import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowDownIcon,
  ArrowUpIcon,
  CpuIcon,
  HardDrivesIcon,
  MemoryIcon,
  PulseIcon
} from "@phosphor-icons/react";
import { Badge, Button, LayerCard, Tooltip } from "@cloudflare/kumo";
import { Meter as BaseMeter } from "@cloudflare/kumo/primitives/meter";

import type {
  NATFamilyProbe,
  NATType,
  NodeHostSpecs,
  NodeLiveMetrics,
  NodeMetricsSeriesResponse,
  NodeNATProfile
} from "@/types";
import { useAdminApi } from "@/admin/api";
import { adminKeys, queryString, refreshIntervals } from "@/admin/query";
import { TimeBarChart } from "@/components/chart/time-bar-chart";
import type { TimeBucket, TimeSeries } from "@/components/chart/time-bar-chart";
import { formatBytes, formatBytesPerSecond, formatDateTime, formatRelativeDistance } from "@/utils";

type MetricsRange = "1h" | "6h" | "24h" | "7d";

const METRICS_RANGES: Array<{ value: MetricsRange; label: string; bucket: TimeBucket }> = [
  { value: "1h", label: "1h", bucket: "1m" },
  { value: "6h", label: "6h", bucket: "5m" },
  { value: "24h", label: "24h", bucket: "5m" },
  { value: "7d", label: "7d", bucket: "hour" }
];

