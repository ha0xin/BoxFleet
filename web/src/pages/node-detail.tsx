import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { format, subDays } from "date-fns";
import {
  ArrowLeftIcon,
  ArrowSquareOutIcon,
  ArrowsClockwiseIcon,
  CloudArrowUpIcon,
  CopyIcon,
  PencilSimpleIcon,
  PlusIcon,
  PowerIcon,
  RocketLaunchIcon,
  TrashIcon
} from "@phosphor-icons/react";
import {
  Badge,
  Banner,
  Button,
  Empty,
  LayerCard,
  Loader,
  Table,
  Tabs
} from "@cloudflare/kumo";

import type {
  AdminNode,
  AdminPath,
  AdminProxy,
  AdminRelease,
  AdminUser,
  ConfigChangesResponse,
  NetworkEventsResponse,
  NodeOperation,
  ServiceUsageResponse,
  TrafficSeriesResponse
} from "@/types";
import { getNodeNetwork, useAdminApi } from "@/admin/api";
import { adminKeys, queryString, refreshIntervals } from "@/admin/query";
import { dayBucketOffsetMinutes } from "@/admin/time-range";
import { useAdminMutation } from "@/admin/use-admin-mutation";
import { useCopyFeedback } from "@/admin/use-copy-feedback";
import { TrafficActivityPanel, summarizeTrafficActivity } from "@/components/activity-heatmap";
import { CountryFlag, countryName } from "@/components/country-flag";
import { NodeSelect } from "@/components/node-select";
import { InsightList, ServiceIconStrip, StatStrip } from "@/components/profile-primitives";
import { StatusBadge } from "@/components/status-badge";
import type { StatusTone } from "@/components/status-badge";
import { UserAvatar } from "@/components/user-select";

const NODE_STATUS_TONE: Record<AdminNode["status"], StatusTone> = {
  active: "success",
  pending: "info",
  degraded: "warning",
  disabled: "neutral"
};

const NODE_STATUS_LABEL: Record<AdminNode["status"], string> = {
  active: "Active",
  pending: "Pending",
  degraded: "Degraded",
  disabled: "Disabled"
};
import { errorMessage, formatBytes, formatDateTime, formatRelativeDistance, formatShare } from "@/utils";
import { addressState } from "./node-addresses";
import { DeleteNodeDialog, EditNodeDialog, ReenrollNodeDialog } from "./node-dialogs";
import { NodeUpdateDialog, phaseLabel, versionsEqual } from "./node-update-dialogs";
import { formatRelativeTime } from "./operations-common";
import { ProxyFormDialog } from "./proxy-dialogs";
import type { ProxyDialogState } from "./proxy-dialogs";
import { SoftDeleteDialog } from "./soft-delete-dialog";

type NodeTab = "overview" | "proxies" | "network" | "operations";

const ACTIVITY_DAYS = 365;
const RECENT_DAYS = 30;

function parseTab(raw: string | null): NodeTab {
  if (raw === "proxies" || raw === "network" || raw === "operations") return raw;
  return "overview";
}

