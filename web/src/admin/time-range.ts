import { isValid, parseISO } from "date-fns";

import type { SeriesBucket } from "@/types";

export const HOUR_MS = 60 * 60 * 1000;

export function parseDateParam(value: string | null): Date | null {
  if (!value) return null;
  const date = parseISO(value);
  return isValid(date) ? date : null;
}

/** Milliseconds covered by a resolved range, or null when the range is unbounded. */
export function seriesSpanMillis(start?: string, end?: string): number | null {
  if (!start || !end) return null;
  const from = Date.parse(start);
  const to = Date.parse(end);
  if (!Number.isFinite(from) || !Number.isFinite(to) || to <= from) return null;
  return to - from;
}

/**
 * Day buckets are cut on the browser's local midnight, so the server needs the
 * offset it must add to UTC to reach local time — the opposite sign of the JS
 * convention. Hour buckets stay UTC-aligned and send 0.
 */
export function dayBucketOffsetMinutes(bucket: SeriesBucket, reference: Date | string = new Date()): number {
  if (bucket !== "day") return 0;
  const date = typeof reference === "string"
    ? (() => {
        const parsed = new Date(reference);
        return Number.isFinite(parsed.getTime()) ? parsed : new Date();
      })()
    : reference;
  const offset = date.getTimezoneOffset();
  return offset === 0 ? 0 : -offset;
}