export function formatUptime(seconds?: number): string {
  if (!seconds || !Number.isFinite(seconds) || seconds <= 0) return "";
  const days = Math.floor(seconds / 86400);
  const hours = Math.floor((seconds % 86400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  if (days > 0) return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
  if (hours > 0) return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
  return `${Math.max(1, minutes)}m`;
}

function formatCompactCount(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0";
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 10_000) return `${Math.round(n / 1000)}k`;
  if (n >= 1_000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function usageTone(pct: number): "danger" | "warning" | "normal" {
  if (pct >= 90) return "danger";
  if (pct >= 80) return "warning";
  return "normal";
}

function barColor(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "bg-kumo-danger";
    case "warning":
      return "bg-kumo-warning";
    default:
      return "bg-kumo-brand";
  }
}

function textTone(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "text-kumo-danger";
    case "warning":
      return "text-kumo-warning";
    default:
      return "text-kumo-default";
  }
}

function calcPercent(used: number, total: number): number {
  if (!total || total <= 0) return 0;
  return Math.max(0, Math.min(100, (used / total) * 100));
}

function formatPlatform(raw?: string): string {
  if (!raw) return "";
  return raw
    .split(" ")
    .map((part, idx) => (idx === 0 && part.length > 0 ? part[0].toUpperCase() + part.slice(1) : part))
    .join(" ");
}

type NATMeta = {
  label: string;
  shortLabel: string;
  variant: "success" | "info" | "warning" | "error" | "outline";
  dot?: boolean;
};

export function describeNATType(type?: NATType | string): NATMeta {
  switch (type) {
    case "open_internet":
      return { label: "Open Internet", shortLabel: "Open Internet", variant: "success", dot: true };
    case "symmetric_firewall":
      return { label: "Direct · Firewall", shortLabel: "Direct · FW", variant: "success", dot: true };
    case "full_cone":
      return { label: "Full Cone (NAT1)", shortLabel: "NAT1 · Full Cone", variant: "info" };
    case "restricted_cone":
      return { label: "Restricted (NAT2)", shortLabel: "NAT2 · Restricted", variant: "warning", dot: true };
    case "port_restricted_cone":
      return { label: "Port-Restricted (NAT3)", shortLabel: "NAT3 · Port-Restr", variant: "warning", dot: true };
    case "cone_nat":
      return { label: "Cone NAT", shortLabel: "Cone NAT", variant: "warning", dot: true };
    case "symmetric":
      return { label: "Symmetric (NAT4)", shortLabel: "NAT4 · Symmetric", variant: "error", dot: true };
    case "nat":
      return { label: "Behind NAT", shortLabel: "Behind NAT", variant: "warning", dot: true };
    case "udp_blocked":
      return { label: "UDP Blocked", shortLabel: "UDP Blocked", variant: "error", dot: true };
    default:
      return { label: "Unavailable", shortLabel: "Unavailable", variant: "outline" };
  }
}

function formatNATBehavior(value?: string): string {
  switch (value) {
    case "endpoint_independent":
      return "Endpoint-Independent";
    case "address_dependent":
      return "Address-Dependent";
    case "address_port_dependent":
      return "Address & Port-Dependent";
    default:
      return "—";
  }
}

function formatSTUNEndpoint(probe?: NATFamilyProbe): string {
  if (!probe?.public_ip) return "—";
  if (!probe.public_port) return probe.public_ip;
  return probe.public_ip.includes(":")
    ? `[${probe.public_ip}]:${probe.public_port}`
    : `${probe.public_ip}:${probe.public_port}`;
}

function primaryNATProbe(profile?: NodeNATProfile): { family: "IPv4" | "IPv6"; probe: NATFamilyProbe } | null {
  if (!profile) return null;
  if (profile.ipv4 && (profile.ipv4.available || profile.ipv4.nat_type === "udp_blocked")) {
    return { family: "IPv4", probe: profile.ipv4 };
  }
  if (profile.ipv6 && (profile.ipv6.available || profile.ipv6.nat_type === "udp_blocked")) {
    return { family: "IPv6", probe: profile.ipv6 };
  }
  return null;
}

/**
 * Compact hardware & kernel spec badges shown beneath the Node Detail header.
 */
export function NodeSpecsStrip({
  specs,
  uptimeSeconds,
  natProfile
}: {
  specs?: NodeHostSpecs;
  uptimeSeconds?: number;
  natProfile?: NodeNATProfile;
}) {
  const primaryNAT = primaryNATProbe(natProfile);
  if (!specs && !uptimeSeconds && !primaryNAT) return null;
  const uptime = formatUptime(uptimeSeconds);
  const items: Array<{ key: string; label: string; tooltip?: string; highlight?: boolean }> = [];

  if (specs?.cpu_cores) {
    items.push({
      key: "cpu",
      label: `${specs.cpu_cores} vCPU`,
      tooltip: specs.cpu_model || undefined
    });
  }
  if (specs?.mem_total_bytes) {
    items.push({ key: "ram", label: `${formatBytes(specs.mem_total_bytes)} RAM` });
  }
  if (specs?.disk_total_bytes) {
    items.push({ key: "disk", label: `${formatBytes(specs.disk_total_bytes)} Disk` });
  }
  if (specs?.virtualization) {
    items.push({ key: "virt", label: specs.virtualization.toUpperCase() });
  }
  if (specs?.tcp_congestion) {
    items.push({
      key: "cc",
      label: specs.tcp_congestion.toUpperCase(),
      tooltip: `TCP congestion control: ${specs.tcp_congestion}`,
      highlight: specs.tcp_congestion.toLowerCase() === "bbr"
    });
  }
  if (specs?.platform) {
    items.push({
      key: "os",
      label: formatPlatform(specs.platform),
      tooltip: specs.kernel_version ? `Kernel ${specs.kernel_version}${specs.arch ? ` (${specs.arch})` : ""}` : undefined
    });
  }
  if (uptime) {
    items.push({ key: "uptime", label: `up ${uptime}` });
  }

  if (items.length === 0 && !primaryNAT) return null;

  const natMeta = primaryNAT ? describeNATType(primaryNAT.probe.nat_type) : null;
  const natBadgeLabel =
    primaryNAT && natMeta
      ? primaryNAT.family === "IPv6"
        ? `IPv6 ${natMeta.shortLabel}`
        : natMeta.shortLabel
      : "";

  const natTooltip = natProfile ? (
    <div className="flex min-w-[230px] flex-col gap-1.5 py-0.5 text-xs">
      {(
        [
          ["IPv4", natProfile.ipv4],
          ["IPv6", natProfile.ipv6]
        ] as const
      ).map(([family, probe]) => {
        if (!probe) return null;
        const meta = describeNATType(probe.nat_type);
        return (
          <div key={family} className="flex flex-col gap-0.5">
            <div className="flex items-center justify-between gap-4">
              <span className="opacity-80">{family}</span>
              <span className="font-medium">{meta.label}</span>
            </div>
            {probe.available ? (
              <div className="flex items-center justify-between gap-4 opacity-75">
                <span>{probe.direct ? "Direct NIC IP" : "Behind NAT"}</span>
                <span className="font-mono text-[11px]">{formatSTUNEndpoint(probe)}</span>
              </div>
            ) : null}
          </div>
        );
      })}
      {natProfile.probed_at ? (
        <div className="border-t border-kumo-hairline/40 pt-1 text-[11px] opacity-75">
          Probed {formatRelativeDistance(natProfile.probed_at, { pastUnderMinute: "just now" })}
        </div>
      ) : null}
    </div>
  ) : null;

  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {items.map((item) => {
        const badge = (
          <Badge key={item.key} variant={item.highlight ? "info" : "outline"}>
            {item.label}
          </Badge>
        );
        return item.tooltip ? (
          <Tooltip key={item.key} side="top" content={item.tooltip} render={<span>{badge}</span>} />
        ) : (
          badge
        );
      })}
      {primaryNAT && natMeta ? (
        <Tooltip
          side="top"
          content={natTooltip}
          render={
            <span>
              <Badge
                variant={natMeta.variant}
                appearance={natMeta.dot ? "dot" : "filled"}
              >
                {natBadgeLabel}
              </Badge>
            </span>
          }
        />
      ) : null}
    </div>
  );
}