export function NodeDetailPage() {
  const { nodeId = "" } = useParams<{ nodeId: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { request } = useAdminApi();
  const [searchParams, setSearchParams] = useSearchParams();
  const tab = parseTab(searchParams.get("tab"));
  const { copiedKey, copy } = useCopyFeedback();

  const [dialog, setDialog] = useState<"edit" | "reenroll" | "delete" | "update" | null>(null);
  const [proxyDialog, setProxyDialog] = useState<ProxyDialogState>(null);
  const [deleteProxyTarget, setDeleteProxyTarget] = useState<AdminProxy | null>(null);

  const [windowAnchor] = useState(() => new Date());
  const windowEnd = windowAnchor.toISOString();
  const activityStart = useMemo(() => subDays(windowAnchor, ACTIVITY_DAYS).toISOString(), [windowAnchor]);
  const recentStart = useMemo(() => subDays(windowAnchor, RECENT_DAYS).toISOString(), [windowAnchor]);
  const offsetMinutes = useMemo(() => dayBucketOffsetMinutes("day", windowEnd), [windowEnd]);

  const nodeQuery = useQuery({
    queryKey: adminKeys.node(nodeId),
    queryFn: ({ signal }) =>
      request<AdminNode>(`/api/admin/nodes/${encodeURIComponent(nodeId)}`, { signal }),
    enabled: Boolean(nodeId),
    refetchInterval: refreshIntervals.live
  });
  const nodesQuery = useQuery({
    queryKey: adminKeys.nodes,
    queryFn: ({ signal }) => request<AdminNode[]>("/api/admin/nodes", { signal })
  });
  const usersQuery = useQuery({
    queryKey: adminKeys.users(false),
    queryFn: ({ signal }) => request<AdminUser[]>("/api/admin/users", { signal })
  });
  const pathsQuery = useQuery({
    queryKey: adminKeys.paths,
    queryFn: ({ signal }) => request<AdminPath[]>("/api/admin/paths", { signal })
  });
  const releaseQuery = useQuery({
    queryKey: adminKeys.release,
    queryFn: ({ signal }) => request<AdminRelease>("/api/admin/release", { signal })
  });
  const changesQuery = useQuery({
    queryKey: adminKeys.configChanges,
    queryFn: ({ signal }) => request<ConfigChangesResponse>("/api/admin/config/changes", { signal })
  });

  const node = nodeQuery.data;

  const proxiesQuery = useQuery({
    queryKey: adminKeys.nodeProxies(node?.id ?? nodeId),
    queryFn: ({ signal }) =>
      request<AdminProxy[]>(`/api/admin/nodes/${encodeURIComponent(node!.id)}/proxies`, { signal }),
    enabled: Boolean(node?.id)
  });

  const activityQuery = useQuery({
    queryKey: adminKeys.trafficSeries({
      scope: "node-detail-activity",
      node: node?.name,
      days: ACTIVITY_DAYS,
      offsetMinutes
    }),
    queryFn: ({ signal }) =>
      request<TrafficSeriesResponse>(
        `/api/admin/traffic/series${queryString({
          start: activityStart,
          end: windowEnd,
          bucket: "day",
          offset_minutes: offsetMinutes,
          node: node!.name,
          group: "total"
        })}`,
        { signal }
      ),
    enabled: Boolean(node?.name)
  });

  const byUserQuery = useQuery({
    queryKey: adminKeys.trafficSeries({
      scope: "node-detail-users",
      node: node?.name,
      days: RECENT_DAYS,
      offsetMinutes
    }),
    queryFn: ({ signal }) =>
      request<TrafficSeriesResponse>(
        `/api/admin/traffic/series${queryString({
          start: recentStart,
          end: windowEnd,
          bucket: "day",
          offset_minutes: offsetMinutes,
          node: node!.name,
          group: "user",
          limit: 12
        })}`,
        { signal }
      ),
    enabled: Boolean(node?.name)
  });

  const servicesQuery = useQuery({
    queryKey: adminKeys.networkEventServices({
      scope: "node-detail",
      node: node?.name,
      days: RECENT_DAYS
    }),
    queryFn: ({ signal }) =>
      request<ServiceUsageResponse>(
        `/api/admin/network-events/services${queryString({
          start: recentStart,
          end: windowEnd,
          node: node!.name,
          group: "service",
          limit: 32
        })}`,
        { signal }
      ),
    enabled: Boolean(node?.name)
  });

  const networkQuery = useQuery({
    queryKey: adminKeys.nodeAddresses(node?.id ?? nodeId),
    queryFn: () => getNodeNetwork(request, node!.id),
    enabled: Boolean(node?.id) && tab === "network"
  });

  const configRenderQuery = useQuery({
    queryKey: adminKeys.nodeConfigRender(node?.id ?? nodeId),
    queryFn: ({ signal }) =>
      request<Record<string, unknown>>(`/api/admin/nodes/${encodeURIComponent(node!.id)}/config/render`, {
        signal
      }),
    enabled: Boolean(node?.id) && tab === "network"
  });

  const operationsQuery = useQuery({
    queryKey: adminKeys.nodeOperations(node?.id ?? nodeId),
    queryFn: ({ signal }) =>
      request<NodeOperation[]>(`/api/admin/nodes/${encodeURIComponent(node!.id)}/operations`, { signal }),
    enabled: Boolean(node?.id) && tab === "operations"
  });

  const eventsQuery = useQuery({
    queryKey: adminKeys.networkEvents({ scope: "node-detail", node: node?.name, limit: 25 }),
    queryFn: ({ signal }) =>
      request<NetworkEventsResponse>(
        `/api/admin/network-events${queryString({ node: node!.name, limit: 25 })}`,
        { signal }
      ),
    enabled: Boolean(node?.name) && tab === "operations"
  });

  const toggleStatusMutation = useAdminMutation<string, AdminNode>(
    request,
    (req, nextStatus) =>
      req(`/api/admin/nodes/${encodeURIComponent(node!.id)}`, {
        method: "PATCH",
        body: JSON.stringify({ status: nextStatus })
      }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.node(nodeId) });
        void queryClient.invalidateQueries({ queryKey: adminKeys.nodes });
      }
    }
  );

  const publishMutation = useAdminMutation<void, unknown>(
    request,
    (req) => req(`/api/admin/nodes/${encodeURIComponent(node!.id)}/config/publish`, { method: "POST" }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.node(nodeId) });
        void queryClient.invalidateQueries({ queryKey: adminKeys.configChanges });
      }
    }
  );

  const activityPoints = useMemo(
    () => activityQuery.data?.series[0]?.points ?? [],
    [activityQuery.data?.series]
  );
  const summary = useMemo(() => summarizeTrafficActivity(activityPoints, "billable"), [activityPoints]);

  const userByName = useMemo(
    () => new Map((usersQuery.data ?? []).map((u) => [u.name, u])),
    [usersQuery.data]
  );
  const nodeByName = useMemo(
    () => new Map((nodesQuery.data ?? []).map((n) => [n.name, n])),
    [nodesQuery.data]
  );

  const topUsers = useMemo(() => {
    const series = byUserQuery.data?.series ?? [];
    const rows = series
      .map((entry) => {
        const bytes = entry.totals.downlink_billable_bytes + entry.totals.uplink_billable_bytes;
        return {
          name: entry.label,
          user: userByName.get(entry.label),
          bytes
        };
      })
      .filter((r) => r.bytes > 0)
      .sort((a, b) => b.bytes - a.bytes);
    const total = rows.reduce((sum, r) => sum + r.bytes, 0);
    return { rows, total };
  }, [byUserQuery.data?.series, userByName]);

  const relatedPaths = useMemo(() => {
    if (!node) return [];
    const all = pathsQuery.data ?? [];
    const pathById = new Map(all.map((p) => [p.id, p]));
    const touchesNode = (path: AdminPath): boolean => {
      const seen = new Set<string>();
      let cur: AdminPath | undefined = path;
      while (cur && !seen.has(cur.id)) {
        if (cur.node_name === node.name) return true;
        seen.add(cur.id);
        cur = cur.dialer_path_id ? pathById.get(cur.dialer_path_id) : undefined;
      }
      return false;
    };
    return all.filter(touchesNode);
  }, [node, pathsQuery.data]);

  const currentNodeName = node?.name ?? "";
  const pendingChange = useMemo(
    () => (currentNodeName ? (changesQuery.data?.changed ?? []).find((c) => c.node === currentNodeName) ?? null : null),
    [changesQuery.data?.changed, currentNodeName]
  );

  function setTab(next: NodeTab) {
    const params = new URLSearchParams(searchParams);
    if (next === "overview") params.delete("tab");
    else params.set("tab", next);
    setSearchParams(params, { replace: true });
  }

  if (nodeQuery.isLoading) {
    return (
      <div className="flex min-h-[60vh] items-center justify-center bg-kumo-canvas">
        <Loader size="base" />
      </div>
    );
  }

  if (nodeQuery.isError || !node) {
    return (
      <div className="mx-auto flex max-w-5xl flex-col gap-4 px-4 py-8">
        <Link
          to="/nodes"
          className="inline-flex items-center gap-1.5 text-sm text-kumo-subtle hover:text-kumo-default"
        >
          <ArrowLeftIcon className="size-4" />
          Back to Nodes
        </Link>
        <Banner
          variant="error"
          title="Node unavailable"
          description={errorMessage(nodeQuery.error, "Node not found.")}
        />
      </div>
    );
  }

  const proxies = proxiesQuery.data ?? [];
  const enabledProxies = proxies.filter((p) => p.enabled && !p.deleted_at).length;
  const release = releaseQuery.data;
  const updateAvailable = Boolean(
    release?.updates_enabled &&
      ((node.agent_version && !versionsEqual(node.agent_version, release.agent_version)) ||
        (node.sing_box_version && !versionsEqual(node.sing_box_version, release.sing_box_version)))
  );

  const leadUser = topUsers.rows[0];
  const renderedJson = configRenderQuery.data ? JSON.stringify(configRenderQuery.data, null, 2) : "";
  const regionLabel = node.country_code ? `${countryName(node.country_code)} (${node.country_code})` : "Not set";

  const insights = [
    ...(leadUser
      ? [
          {
            label: "Top user (30d)",
            value: (
              <Link
                to={leadUser.user ? `/users/${encodeURIComponent(leadUser.user.id)}` : "/users"}
                className="inline-flex items-center gap-1.5 hover:underline"
              >
                <UserAvatar
                  name={leadUser.name}
                  displayName={leadUser.user?.display_name}
                  size="xs"
                />
                <span>{leadUser.user?.display_name?.trim() || leadUser.name}</span>
                <span className="text-kumo-subtle">
                  · {formatShare(leadUser.bytes, topUsers.total, "0%")}
                </span>
              </Link>
            )
          }
        ]
      : []),
    {
      label: "Region",
      value: (
        <span className="inline-flex items-center gap-1.5">
          <CountryFlag code={node.country_code} size="xs" />
          <span>{regionLabel}</span>
        </span>
      )
    },
    {
      label: "Downlink / Uplink (1y)",
      value:
        summary.totalBytes > 0
          ? `${formatShare(summary.downlinkBytes, summary.totalBytes, "0%")} ↓ · ${formatShare(summary.uplinkBytes, summary.totalBytes, "0%")} ↑`
          : "No traffic"
    },
    {
      label: "Active days & daily average",
      value: `${summary.activeDays} / ${summary.totalDays || ACTIVITY_DAYS} days${summary.averageDailyBytes > 0 ? ` · ${formatBytes(summary.averageDailyBytes)}/day` : ""}`
    },
    {
      label: "Config version & sync",
      value: `${node.current_version ? `v${node.current_version}` : "unapplied"}${node.target_version && node.target_version !== node.current_version ? ` → v${node.target_version}` : ""}${node.apply_status ? ` · ${node.apply_status}` : ""}`
    },
    {
      label: "Runtime & platform",
      value: `${node.agent_goos && node.agent_goarch ? `${node.agent_goos}/${node.agent_goarch}` : "unknown"} · sing-box ${node.sing_box_version || "n/a"} · agent ${node.agent_version || "n/a"}`
    },
    {
      label: "Hosts & observed IPs",
      value: `${node.hosts?.length || 1} host${(node.hosts?.length || 1) > 1 ? "s" : ""} · ${node.network?.observed_ips.length ?? 0} observed IP${(node.network?.observed_ips.length ?? 0) === 1 ? "" : "s"}`
    }
  ];

  const canPause = node.status === "active" || node.status === "degraded";
  const canResume = node.status === "disabled" && Boolean(node.has_active_token);
  const canReenroll = node.status === "pending" || (node.status === "disabled" && !node.has_active_token);

  return (
    <div className="min-h-full bg-kumo-canvas">
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-5 px-4 py-6 pb-12">
        {/* Compact top navigation & switcher */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-3">
            <Link
              to="/nodes"
              className="inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-1 text-sm text-kumo-subtle transition-colors hover:bg-kumo-tint hover:text-kumo-default"
            >
              <ArrowLeftIcon className="size-4" />
              Nodes
            </Link>
            <span className="text-kumo-line" aria-hidden="true">/</span>
            <CountryFlag code={node.country_code} shape="circle" size="md" showFallback />
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="truncate text-lg font-semibold leading-tight text-kumo-default">
                  {node.name}
                </h1>
                <StatusBadge tone={NODE_STATUS_TONE[node.status]}>
                  {NODE_STATUS_LABEL[node.status]}
                </StatusBadge>
                {pendingChange ? <Badge variant="beta">Unpublished changes</Badge> : null}
              </div>
              <p className="truncate font-mono text-xs text-kumo-subtle">{node.public_host}</p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <NodeSelect
              size="sm"
              nodes={nodesQuery.data ?? []}
              value={node.id}
              valueKey="id"
              onChange={(nextId) => {
                if (nextId && nextId !== node.id) {
                  navigate(`/nodes/${encodeURIComponent(nextId)}`);
                }
              }}
              placeholder="Switch node"
              triggerClassName="w-48"
            />
            {pendingChange ? (
              <Button
                size="sm"
                variant="primary"
                icon={CloudArrowUpIcon}
                loading={publishMutation.isPending}
                onClick={() => publishMutation.mutate()}
              >
                Publish
              </Button>
            ) : null}
            <Button size="sm" variant="ghost" icon={PencilSimpleIcon} onClick={() => setDialog("edit")}>
              Edit
            </Button>
            {canPause || canResume ? (
              <Button
                size="sm"
                variant="ghost"
                icon={PowerIcon}
                loading={toggleStatusMutation.isPending}
                onClick={() => toggleStatusMutation.mutate(canPause ? "disabled" : "active")}
              >
                {canPause ? "Pause" : "Resume"}
              </Button>
            ) : null}
            {release?.updates_enabled && node.status !== "pending" ? (
              <Button
                size="sm"
                variant={updateAvailable ? "secondary" : "ghost"}
                icon={RocketLaunchIcon}
                onClick={() => setDialog("update")}
              >
                {updateAvailable ? "Update available" : "Update"}
              </Button>
            ) : null}
            {canReenroll ? (
              <Button size="sm" variant="ghost" icon={ArrowsClockwiseIcon} onClick={() => setDialog("reenroll")}>
                Re-enroll
              </Button>
            ) : null}
            <Button
              size="sm"
              variant="ghost"
              icon={TrashIcon}
              onClick={() => setDialog("delete")}
              aria-label="Delete node"
            />
          </div>
        </div>

        {node.apply_status === "failed" && node.apply_error ? (
          <Banner variant="error" title="Last config apply failed" description={node.apply_error} />
        ) : null}

        {/* Single rounded 5-metric bar */}
        <StatStrip
          items={[
            {
              label: "Traffic (1y)",
              value: formatBytes(summary.totalBytes),
              sublabel: topUsers.total > 0 ? `${formatBytes(topUsers.total)} last 30d` : undefined
            },
            {
              label: "Peak day",
              value: summary.peakDay ? formatBytes(summary.peakDay.bytes) : "0 B",
              sublabel: summary.peakDay ? format(summary.peakDay.date, "MMM d, yyyy") : undefined
            },
            {
              label: "Active users (30d)",
              value: topUsers.rows.length
            },
            {
              label: "Proxies / Paths",
              value: `${enabledProxies}/${proxies.length}`,
              sublabel: `${relatedPaths.length} paths`
            },
            {
              label: "Heartbeat",
              value: node.last_seen_at
                ? formatRelativeDistance(node.last_seen_at, { pastUnderMinute: "just now" })
                : "Never",
              sublabel: node.sing_box_version || undefined
            }
          ]}
        />

        {/* Compact section tabs */}
        <div className="flex items-center justify-between border-b border-kumo-hairline pb-2">
          <Tabs
            size="sm"
            aria-label="Node detail sections"
            tabs={[
              { value: "overview", label: "Overview" },
              { value: "proxies", label: `Proxies & Paths (${proxies.length})` },
              { value: "network", label: "Network & Config" },
              { value: "operations", label: "Operations & Activity" }
            ]}
            value={tab}
            onValueChange={(value) => setTab(parseTab(value))}
          />
          <Link
            to={`/traffic?node=${encodeURIComponent(node.name)}&group=user`}
            className="inline-flex items-center gap-1 text-xs text-kumo-subtle hover:text-kumo-default"
          >
            Full traffic view
            <ArrowSquareOutIcon className="size-3.5" />
          </Link>
        </div>

        {tab === "overview" ? (
          <div className="flex flex-col gap-6">
            <TrafficActivityPanel
              points={activityPoints}
              loading={activityQuery.isLoading}
              title="Traffic activity"
            />

            {topUsers.rows.length > 0 ? (
              <section className="flex flex-col gap-2.5">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-kumo-default">Top users</h2>
                  <span className="text-xs text-kumo-subtle">Last 30 days</span>
                </div>
                <div className="flex flex-wrap gap-2.5">
                  {topUsers.rows.slice(0, 8).map((item) => {
                    const display = item.user?.display_name?.trim() || item.name;
                    const card = (
                      <div className="flex w-40 flex-col gap-1.5 rounded-xl border border-kumo-hairline bg-kumo-base px-3 py-2.5 transition-colors hover:border-kumo-line hover:bg-kumo-tint">
                        <div className="flex items-center gap-2">
                          <UserAvatar name={item.name} displayName={item.user?.display_name} size="sm" />
                          <div className="min-w-0">
                            <div className="truncate text-sm font-medium leading-tight text-kumo-default">
                              {display}
                            </div>
                            <div className="truncate font-mono text-[11px] leading-tight text-kumo-subtle">
                              @{item.name}
                            </div>
                          </div>
                        </div>
                        <div className="flex items-baseline justify-between text-xs tabular-nums">
                          <span className="text-kumo-default">{formatBytes(item.bytes)}</span>
                          <span className="text-kumo-subtle">
                            {formatShare(item.bytes, topUsers.total, "0%")}
                          </span>
                        </div>
                      </div>
                    );
                    return item.user ? (
                      <Link key={item.name} to={`/users/${encodeURIComponent(item.user.id)}`}>
                        {card}
                      </Link>
                    ) : (
                      <div key={item.name}>{card}</div>
                    );
                  })}
                </div>
              </section>
            ) : null}

            <ServiceIconStrip
              key={node.id}
              rows={servicesQuery.data?.rows ?? []}
              other={servicesQuery.data?.other}
              totalConnections={servicesQuery.data?.total_connections}
              allServicesHref={`/network-events?view=services&range=30d&node=${encodeURIComponent(node.name)}`}
              onSelect={(svc) =>
                navigate(
                  `/network-events?view=services&range=30d&node=${encodeURIComponent(node.name)}&service=${encodeURIComponent(svc.key)}`
                )
              }
            />

            <InsightList rows={insights} />
          </div>
        ) : null}

        {tab === "proxies" ? (
          <div className="flex flex-col gap-5">
            <LayerCard>
              <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-kumo-default">Proxies ({proxies.length})</h2>
                <Button
                  size="sm"
                  variant="primary"
                  icon={PlusIcon}
                  onClick={() => setProxyDialog({ mode: "create" })}
                >
                  Add proxy
                </Button>
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-0">
                {proxies.length === 0 ? (
                  <div className="p-6">
                    <Empty size="sm" title="No proxies configured on this node" />
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <Table.Header variant="compact">
                        <Table.Row>
                          <Table.Head>Name</Table.Head>
                          <Table.Head>Protocol</Table.Head>
                          <Table.Head>Listen</Table.Head>
                          <Table.Head>Multiplier</Table.Head>
                          <Table.Head>Status</Table.Head>
                          <Table.Head className="text-right">Actions</Table.Head>
                        </Table.Row>
                      </Table.Header>
                      <Table.Body>
                        {proxies.map((proxy) => (
                          <Table.Row key={proxy.id}>
                            <Table.Cell className="font-medium text-kumo-default">{proxy.name}</Table.Cell>
                            <Table.Cell className="font-mono text-xs">{proxy.protocol}</Table.Cell>
                            <Table.Cell className="font-mono text-xs text-kumo-subtle">
                              {proxy.listen}:{proxy.listen_port}
                            </Table.Cell>
                            <Table.Cell className="tabular-nums">{proxy.traffic_multiplier}x</Table.Cell>
                            <Table.Cell>
                              <StatusBadge tone={proxy.enabled ? "success" : "neutral"}>
                                {proxy.enabled ? "Enabled" : "Disabled"}
                              </StatusBadge>
                            </Table.Cell>
                            <Table.Cell className="text-right">
                              <div className="inline-flex items-center gap-1">
                                <Button
                                  size="xs"
                                  variant="ghost"
                                  onClick={() => setProxyDialog({ mode: "edit", proxy })}
                                >
                                  Edit
                                </Button>
                                <Button
                                  size="xs"
                                  variant="ghost"
                                  onClick={() => setDeleteProxyTarget(proxy)}
                                >
                                  Delete
                                </Button>
                              </div>
                            </Table.Cell>
                          </Table.Row>
                        ))}
                      </Table.Body>
                    </Table>
                  </div>
                )}
              </LayerCard.Primary>
            </LayerCard>

            <LayerCard>
              <LayerCard.Secondary>
                <h2 className="text-sm font-semibold text-kumo-default">
                  Related paths ({relatedPaths.length})
                </h2>
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-0">
                {relatedPaths.length === 0 ? (
                  <div className="p-6">
                    <Empty size="sm" title="No paths reference this node" />
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <Table.Header variant="compact">
                        <Table.Row>
                          <Table.Head>Path</Table.Head>
                          <Table.Head>Exit node</Table.Head>
                          <Table.Head>Role</Table.Head>
                          <Table.Head>Status</Table.Head>
                        </Table.Row>
                      </Table.Header>
                      <Table.Body>
                        {relatedPaths.map((path) => {
                          const exitNode = nodeByName.get(path.node_name);
                          const isExit = path.node_name === node.name;
                          return (
                            <Table.Row key={path.id}>
                              <Table.Cell className="font-medium text-kumo-default">
                                {path.display_name || path.name}
                              </Table.Cell>
                              <Table.Cell>
                                <span className="inline-flex items-center gap-1.5">
                                  <CountryFlag code={exitNode?.country_code} size="xs" />
                                  <span>{path.node_name}</span>
                                </span>
                              </Table.Cell>
                              <Table.Cell>
                                <Badge variant={isExit ? "secondary" : "outline"}>
                                  {isExit ? "Exit" : "Relay hop"}
                                </Badge>
                              </Table.Cell>
                              <Table.Cell>
                                <StatusBadge tone={path.enabled ? "success" : "neutral"}>
                                  {path.enabled ? "Enabled" : "Disabled"}
                                </StatusBadge>
                              </Table.Cell>
                            </Table.Row>
                          );
                        })}
                      </Table.Body>
                    </Table>
                  </div>
                )}
              </LayerCard.Primary>
            </LayerCard>
          </div>
        ) : null}

        {tab === "network" ? (
          <div className="flex flex-col gap-5">
            <LayerCard>
              <LayerCard.Secondary>
                <h2 className="text-sm font-semibold text-kumo-default">Hosts & observed IPs</h2>
              </LayerCard.Secondary>
              <LayerCard.Primary className="flex flex-col gap-4 p-4">
                <div>
                  <h3 className="mb-1.5 text-xs font-medium uppercase tracking-wide text-kumo-subtle">
                    Configured hosts
                  </h3>
                  <div className="flex flex-wrap gap-2">
                    {(node.hosts && node.hosts.length > 0
                      ? node.hosts
                      : [{ id: "primary", host: node.public_host, tag: "", selected: true }]
                    ).map((h, idx) => (
                      <Badge key={h.id || idx} variant={h.selected ? "secondary" : "outline"}>
                        <span className="font-mono">{h.host}</span>
                        {h.tag ? <span className="ml-1 text-kumo-subtle">({h.tag})</span> : null}
                      </Badge>
                    ))}
                  </div>
                </div>

                {networkQuery.isLoading ? (
                  <Loader size="sm" />
                ) : networkQuery.isError ? (
                  <Banner variant="error" title={errorMessage(networkQuery.error)} />
                ) : networkQuery.data ? (
                  <>
                    <div>
                      <h3 className="mb-1.5 text-xs font-medium uppercase tracking-wide text-kumo-subtle">
                        Observed public source
                      </h3>
                      {networkQuery.data.observed_ips.length === 0 ? (
                        <p className="text-sm text-kumo-subtle">No public source observed yet.</p>
                      ) : (
                        <ul className="flex flex-col gap-1.5 text-sm">
                          {networkQuery.data.observed_ips.map((ip) => (
                            <li key={`${ip.source}/${ip.address}`}>
                              <span className="font-medium">IPv{ip.family} · </span>
                              <span className="font-mono">{ip.address}</span>
                              <span className="text-kumo-subtle">
                                {" "}· {formatRelativeTime(ip.observed_at)}
                                {ip.stale ? " · Stale" : ""} ·{" "}
                                {ip.source === "cloudflare" ? "via Cloudflare" : "direct"}
                              </span>
                            </li>
                          ))}
                        </ul>
                      )}
                    </div>

                    {networkQuery.data.addresses.length > 0 ? (
                      <div className="overflow-x-auto">
                        <Table>
                          <Table.Header variant="compact">
                            <Table.Row>
                              <Table.Head>Address</Table.Head>
                              <Table.Head>Interface</Table.Head>
                              <Table.Head>State</Table.Head>
                              <Table.Head>Scope</Table.Head>
                            </Table.Row>
                          </Table.Header>
                          <Table.Body>
                            {networkQuery.data.addresses.map((addr) => (
                              <Table.Row key={`${addr.interface_index}/${addr.address}/${addr.prefix_length}`}>
                                <Table.Cell className="font-mono text-xs">
                                  {addr.address}/{addr.prefix_length}
                                </Table.Cell>
                                <Table.Cell>{addr.interface}</Table.Cell>
                                <Table.Cell>{addressState(addr)}</Table.Cell>
                                <Table.Cell>{addr.scope}</Table.Cell>
                              </Table.Row>
                            ))}
                          </Table.Body>
                        </Table>
                      </div>
                    ) : null}
                  </>
                ) : null}
              </LayerCard.Primary>
            </LayerCard>

            <LayerCard>
              <LayerCard.Secondary className="flex items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-kumo-default">Rendered sing-box config</h2>
                {renderedJson ? (
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={CopyIcon}
                    onClick={() => void copy("config", renderedJson)}
                  >
                    {copiedKey === "config" ? "Copied" : "Copy JSON"}
                  </Button>
                ) : null}
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-4">
                {configRenderQuery.isLoading ? (
                  <Loader size="sm" />
                ) : configRenderQuery.isError ? (
                  <Banner variant="error" title={errorMessage(configRenderQuery.error)} />
                ) : (
                  <pre className="max-h-96 overflow-auto rounded-lg bg-kumo-tint p-3 font-mono text-xs text-kumo-default">
                    {renderedJson}
                  </pre>
                )}
              </LayerCard.Primary>
            </LayerCard>
          </div>
        ) : null}

        {tab === "operations" ? (
          <div className="flex flex-col gap-5">
            <LayerCard>
              <LayerCard.Secondary>
                <h2 className="text-sm font-semibold text-kumo-default">Recent operations</h2>
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-0">
                {operationsQuery.isLoading ? (
                  <div className="flex justify-center p-6">
                    <Loader size="sm" />
                  </div>
                ) : (operationsQuery.data?.length ?? 0) === 0 ? (
                  <div className="p-6">
                    <Empty size="sm" title="No operations recorded for this node" />
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <Table.Header variant="compact">
                        <Table.Row>
                          <Table.Head>Kind</Table.Head>
                          <Table.Head>Status</Table.Head>
                          <Table.Head>Phase</Table.Head>
                          <Table.Head>Requested</Table.Head>
                          <Table.Head>Error</Table.Head>
                        </Table.Row>
                      </Table.Header>
                      <Table.Body>
                        {(operationsQuery.data ?? []).slice(0, 15).map((op) => (
                          <Table.Row key={op.id}>
                            <Table.Cell className="font-mono text-xs">{op.kind}</Table.Cell>
                            <Table.Cell>
                              <Badge variant={op.status === "failed" ? "error" : "secondary"}>
                                {op.status}
                              </Badge>
                            </Table.Cell>
                            <Table.Cell className="text-xs text-kumo-subtle">
                              {phaseLabel(op.phase)}
                            </Table.Cell>
                            <Table.Cell className="whitespace-nowrap text-xs text-kumo-subtle tabular-nums">
                              {formatDateTime(op.requested_at)}
                            </Table.Cell>
                            <Table.Cell className="max-w-xs truncate text-xs text-kumo-danger">
                              {op.error || "—"}
                            </Table.Cell>
                          </Table.Row>
                        ))}
                      </Table.Body>
                    </Table>
                  </div>
                )}
              </LayerCard.Primary>
            </LayerCard>

            <LayerCard>
              <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-kumo-default">Recent network events</h2>
                <Link to={`/network-events?node=${encodeURIComponent(node.name)}`}>
                  <Button size="sm" variant="secondary" icon={ArrowSquareOutIcon}>
                    Open full log
                  </Button>
                </Link>
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-0">
                {eventsQuery.isLoading ? (
                  <div className="flex justify-center p-6">
                    <Loader size="sm" />
                  </div>
                ) : (eventsQuery.data?.events.length ?? 0) === 0 ? (
                  <div className="p-6">
                    <Empty size="sm" title="No recent network events" />
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <Table.Header variant="compact">
                        <Table.Row>
                          <Table.Head>Time</Table.Head>
                          <Table.Head>User</Table.Head>
                          <Table.Head>Destination</Table.Head>
                          <Table.Head>Volume</Table.Head>
                        </Table.Row>
                      </Table.Header>
                      <Table.Body>
                        {(eventsQuery.data?.events ?? []).map((ev, i) => {
                          const user = userByName.get(ev.user_name);
                          const bytes = (ev.downlink_bytes ?? 0) + (ev.uplink_bytes ?? 0);
                          return (
                            <Table.Row key={ev.id ?? `${ev.event_time ?? ev.created_at}-${i}`}>
                              <Table.Cell className="whitespace-nowrap text-xs text-kumo-subtle tabular-nums">
                                {formatDateTime(ev.event_time || ev.started_at || ev.created_at)}
                              </Table.Cell>
                              <Table.Cell className="whitespace-nowrap text-sm">
                                {user ? (
                                  <Link
                                    to={`/users/${encodeURIComponent(user.id)}`}
                                    className="inline-flex items-center gap-1.5 hover:underline"
                                  >
                                    <UserAvatar name={user.name} displayName={user.display_name} size="xs" />
                                    <span>{user.display_name?.trim() || user.name}</span>
                                  </Link>
                                ) : (
                                  ev.user_name || "—"
                                )}
                              </Table.Cell>
                              <Table.Cell className="font-mono text-xs text-kumo-default">
                                {ev.target_host}:{ev.target_port}
                              </Table.Cell>
                              <Table.Cell className="whitespace-nowrap text-xs text-kumo-subtle tabular-nums">
                                {bytes > 0 ? formatBytes(bytes) : `${ev.count} conn`}
                              </Table.Cell>
                            </Table.Row>
                          );
                        })}
                      </Table.Body>
                    </Table>
                  </div>
                )}
              </LayerCard.Primary>
            </LayerCard>
          </div>
        ) : null}
      </div>

      {dialog === "edit" ? (
        <EditNodeDialog
          request={request}
          node={node}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.node(nodeId) });
          }}
        />
      ) : null}
      {dialog === "reenroll" ? (
        <ReenrollNodeDialog
          request={request}
          node={node}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.node(nodeId) });
          }}
        />
      ) : null}
      {dialog === "update" && release ? (
        <NodeUpdateDialog
          request={request}
          node={node}
          release={release}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.node(nodeId) });
            void queryClient.invalidateQueries({ queryKey: adminKeys.nodeOperations(node.id) });
          }}
        />
      ) : null}
      {dialog === "delete" ? (
        <DeleteNodeDialog
          request={request}
          node={node}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.nodes });
            navigate("/nodes", { replace: true });
          }}
        />
      ) : null}
      {proxyDialog ? (
        <ProxyFormDialog
          request={request}
          state={proxyDialog}
          onClose={() => {
            setProxyDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.nodeProxies(node.id) });
            void queryClient.invalidateQueries({ queryKey: adminKeys.configChanges });
          }}
        />
      ) : null}
      {deleteProxyTarget ? (
        <SoftDeleteDialog
          request={request}
          title={`Delete proxy ${deleteProxyTarget.name}`}
          description={`Remove proxy ${deleteProxyTarget.name} from ${node.name}.`}
          resource={{ kind: "proxy", id: deleteProxyTarget.id }}
          endpoint={`/api/admin/nodes/${encodeURIComponent(node.id)}/proxies/${encodeURIComponent(deleteProxyTarget.id)}`}
          confirmLabel="Delete proxy"
          onClose={() => {
            setDeleteProxyTarget(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.nodeProxies(node.id) });
            void queryClient.invalidateQueries({ queryKey: adminKeys.configChanges });
          }}
        />
      ) : null}
    </div>
  );
}
