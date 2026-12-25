import { Fragment, useEffect, useMemo, useState, type ReactNode } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  useReactTable
} from "@tanstack/react-table";
import { useForm } from "react-hook-form";
import { Link, useSearchParams } from "react-router-dom";
import type { DateRange } from "react-day-picker";
import { z } from "zod";
import {
  ArrowClockwiseIcon,
  ArrowLeftIcon,
  ArrowSquareOutIcon,
  CalendarBlankIcon,
  FunnelIcon,
  PauseIcon,
  PlayIcon,
  WarningCircleIcon,
  XIcon
} from "@phosphor-icons/react";
import {
  Badge,
  Button,
  Collapsible,
  DatePicker,
  Empty,
  Input,
  Loader,
  Popover,
  Table,
  Tabs
} from "@cloudflare/kumo";
import {
  endOfDay,
  format,
  formatDuration,
  intervalToDuration,
  startOfDay,
  subDays,
  subHours
} from "date-fns";

import type {
  ActiveConnectionsResponse,
  AdminNode,
  AdminUser,
  NetworkEvent,
  NetworkEventHostsResponse,
  NetworkEventSeriesResponse,
  NetworkEventsResponse,
  SeriesBucket,
  ServiceCatalogResponse,
  ServiceUsageGroup,
  ServiceUsageResponse
} from "../types";
import { useAdminApi } from "@/admin/api";
import { adminKeys, queryString } from "@/admin/query";
import { dayBucketOffsetMinutes, HOUR_MS, parseDateParam, seriesSpanMillis } from "@/admin/time-range";
import { TableCard, TableEmpty, TableError, TableLoading } from "@/components/admin-table";
import { LogExpandButton, LogRowDetails } from "@/components/log-row-details";
import { LogWorkspace, LogFieldsToggle, LogActions, LogResults, manualLogQueryOptions } from "@/components/log-workspace";
import { AppPageHeader } from "@/components/app-page-header";
import { RankedBarList, type RankedBarRow } from "@/components/chart/ranked-bar-list";
import { TimeBarChart, type TimeSeries } from "@/components/chart/time-bar-chart";
import { CountryFlag } from "@/components/country-flag";
import { NodeSelect } from "@/components/node-select";
import { ServiceIcon } from "@/components/service-icon";
import { CategorySelect, ServiceSelect } from "@/components/service-select";
import { UserSelect } from "@/components/user-select";
import { errorMessage, formatBytes } from "../utils";

export { seriesSpanMillis };

type RangePreset = "1h" | "24h" | "7d" | "30d" | "custom" | "all";

// Logs reads a server-owned union; unavailable legacy metadata stays null.

type ColumnMeta = {
  headClassName?: string;
  cellClassName?: string;
};

/**
 * The six filters every network-event endpoint reads with identical semantics.
 * One object feeds the table, the activity chart and the audit panel so the
 * three can never disagree about what is being shown.
 */
type EventScope = {
  search?: string;
  action?: string;
  node?: string;
  user?: string;
  service?: string;
  category?: string;
  start?: string;
  end?: string;
};

const filterSchema = z.object({
  search: z.string(),
  action: z.string(),
  node: z.string(),
  user: z.string(),
  service: z.string(),
  category: z.string(),
  range: z.enum(["1h", "24h", "7d", "30d", "custom", "all"])
});

type FilterValues = z.infer<typeof filterSchema>;

const defaultFilters: FilterValues = {
  search: "",
  action: "all",
  node: "all",
  user: "all",
  service: "all",
  category: "all",
  range: "24h"
};


/** Span at or below which the server derives hour buckets when `bucket` is absent. */
const DERIVED_HOUR_SPAN_MS = 48 * HOUR_MS;
/**
 * 168 hourly bars is the practical ceiling in a full-width card, so hourly is
 * withdrawn past a week. The server independently rejects hour buckets at eight
 * days, which makes this a usability limit rather than the safety limit.
 */
const HOUR_BUCKET_MAX_SPAN_MS = 7 * 24 * HOUR_MS;
/** Available top-N page sizes for the service audit ranking ("all" disables truncation). */
type AuditServiceLimit = 10 | 25 | 50 | 100 | "all";
const AUDIT_SERVICE_LIMITS: readonly AuditServiceLimit[] = [10, 25, 50, 100, "all"];
const DEFAULT_AUDIT_SERVICE_LIMIT: AuditServiceLimit = 25;
/** Hosts requested for a service drill-down. */
const AUDIT_HOST_ROWS = 50;
/** Destinations requested for the connection-stream byte ranking. */
/** Aggregated connection rows shown when drilling into one destination. */
const columnHelper = createColumnHelper<NetworkEvent>();

function validRange(value: string | null): RangePreset {
  if (value === "1h" || value === "24h" || value === "7d" || value === "30d" || value === "custom" || value === "all") {
    return value;
  }
  return "24h";
}

function filtersFromSearchParams(params: URLSearchParams): FilterValues {
  return {
    search: params.get("search") ?? "",
    action: params.get("action") ?? "all",
    node: params.get("node") ?? "all",
    user: params.get("user") ?? "all",
    service: params.get("service") ?? "all",
    category: params.get("category") ?? "all",
    range: validRange(params.get("range"))
  };
}

function resolveTimeRange(filters: FilterValues, startParam: string | null, endParam: string | null, now: Date) {
  if (filters.range === "all") {
    return { start: undefined, end: undefined, label: "All time" };
  }
  if (filters.range === "custom") {
    const start = parseDateParam(startParam);
    const end = parseDateParam(endParam);
    if (!start || !end) {
      return { start: undefined, end: undefined, label: "Custom range" };
    }
    return { start: start.toISOString(), end: end.toISOString(), label: `${format(start, "MMM d")} - ${format(end, "MMM d")}` };
  }
  if (filters.range === "1h") {
    return { start: subHours(now, 1).toISOString(), end: now.toISOString(), label: "Last hour" };
  }
  if (filters.range === "7d") {
    return { start: subDays(now, 7).toISOString(), end: now.toISOString(), label: "Last 7 days" };
  }
  if (filters.range === "30d") {
    return { start: subDays(now, 30).toISOString(), end: now.toISOString(), label: "Last 30 days" };
  }
  return { start: subHours(now, 24).toISOString(), end: now.toISOString(), label: "Last 24 hours" };
}

function dateRangeFromParams(filters: FilterValues, startParam: string | null, endParam: string | null, now: Date): DateRange {
  if (filters.range === "all") {
    return { from: undefined, to: undefined };
  }
  const resolved = resolveTimeRange(filters, startParam, endParam, now);
  const start = resolved.start ? parseDateParam(resolved.start) : subHours(now, 24);
  const end = resolved.end ? parseDateParam(resolved.end) : now;
  return { from: start ?? subHours(now, 24), to: end ?? now };
}