function meterTone(pct: number): "danger" | "warning" | "normal" {
  if (pct >= 90) return "danger";
  if (pct >= 75) return "warning";
  return "normal";
}

function verticalFillColor(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "bg-kumo-danger";
    case "warning":
      return "bg-kumo-warning";
    default:
      return "bg-kumo-success";
  }
}

function VerticalResourceBar({
  label,
  percent
}: {
  label: string;
  percent: number;
}) {
  const clamped = Math.max(0, Math.min(100, percent));
  const tone = meterTone(clamped);
  const fillHeight = clamped > 0 ? Math.max(10, clamped) : 0;

  return (
    <div className="flex flex-col items-center gap-0.5">
      <div className="relative flex h-[20px] w-[11px] items-end overflow-hidden rounded-[3px] border border-kumo-line bg-kumo-tint/60">
        {fillHeight > 0 ? (
          <div
            className={`w-full transition-[height] duration-300 ${verticalFillColor(tone)}`}
            style={{ height: `${fillHeight}%` }}
          />
        ) : null}
      </div>
      <span
        className={`text-[9px] font-medium leading-none tracking-tight ${
          tone === "normal" ? "text-kumo-subtle" : textTone(tone)
        }`}
      >
        {label}
      </span>
    </div>
  );
}

/**
 * Compact iStat Menus / Activity Monitor style vertical micro-bars for the
 * Nodes table: 3 side-by-side columns (CPU, Memory, Disk) whose fill height
 * encodes utilization and color shifts on warning/critical thresholds.
 */
