import { useEffect, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import QRCode from "qrcode";
import { format, subDays } from "date-fns";
import {
  ArrowLeftIcon,
  ArrowSquareOutIcon,
  ArrowsClockwiseIcon,
  CopyIcon,
  KeyIcon,
  LinkSimpleIcon,
  PencilSimpleIcon,
  PowerIcon,
  QrCodeIcon,
  SlidersHorizontalIcon,
  TrashIcon
} from "@phosphor-icons/react";
import {
  Badge,
  Banner,
  Button,
  ClipboardText,
  Dialog,
  Empty,
  LayerCard,
  Loader,
  Table,
  Tabs
} from "@cloudflare/kumo";

import type {
  AdminNode,
  AdminPath,
  AdminPathAccess,
  AdminUser,
  AdminUserRow,
  MihomoProfile,
  MihomoProfileSubscription,
  NetworkEventsResponse,
  ServiceUsageResponse,
  TrafficSeriesResponse
} from "@/types";
import { useAdminApi } from "@/admin/api";
import { adminKeys, queryString, refreshIntervals } from "@/admin/query";
import { dayBucketOffsetMinutes } from "@/admin/time-range";
import { useAdminMutation } from "@/admin/use-admin-mutation";
import { TrafficActivityPanel, summarizeTrafficActivity } from "@/components/activity-heatmap";
import { CountryFlag } from "@/components/country-flag";
import { InsightList, ServiceIconStrip, StatStrip } from "@/components/profile-primitives";
import { StatusBadge } from "@/components/status-badge";
import type { StatusTone } from "@/components/status-badge";
import { UserAvatar, UserSelect } from "@/components/user-select";

const USER_STATUS_TONE: Record<AdminUserRow["effective_status"], StatusTone> = {
  active: "success",
  disabled: "neutral",
  expired: "warning",
  quota_exceeded: "warning",
  deleted: "error"
};

const USER_STATUS_LABEL: Record<AdminUserRow["effective_status"], string> = {
  active: "Active",
  disabled: "Disabled",
  expired: "Expired",
  quota_exceeded: "Over quota",
  deleted: "Deleted"
};
import { errorMessage, formatBytes, formatDateTime, formatRelativeDistance, formatShare } from "@/utils";
import { RotateCredentialsDialog } from "./rotate-credentials-dialog";
import { SoftDeleteDialog } from "./soft-delete-dialog";
import { ConnectionInfoDialog, ManageAccessDialog, UserFormDialog } from "./user-dialogs";

type DetailTab = "overview" | "access" | "activity";

const ACTIVITY_DAYS = 365;
const RECENT_DAYS = 30;

function parseTab(raw: string | null): DetailTab {
  if (raw === "access" || raw === "activity") return raw;
  return "overview";
}

function SubscriptionQrDialog({
  url,
  title,
  onClose
}: {
  url: string;
  title: string;
  onClose: () => void;
}) {
  const [dataUrl, setDataUrl] = useState<string>("");
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    QRCode.toDataURL(url, { width: 240, margin: 2 })
      .then((out) => {
        if (active) setDataUrl(out);
      })
      .catch((e) => {
        if (active) setErr(errorMessage(e, "Failed to generate QR code."));
      });
    return () => {
      active = false;
    };
  }, [url]);

  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog size="sm" className="p-6">
        <Dialog.Title className="text-lg font-semibold text-kumo-default">{title}</Dialog.Title>
        <div className="my-4 flex flex-col items-center gap-3">
          {err ? (
            <Banner variant="error" title={err} />
          ) : dataUrl ? (
            <img
              src={dataUrl}
              alt="Subscription QR code"
              className="size-56 rounded-lg border border-kumo-hairline bg-white p-2"
            />
          ) : (
            <div className="flex size-56 items-center justify-center">
              <Loader size="sm" />
            </div>
          )}
          <ClipboardText
            size="sm"
            text={url}
            className="w-full"
            tooltip={{ text: "Copy subscription URL", copiedText: "Copied" }}
          />
        </div>
        <div className="flex justify-end">
          <Button onClick={onClose}>Done</Button>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}

