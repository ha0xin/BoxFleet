import { describe, expect, it } from "vitest";

import type { TrafficPoint } from "@/types";
import { summarizeTrafficActivity } from "./activity-heatmap";

function dayPoint(isoDate: string, downlink: number, uplink = 0): TrafficPoint {
  return {
    bucket_start: `${isoDate}T00:00:00Z`,
    downlink_billable_bytes: downlink,
    uplink_billable_bytes: uplink,
    downlink_raw_bytes: downlink,
    uplink_raw_bytes: uplink
  };
}

describe("summarizeTrafficActivity", () => {
  it("computes totals, peak day, active days, and streaks", () => {
    const points: TrafficPoint[] = [
      dayPoint("2026-12-01", 100),
      dayPoint("2026-12-02", 500, 100),
      dayPoint("2026-12-03", 200),
      dayPoint("2026-12-04", 0),
      dayPoint("2026-12-05", 300),
      dayPoint("2026-12-06", 400),
      dayPoint("2026-12-07", 0) // today still quiet -> streak counts up to yesterday
    ];

    const summary = summarizeTrafficActivity(points, "billable");
    expect(summary.totalBytes).toBe(1600);
    expect(summary.downlinkBytes).toBe(1500);
    expect(summary.uplinkBytes).toBe(100);
    expect(summary.activeDays).toBe(5);
    expect(summary.longestStreak).toBe(3);
    expect(summary.currentStreak).toBe(2);
    expect(summary.peakDay?.bytes).toBe(600);
    expect(summary.averageDailyBytes).toBe(320);
  });

  it("handles empty and zero-traffic series cleanly", () => {
    const empty = summarizeTrafficActivity([], "billable");
    expect(empty.totalBytes).toBe(0);
    expect(empty.peakDay).toBeNull();
    expect(empty.longestStreak).toBe(0);
    expect(empty.currentStreak).toBe(0);

    const zeros = summarizeTrafficActivity([dayPoint("2026-12-01", 0), dayPoint("2026-12-02", 0)], "billable");
    expect(zeros.activeDays).toBe(0);
    expect(zeros.peakDay).toBeNull();
  });
});