export function NodeResourcesCell({
  metrics,
  specs
}: {
  metrics?: NodeLiveMetrics;
  specs?: NodeHostSpecs;
}) {
  if (!metrics) {
    return <span className="text-sm text-kumo-subtle">—</span>;
  }

  const cpuPct = Math.max(0, Math.min(100, metrics.cpu_percent));
  const memPct = calcPercent(metrics.mem_used_bytes, metrics.mem_total_bytes);
  const diskPct = calcPercent(metrics.disk_used_bytes, metrics.disk_total_bytes);
  const uptime = formatUptime(metrics.uptime_seconds);

  const tooltip = (
    <div className="flex min-w-[230px] flex-col gap-1.5 py-0.5 text-xs">
      <div className="flex items-center justify-between gap-4">
        <span className="opacity-80">CPU / Load</span>
        <span className="tabular-nums font-medium">
          {cpuPct.toFixed(1)}% · {metrics.load1.toFixed(2)} {metrics.load5.toFixed(2)} {metrics.load15.toFixed(2)}
        </span>
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="opacity-80">Memory</span>
        <span className="tabular-nums">
          {formatBytes(metrics.mem_used_bytes)} / {formatBytes(metrics.mem_total_bytes)} ({Math.round(memPct)}%)
        </span>
      </div>
      {metrics.sing_box_rss_bytes > 0 ? (
        <div className="flex items-center justify-between gap-4 opacity-85">
          <span>sing-box RSS</span>
          <span className="tabular-nums">{formatBytes(metrics.sing_box_rss_bytes)}</span>
        </div>
      ) : null}
      <div className="flex items-center justify-between gap-4">
        <span className="opacity-80">Disk</span>
        <span className="tabular-nums">
          {formatBytes(metrics.disk_used_bytes)} / {formatBytes(metrics.disk_total_bytes)} ({Math.round(diskPct)}%)
        </span>
      </div>
      <div className="border-t border-current/15 pt-1">
        <div className="flex items-center justify-between gap-4">
          <span className="opacity-80">Live speed</span>
          <span className="tabular-nums">
            {formatBytesPerSecond(metrics.net_rx_bytes_per_sec)} ↓ · {formatBytesPerSecond(metrics.net_tx_bytes_per_sec)} ↑
          </span>
        </div>
        <div className="flex items-center justify-between gap-4 opacity-85">
          <span>Sockets / FD</span>
          <span className="tabular-nums">
            TCP {metrics.tcp_connections} · UDP {metrics.udp_connections}
            {metrics.sing_box_fds > 0 ? ` · FD ${metrics.sing_box_fds}` : ""}
          </span>
        </div>
        {uptime || specs?.tcp_congestion ? (
          <div className="flex items-center justify-between gap-4 opacity-75">
            <span>{specs?.tcp_congestion ? specs.tcp_congestion.toUpperCase() : "Host"}</span>
            <span>{uptime ? `up ${uptime}` : specs?.platform ?? ""}</span>
          </div>
        ) : null}
      </div>
    </div>
  );

  return (
    <Tooltip
      side="top"
      content={tooltip}
      render={
        <div
          tabIndex={0}
          role="img"
          aria-label={`CPU ${Math.round(cpuPct)}%, Memory ${Math.round(memPct)}%, Disk ${Math.round(diskPct)}%`}
          className="inline-flex items-end gap-1.5 rounded px-0.5 py-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand"
        >
          <VerticalResourceBar label="C" percent={cpuPct} />
          <VerticalResourceBar label="M" percent={memPct} />
          <VerticalResourceBar label="D" percent={diskPct} />
        </div>
      }
    />
  );
}

/**
 * Node Detail live resource telemetry panel: 4 visual resource cards (CPU,
 * Memory with sing-box RSS highlight, Disk, Live Speed & Sockets) plus live
 * CPU/Memory and Network throughput trend charts.
 */