/**
 * Granularity actually sent to the server. The URL keeps the operator's choice,
 * but an unbounded or week-plus range can only be charted by day, so the choice
 * is clamped here instead of being answered with a 422.
 */
export function resolveSeriesBucket(
  requested: string | null,
  spanMs: number | null
): { bucket: SeriesBucket; hourAllowed: boolean } {
  const hourAllowed = spanMs !== null && spanMs <= HOUR_BUCKET_MAX_SPAN_MS;
  if (!hourAllowed) return { bucket: "day", hourAllowed };
  if (requested === "hour" || requested === "day") return { bucket: requested, hourAllowed };
  return { bucket: spanMs <= DERIVED_HOUR_SPAN_MS ? "hour" : "day", hourAllowed };
}

export function bucketOffsetMinutes(bucket: SeriesBucket, now = new Date()): number {
  return dayBucketOffsetMinutes(bucket, now);
}

function validBreakdown(value: string | null): ServiceUsageGroup {
  return value === "category" ? "category" : "service";
}

/**
 * Ranking dimension for the connection-stream host list. The server reads it
 * through the shared `group` whitelist and answers 422 for anything else, so the
 * URL is narrowed to the two values it accepts before a request is built.
 */
function formatEventTime(value: string): string {
  const date = parseDateParam(value);
  return date ? format(date, "MMM d, HH:mm") : "n/a";
}

function formatCount(value: number): string {
  return value.toLocaleString();
}

/** Units the summed session time is rendered in, largest first. */
const DURATION_UNITS = ["years", "months", "days", "hours", "minutes", "seconds"] as const;
const DURATION_SUFFIXES: Record<string, string> = {
  xYears: "y", xMonths: "mo", xDays: "d", xHours: "h", xMinutes: "m", xSeconds: "s"
};

/** Report observed lifecycle state without treating legacy buckets as sessions. */
export function connectionStatus(event: Pick<NetworkEvent, "connection_id" | "connections_closed">): { label: string; description: string; variant: "secondary" | "info" } {
  if (!event.connection_id) {
    return { label: "Aggregated", description: "This bucket contains multiple connections.", variant: "secondary" };
  }
  if (event.connections_closed == null) {
    return { label: "Unknown", description: "Connection lifecycle state is unavailable.", variant: "secondary" };
  }
  if (event.connections_closed > 0) {
    return { label: "Closed", description: "A connection close event was observed.", variant: "secondary" };
  }
  return { label: "Last seen active", description: "No close event observed yet.", variant: "info" };
}

/** Render the two largest non-zero units using compact table labels. */
export function formatDurationMs(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0s";
  if (value < 1000) return "<1s";
  const duration = intervalToDuration({ start: 0, end: Math.round(value) });
  return formatDuration(duration, {
    format: DURATION_UNITS.filter((unit) => (duration[unit] ?? 0) > 0).slice(0, 2),
    delimiter: "",
    zero: false,
    locale: { formatDistance: (token, count) => `${count}${DURATION_SUFFIXES[token]}` }
  });
}

function sourceLabel(source: string): string {
  if (source === "publicsuffix") return "Public suffix";
  if (source === "ip") return "IP literal";
  if (!source) return "Unknown";
  return source.charAt(0).toUpperCase() + source.slice(1);
}

function eventDestination(event: NetworkEvent): string {
  if (!event.target_host) return "n/a";
  return event.target_port ? `${event.target_host}:${event.target_port}` : event.target_host;
}

function columnClass(column: { columnDef: { meta?: unknown } }, key: keyof ColumnMeta) {
  return ((column.columnDef.meta as ColumnMeta | undefined)?.[key] ?? "") as string;
}

function Panel({ children, className = "" }: { children: ReactNode; className?: string }) {
  return (
    <div className={`flex flex-col rounded-lg border border-kumo-line bg-kumo-base ${className}`}>{children}</div>
  );
}

function PanelHeader({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 border-b border-kumo-line px-4 py-3">
      {children}
    </div>
  );
}

/** Panel-shaped counterpart to `TableError`: a failed query never reads as empty. */
function PanelError({ children }: { children: string }) {
  return (
    <div className="flex min-h-36 items-center justify-center gap-2 p-4 text-sm text-kumo-danger">
      <WarningCircleIcon className="size-4 shrink-0" aria-hidden="true" />
      {children}
    </div>
  );
}

function PanelNotice({ title, description }: { title: string; description?: string }) {
  return (
    <div className="flex min-h-36 items-center justify-center p-4">
      <Empty size="sm" title={title} description={description} />
    </div>
  );
}

/**
 * Connections over time, bucketed by the server.
 *
 * Every bucket boundary, zero-filled gap and ordering decision belongs to
 * `/network-events/series`; this component plots the points it is handed. The
 * previous client-side version aggregated only the visible table page, so
 * paging changed the chart — no client-side variant can fix that.
 */
export function ActivityPanel({
  scope,
  scopeKey,
  bucket,
  hourAllowed,
  onBucketChange,
  onTimeRangeChange
}: {
  scope: EventScope;
  scopeKey: object;
  bucket: SeriesBucket;
  hourAllowed: boolean;
  onBucketChange: (bucket: SeriesBucket) => void;
  onTimeRangeChange: (fromMs: number, toMs: number) => void;
}) {
  const { request } = useAdminApi();
  const offsetMinutes = bucketOffsetMinutes(bucket);
  const bounded = Boolean(scope.start && scope.end);
  const path = "/api/admin/network-events/series" + queryString({
    ...scope,
    bucket,
    offset_minutes: offsetMinutes,
    group: "total"
  });
  const query = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.networkEventSeries({ ...scopeKey, bucket, offsetMinutes }),
    queryFn: ({ signal }) => request<NetworkEventSeriesResponse>(path, { signal }),
    placeholderData: (previous) => previous,
    enabled: bounded
  });

  const series = useMemo<TimeSeries[]>(() => {
    const total = query.data?.series[0];
    if (!total) return [];
    return [{
      key: total.key,
      label: total.label,
      points: total.points.map((point) => [Date.parse(point.bucket_start), point.count] as [number, number])
    }];
  }, [query.data]);

  const granularity = bucket === "hour" ? "hour" : "day";

  return (
    <Panel>
      <PanelHeader>
        <h2 className="text-sm font-semibold text-kumo-default">Connection starts</h2>
        <div className="flex items-center gap-1" role="group" aria-label="Chart granularity">
          <Button
            size="sm"
            variant={bucket === "hour" ? "primary" : "secondary"}
            aria-pressed={bucket === "hour"}
            disabled={!hourAllowed}
            title={hourAllowed ? undefined : "Hourly buckets cover at most 7 days"}
            onClick={() => onBucketChange("hour")}
          >
            Hourly
          </Button>
          <Button
            size="sm"
            variant={bucket === "day" ? "primary" : "secondary"}
            aria-pressed={bucket === "day"}
            onClick={() => onBucketChange("day")}
          >
            Daily
          </Button>
        </div>
      </PanelHeader>

      {!bounded ? (
        <PanelNotice title="Activity needs a bounded time range" />
      ) : query.error ? (
        <PanelError>{errorMessage(query.error)}</PanelError>
      ) : (
        <div className="px-2 pt-2">
          <TimeBarChart
            series={series}
            bucket={bucket}
            height={150}
            loading={query.isLoading}
            valueFormat={formatCount}
            yAxisName="Connections"
            ariaDescription={`Connections per ${granularity} for the selected filters, oldest bucket first.`}
            onTimeRangeChange={onTimeRangeChange}
          />
        </div>
      )}

    </Panel>
  );
}

