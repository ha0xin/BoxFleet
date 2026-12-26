import type { CSSProperties } from "react";
import { format } from "date-fns";
import {
  ArrowDownIcon,
  ArrowsClockwiseIcon,
  ArrowUpIcon,
  CalendarBlankIcon,
  PencilSimpleIcon,
  TrendUpIcon,
  WarningCircleIcon
} from "@phosphor-icons/react";
import { Badge, Button, Tooltip } from "@cloudflare/kumo";
import { Meter as BaseMeter } from "@cloudflare/kumo/primitives/meter";

import type {
  NodeTrafficBillingMode,
  NodeTrafficCycle,
  NodeTrafficProviderStatus,
  NodeTrafficSource
} from "@/types";
import { formatBytes, formatRelativeDistance } from "@/utils";

export const GIB = 1024 ** 3;
export const TIB = 1024 ** 4;

export type QuotaUnit = "GB" | "TB";

export const BILLING_MODE_LABELS: Record<NodeTrafficBillingMode, string> = {
  bidirectional: "Bidirectional (RX + TX)",
  outbound: "Outbound (TX)",
  inbound: "Inbound (RX)",
  max: "Max (RX or TX)"
};

export const BILLING_MODE_SHORT: Record<NodeTrafficBillingMode, string> = {
  bidirectional: "Bidirectional",
  outbound: "Outbound",
  inbound: "Inbound",
  max: "Max"
};

export const TRAFFIC_SOURCE_LABELS: Record<NodeTrafficSource, string> = {
  auto: "Auto (NIC + sing-box)",
  nic: "Host NIC",
  sing_box: "sing-box"
};

export function providerDisplayName(provider?: string): string {
  switch (provider) {
    case "kiwivm":
      return "KiwiVM";
    default:
      return provider ? provider.toUpperCase() : "Provider API";
  }
}

export function effectiveSourceLabel(
  source: NodeTrafficCycle["effective_source"],
  provider?: NodeTrafficProviderStatus
): string {
  switch (source) {
    case "nic":
      return "Host NIC";
    case "sing_box":
      return "sing-box";
    case "hybrid":
      return "NIC + sing-box";
    case "provider":
      return providerDisplayName(provider?.provider);
    default:
      return "No data";
  }
}

export function bytesToQuotaInput(bytes?: number): { amount: string; unit: QuotaUnit } {
  if (!bytes || !Number.isFinite(bytes) || bytes <= 0) {
    return { amount: "", unit: "GB" };
  }
  if (bytes >= TIB) {
    const tb = bytes / TIB;
    const formatted = Number.isInteger(tb) ? String(tb) : tb.toFixed(2).replace(/\.?0+$/, "");
    return { amount: formatted, unit: "TB" };
  }
  const gb = bytes / GIB;
  const formatted = Number.isInteger(gb) ? String(gb) : gb.toFixed(2).replace(/\.?0+$/, "");
  return { amount: formatted, unit: "GB" };
}

export function quotaInputToBytes(amountRaw: string, unit: QuotaUnit): number | null {
  const trimmed = amountRaw.trim();
  if (trimmed === "") return 0;
  const parsed = Number(trimmed);
  if (!Number.isFinite(parsed) || parsed < 0) return null;
  if (parsed === 0) return 0;
  return Math.round(parsed * (unit === "TB" ? TIB : GIB));
}

function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

export function formatLocalOffset(date: Date): string {
  const offsetMin = -date.getTimezoneOffset();
  if (offsetMin === 0) return "Z";
  const sign = offsetMin > 0 ? "+" : "-";
  const abs = Math.abs(offsetMin);
  return `${sign}${pad2(Math.floor(abs / 60))}:${pad2(abs % 60)}`;
}