export function NodeLiveMetricsSection({
  nodeId,
  metrics,
  specs
}: {
  nodeId: string;
  metrics?: NodeLiveMetrics;
  specs?: NodeHostSpecs;
}) {
  const { request } = useAdminApi();
  const [range, setRange] = useState<MetricsRange>("1h");
  const activeRange = METRICS_RANGES.find((r) => r.value === range) ?? METRICS_RANGES[0];

  const seriesQuery = useQuery({
    queryKey: adminKeys.nodeMetrics(nodeId, range),
    queryFn: ({ signal }) =>
      request<NodeMetricsSeriesResponse>(
        `/api/admin/nodes/${encodeURIComponent(nodeId)}/metrics${queryString({ range })}`,
        { signal }
      ),
    enabled: Boolean(nodeId && (metrics || specs)),
    refetchInterval: range === "1h" ? refreshIntervals.live : refreshIntervals.telemetry
  });

  const points = useMemo(() => seriesQuery.data?.points ?? [], [seriesQuery.data?.points]);

  const cpuMemSeries = useMemo<TimeSeries[]>(() => {
    if (points.length === 0) return [];
    const cpuPts: [number, number][] = [];
    const memPts: [number, number][] = [];
    for (const p of points) {
      const ts = new Date(p.bucket_start).getTime();
      if (!Number.isFinite(ts)) continue;
      cpuPts.push([ts, Number(p.cpu_percent.toFixed(1))]);
      const memPct = p.mem_total_bytes > 0 ? (p.mem_used_bytes / p.mem_total_bytes) * 100 : 0;
      memPts.push([ts, Number(memPct.toFixed(1))]);
    }
    return [
      { key: "cpu", label: "CPU", points: cpuPts },
      { key: "memory", label: "Memory", points: memPts }
    ];
  }, [points]);

  const netSpeedSeries = useMemo<TimeSeries[]>(() => {
    if (points.length === 0) return [];
    const rxPts: [number, number][] = [];
    const txPts: [number, number][] = [];
    for (const p of points) {
      const ts = new Date(p.bucket_start).getTime();
      if (!Number.isFinite(ts)) continue;
      rxPts.push([ts, Math.round(p.net_rx_bytes_per_sec)]);
      txPts.push([ts, Math.round(p.net_tx_bytes_per_sec)]);
    }
    return [
      { key: "rx", label: "Inbound (RX)", points: rxPts },
      { key: "tx", label: "Outbound (TX)", points: txPts }
    ];
  }, [points]);

  if (!metrics && points.length === 0) {
    return null;
  }

  const cpuPct = metrics ? Math.max(0, Math.min(100, metrics.cpu_percent)) : 0;
  const memPct = metrics ? calcPercent(metrics.mem_used_bytes, metrics.mem_total_bytes) : 0;
  const singBoxMemPct = metrics ? calcPercent(metrics.sing_box_rss_bytes, metrics.mem_total_bytes) : 0;
  const diskPct = metrics ? calcPercent(metrics.disk_used_bytes, metrics.disk_total_bytes) : 0;
  const fdPct = metrics && metrics.sing_box_fd_limit > 0 ? calcPercent(metrics.sing_box_fds, metrics.sing_box_fd_limit) : 0;

  const cpuTone = usageTone(cpuPct);
  const memTone = usageTone(memPct);
  const diskTone = usageTone(diskPct);
  const fdTone = usageTone(fdPct);

  return (
    <section className="flex flex-col gap-3">
      {metrics ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {/* CPU & Load */}
          <div className="flex flex-col gap-2 rounded-xl border border-kumo-hairline bg-kumo-base px-3.5 py-3">
            <div className="flex items-center justify-between text-xs text-kumo-subtle">
              <span className="inline-flex items-center gap-1.5 font-medium text-kumo-default">
                <CpuIcon className="size-3.5 text-kumo-subtle" aria-hidden="true" />
                CPU
              </span>
              <span className={`text-sm font-semibold tabular-nums ${textTone(cpuTone)}`}>
                {cpuPct.toFixed(1)}%
              </span>
            </div>
            <BaseMeter.Root value={cpuPct} min={0} max={100} aria-label={`CPU ${cpuPct.toFixed(1)}%`}>
              <BaseMeter.Track className="h-1.5 w-full overflow-hidden rounded-full bg-kumo-tint">
                <BaseMeter.Indicator className={`h-full rounded-full transition-[width] duration-300 ${barColor(cpuTone)}`} />
              </BaseMeter.Track>
            </BaseMeter.Root>
            <div className="flex items-center justify-between text-[11px] tabular-nums text-kumo-subtle">
              <span>Load {metrics.load1.toFixed(2)} · {metrics.load5.toFixed(2)} · {metrics.load15.toFixed(2)}</span>
              {specs?.cpu_cores ? <span>{specs.cpu_cores}c</span> : null}
            </div>
          </div>

          {/* Memory + sing-box RSS */}
          <div className="flex flex-col gap-2 rounded-xl border border-kumo-hairline bg-kumo-base px-3.5 py-3">
            <div className="flex items-center justify-between text-xs text-kumo-subtle">
              <span className="inline-flex items-center gap-1.5 font-medium text-kumo-default">
                <MemoryIcon className="size-3.5 text-kumo-subtle" aria-hidden="true" />
                Memory
              </span>
              <span className={`text-sm font-semibold tabular-nums ${textTone(memTone)}`}>
                {Math.round(memPct)}%
              </span>
            </div>
            <BaseMeter.Root
              value={memPct}
              min={0}
              max={100}
              aria-label={`Memory ${formatBytes(metrics.mem_used_bytes)} of ${formatBytes(metrics.mem_total_bytes)}`}
            >
              <BaseMeter.Track className="relative h-1.5 w-full overflow-hidden rounded-full bg-kumo-tint">
                <BaseMeter.Indicator className={`h-full rounded-full transition-[width] duration-300 ${barColor(memTone)}`} />
                {singBoxMemPct > 0 ? (
                  <div
                    aria-hidden="true"
                    className="absolute inset-y-0 left-0 rounded-full bg-kumo-info"
                    style={{ width: `${Math.min(singBoxMemPct, memPct)}%` }}
                  />
                ) : null}
              </BaseMeter.Track>
            </BaseMeter.Root>
            <div className="flex items-center justify-between gap-2 text-[11px] tabular-nums text-kumo-subtle">
              <span className="truncate">
                {formatBytes(metrics.mem_used_bytes)} / {formatBytes(metrics.mem_total_bytes)}
              </span>
              {metrics.sing_box_rss_bytes > 0 ? (
                <Tooltip
                  side="top"
                  content={`sing-box resident memory (RSS): ${formatBytes(metrics.sing_box_rss_bytes)}`}
                  render={
                    <span className="inline-flex shrink-0 items-center gap-1 text-kumo-info">
                      <span className="size-1.5 rounded-full bg-kumo-info" aria-hidden="true" />
                      {formatBytes(metrics.sing_box_rss_bytes)}
                    </span>
                  }
                />
              ) : null}
            </div>
          </div>

          {/* Root Disk */}
          <div className="flex flex-col gap-2 rounded-xl border border-kumo-hairline bg-kumo-base px-3.5 py-3">
            <div className="flex items-center justify-between text-xs text-kumo-subtle">
              <span className="inline-flex items-center gap-1.5 font-medium text-kumo-default">
                <HardDrivesIcon className="size-3.5 text-kumo-subtle" aria-hidden="true" />
                Disk
              </span>
              <span className={`text-sm font-semibold tabular-nums ${textTone(diskTone)}`}>
                {Math.round(diskPct)}%
              </span>
            </div>
            <BaseMeter.Root
              value={diskPct}
              min={0}
              max={100}
              aria-label={`Disk ${formatBytes(metrics.disk_used_bytes)} of ${formatBytes(metrics.disk_total_bytes)}`}
            >
              <BaseMeter.Track className="h-1.5 w-full overflow-hidden rounded-full bg-kumo-tint">
                <BaseMeter.Indicator className={`h-full rounded-full transition-[width] duration-300 ${barColor(diskTone)}`} />
              </BaseMeter.Track>
            </BaseMeter.Root>
            <div className="flex items-center justify-between gap-2 text-[11px] tabular-nums text-kumo-subtle">
              <span className="truncate">
                {formatBytes(metrics.disk_used_bytes)} / {formatBytes(metrics.disk_total_bytes)}
              </span>
              {metrics.swap_total_bytes > 0 ? (
                <span className="shrink-0">Swap {formatBytes(metrics.swap_used_bytes)}</span>
              ) : null}
            </div>
          </div>

          {/* Live Network Speed & Sockets / FD */}
          <div className="flex flex-col gap-2 rounded-xl border border-kumo-hairline bg-kumo-base px-3.5 py-3">
            <div className="flex items-center justify-between text-xs text-kumo-subtle">
              <span className="inline-flex items-center gap-1.5 font-medium text-kumo-default">
                <PulseIcon className="size-3.5 text-kumo-subtle" aria-hidden="true" />
                Network
              </span>
              <span className="tabular-nums text-[11px] text-kumo-subtle">
                TCP {metrics.tcp_connections} · UDP {metrics.udp_connections}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2 text-xs font-semibold tabular-nums">
              <span className="inline-flex items-center gap-1 text-kumo-default">
                <ArrowDownIcon className="size-3 text-kumo-link" weight="bold" aria-hidden="true" />
                {formatBytesPerSecond(metrics.net_rx_bytes_per_sec)}
              </span>
              <span className="inline-flex items-center gap-1 text-kumo-default">
                <ArrowUpIcon className="size-3 text-kumo-info" weight="bold" aria-hidden="true" />
                {formatBytesPerSecond(metrics.net_tx_bytes_per_sec)}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2 text-[11px] tabular-nums text-kumo-subtle">
              {metrics.sing_box_fds > 0 ? (
                <span className={fdTone !== "normal" ? textTone(fdTone) : undefined}>
                  FD {formatCompactCount(metrics.sing_box_fds)}
                  {metrics.sing_box_fd_limit > 0 ? ` / ${formatCompactCount(metrics.sing_box_fd_limit)}` : ""}
                </span>
              ) : (
                <span>sing-box idle</span>
              )}
              {metrics.uptime_seconds > 0 ? <span>up {formatUptime(metrics.uptime_seconds)}</span> : null}
            </div>
          </div>
        </div>
      ) : null}

      {points.length >= 2 ? (
        <div className="flex flex-col gap-2.5 rounded-xl border border-kumo-hairline bg-kumo-base p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-semibold text-kumo-default">Live telemetry</span>
            <div className="flex items-center gap-1" role="group" aria-label="Telemetry window">
              {METRICS_RANGES.map((opt) => (
                <Button
                  key={opt.value}
                  size="xs"
                  variant={range === opt.value ? "primary" : "secondary"}
                  aria-pressed={range === opt.value}
                  onClick={() => setRange(opt.value)}
                >
                  {opt.label}
                </Button>
              ))}
            </div>
          </div>

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div className="flex flex-col gap-1">
              <span className="text-xs font-medium text-kumo-subtle">CPU & Memory</span>
              <TimeBarChart
                series={cpuMemSeries}
                bucket={activeRange.bucket}
                type="line"
                height={170}
                loading={seriesQuery.isLoading}
                valueFormat={(v) => `${Math.round(v)}%`}
                ariaDescription="CPU and memory utilization over time"
              />
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-xs font-medium text-kumo-subtle">Network speed</span>
              <TimeBarChart
                series={netSpeedSeries}
                bucket={activeRange.bucket}
                type="line"
                height={170}
                loading={seriesQuery.isLoading}
                valueFormat={formatBytesPerSecond}
                ariaDescription="Inbound and outbound host network speed over time"
              />
            </div>
          </div>
        </div>
      ) : null}
    </section>
  );
}

