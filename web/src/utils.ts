import { formatDistanceToNowStrict } from "date-fns";

const COMPACT_DISTANCE_UNITS: Record<string, string> = {
  xSeconds: "s",
  xMinutes: "m",
  xHours: "h",
  xDays: "d",
  xMonths: "mo",
  xYears: "y"
};

const COMPACT_DISTANCE_LOCALE = {
  formatDistance: (token: string, count: number, options?: { addSuffix?: boolean; comparison?: number }) => {
    const label = `${count}${COMPACT_DISTANCE_UNITS[token] ?? ""}`;
    if (!options?.addSuffix) return label;
    return (options.comparison ?? 0) > 0 ? `in ${label}` : `${label} ago`;
  }
};

export function formatRelativeDistance(
  value: string,
  options: { pastUnderMinute: string; futureUnderMinute?: string; empty?: string }
): string {
  const { pastUnderMinute, futureUnderMinute = pastUnderMinute, empty = "never" } = options;
  if (!value) return empty;
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return value;
  const diffMs = date.getTime() - Date.now();
  if (Math.abs(diffMs) < 60_000) return diffMs >= 0 ? futureUnderMinute : pastUnderMinute;
  const unit = Math.abs(diffMs) >= 86_400_000 ? "day" : undefined;
  return formatDistanceToNowStrict(date, {
    addSuffix: true,
    roundingMethod: "floor",
    unit,
    locale: COMPACT_DISTANCE_LOCALE
  });
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) {
    return "0 B";
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let size = value;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit += 1;
  }
  return `${size >= 10 || unit === 0 ? size.toFixed(0) : size.toFixed(1)} ${units[unit]}`;
}

export function formatBytesPerSecond(value: number): string {
  if (!Number.isFinite(value) || value <= 0) {
    return "0 B/s";
  }
  return `${formatBytes(value)}/s`;
}

export function formatDateTime(value: string, empty = "Never"): string {
  if (!value) return empty;
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return value;
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(date);
}

export function errorMessage(error: unknown, fallback = "Request failed."): string {
  return error instanceof Error ? error.message : fallback;
}

export function formatShare(value: number, total: number, zeroLabel = ""): string {
  if (total <= 0) return zeroLabel;
  const share = (value / total) * 100;
  if (share > 0 && share < 0.1) return "<0.1%";
  return `${share.toFixed(share >= 10 ? 0 : 1)}%`;
}

export async function copyText(value: string): Promise<void> {
  if (!navigator.clipboard) throw new Error("Clipboard access is unavailable.");
  await navigator.clipboard.writeText(value);
}