/**
 * Which services the filtered connections went to.
 *
 * This is a connection count, never a volume: `log_events` carries no byte
 * columns and traffic deltas carry no host, so bytes cannot be attributed to a
 * destination at all. Every label here says "connections" on purpose.
 */
export function ServiceAuditPanel({
  scope,
  scopeKey,
  breakdown,
  onBreakdownChange,
  service,
  onServiceChange,
  category = "",
  onCategoryChange,
  onOpenHostInLogs,
  onOpenInLogs
}: {
  scope: EventScope;
  scopeKey: object;
  breakdown: ServiceUsageGroup;
  onBreakdownChange: (breakdown: ServiceUsageGroup) => void;
  service: string;
  onServiceChange: (service: string) => void;
  category?: string;
  onCategoryChange?: (category: string) => void;
  onOpenHostInLogs?: (host: string) => void;
  onOpenInLogs?: (target: { service?: string; category?: string }) => void;
}) {
  const { request } = useAdminApi();
  const [serviceLimit, setServiceLimit] = useState<AuditServiceLimit>(DEFAULT_AUDIT_SERVICE_LIMIT);
  const [filterInput, setFilterInput] = useState("");
  const [debouncedQuery, setDebouncedQuery] = useState("");

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(filterInput.trim()), 180);
    return () => window.clearTimeout(timer);
  }, [filterInput]);

  // Exclude `service` from the ranking query so the summary/label stays available
  // while drilling into hosts, but keep `category` so category drilldown narrows services.
  const auditScope = useMemo<EventScope>(() => ({
    ...scope,
    service: undefined,
    category: category || undefined
  }), [scope, category]);

  const servicesPath = "/api/admin/network-events/services" + queryString({
    ...auditScope,
    group: breakdown,
    limit: serviceLimit === "all" ? undefined : serviceLimit,
    all: serviceLimit === "all" ? true : undefined,
    q: debouncedQuery || undefined
  });
  const servicesQuery = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.networkEventServices({
      ...scopeKey,
      service: undefined,
      category: category || undefined,
      group: breakdown,
      limit: serviceLimit,
      q: debouncedQuery
    }),
    queryFn: ({ signal }) => request<ServiceUsageResponse>(servicesPath, { signal }),
    placeholderData: (previous) => previous
  });

  const hostsPath = "/api/admin/network-events/hosts" + queryString({
    ...auditScope,
    service: service || undefined,
    limit: AUDIT_HOST_ROWS
  });
  const hostsQuery = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.networkEventHosts({ ...scopeKey, category: category || undefined, service }),
    queryFn: ({ signal }) => request<NetworkEventHostsResponse>(hostsPath, { signal }),
    placeholderData: (previous) => previous,
    enabled: service !== ""
  });

  const usage = servicesQuery.data;
  const rows = useMemo<RankedBarRow[]>(
    () => (usage?.rows ?? []).map((row) => ({
      key: row.key,
      label: row.label,
      value: row.connections,
      secondary: `${formatCount(row.hosts)} ${row.hosts === 1 ? "host" : "hosts"}`,
      icon: breakdown === "service" ? <ServiceIcon serviceKey={row.key} category={row.category} size="xs" /> : undefined
    })),
    [usage?.rows, breakdown]
  );
  const serviceLabel = usage?.rows.find((row) => row.key === service)?.label ?? service;
  const hosts = hostsQuery.data?.hosts ?? [];

  const handleRowSelect = (key: string) => {
    if (breakdown === "category") {
      if (onCategoryChange) {
        onCategoryChange(key);
        onBreakdownChange("service");
      }
      return;
    }
    onServiceChange(key);
  };

  return (
    <Panel>
      <PanelHeader>
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-sm font-semibold text-kumo-default">
            {service
              ? `Hosts in ${serviceLabel}`
              : category
                ? `Services in ${category}`
                : breakdown === "category"
                  ? "Connections by category"
                  : "Connections by service"}
          </h2>
          {!service && usage ? (
            <span className="text-xs text-kumo-subtle tabular-nums">
              {formatCount(usage.rows.length)}
              {usage.other && usage.other.connections > 0 ? "+" : ""}
            </span>
          ) : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {service ? (
            <>
              {onOpenInLogs ? (
                <Button
                  size="sm"
                  variant="secondary"
                  icon={ArrowSquareOutIcon}
                  onClick={() => onOpenInLogs({ service })}
                >
                  View in logs
                </Button>
              ) : null}
              <Button size="sm" variant="secondary" icon={ArrowLeftIcon} onClick={() => onServiceChange("")}>
                All services
              </Button>
            </>
          ) : (
            <>
              {category ? (
                <>
                  {onOpenInLogs ? (
                    <Button
                      size="sm"
                      variant="secondary"
                      icon={ArrowSquareOutIcon}
                      onClick={() => onOpenInLogs({ category })}
                    >
                      View in logs
                    </Button>
                  ) : null}
                  {onCategoryChange ? (
                    <Button size="sm" variant="secondary" icon={ArrowLeftIcon} onClick={() => onCategoryChange("")}>
                      All categories
                    </Button>
                  ) : null}
                </>
              ) : null}
              <Input
                type="search"
                size="sm"
                placeholder={breakdown === "category" ? "Filter categories…" : "Filter services…"}
                aria-label="Filter services or categories"
                value={filterInput}
                onChange={(event) => setFilterInput(event.target.value)}
                className="w-40 sm:w-48"
              />
              <div className="flex items-center gap-1" role="group" aria-label="Service row limit">
                {AUDIT_SERVICE_LIMITS.map((limit) => (
                  <Button
                    key={limit}
                    size="sm"
                    variant={serviceLimit === limit ? "primary" : "secondary"}
                    aria-pressed={serviceLimit === limit}
                    onClick={() => setServiceLimit(limit)}
                  >
                    {limit === "all" ? "All" : `Top ${limit}`}
                  </Button>
                ))}
              </div>
              <div className="flex items-center gap-1" role="group" aria-label="Audit breakdown">
                <Button
                  size="sm"
                  variant={breakdown === "service" ? "primary" : "secondary"}
                  aria-pressed={breakdown === "service"}
                  onClick={() => onBreakdownChange("service")}
                >
                  Services
                </Button>
                <Button
                  size="sm"
                  variant={breakdown === "category" ? "primary" : "secondary"}
                  aria-pressed={breakdown === "category"}
                  onClick={() => {
                    if (category && onCategoryChange) onCategoryChange("");
                    onBreakdownChange("category");
                  }}
                >
                  Categories
                </Button>
              </div>
            </>
          )}
        </div>
      </PanelHeader>

      {service ? (
        hostsQuery.error ? (
          <PanelError>{errorMessage(hostsQuery.error)}</PanelError>
        ) : hostsQuery.isLoading ? (
          <div className="flex min-h-36 items-center justify-center"><Loader size={20} /></div>
        ) : hosts.length === 0 ? (
          <PanelNotice title="No hosts in this service" />
        ) : (
          <>
            <div
              tabIndex={0}
              role="region"
              aria-label={`Hosts in ${serviceLabel}`}
              className="overflow-x-auto overscroll-x-contain focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-kumo-brand"
            >
              <Table className="min-w-[720px] table-fixed">
                <caption className="sr-only">Hosts in {serviceLabel}</caption>
                <Table.Header variant="compact">
                  <Table.Row>
                    <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-72">Host</Table.Head>
                    <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-36">Category</Table.Head>
                    <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-32">Match</Table.Head>
                    <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-28">Connections</Table.Head>
                    <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-40">Last seen</Table.Head>
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {hosts.map((host) => (
                    <Table.Row key={host.host}>
                      <Table.Cell className="w-72">
                        {onOpenHostInLogs ? (
                          <button
                            type="button"
                            onClick={() => onOpenHostInLogs(host.host)}
                            className="block max-w-full truncate text-left font-mono text-xs text-kumo-default hover:underline"
                            title={`Inspect ${host.host} in logs`}
                          >
                            {host.host}
                          </button>
                        ) : (
                          <span className="block truncate text-kumo-default" title={host.host}>{host.host}</span>
                        )}
                      </Table.Cell>
                      <Table.Cell className="w-36">
                        <span className="block truncate text-kumo-subtle" title={host.category}>{host.category || "n/a"}</span>
                      </Table.Cell>
                      <Table.Cell className="w-32">
                        <Badge variant="secondary">{sourceLabel(host.source)}</Badge>
                      </Table.Cell>
                      <Table.Cell className="w-28">
                        <span className="whitespace-nowrap text-kumo-default tabular-nums">{formatCount(host.connections)}</span>
                      </Table.Cell>
                      <Table.Cell className="w-40">
                        <span className="whitespace-nowrap text-kumo-subtle">{formatEventTime(host.last_seen)}</span>
                      </Table.Cell>
                    </Table.Row>
                  ))}
                </Table.Body>
              </Table>
            </div>
            <p className="border-t border-kumo-line px-4 py-2 text-xs text-kumo-subtle">
              Showing {formatCount(hosts.length)} of {formatCount(hostsQuery.data?.total ?? hosts.length)} hosts.
            </p>
          </>
        )
      ) : servicesQuery.error ? (
        <PanelError>{errorMessage(servicesQuery.error)}</PanelError>
      ) : (
        <>
          <div className="px-2 py-1.5">
            <RankedBarList
              rows={rows}
              total={usage?.total_connections ?? 0}
              otherRow={
                usage?.other && usage.other.connections > 0
                  ? {
                      label: usage.other.label || "Other",
                      value: usage.other.connections,
                      secondary: `${formatCount(usage.other.hosts)} ${usage.other.hosts === 1 ? "host" : "hosts"}`
                    }
                  : undefined
              }
              valueFormat={formatCount}
              maxRows={serviceLimit === "all" ? Number.MAX_SAFE_INTEGER : serviceLimit}
              loading={servicesQuery.isLoading}
              emptyLabel={debouncedQuery ? `No matches for "${debouncedQuery}"` : "No classified connections in this range"}
              onSelect={breakdown === "service" || onCategoryChange ? handleRowSelect : undefined}
            />
          </div>
          {usage?.truncated ? (
            <p className="border-t border-kumo-line px-4 py-2 text-xs text-kumo-subtle">
              More distinct hosts than one breakdown can classify; ranking is partial.
            </p>
          ) : null}
        </>
      )}
    </Panel>
  );
}