function NATFamilyPanel({
  family,
  probe
}: {
  family: "IPv4" | "IPv6";
  probe?: NATFamilyProbe;
}) {
  const meta = describeNATType(probe?.nat_type);
  const available = Boolean(probe?.available);

  return (
    <div className="flex flex-col gap-2.5 rounded-lg border border-kumo-hairline bg-kumo-canvas/60 p-3.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-semibold uppercase tracking-wide text-kumo-subtle">
          {family}
        </span>
        <Badge variant={meta.variant} appearance={meta.dot ? "dot" : "filled"}>
          {meta.label}
        </Badge>
      </div>

      {available && probe ? (
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-xs">
          <dt className="text-kumo-subtle">Topology</dt>
          <dd className="text-right font-medium text-kumo-default">
            {probe.direct ? "Direct public IP" : "Behind NAT"}
          </dd>

          <dt className="text-kumo-subtle">UDP endpoint</dt>
          <dd className="truncate text-right font-mono text-kumo-default">
            {formatSTUNEndpoint(probe)}
          </dd>

          <dt className="text-kumo-subtle">Mapping</dt>
          <dd className="text-right text-kumo-default">{formatNATBehavior(probe.mapping)}</dd>

          <dt className="text-kumo-subtle">Filtering</dt>
          <dd className="text-right text-kumo-default">{formatNATBehavior(probe.filtering)}</dd>

          {probe.stun_server ? (
            <>
              <dt className="text-kumo-subtle">STUN server</dt>
              <dd className="truncate text-right font-mono text-[11px] text-kumo-subtle">
                {probe.stun_server}
              </dd>
            </>
          ) : null}
        </dl>
      ) : (
        <p className="text-xs text-kumo-subtle">
          {probe?.nat_type === "udp_blocked"
            ? probe.error || "Outbound UDP STUN probes timed out."
            : `No ${family} connectivity detected on this node.`}
        </p>
      )}
    </div>
  );
}

/**
 * Detailed RFC 5780 STUN NAT & UDP connectivity diagnostics card shown in the
 * Network & Config tab of Node Detail.
 */
export function NodeNATCard({ nat }: { nat?: NodeNATProfile }) {
  return (
    <LayerCard>
      <LayerCard.Secondary className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-kumo-default">NAT &amp; UDP connectivity</h2>
        {nat?.probed_at ? (
          <Tooltip
            side="top"
            content={formatDateTime(nat.probed_at)}
            render={
              <span className="text-xs text-kumo-subtle">
                Probed {formatRelativeDistance(nat.probed_at, { pastUnderMinute: "just now" })}
              </span>
            }
          />
        ) : null}
      </LayerCard.Secondary>
      <LayerCard.Primary className="p-4">
        {nat ? (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <NATFamilyPanel family="IPv4" probe={nat.ipv4} />
            <NATFamilyPanel family="IPv6" probe={nat.ipv6} />
          </div>
        ) : (
          <p className="text-xs text-kumo-subtle">
            No STUN NAT probe reported yet. Agents run an RFC 5780 UDP probe on startup and hourly.
          </p>
        )}
      </LayerCard.Primary>
    </LayerCard>
  );
}