export function rfc3339ToLocalInput(rfc3339?: string): string {
  if (!rfc3339) return "";
  const date = new Date(rfc3339);
  if (!Number.isFinite(date.getTime())) return "";
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}T${pad2(date.getHours())}:${pad2(date.getMinutes())}:${pad2(date.getSeconds())}`;
}

export function localInputToRfc3339(localValue: string): string | null {
  const trimmed = localValue.trim();
  if (trimmed === "") return "";
  const match = trimmed.match(/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2}))?$/);
  if (!match) return null;
  const [, y, mo, d, h, mi, s = "00"] = match;
  const date = new Date(Number(y), Number(mo) - 1, Number(d), Number(h), Number(mi), Number(s));
  if (!Number.isFinite(date.getTime())) return null;
  return `${y}-${mo}-${d}T${h}:${mi}:${s}${formatLocalOffset(date)}`;
}

export function formatExactDateTime(iso?: string): string {
  if (!iso) return "n/a";
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return iso;
  return format(date, "yyyy-MM-dd HH:mm:ss");
}

function formatShortDate(iso?: string): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  return format(date, "MMM d");
}

export function formatPercent(percent: number): string {
  if (!Number.isFinite(percent) || percent <= 0) return "0%";
  if (percent < 1) return "<1%";
  return `${Math.round(percent)}%`;
}

function quotaTone(percent: number): "danger" | "warning" | "normal" {
  if (percent >= 90) return "danger";
  if (percent >= 75) return "warning";
  return "normal";
}

function meterIndicatorClass(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "bg-kumo-danger";
    case "warning":
      return "bg-kumo-warning";
    default:
      return "bg-kumo-brand";
  }
}

function ringFillToken(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "var(--color-kumo-danger)";
    case "warning":
      return "var(--color-kumo-warning)";
    default:
      return "var(--color-kumo-brand)";
  }
}

function valueTextClass(tone: "danger" | "warning" | "normal"): string {
  switch (tone) {
    case "danger":
      return "text-kumo-danger";
    case "warning":
      return "text-kumo-warning";
    default:
      return "text-kumo-default";
  }
}

function QuotaTooltipContent({
  cycle,
  provider
}: {
  cycle: NodeTrafficCycle;
  provider?: NodeTrafficProviderStatus;
}) {
  const hasQuota = cycle.quota_bytes > 0;
  const remaining = hasQuota ? cycle.quota_bytes - cycle.used_bytes : 0;
  const overage = remaining < 0 ? Math.abs(remaining) : 0;
  const willExceed = hasQuota && cycle.projected_bytes > cycle.quota_bytes;
  const resetCountdown = formatRelativeDistance(cycle.cycle_end, {
    pastUnderMinute: "now",
    futureUnderMinute: "in <1m"
  });

  return (
    <div className="flex min-w-[230px] flex-col gap-1.5 py-0.5 text-xs">
      <div className="flex items-center justify-between gap-4 font-medium">
        <span>{hasQuota ? "Cycle traffic" : "Monthly traffic"}</span>
        <span className="tabular-nums">
          {hasQuota
            ? `${formatBytes(cycle.used_bytes)} / ${formatBytes(cycle.quota_bytes)} (${formatPercent(cycle.percent)})`
            : formatBytes(cycle.used_bytes)}
        </span>
      </div>

      {hasQuota ? (
        <div className="flex items-center justify-between gap-4 opacity-85">
          <span>{overage > 0 ? "Over quota" : "Remaining"}</span>
          <span className="tabular-nums">{formatBytes(overage > 0 ? overage : remaining)}</span>
        </div>
      ) : null}

      <div className="flex items-center justify-between gap-4 opacity-85">
        <span>Resets</span>
        <span className="font-mono tabular-nums">
          {formatExactDateTime(cycle.cycle_end)} ({resetCountdown})
        </span>
      </div>

      <div className="flex items-center justify-between gap-4 opacity-85">
        <span>Cycle elapsed</span>
        <span className="tabular-nums">{Math.round(cycle.elapsed_fraction * 100)}%</span>
      </div>

      {cycle.projected_bytes > 0 ? (
        <div className="flex items-center justify-between gap-4 opacity-85">
          <span>Projected</span>
          <span className="tabular-nums">
            ~{formatBytes(cycle.projected_bytes)}
            {willExceed ? " (over)" : ""}
          </span>
        </div>
      ) : null}

      <div className="border-t border-current/15 pt-1 opacity-75">
        <div className="flex items-center justify-between gap-4">
          <span>RX / TX</span>
          <span className="tabular-nums">
            {formatBytes(cycle.rx_bytes)} ↓ · {formatBytes(cycle.tx_bytes)} ↑
          </span>
        </div>
        {cycle.calibration_offset_bytes ? (
          <div className="flex items-center justify-between gap-4">
            <span>Calibration</span>
            <span className="tabular-nums">
              {cycle.calibration_offset_bytes > 0 ? "+" : "-"}
              {formatBytes(Math.abs(cycle.calibration_offset_bytes))}
            </span>
          </div>
        ) : null}
        <div className="flex items-center justify-between gap-4">
          <span>{BILLING_MODE_SHORT[cycle.billing_mode]}</span>
          <span>{effectiveSourceLabel(cycle.effective_source, provider)}</span>
        </div>
        {provider?.last_synced_at ? (
          <div className="flex items-center justify-between gap-4">
            <span>Synced</span>
            <span>
              {formatRelativeDistance(provider.last_synced_at, { pastUnderMinute: "just now" })}
            </span>
          </div>
        ) : null}
        {provider?.last_error ? (
          <div className="text-kumo-warning">{provider.last_error}</div>
        ) : null}
      </div>
    </div>
  );
}

/**
 * Compact single-row traffic indicator for the Nodes table.
 * Quota-configured nodes display used/quota + percent + a slim meter bar with
 * projected pace & cycle-elapsed tick; unlimited nodes show current-cycle bytes
 * paired with a relative volume bar so traffic stands out visually on every row.
 */
export function NodeTrafficCell({
  cycle,
  provider,
  maxCycleBytes = 0
}: {
  cycle?: NodeTrafficCycle;
  provider?: NodeTrafficProviderStatus;
  maxCycleBytes?: number;
}) {
  if (!cycle) {
    return <span className="text-sm text-kumo-subtle">—</span>;
  }

  if (cycle.quota_bytes <= 0) {
    const relPct =
      maxCycleBytes > 0 && cycle.used_bytes > 0
        ? Math.max(4, Math.min(100, (cycle.used_bytes / maxCycleBytes) * 100))
        : 0;
    return (
      <Tooltip
        side="top"
        content={<QuotaTooltipContent cycle={cycle} provider={provider} />}
        render={
          <div
            tabIndex={0}
            className="flex min-w-0 flex-col gap-1 rounded py-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand"
          >
            <div className="flex items-center justify-between gap-1.5 text-xs leading-none tabular-nums">
              <span className={cycle.used_bytes > 0 ? "font-medium text-kumo-default" : "text-kumo-subtle"}>
                {formatBytes(cycle.used_bytes)}
              </span>
              <span className="text-[11px] text-kumo-subtle">
                {formatShortDate(cycle.cycle_end)}
              </span>
            </div>
            <div className="h-1 w-full overflow-hidden rounded-full bg-kumo-tint" aria-hidden="true">
              {relPct > 0 ? (
                <div
                  className="h-full rounded-full bg-kumo-brand/45 transition-[width] duration-300"
                  style={{ width: `${relPct}%` }}
                />
              ) : null}
            </div>
          </div>
        }
      />
    );
  }

  const tone = quotaTone(cycle.percent);
  const clamped = Math.min(Math.max(cycle.percent, 0), 100);
  const projectedPct = Math.min(
    Math.max((cycle.projected_bytes / cycle.quota_bytes) * 100, clamped),
    100
  );
  const elapsedPct = Math.min(Math.max(cycle.elapsed_fraction * 100, 0), 100);
  const label = `${formatBytes(cycle.used_bytes)} of ${formatBytes(cycle.quota_bytes)} (${formatPercent(cycle.percent)})`;

  return (
    <Tooltip
      side="top"
      content={<QuotaTooltipContent cycle={cycle} provider={provider} />}
      render={
        <div
          tabIndex={0}
          className="flex min-w-0 flex-col gap-1 rounded py-0.5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand"
        >
          <div className="flex items-center justify-between gap-2 text-xs leading-none tabular-nums">
            <span className="min-w-0 truncate">
              <span className={`font-medium ${valueTextClass(tone)}`}>{formatBytes(cycle.used_bytes)}</span>
              <span className="text-kumo-subtle"> / {formatBytes(cycle.quota_bytes)}</span>
            </span>
            <span className="inline-flex shrink-0 items-center gap-2">
              <span className={`inline-flex items-center gap-0.5 ${tone === "normal" ? "text-kumo-subtle" : valueTextClass(tone)}`}>
                {tone !== "normal" ? <WarningCircleIcon className="size-3" weight="fill" aria-hidden="true" /> : null}
                {formatPercent(cycle.percent)}
              </span>
              <span className="w-[2.625rem] text-right text-[11px] text-kumo-subtle">
                {formatShortDate(cycle.cycle_end)}
              </span>
            </span>
          </div>
          <BaseMeter.Root value={clamped} min={0} max={100} aria-label={label}>
            <div className="relative">
              <BaseMeter.Track className="relative h-1.5 w-full overflow-hidden rounded-full bg-kumo-tint">
                {projectedPct > clamped ? (
                  <div
                    aria-hidden="true"
                    className={`absolute inset-y-0 left-0 rounded-full opacity-25 ${meterIndicatorClass(tone)}`}
                    style={{ width: `${projectedPct}%` }}
                  />
                ) : null}
                <BaseMeter.Indicator className={`relative h-full rounded-full transition-[width] duration-300 ${meterIndicatorClass(tone)}`} />
              </BaseMeter.Track>
              {elapsedPct > 2 && elapsedPct < 98 ? (
                <span
                  aria-hidden="true"
                  style={{ left: `${elapsedPct}%` }}
                  className="pointer-events-none absolute -top-0.5 h-2.5 w-0.5 -translate-x-1/2 rounded-full bg-kumo-default/75 ring-1 ring-kumo-base"
                />
              ) : null}
            </div>
          </BaseMeter.Root>
        </div>
      }
    />
  );
}

/**
 * Graphic-first monthly traffic quota & cycle card for the Node Detail page.
 * Renders a circular semantic <progress> ring, layered usage/projected bar with
 * cycle-elapsed reference pin, cycle timeline, and RX/TX proportional split bar
 * for both quota-configured and unlimited nodes.
 */
export function NodeTrafficQuotaCard({
  cycle,
  provider,
  onEdit,
  onSync,
  syncing = false
}: {
  cycle: NodeTrafficCycle;
  provider?: NodeTrafficProviderStatus;
  onEdit: () => void;
  onSync?: () => void;
  syncing?: boolean;
}) {
  const hasQuota = cycle.quota_bytes > 0;
  const tone = hasQuota ? quotaTone(cycle.percent) : "normal";
  const usedPct = hasQuota ? Math.min(Math.max(cycle.percent, 0), 100) : 0;
  const projectedPct =
    hasQuota && cycle.projected_bytes > 0
      ? Math.min(Math.max((cycle.projected_bytes / cycle.quota_bytes) * 100, usedPct), 100)
      : usedPct;
  const elapsedPct = Math.min(Math.max(cycle.elapsed_fraction * 100, 0), 100);
  const willExceed = hasQuota && cycle.projected_bytes > cycle.quota_bytes;

  const rxTxTotal = cycle.rx_bytes + cycle.tx_bytes;
  const rxPct = rxTxTotal > 0 ? (cycle.rx_bytes / rxTxTotal) * 100 : 50;
  const txPct = rxTxTotal > 0 ? 100 - rxPct : 50;

  const resetCountdown = formatRelativeDistance(cycle.cycle_end, {
    pastUnderMinute: "now",
    futureUnderMinute: "<1m"
  });
  const shortCountdown = resetCountdown.replace(/^in\s+/, "");

  const ringValue = hasQuota ? usedPct : elapsedPct;
  const ringProjected = hasQuota ? projectedPct : elapsedPct;
  const ringStyle = {
    "--bf-ring-value": ringValue,
    "--bf-ring-projected": ringProjected,
    "--ring-fill": hasQuota ? ringFillToken(tone) : "var(--color-kumo-brand)"
  } as CSSProperties;

  const elapsedAngleDeg = (elapsedPct / 100) * 360;

  return (
    <div className="flex flex-col gap-4 rounded-xl border border-kumo-hairline bg-kumo-base px-4 py-3.5 sm:flex-row sm:items-center">
      {/* Left: Semantic circular gauge ring */}
      <div className="relative grid shrink-0 place-items-center self-start sm:self-center">
        <progress
          className="bf-progress-ring"
          value={ringValue}
          max={100}
          aria-label={hasQuota ? "Monthly traffic quota usage" : "Billing cycle elapsed"}
          aria-valuetext={
            hasQuota
              ? `${formatPercent(cycle.percent)} used, ${formatBytes(cycle.used_bytes)} of ${formatBytes(cycle.quota_bytes)}`
              : `${Math.round(elapsedPct)}% of cycle elapsed, resets ${formatExactDateTime(cycle.cycle_end)}`
          }
          style={ringStyle}
        />
        {hasQuota && elapsedPct > 1 && elapsedPct < 99 ? (
          <Tooltip
            side="top"
            content={`Cycle elapsed: ${Math.round(elapsedPct)}%`}
            render={
              <span
                aria-hidden="true"
                className="pointer-events-none absolute inset-0"
                style={{ transform: `rotate(${elapsedAngleDeg}deg)` }}
              >
                <span className="mx-auto block h-2.5 w-0.5 -translate-y-0.5 rounded-full bg-kumo-default/75" />
              </span>
            }
          />
        ) : null}
        <div className="pointer-events-none absolute flex flex-col items-center justify-center leading-none" aria-hidden="true">
          {hasQuota ? (
            <span className={`text-base font-semibold tabular-nums ${valueTextClass(tone)}`}>
              {formatPercent(cycle.percent)}
            </span>
          ) : (
            <>
              <span className="text-sm font-semibold tabular-nums text-kumo-default">{shortCountdown}</span>
              <span className="mt-0.5 text-[10px] text-kumo-subtle">left</span>
            </>
          )}
        </div>
      </div>

      {/* Right: Graphic bars + compact telemetry strip */}
      <div className="flex min-w-0 flex-1 flex-col gap-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-baseline gap-1.5 tabular-nums">
            <span className={`text-lg font-semibold leading-none ${valueTextClass(tone)}`}>
              {formatBytes(cycle.used_bytes)}
            </span>
            <span className="text-sm text-kumo-subtle">
              / {hasQuota ? formatBytes(cycle.quota_bytes) : "∞"}
            </span>
            {willExceed ? (
              <Tooltip
                side="top"
                content={`Projected ~${formatBytes(cycle.projected_bytes)} by ${formatExactDateTime(cycle.cycle_end)}`}
                render={
                  <span className="ml-1 inline-flex items-center gap-1 rounded-full bg-kumo-warning/15 px-2 py-0.5 text-[11px] font-medium text-kumo-warning">
                    <TrendUpIcon className="size-3" weight="bold" aria-hidden="true" />
                    ~{formatBytes(cycle.projected_bytes)}
                  </span>
                }
              />
            ) : hasQuota && cycle.projected_bytes > 0 ? (
              <Tooltip
                side="top"
                content={`Projected end-of-cycle usage at current pace`}
                render={
                  <span className="ml-1 inline-flex items-center gap-1 text-xs text-kumo-subtle">
                    <TrendUpIcon className="size-3" aria-hidden="true" />
                    ~{formatBytes(cycle.projected_bytes)}
                  </span>
                }
              />
            ) : null}
          </div>

          <div className="flex items-center gap-1.5">
            <Badge variant="outline">{BILLING_MODE_SHORT[cycle.billing_mode]}</Badge>
            {provider ? (
              <Tooltip
                side="top"
                content={
                  <div className="flex min-w-[210px] flex-col gap-1 py-0.5 text-xs">
                    <div className="font-medium">
                      {providerDisplayName(provider.provider)}
                      {provider.veid ? ` · VEID ${provider.veid}` : ""}
                    </div>
                    {provider.node_datacenter ? (
                      <div className="opacity-85">{provider.node_datacenter}</div>
                    ) : null}
                    {provider.plan ? (
                      <div className="opacity-75">Plan: {provider.plan}</div>
                    ) : null}
                    {provider.data_multiplier && provider.data_multiplier !== 1 ? (
                      <div className="opacity-85">Multiplier: ×{provider.data_multiplier}</div>
                    ) : null}
                    {provider.last_synced_at ? (
                      <div className="opacity-75">
                        Synced {formatRelativeDistance(provider.last_synced_at, { pastUnderMinute: "just now" })} (
                        {formatExactDateTime(provider.last_synced_at)})
                      </div>
                    ) : null}
                    {provider.last_error ? (
                      <div className="text-kumo-warning">Last error: {provider.last_error}</div>
                    ) : null}
                  </div>
                }
                render={
                  <span>
                    <Badge variant={provider.last_error ? "warning" : "info"}>
                      {effectiveSourceLabel(cycle.effective_source, provider)}
                    </Badge>
                  </span>
                }
              />
            ) : (
              <Badge variant="outline">{effectiveSourceLabel(cycle.effective_source)}</Badge>
            )}
            {cycle.calibration_offset_bytes ? (
              <Badge variant="outline">Calibrated</Badge>
            ) : null}
            {provider && onSync ? (
              <Button
                size="xs"
                variant="ghost"
                icon={ArrowsClockwiseIcon}
                loading={syncing}
                onClick={onSync}
              >
                Sync
              </Button>
            ) : null}
            <Button size="xs" variant="ghost" icon={PencilSimpleIcon} onClick={onEdit}>
              {hasQuota ? "Edit" : "Set quota"}
            </Button>
          </div>
        </div>

        {/* Main visual bar: quota + projected + elapsed pin (or RX/TX split when unlimited) */}
        {hasQuota ? (
          <BaseMeter.Root
            value={usedPct}
            min={0}
            max={100}
            aria-label={`${formatPercent(cycle.percent)} of monthly quota used`}
          >
            <div className="relative">
              <BaseMeter.Track className="relative h-2.5 w-full overflow-hidden rounded-full bg-kumo-tint">
                {projectedPct > usedPct ? (
                  <div
                    aria-hidden="true"
                    className={`absolute inset-y-0 left-0 rounded-full opacity-25 ${meterIndicatorClass(tone)}`}
                    style={{ width: `${projectedPct}%` }}
                  />
                ) : null}
                <BaseMeter.Indicator className={`relative h-full rounded-full transition-[width] duration-300 ${meterIndicatorClass(tone)}`} />
              </BaseMeter.Track>
              {elapsedPct > 1 && elapsedPct < 99 ? (
                <Tooltip
                  side="top"
                  content={`Cycle elapsed: ${Math.round(elapsedPct)}%`}
                  render={
                    <span
                      aria-hidden="true"
                      style={{ left: `${elapsedPct}%` }}
                      className="pointer-events-auto absolute -top-0.5 h-3.5 w-0.5 -translate-x-1/2 rounded-full bg-kumo-default/70"
                    />
                  }
                />
              ) : null}
            </div>
          </BaseMeter.Root>
        ) : (
          <Tooltip
            side="top"
            content={`RX ${formatBytes(cycle.rx_bytes)} (${Math.round(rxPct)}%) · TX ${formatBytes(cycle.tx_bytes)} (${Math.round(txPct)}%)`}
            render={
              <div
                className="flex h-2 w-full overflow-hidden rounded-full bg-kumo-tint"
                role="img"
                aria-label={`Inbound ${formatBytes(cycle.rx_bytes)}, outbound ${formatBytes(cycle.tx_bytes)}`}
              >
                {rxTxTotal > 0 ? (
                  <>
                    <div className="h-full bg-kumo-brand transition-[width] duration-300" style={{ width: `${rxPct}%` }} />
                    <div className="h-full bg-kumo-info/60 transition-[width] duration-300" style={{ width: `${txPct}%` }} />
                  </>
                ) : null}
              </div>
            }
          />
        )}

        {/* Bottom compact visual indicators: cycle timeline + RX/TX balance */}
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1.5 text-xs text-kumo-subtle tabular-nums">
          <Tooltip
            side="top"
            content={`${formatExactDateTime(cycle.cycle_start)} → ${formatExactDateTime(cycle.cycle_end)}`}
            render={
              <div className="inline-flex items-center gap-2">
                <CalendarBlankIcon className="size-3.5 shrink-0" aria-hidden="true" />
                <span>{formatShortDate(cycle.cycle_start)}</span>
                <span className="relative inline-flex h-1 w-16 overflow-hidden rounded-full bg-kumo-tint" aria-hidden="true">
                  <span className="h-full rounded-full bg-kumo-default/45" style={{ width: `${elapsedPct}%` }} />
                </span>
                <span className="font-medium text-kumo-default">{formatShortDate(cycle.cycle_end)}</span>
                <span>({resetCountdown})</span>
              </div>
            }
          />

          <div className="inline-flex items-center gap-3">
            <span className="inline-flex items-center gap-1">
              <ArrowDownIcon className="size-3 text-kumo-link" weight="bold" aria-hidden="true" />
              <span>{formatBytes(cycle.rx_bytes)}</span>
            </span>
            <span className="inline-flex items-center gap-1">
              <ArrowUpIcon className="size-3 text-kumo-info" weight="bold" aria-hidden="true" />
              <span>{formatBytes(cycle.tx_bytes)}</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  );
}