export function UserDetailPage() {
  const { userId = "" } = useParams<{ userId: string }>();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { request } = useAdminApi();
  const [searchParams, setSearchParams] = useSearchParams();
  const tab = parseTab(searchParams.get("tab"));

  const [dialog, setDialog] = useState<
    "edit" | "access" | "connection" | "rotate" | "delete" | "qr" | null
  >(null);

  const [windowAnchor] = useState(() => new Date());
  const windowEnd = windowAnchor.toISOString();
  const activityStart = useMemo(() => subDays(windowAnchor, ACTIVITY_DAYS).toISOString(), [windowAnchor]);
  const recentStart = useMemo(() => subDays(windowAnchor, RECENT_DAYS).toISOString(), [windowAnchor]);
  const offsetMinutes = useMemo(() => dayBucketOffsetMinutes("day", windowEnd), [windowEnd]);

  const userQuery = useQuery({
    queryKey: adminKeys.user(userId),
    queryFn: ({ signal }) =>
      request<AdminUserRow>(`/api/admin/users/${encodeURIComponent(userId)}`, { signal }),
    enabled: Boolean(userId),
    refetchInterval: refreshIntervals.live
  });
  const usersQuery = useQuery({
    queryKey: adminKeys.users(false),
    queryFn: ({ signal }) => request<AdminUser[]>("/api/admin/users", { signal })
  });
  const nodesQuery = useQuery({
    queryKey: adminKeys.nodes,
    queryFn: ({ signal }) => request<AdminNode[]>("/api/admin/nodes", { signal })
  });
  const pathsQuery = useQuery({
    queryKey: adminKeys.paths,
    queryFn: ({ signal }) => request<AdminPath[]>("/api/admin/paths", { signal })
  });
  const profilesQuery = useQuery({
    queryKey: adminKeys.mihomoProfiles,
    queryFn: ({ signal }) => request<MihomoProfile[]>("/api/admin/mihomo/profiles", { signal })
  });

  const user = userQuery.data;

  const accessQuery = useQuery({
    queryKey: adminKeys.userAccess(user?.name ?? userId),
    queryFn: ({ signal }) =>
      request<AdminPathAccess[]>(`/api/admin/users/${encodeURIComponent(user!.id)}/paths`, { signal }),
    enabled: Boolean(user?.id)
  });

  const activityQuery = useQuery({
    queryKey: adminKeys.trafficSeries({
      scope: "user-detail-activity",
      user: user?.name,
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
          user: user!.name,
          group: "total"
        })}`,
        { signal }
      ),
    enabled: Boolean(user?.name)
  });

  const byNodeQuery = useQuery({
    queryKey: adminKeys.trafficSeries({
      scope: "user-detail-nodes",
      user: user?.name,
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
          user: user!.name,
          group: "node",
          limit: 12
        })}`,
        { signal }
      ),
    enabled: Boolean(user?.name)
  });

  const servicesQuery = useQuery({
    queryKey: adminKeys.networkEventServices({
      scope: "user-detail",
      user: user?.name,
      days: RECENT_DAYS
    }),
    queryFn: ({ signal }) =>
      request<ServiceUsageResponse>(
        `/api/admin/network-events/services${queryString({
          start: recentStart,
          end: windowEnd,
          user: user!.name,
          group: "service",
          limit: 32
        })}`,
        { signal }
      ),
    enabled: Boolean(user?.name)
  });

  const eventsQuery = useQuery({
    queryKey: adminKeys.networkEvents({ scope: "user-detail", user: user?.name, limit: 25 }),
    queryFn: ({ signal }) =>
      request<NetworkEventsResponse>(
        `/api/admin/network-events${queryString({ user: user!.name, limit: 25 })}`,
        { signal }
      ),
    enabled: Boolean(user?.name) && tab === "activity"
  });

  const currentUserId = user?.id ?? "";
  const boundProfile = useMemo(
    () => (currentUserId ? (profilesQuery.data ?? []).find((p) => p.proxy_user_id === currentUserId) ?? null : null),
    [profilesQuery.data, currentUserId]
  );

  const boundProfileId = boundProfile?.id ?? "";
  const subscriptionEndpoint = boundProfileId
    ? `/api/admin/mihomo/profiles/${encodeURIComponent(boundProfileId)}/subscription`
    : "";
  const subscriptionQuery = useQuery({
    queryKey: adminKeys.subscription("mihomo-profile", boundProfileId),
    queryFn: ({ signal }) => request<MihomoProfileSubscription>(subscriptionEndpoint, { signal }),
    enabled: Boolean(boundProfileId)
  });
  const generateSubscription = useAdminMutation<void, MihomoProfileSubscription>(
    request,
    (req) => req(subscriptionEndpoint, { method: "POST" }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.subscription("mihomo-profile", boundProfileId) });
      }
    }
  );
  const rotateSubscription = useAdminMutation<void, MihomoProfileSubscription>(
    request,
    (req) => req(`${subscriptionEndpoint}/rotate`, { method: "POST" }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.subscription("mihomo-profile", boundProfileId) });
      }
    }
  );
  const revokeSubscription = useAdminMutation<void, MihomoProfileSubscription>(
    request,
    (req) => req(subscriptionEndpoint, { method: "DELETE" }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.subscription("mihomo-profile", boundProfileId) });
      }
    }
  );

  const toggleStatusMutation = useAdminMutation<string, AdminUser>(
    request,
    (req, nextStatus) =>
      req(`/api/admin/users/${encodeURIComponent(user!.id)}`, {
        method: "PATCH",
        body: JSON.stringify({ status: nextStatus })
      }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.user(userId) });
        void queryClient.invalidateQueries({ queryKey: adminKeys.users(false) });
      }
    }
  );

  const activityPoints = useMemo(
    () => activityQuery.data?.series[0]?.points ?? [],
    [activityQuery.data?.series]
  );
  const summary = useMemo(() => summarizeTrafficActivity(activityPoints, "billable"), [activityPoints]);

  const nodeByName = useMemo(
    () => new Map((nodesQuery.data ?? []).map((n) => [n.name, n])),
    [nodesQuery.data]
  );
  const pathById = useMemo(
    () => new Map((pathsQuery.data ?? []).map((p) => [p.id, p])),
    [pathsQuery.data]
  );

  const topNodes = useMemo(() => {
    const series = byNodeQuery.data?.series ?? [];
    const rows = series
      .map((entry) => {
        const bytes = entry.totals.downlink_billable_bytes + entry.totals.uplink_billable_bytes;
        return {
          name: entry.label,
          node: nodeByName.get(entry.label),
          bytes
        };
      })
      .filter((r) => r.bytes > 0)
      .sort((a, b) => b.bytes - a.bytes);
    const total = rows.reduce((sum, r) => sum + r.bytes, 0);
    return { rows, total };
  }, [byNodeQuery.data?.series, nodeByName]);

  const activeAccesses = useMemo(
    () => (accessQuery.data ?? []).filter((a) => a.enabled && !a.deleted_at),
    [accessQuery.data]
  );

  const distinctGroupNames = useMemo(() => {
    const set = new Set<string>();
    for (const access of activeAccesses) {
      for (const group of access.groups ?? []) {
        set.add(group.name);
      }
    }
    return Array.from(set);
  }, [activeAccesses]);

  function setTab(next: DetailTab) {
    const params = new URLSearchParams(searchParams);
    if (next === "overview") params.delete("tab");
    else params.set("tab", next);
    setSearchParams(params, { replace: true });
  }

  if (userQuery.isLoading) {
    return (
      <div className="flex min-h-[60vh] items-center justify-center bg-kumo-canvas">
        <Loader size="base" />
      </div>
    );
  }

  if (userQuery.isError || !user) {
    return (
      <div className="mx-auto flex max-w-5xl flex-col gap-4 px-4 py-8">
        <Link
          to="/users"
          className="inline-flex items-center gap-1.5 text-sm text-kumo-subtle hover:text-kumo-default"
        >
          <ArrowLeftIcon className="size-4" />
          Back to Users
        </Link>
        <Banner
          variant="error"
          title="User unavailable"
          description={errorMessage(userQuery.error, "User not found.")}
        />
      </div>
    );
  }

  const totalBillable = user.traffic.downlink_billable_bytes + user.traffic.uplink_billable_bytes;
  const totalRaw = user.traffic.downlink_raw_bytes + user.traffic.uplink_raw_bytes;
  const quotaText =
    user.global_quota_bytes > 0
      ? `${formatShare(totalBillable, user.global_quota_bytes, "0%")} of ${formatBytes(user.global_quota_bytes)}`
      : "Unlimited";
  const expiryText = user.expire_at
    ? formatRelativeDistance(user.expire_at, {
        pastUnderMinute: "just expired",
        futureUnderMinute: "expires soon"
      })
    : "Never expires";

  const displayName = user.display_name?.trim() || user.name;
  const subUrl = subscriptionQuery.data?.active ? subscriptionQuery.data.url : "";
  const subLastUsed = subscriptionQuery.data?.last_used_at ?? "";

  const leadNode = topNodes.rows[0];
  const insights = [
    ...(leadNode
      ? [
          {
            label: "Most used node (30d)",
            value: (
              <Link
                to={leadNode.node ? `/nodes/${encodeURIComponent(leadNode.node.id)}` : "/nodes"}
                className="inline-flex items-center gap-1.5 hover:underline"
              >
                <CountryFlag code={leadNode.node?.country_code} size="xs" />
                <span>{leadNode.name}</span>
                <span className="text-kumo-subtle">
                  · {formatShare(leadNode.bytes, topNodes.total, "0%")}
                </span>
              </Link>
            )
          }
        ]
      : []),
    {
      label: "Downlink / Uplink (1y)",
      value:
        summary.totalBytes > 0
          ? `${formatShare(summary.downlinkBytes, summary.totalBytes, "0%")} ↓ · ${formatShare(summary.uplinkBytes, summary.totalBytes, "0%")} ↑`
          : "No traffic"
    },
    {
      label: "Active days (1y)",
      value: `${summary.activeDays} / ${summary.totalDays || ACTIVITY_DAYS} days${summary.averageDailyBytes > 0 ? ` · ${formatBytes(summary.averageDailyBytes)}/active day` : ""}`
    },
    {
      label: "Granted paths",
      value:
        distinctGroupNames.length > 0
          ? `${activeAccesses.length} paths · ${distinctGroupNames.length} group${distinctGroupNames.length > 1 ? "s" : ""}`
          : `${activeAccesses.length} paths`
    },
    {
      label: "Mihomo subscription",
      value: boundProfile
        ? subUrl
          ? `${boundProfile.name} · ${subLastUsed ? `fetched ${formatRelativeDistance(subLastUsed, { pastUnderMinute: "just now" })}` : "never fetched"}`
          : `${boundProfile.name} · token inactive`
        : "Not assigned"
    },
    {
      label: "Quota & expiry",
      value: `${quotaText} · ${user.expire_at ? formatDateTime(user.expire_at) : "No expiry"}`
    }
  ];

  return (
    <div className="min-h-full bg-kumo-canvas">
      <div className="mx-auto flex w-full max-w-5xl flex-col gap-5 px-4 py-6 pb-12">
        {/* Compact top navigation & switcher */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-3">
            <Link
              to="/users"
              className="inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-1 text-sm text-kumo-subtle transition-colors hover:bg-kumo-tint hover:text-kumo-default"
            >
              <ArrowLeftIcon className="size-4" />
              Users
            </Link>
            <span className="text-kumo-line" aria-hidden="true">/</span>
            <UserAvatar name={user.name} displayName={user.display_name} size="md" />
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <h1 className="truncate text-lg font-semibold leading-tight text-kumo-default">
                  {displayName}
                </h1>
                <StatusBadge tone={USER_STATUS_TONE[user.effective_status]}>
                  {USER_STATUS_LABEL[user.effective_status]}
                </StatusBadge>
              </div>
              <p className="truncate font-mono text-xs text-kumo-subtle">@{user.name}</p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <UserSelect
              size="sm"
              users={usersQuery.data ?? []}
              value={user.id}
              valueKey="id"
              onChange={(nextId) => {
                if (nextId && nextId !== user.id) {
                  navigate(`/users/${encodeURIComponent(nextId)}`);
                }
              }}
              placeholder="Switch user"
              triggerClassName="w-52"
            />
            {subUrl ? (
              <Button size="sm" variant="ghost" icon={QrCodeIcon} onClick={() => setDialog("qr")}>
                Subscription
              </Button>
            ) : null}
            <Button size="sm" variant="ghost" icon={PencilSimpleIcon} onClick={() => setDialog("edit")}>
              Edit
            </Button>
            <Button
              size="sm"
              variant="ghost"
              icon={PowerIcon}
              loading={toggleStatusMutation.isPending}
              onClick={() =>
                toggleStatusMutation.mutate(user.status === "disabled" ? "active" : "disabled")
              }
            >
              {user.status === "disabled" ? "Enable" : "Disable"}
            </Button>
            <Button size="sm" variant="ghost" icon={KeyIcon} onClick={() => setDialog("rotate")}>
              Rotate
            </Button>
            <Button
              size="sm"
              variant="ghost"
              icon={TrashIcon}
              onClick={() => setDialog("delete")}
              aria-label="Delete user"
            />
          </div>
        </div>

        {/* Single rounded 5-metric bar */}
        <StatStrip
          items={[
            {
              label: "Total billable",
              value: formatBytes(totalBillable),
              sublabel: totalRaw !== totalBillable ? `${formatBytes(totalRaw)} metered` : undefined
            },
            {
              label: "Peak day",
              value: summary.peakDay ? formatBytes(summary.peakDay.bytes) : "0 B",
              sublabel: summary.peakDay ? format(summary.peakDay.date, "MMM d, yyyy") : undefined
            },
            {
              label: "Longest streak",
              value: `${summary.longestStreak} d`
            },
            {
              label: "Current streak",
              value: `${summary.currentStreak} d`
            },
            {
              label: user.global_quota_bytes > 0 ? "Quota used" : "Expiry",
              value:
                user.global_quota_bytes > 0
                  ? formatShare(totalBillable, user.global_quota_bytes, "0%")
                  : expiryText,
              sublabel:
                user.global_quota_bytes > 0
                  ? formatBytes(user.global_quota_bytes)
                  : `${user.proxy_count} paths`
            }
          ]}
        />

        {/* Compact section tabs */}
        <div className="flex items-center justify-between border-b border-kumo-hairline pb-2">
          <Tabs
            size="sm"
            aria-label="User detail sections"
            tabs={[
              { value: "overview", label: "Overview" },
              { value: "access", label: "Access & Subscription" },
              { value: "activity", label: "Activity" }
            ]}
            value={tab}
            onValueChange={(value) => setTab(parseTab(value))}
          />
          <Link
            to={`/traffic?user=${encodeURIComponent(user.name)}`}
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

            {topNodes.rows.length > 0 ? (
              <section className="flex flex-col gap-2.5">
                <div className="flex items-center justify-between">
                  <h2 className="text-sm font-semibold text-kumo-default">Top nodes</h2>
                  <span className="text-xs text-kumo-subtle">Last 30 days</span>
                </div>
                <div className="flex flex-wrap gap-2.5">
                  {topNodes.rows.slice(0, 8).map((item) => {
                    const card = (
                      <div className="flex w-36 flex-col gap-1.5 rounded-xl border border-kumo-hairline bg-kumo-base px-3 py-2.5 transition-colors hover:border-kumo-line hover:bg-kumo-tint">
                        <div className="flex items-center gap-2">
                          <CountryFlag code={item.node?.country_code} size="sm" showFallback />
                          <span className="truncate text-sm font-medium text-kumo-default">
                            {item.name}
                          </span>
                        </div>
                        <div className="flex items-baseline justify-between text-xs tabular-nums">
                          <span className="text-kumo-default">{formatBytes(item.bytes)}</span>
                          <span className="text-kumo-subtle">
                            {formatShare(item.bytes, topNodes.total, "0%")}
                          </span>
                        </div>
                      </div>
                    );
                    return item.node ? (
                      <Link key={item.name} to={`/nodes/${encodeURIComponent(item.node.id)}`}>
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
              key={user.id}
              rows={servicesQuery.data?.rows ?? []}
              other={servicesQuery.data?.other}
              totalConnections={servicesQuery.data?.total_connections}
              allServicesHref={`/network-events?view=services&range=30d&user=${encodeURIComponent(user.name)}`}
              onSelect={(svc) =>
                navigate(
                  `/network-events?view=services&range=30d&user=${encodeURIComponent(user.name)}&service=${encodeURIComponent(svc.key)}`
                )
              }
            />

            <InsightList rows={insights} />
          </div>
        ) : null}

        {tab === "access" ? (
          <div className="flex flex-col gap-5">
            <LayerCard>
              <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <LinkSimpleIcon className="size-4 text-kumo-subtle" />
                  <h2 className="text-sm font-semibold text-kumo-default">Mihomo subscription</h2>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={CopyIcon}
                    onClick={() => setDialog("connection")}
                  >
                    Connection info
                  </Button>
                  {boundProfile ? (
                    <Link to={`/mihomo-profiles/${encodeURIComponent(boundProfile.id)}`}>
                      <Button size="sm" variant="secondary" icon={ArrowSquareOutIcon}>
                        Open profile
                      </Button>
                    </Link>
                  ) : null}
                </div>
              </LayerCard.Secondary>
              <LayerCard.Primary className="flex flex-col gap-3 p-4">
                {!boundProfile ? (
                  <Empty
                    size="sm"
                    title="No Mihomo profile assigned"
                    description="Assign a Mihomo profile in the Mihomo Profiles section to issue a subscription link."
                  />
                ) : (
                  <>
                    <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
                      <div>
                        <span className="font-medium text-kumo-default">{boundProfile.name}</span>
                        <span className="ml-2 text-xs text-kumo-subtle">
                          {subLastUsed
                            ? `Last fetched ${formatRelativeDistance(subLastUsed, { pastUnderMinute: "just now" })}`
                            : "Not fetched yet"}
                        </span>
                      </div>
                      <div className="flex items-center gap-2">
                        {subUrl ? (
                          <>
                            <Button size="sm" variant="secondary" icon={QrCodeIcon} onClick={() => setDialog("qr")}>
                              QR
                            </Button>
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={ArrowsClockwiseIcon}
                              loading={rotateSubscription.isPending}
                              onClick={() => rotateSubscription.mutate()}
                            >
                              Rotate
                            </Button>
                            <Button
                              size="sm"
                              variant="ghost"
                              loading={revokeSubscription.isPending}
                              onClick={() => revokeSubscription.mutate()}
                            >
                              Revoke
                            </Button>
                          </>
                        ) : (
                          <Button
                            size="sm"
                            variant="primary"
                            loading={generateSubscription.isPending}
                            onClick={() => generateSubscription.mutate()}
                          >
                            Issue subscription URL
                          </Button>
                        )}
                      </div>
                    </div>
                    {subUrl ? (
                      <ClipboardText
                        size="sm"
                        text={subUrl}
                        tooltip={{ text: "Copy subscription URL", copiedText: "Copied" }}
                      />
                    ) : null}
                  </>
                )}
              </LayerCard.Primary>
            </LayerCard>

            <LayerCard>
              <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-sm font-semibold text-kumo-default">
                  Effective paths ({activeAccesses.length})
                </h2>
                <Button
                  size="sm"
                  variant="secondary"
                  icon={SlidersHorizontalIcon}
                  onClick={() => setDialog("access")}
                >
                  Manage paths
                </Button>
              </LayerCard.Secondary>
              <LayerCard.Primary className="p-0">
                {activeAccesses.length === 0 ? (
                  <div className="p-6">
                    <Empty size="sm" title="No active paths granted" />
                  </div>
                ) : (
                  <div className="overflow-x-auto">
                    <Table>
                      <Table.Header variant="compact">
                        <Table.Row>
                          <Table.Head>Path</Table.Head>
                          <Table.Head>Node</Table.Head>
                          <Table.Head>Endpoint</Table.Head>
                          <Table.Head>Source</Table.Head>
                        </Table.Row>
                      </Table.Header>
                      <Table.Body>
                        {activeAccesses.map((access) => {
                          const path = pathById.get(access.path_id);
                          const node = path ? nodeByName.get(path.node_name) : undefined;
                          const dialer = path?.dialer_path_id ? pathById.get(path.dialer_path_id) : undefined;
                          return (
                            <Table.Row key={access.id}>
                              <Table.Cell className="font-medium text-kumo-default">
                                <div className="flex items-center gap-2">
                                  <span>{path?.display_name || path?.name || access.path_id}</span>
                                  {dialer ? (
                                    <Badge variant="secondary">via {dialer.display_name || dialer.name}</Badge>
                                  ) : null}
                                </div>
                              </Table.Cell>
                              <Table.Cell>
                                {path ? (
                                  node ? (
                                    <Link
                                      to={`/nodes/${encodeURIComponent(node.id)}`}
                                      className="inline-flex items-center gap-1.5 hover:underline"
                                    >
                                      <CountryFlag code={node.country_code} size="xs" showFallback />
                                      <span>{path.node_name}</span>
                                    </Link>
                                  ) : (
                                    path.node_name
                                  )
                                ) : (
                                  "—"
                                )}
                              </Table.Cell>
                              <Table.Cell className="font-mono text-xs text-kumo-subtle">
                                {path ? `${path.host}${path.host_tag ? ` (${path.host_tag})` : ""}` : "—"}
                              </Table.Cell>
                              <Table.Cell>
                                <div className="flex flex-wrap gap-1">
                                  {access.direct_grant ? <Badge variant="secondary">Direct</Badge> : null}
                                  {(access.groups ?? []).map((g) => (
                                    <Badge key={g.id} variant="outline">
                                      {g.name}
                                    </Badge>
                                  ))}
                                </div>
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

        {tab === "activity" ? (
          <LayerCard>
            <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold text-kumo-default">Recent network events</h2>
              <Link to={`/network-events?user=${encodeURIComponent(user.name)}`}>
                <Button size="sm" variant="secondary" icon={ArrowSquareOutIcon}>
                  Open full log
                </Button>
              </Link>
            </LayerCard.Secondary>
            <LayerCard.Primary className="p-0">
              {eventsQuery.isLoading ? (
                <div className="flex justify-center p-8">
                  <Loader size="sm" />
                </div>
              ) : eventsQuery.isError ? (
                <div className="p-4">
                  <Banner variant="error" title={errorMessage(eventsQuery.error)} />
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
                        <Table.Head>Node</Table.Head>
                        <Table.Head>Destination</Table.Head>
                        <Table.Head>Volume</Table.Head>
                      </Table.Row>
                    </Table.Header>
                    <Table.Body>
                      {(eventsQuery.data?.events ?? []).map((ev, i) => {
                        const node = nodeByName.get(ev.node_name);
                        const bytes = (ev.downlink_bytes ?? 0) + (ev.uplink_bytes ?? 0);
                        return (
                          <Table.Row key={ev.id ?? `${ev.event_time ?? ev.created_at}-${i}`}>
                            <Table.Cell className="whitespace-nowrap text-xs text-kumo-subtle tabular-nums">
                              {formatDateTime(ev.event_time || ev.started_at || ev.created_at)}
                            </Table.Cell>
                            <Table.Cell className="whitespace-nowrap">
                              <span className="inline-flex items-center gap-1.5 text-sm">
                                <CountryFlag code={node?.country_code} size="xs" />
                                <span>{ev.node_name}</span>
                              </span>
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
        ) : null}
      </div>

      {dialog === "edit" ? (
        <UserFormDialog
          request={request}
          state={{ mode: "edit", user }}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.user(userId) });
          }}
        />
      ) : null}
      {dialog === "access" ? (
        <ManageAccessDialog
          request={request}
          user={user}
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.user(userId) });
            void queryClient.invalidateQueries({ queryKey: adminKeys.userAccess(user.name) });
          }}
        />
      ) : null}
      {dialog === "connection" ? (
        <ConnectionInfoDialog request={request} user={user} onClose={() => setDialog(null)} />
      ) : null}
      {dialog === "rotate" ? (
        <RotateCredentialsDialog request={request} user={user} onClose={() => setDialog(null)} />
      ) : null}
      {dialog === "qr" && subUrl ? (
        <SubscriptionQrDialog
          url={subUrl}
          title={`${displayName} · Subscription`}
          onClose={() => setDialog(null)}
        />
      ) : null}
      {dialog === "delete" ? (
        <SoftDeleteDialog
          request={request}
          title={`Delete user ${displayName}`}
          description={`Remove ${user.name} from active access. Traffic history is retained.`}
          resource={{ kind: "user", id: user.id }}
          endpoint={`/api/admin/users/${encodeURIComponent(user.id)}`}
          confirmLabel="Delete user"
          onClose={() => {
            setDialog(null);
            void queryClient.invalidateQueries({ queryKey: adminKeys.users(false) });
            void queryClient.invalidateQueries({ queryKey: adminKeys.user(userId) });
          }}
        />
      ) : null}
    </div>
  );
}