function ActiveConnectionsPanel({
  node,
  user,
  search,
  service,
  category,
  nodes,
  users
}: {
  node?: string;
  user?: string;
  search?: string;
  service?: string;
  category?: string;
  nodes: readonly AdminNode[];
  users: readonly AdminUser[];
}) {
  const { request } = useAdminApi();
  const [live, setLive] = useState(true);
  const queryParams = { node, user, search, service, category, limit: 200 };
  const activeQuery = useQuery({
    queryKey: adminKeys.activeConnections(queryParams),
    queryFn: ({ signal }) =>
      request<ActiveConnectionsResponse>("/api/admin/network-events/active" + queryString(queryParams), { signal }),
    refetchInterval: live ? 3_000 : false,
    placeholderData: (previous) => previous
  });

  const nodeByName = useMemo(() => new Map(nodes.map((n) => [n.name, n])), [nodes]);
  const userByName = useMemo(() => new Map(users.map((u) => [u.name, u])), [users]);
  const data = activeQuery.data;
  const rows = data?.connections ?? [];

  return (
    <Panel>
      <PanelHeader>
        <div className="flex flex-wrap items-center gap-3">
          <h2 className="text-sm font-semibold text-kumo-default">Active connections</h2>
          {data ? (
            <div className="flex flex-wrap items-center gap-2 text-xs text-kumo-subtle tabular-nums">
              <Badge variant={data.total > 0 ? "primary" : "secondary"}>{formatCount(data.total)} live</Badge>
              <span>↑ {formatBytes(data.total_uplink_bytes)}</span>
              <span>↓ {formatBytes(data.total_downlink_bytes)}</span>
            </div>
          ) : null}
        </div>
        <div className="flex items-center gap-1.5">
          <Button
            size="sm"
            variant={live ? "primary" : "secondary"}
            icon={live ? PauseIcon : PlayIcon}
            onClick={() => setLive((v) => !v)}
          >
            {live ? "Live (3s)" : "Paused"}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            icon={ArrowClockwiseIcon}
            loading={activeQuery.isFetching}
            onClick={() => void activeQuery.refetch()}
          >
            Refresh
          </Button>
        </div>
      </PanelHeader>

      {activeQuery.error ? (
        <PanelError>{errorMessage(activeQuery.error)}</PanelError>
      ) : activeQuery.isLoading ? (
        <div className="flex min-h-36 items-center justify-center"><Loader size={20} /></div>
      ) : rows.length === 0 ? (
        <PanelNotice title="No active connections reported right now" />
      ) : (
        <div
          tabIndex={0}
          role="region"
          aria-label="Active connections"
          className="overflow-x-auto overscroll-x-contain focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-kumo-brand"
        >
          <Table className="min-w-[880px] table-fixed">
            <caption className="sr-only">Active connections</caption>
            <Table.Header variant="compact">
              <Table.Row>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-72">Destination</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-36">User</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-36">Node</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-36">Source IP</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-28">Protocol</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-24">Upload</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-24">Download</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-24">Duration</Table.Head>
                <Table.Head {...({ scope: "col" } as Record<string, string>)} className="w-28">Outbound</Table.Head>
              </Table.Row>
            </Table.Header>
            <Table.Body>
              {rows.map((conn) => {
                const matchedNode = nodeByName.get(conn.node_name);
                const matchedUser = userByName.get(conn.user_name);
                const dest = conn.target_port > 0 ? `${conn.target_host}:${conn.target_port}` : conn.target_host;
                const proto = [conn.network, conn.protocol].filter(Boolean).join(" · ") || "—";
                return (
                  <Table.Row key={`${conn.node_name}:${conn.connection_id}`}>
                    <Table.Cell className="w-72">
                      <div className="flex min-w-0 items-center gap-2">
                        <ServiceIcon serviceKey={conn.service} category={conn.service_category} size="xs" />
                        <div className="min-w-0">
                          <div className="truncate text-kumo-default" title={dest}>{dest}</div>
                          <div className="truncate text-xs text-kumo-subtle">{conn.service_label}</div>
                        </div>
                      </div>
                    </Table.Cell>
                    <Table.Cell className="w-36">
                      {matchedUser ? (
                        <Link
                          to={`/users/${encodeURIComponent(matchedUser.id)}`}
                          className="block truncate text-kumo-default hover:underline"
                          title={matchedUser.display_name || matchedUser.name}
                        >
                          {matchedUser.display_name?.trim() || matchedUser.name}
                        </Link>
                      ) : (
                        <span className="block truncate text-kumo-subtle" title={conn.user_name || conn.auth_name}>
                          {conn.user_name || conn.auth_name || "—"}
                        </span>
                      )}
                    </Table.Cell>
                    <Table.Cell className="w-36">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <CountryFlag code={matchedNode?.country_code} size="xs" />
                        {matchedNode ? (
                          <Link
                            to={`/nodes/${encodeURIComponent(matchedNode.id)}`}
                            className="truncate text-kumo-default hover:underline"
                            title={conn.node_name}
                          >
                            {conn.node_name}
                          </Link>
                        ) : (
                          <span className="truncate text-kumo-subtle" title={conn.node_name}>{conn.node_name || "—"}</span>
                        )}
                      </div>
                    </Table.Cell>
                    <Table.Cell className="w-36">
                      <span className="block truncate font-mono text-xs text-kumo-subtle" title={conn.source_ip}>{conn.source_ip || "—"}</span>
                    </Table.Cell>
                    <Table.Cell className="w-28">
                      <span className="block truncate text-xs text-kumo-subtle uppercase">{proto}</span>
                    </Table.Cell>
                    <Table.Cell className="w-24">
                      <span className="whitespace-nowrap text-kumo-default tabular-nums">{formatBytes(conn.uplink_bytes)}</span>
                    </Table.Cell>
                    <Table.Cell className="w-24">
                      <span className="whitespace-nowrap text-kumo-default tabular-nums">{formatBytes(conn.downlink_bytes)}</span>
                    </Table.Cell>
                    <Table.Cell className="w-24">
                      <span className="whitespace-nowrap text-kumo-subtle tabular-nums">{formatDurationMs(conn.duration_ms)}</span>
                    </Table.Cell>
                    <Table.Cell className="w-28">
                      <span className="block truncate text-kumo-subtle" title={conn.outbound}>{conn.outbound || "—"}</span>
                    </Table.Cell>
                  </Table.Row>
                );
              })}
            </Table.Body>
          </Table>
        </div>
      )}
    </Panel>
  );
}

export function NetworkEventsPage() {
  const [expandedEvent, setExpandedEvent] = useState<string | null>(null);
  const { request } = useAdminApi();
  const [searchParams, setSearchParams] = useSearchParams();
  const [nowAnchor, setNowAnchor] = useState(() => new Date());
  const [refreshGeneration, setRefreshGeneration] = useState(0);
  const [filterOpen, setFilterOpen] = useState(false);
  const [rangeOpen, setRangeOpen] = useState(false);
  const filters = useMemo(() => filtersFromSearchParams(searchParams), [searchParams]);
  const startParam = searchParams.get("start");
  const endParam = searchParams.get("end");
  const perPage = Math.max(1, Math.min(Number(searchParams.get("limit") ?? 25) || 25, 100));
  const offset = Math.max(0, Number(searchParams.get("offset") ?? 0) || 0);
  const timeRange = useMemo(() => resolveTimeRange(filters, startParam, endParam, nowAnchor), [endParam, filters, nowAnchor, startParam]);
  const [draftRange, setDraftRange] = useState<DateRange>(() => dateRangeFromParams(filters, startParam, endParam, nowAnchor));
  const { bucket, hourAllowed } = resolveSeriesBucket(
    searchParams.get("bucket"),
    seriesSpanMillis(timeRange.start, timeRange.end)
  );
  const breakdown = validBreakdown(searchParams.get("breakdown"));
  const service = filters.service === "all" ? "" : filters.service;
  const category = filters.category === "all" ? "" : filters.category;
  const viewParam = searchParams.get("view");
  const view = viewParam === "services" ? "services" : viewParam === "active" ? "active" : "logs";

  const form = useForm<FilterValues>({
    resolver: zodResolver(filterSchema),
    values: filters
  });
  const formValues = form.watch();

  useEffect(() => {
    setDraftRange(dateRangeFromParams(filters, startParam, endParam, nowAnchor));
  }, [endParam, filters, nowAnchor, startParam]);

  function writeParams(values: FilterValues, nextLimit = perPage, nextOffset = 0, nextStart = startParam, nextEnd = endParam) {
    if (values.range !== "custom") setNowAnchor(new Date());
    const next = new URLSearchParams();
    if (values.search.trim()) next.set("search", values.search.trim());
    if (values.action !== "all") next.set("action", values.action);
    if (values.node !== "all") next.set("node", values.node);
    if (values.user !== "all") next.set("user", values.user);
    if (values.service !== "all") next.set("service", values.service);
    if (values.category !== "all") next.set("category", values.category);
    if (values.range !== "24h") next.set("range", values.range);
    if (values.range === "custom") {
      if (nextStart) next.set("start", nextStart);
      if (nextEnd) next.set("end", nextEnd);
    }
    // View preferences survive a filter change; only an explicit reset drops them.
    for (const key of ["bucket", "breakdown", "view"] as const) {
      const carried = searchParams.get(key);
      if (carried) next.set(key, carried);
    }
    next.set("limit", String(nextLimit));
    if (nextOffset > 0) next.set("offset", String(nextOffset));
    setSearchParams(next);
  }

  function setViewParam(key: "bucket" | "breakdown" | "service" | "category" | "view", value: string) {
    const next = new URLSearchParams(searchParams);
    if (value) next.set(key, value);
    else next.delete(key);
    setSearchParams(next);
  }

  function openHostInLogs(host: string) {
    const next = new URLSearchParams(searchParams);
    next.delete("view");
    next.delete("service");
    next.delete("offset");
    next.set("search", host);
    setSearchParams(next);
  }

  function openFilterInLogs(target: { service?: string; category?: string }) {
    const next = new URLSearchParams(searchParams);
    next.delete("view");
    next.delete("offset");
    if (target.service) {
      next.set("service", target.service);
    }
    if (target.category) {
      next.set("category", target.category);
    }
    setSearchParams(next);
  }

  function applyFilters(values: FilterValues) {
    writeParams(values, perPage, 0);
  }

  function clearFilters() {
    form.reset(defaultFilters);
    setSearchParams(new URLSearchParams({ limit: String(perPage) }));
  }

  function setRangePreset(value: RangePreset) {
    form.setValue("range", value);
    if (value !== "custom") {
      writeParams({ ...form.getValues(), range: value }, perPage, 0, null, null);
      setRangeOpen(false);
    }
  }

  function applyCustomRange() {
    const current = form.getValues();
    if (current.range !== "custom") {
      writeParams(current, perPage, 0, null, null);
      return;
    }
    const from = draftRange.from ? startOfDay(draftRange.from).toISOString() : null;
    const to = draftRange.to ? endOfDay(draftRange.to).toISOString() : draftRange.from ? endOfDay(draftRange.from).toISOString() : null;
    writeParams({ ...current, range: "custom" }, perPage, 0, from, to);
  }

  // Dragging across the chart narrows every query on the page, not just the chart.
  function applyChartRange(fromMs: number, toMs: number) {
    if (!Number.isFinite(fromMs) || !Number.isFinite(toMs) || toMs <= fromMs) return;
    writeParams(
      { ...form.getValues(), range: "custom" },
      perPage,
      0,
      new Date(fromMs).toISOString(),
      new Date(toMs).toISOString()
    );
  }

  const scope = useMemo<EventScope>(() => ({
    search: filters.search.trim() || undefined,
    action: filters.action === "all" ? undefined : filters.action,
    node: filters.node === "all" ? undefined : filters.node,
    user: filters.user === "all" ? undefined : filters.user,
    service: filters.service === "all" ? undefined : filters.service,
    category: filters.category === "all" ? undefined : filters.category,
    start: timeRange.start,
    end: timeRange.end
  }), [filters, timeRange.end, timeRange.start]);

  // Preset ranges deliberately key on the preset instead of their exact
  // millisecond timestamps. This lets a quick route revisit use TanStack's
  // short-lived cache; once stale, the current queryFn still fetches a fresh
  // time window. Custom ranges retain their exact boundaries in the key.
  const scopeKey = useMemo(() => ({
    search: filters.search.trim(),
    action: filters.action,
    node: filters.node,
    user: filters.user,
    service: filters.service,
    category: filters.category,
    range: filters.range,
    start: filters.range === "custom" ? timeRange.start : undefined,
    end: filters.range === "custom" ? timeRange.end : undefined,
    refreshGeneration
  }), [filters, refreshGeneration, timeRange.end, timeRange.start]);

  const eventsQuery = useInfiniteQuery({
    ...manualLogQueryOptions,
    queryKey: [...adminKeys.networkEvents({ ...scopeKey, limit: perPage, offset }), "infinite"],
    initialPageParam: offset,
    queryFn: ({ signal, pageParam }) => request<NetworkEventsResponse>("/api/admin/network-events" + queryString({ ...scope, limit: perPage, offset: pageParam }), { signal }),
    getNextPageParam: (last, _pages, previousOffset) => {
      const next = previousOffset + last.events.length;
      return last.events.length && next < last.total ? next : undefined;
    }
  });
  const nodesQuery = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.nodes,
    queryFn: ({ signal }) => request<AdminNode[]>("/api/admin/nodes", { signal })
  });
  const usersQuery = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.users(false),
    queryFn: ({ signal }) => request<AdminUser[]>("/api/admin/users", { signal })
  });
  const catalogQuery = useQuery({
    ...manualLogQueryOptions,
    queryKey: adminKeys.networkEventCatalog,
    queryFn: ({ signal }) => request<ServiceCatalogResponse>("/api/admin/network-events/catalog", { signal }),
    staleTime: 10 * 60_000
  });
  const catalogServices = useMemo(() => catalogQuery.data?.services ?? [], [catalogQuery.data?.services]);
  const catalogCategories = useMemo(() => catalogQuery.data?.categories ?? [], [catalogQuery.data?.categories]);
  const activeServiceItem = useMemo(
    () => (service ? catalogServices.find((item) => item.key === service) : undefined),
    [catalogServices, service]
  );

  const events = useMemo(() => eventsQuery.data?.pages.flatMap((page) => page.events) ?? [], [eventsQuery.data]);
  const total = eventsQuery.data?.pages[0]?.total ?? 0;
  const activeFilterCount = [
    filters.search.trim() !== "",
    filters.action !== "all",
    filters.node !== "all",
    filters.user !== "all",
    filters.service !== "all",
    filters.category !== "all",
    filters.range !== defaultFilters.range
  ].filter(Boolean).length;

  function applyPanelFilters() {
    void form.handleSubmit((values) => {
      applyFilters(values);
      setFilterOpen(false);
    })();
  }

  function clearPanelFilters() {
    clearFilters();
    setFilterOpen(false);
  }

  const columns = useMemo(() => [
    columnHelper.display({ id: "details", header: "Details", cell: () => null }),
    columnHelper.accessor((row) => row.event_time ?? row.started_at ?? row.window_start, {
      id: "event_time",
      header: "Started",
      cell: (info) => (
        <div
          className="flex min-w-0 items-baseline justify-between gap-3 whitespace-nowrap"
          title={`Last observed: ${info.row.original.window_end}`}
        >
          <span className="font-mono text-xs text-kumo-default">{parseDateParam(info.getValue()) ? format(parseDateParam(info.getValue())!, "yyyy-MM-dd HH:mm:ss.SSS") : "—"}</span>
        </div>
      ),
      meta: { headClassName: "w-56", cellClassName: "w-56" }
    }),
    columnHelper.accessor("user_name", {
      header: "User",
      cell: (info) => <span className="block truncate text-kumo-default" title={info.getValue()}>{info.getValue() || "—"}</span>,
      meta: { headClassName: "w-40", cellClassName: "w-40" }
    }),
    columnHelper.accessor("node_name", {
      header: "Node",
      cell: (info) => <span className="block truncate text-kumo-subtle" title={info.getValue()}>{info.getValue() || "—"}</span>,
      meta: { headClassName: "w-28", cellClassName: "w-28" }
    }),
    columnHelper.accessor("source_ip", {
      header: "Source IP",
      cell: (info) => <span className="block truncate font-mono text-sm text-kumo-subtle" title={info.getValue()}>{info.getValue() || "—"}</span>,
      meta: { headClassName: "w-36", cellClassName: "w-36" }
    }),
    columnHelper.display({
      id: "destination",
      header: "Destination",
      cell: (info) => <span className="block truncate text-kumo-default" title={eventDestination(info.row.original)}>{eventDestination(info.row.original)}</span>,
      meta: { headClassName: "w-64", cellClassName: "w-64" }
    }),
    columnHelper.accessor("count", {
      header: "Count",
      cell: (info) => <span className="whitespace-nowrap text-kumo-subtle tabular-nums">{info.getValue()}</span>,
      meta: { headClassName: "w-20", cellClassName: "w-20" }
    }),
    columnHelper.accessor("auth_name", {
      header: "Auth",
      cell: (info) => <span className="block truncate text-kumo-subtle" title={info.getValue()}>{info.getValue() || "—"}</span>,
      meta: { headClassName: "w-44", cellClassName: "w-44" }
    }),
    columnHelper.display({
      id: "connection_status",
      header: "Status",
      cell: (info) => {
        const status = connectionStatus(info.row.original);
        return <span title={status.description}><Badge variant={status.variant} className="whitespace-nowrap">{status.label}</Badge></span>;
      }
    }),
    columnHelper.accessor("network", { header: "Network", cell: (info) => info.getValue() || "—" }),
    columnHelper.accessor("uplink_bytes", { header: "Upload (lifetime)", cell: (info) => !info.row.original.connection_id || info.getValue() == null ? "—" : formatBytes(info.getValue()!) }),
    columnHelper.accessor("downlink_bytes", { header: "Download (lifetime)", cell: (info) => !info.row.original.connection_id || info.getValue() == null ? "—" : formatBytes(info.getValue()!) }),
    columnHelper.accessor("duration_ms", { header: "Duration", cell: (info) => <span className="whitespace-nowrap text-kumo-subtle tabular-nums">{info.getValue() == null || !info.row.original.connections_closed ? "—" : formatDurationMs(info.getValue()!)}</span> }),
    columnHelper.accessor("outbound", { header: "Outbound", cell: (info) => info.getValue() || "—" }),
    columnHelper.accessor("raw_message", {
      header: "Message",
      cell: (info) => <span className="block truncate text-kumo-subtle" title={info.getValue()}>{info.getValue() || "—"}</span>,
      meta: { headClassName: "w-80", cellClassName: "w-80" }
    })
  ], []);

  const table = useReactTable({
    data: events,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId: (row) => row.id ?? [row.node_name, row.auth_name, row.window_start, row.source_ip, row.target_host, row.target_port].join("|"),
    manualPagination: true,
    pageCount: Math.max(1, Math.ceil(total / perPage))
  });

  return (
    <div className="flex min-h-full min-w-0 flex-col bg-kumo-canvas">
      <AppPageHeader
        compact
        title="Network Events"
      />
      <div className="w-full grow bg-kumo-canvas">
        <LogWorkspace>
        <div className="flex w-full min-w-0 flex-col gap-4">
          <section className="flex flex-col gap-4">
            <Tabs
              variant="underline"
              value={view}
              onValueChange={(value) => setViewParam("view", value === "logs" ? "" : value)}
              tabs={[
                { value: "logs", label: "Logs" },
                { value: "services", label: "Service activity" },
                { value: "active", label: "Active" }
              ]}
            />

            <Collapsible.Root open={filterOpen} onOpenChange={setFilterOpen}>
              <div className="bf-log-toolbar flex flex-wrap items-center gap-2">
                <LogFieldsToggle />
                <Collapsible.Trigger render={<Button type="button" variant="secondary" icon={FunnelIcon} />}>Add filter{activeFilterCount > 0 ? <Badge variant="secondary" className="ml-1.5">{activeFilterCount}</Badge> : null}</Collapsible.Trigger>
                <search className="flex min-w-0 flex-1">
                  <form
                    className="flex min-w-0 flex-1 gap-2"
                    onSubmit={form.handleSubmit(applyFilters)}
                  >
                    <Input
                      type="search"
                      placeholder="Search logs…"
                      aria-label="Search network events"
                      autoCorrect="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      className="min-w-0 flex-1"
                      {...form.register("search")}
                    />
                    <Button type="submit" variant="secondary">
                      Search
                    </Button>
                  </form>
                </search>
                <div className="ml-auto flex shrink-0 items-center gap-2">
                  <Popover open={rangeOpen} onOpenChange={setRangeOpen}>
                    <Popover.Trigger
                      render={
                        <Button variant="secondary" icon={CalendarBlankIcon} />
                      }
                    >
                      {timeRange.label}
                    </Popover.Trigger>
                    <Popover.Content>
                      <Popover.Title>Time range</Popover.Title>
                      <div className="mt-3 flex flex-wrap gap-2">
                        {([
                          ["1h", "Last hour"],
                          ["24h", "Last 24 hours"],
                          ["7d", "Last 7 days"],
                          ["30d", "Last 30 days"],
                          ["all", "All time"]
                        ] as const).map(([value, label]) => (
                          <Button key={value} variant={formValues.range === value ? "primary" : "secondary"} size="sm" onClick={() => setRangePreset(value)}>
                            {label}
                          </Button>
                        ))}
                      </div>
                      <div className="mt-4">
                        <DatePicker
                          mode="range"
                          selected={draftRange}
                          onChange={(range) => {
                            setDraftRange(range ?? { from: undefined });
                            form.setValue("range", "custom");
                          }}
                          numberOfMonths={1}
                        />
                      </div>
                      <div className="mt-3 flex justify-end gap-2">
                        <Button variant="secondary" size="sm" onClick={() => setDraftRange(dateRangeFromParams(filters, startParam, endParam, nowAnchor))}>
                          Reset
                        </Button>
                        <Popover.Close render={<Button variant="primary" size="sm" onClick={applyCustomRange} />}>
                          Apply
                        </Popover.Close>
                      </div>
                    </Popover.Content>
                  </Popover>
                  <LogActions busy={eventsQuery.isFetching} refresh={() => { setExpandedEvent(null); setNowAnchor(new Date()); setRefreshGeneration((value) => value + 1); }} />


                </div>
              </div>

              <Collapsible.Panel className="rounded-lg bg-kumo-tint p-3">
                <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                  <NodeSelect
                    label="Node"
                    allowAll
                    nodes={nodesQuery.data ?? []}
                    value={formValues.node}
                    onChange={(value) => form.setValue("node", value || "all")}
                  />

                  <UserSelect
                    label="User"
                    allowAll
                    users={usersQuery.data ?? []}
                    value={formValues.user}
                    onChange={(value) => form.setValue("user", value || "all")}
                  />

                  <ServiceSelect
                    label="Service"
                    allowAll
                    services={catalogServices}
                    value={formValues.service}
                    onChange={(value) => form.setValue("service", value || "all")}
                  />

                  <CategorySelect
                    label="Category"
                    allowAll
                    categories={catalogCategories}
                    value={formValues.category}
                    onChange={(value) => form.setValue("category", value || "all")}
                  />
                </div>
                <div className="mt-3 flex justify-end gap-2">
                  <Button variant="secondary" size="sm" onClick={clearPanelFilters}>
                    Reset
                  </Button>
                  <Button variant="primary" size="sm" onClick={applyPanelFilters}>
                    Apply
                  </Button>
                </div>
              </Collapsible.Panel>
            </Collapsible.Root>

            {(service || category) && view !== "services" ? (
              <div className="flex flex-wrap items-center gap-2">
                {service ? (
                  <button
                    type="button"
                    onClick={() => setViewParam("service", "")}
                    className="inline-flex items-center gap-1.5 rounded-full border border-kumo-hairline bg-kumo-base px-2.5 py-1 text-xs text-kumo-default transition-colors hover:bg-kumo-tint"
                  >
                    <ServiceIcon
                      serviceKey={service}
                      category={activeServiceItem?.category}
                      size="xs"
                    />
                    <span>Service: {activeServiceItem?.label ?? service}</span>
                    <XIcon className="size-3 text-kumo-subtle" />
                  </button>
                ) : null}
                {category ? (
                  <button
                    type="button"
                    onClick={() => setViewParam("category", "")}
                    className="inline-flex items-center gap-1.5 rounded-full border border-kumo-hairline bg-kumo-base px-2.5 py-1 text-xs text-kumo-default transition-colors hover:bg-kumo-tint"
                  >
                    <span>Category: {category}</span>
                    <XIcon className="size-3 text-kumo-subtle" />
                  </button>
                ) : null}
              </div>
            ) : null}

            {view === "logs" ? <>
            <ActivityPanel
              scope={scope}
              scopeKey={scopeKey}
              bucket={bucket}
              hourAllowed={hourAllowed}
              onBucketChange={(value) => setViewParam("bucket", value)}
              onTimeRangeChange={applyChartRange}
            />

            <TableCard key={JSON.stringify(scopeKey)} loadMore={{ hasMore: !!eventsQuery.hasNextPage && !eventsQuery.isFetchNextPageError, loading: eventsQuery.isFetching, fetch: () => { void eventsQuery.fetchNextPage({ cancelRefetch: false }); } }} tableId="network-events-unified" variant="log" className="bf-log-edge" widths={[36, 270, 120, 136, 180, 220, 80, 160, 180, 100, 160, 180, 120, 160, { min: 320 }]}>
              <Table className="table-fixed">
                <Table.Header variant="compact">
                  {table.getHeaderGroups().map((headerGroup) => (
                    <Table.Row key={headerGroup.id}>
                      {headerGroup.headers.map((header) => (
                        <Table.Head
                          key={header.id}

                          className={columnClass(header.column, "headClassName")}
                        >
                          {header.isPlaceholder ? null : flexRender(header.column.columnDef.header, header.getContext())}
                        </Table.Head>
                      ))}
                    </Table.Row>
                  ))}
                </Table.Header>
                <Table.Body>
                  {eventsQuery.error && !events.length ? (
                    <TableError colSpan={columns.length}>{errorMessage(eventsQuery.error)}</TableError>
                  ) : eventsQuery.isLoading ? (
                    <TableLoading colSpan={columns.length} />
                  ) : table.getRowModel().rows.length > 0 ? (
                    table.getRowModel().rows.map((row) => (
                      <Fragment key={row.id}><Table.Row>
                        {row.getVisibleCells().map((cell) => (
                          <Table.Cell
                            key={cell.id}

                            className={columnClass(cell.column, "cellClassName")}
                          >
                            {cell.column.id === "details" ? <LogExpandButton expanded={expandedEvent === row.id} onClick={() => setExpandedEvent(expandedEvent === row.id ? null : row.id)} label="network event" /> : flexRender(cell.column.columnDef.cell, cell.getContext())}
                          </Table.Cell>
                        ))}
                      </Table.Row>
                      {expandedEvent === row.id ? <LogRowDetails value={row.original} colSpan={columns.length} /> : null}
                      </Fragment>
                    ))
                  ) : (
                    <TableEmpty colSpan={columns.length}>
                      No events match this filter
                    </TableEmpty>
                  )}
                </Table.Body>
              </Table>
            </TableCard>

            <LogResults loaded={events.length} total={total} loading={eventsQuery.isFetchingNextPage} error={eventsQuery.isFetchNextPageError} retry={() => { void eventsQuery.fetchNextPage(); }} />
            </> : null}
            {view === "services" ? <>
            <ServiceAuditPanel
              scope={scope}
              scopeKey={scopeKey}
              breakdown={breakdown}
              onBreakdownChange={(value) => setViewParam("breakdown", value === "service" ? "" : value)}
              service={service}
              onServiceChange={(value) => setViewParam("service", value)}
              category={category}
              onCategoryChange={(value) => setViewParam("category", value)}
              onOpenHostInLogs={openHostInLogs}
              onOpenInLogs={openFilterInLogs}
            />

            </> : null}
            {view === "active" ? (
              <ActiveConnectionsPanel
                node={scope.node}
                user={scope.user}
                search={scope.search}
                service={scope.service}
                category={scope.category}
                nodes={nodesQuery.data ?? []}
                users={usersQuery.data ?? []}
              />
            ) : null}
          </section>


        </div>
      </LogWorkspace>
      </div>
    </div>
  );
}
