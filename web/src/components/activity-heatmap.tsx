import { useMemo, useState } from "react";
import { ActivityCalendar } from "react-activity-calendar";
import type { Activity, ThemeInput } from "react-activity-calendar";
import "react-activity-calendar/tooltips.css";
import { Empty, Tabs, TimeseriesChart } from "@cloudflare/kumo";
import { format, startOfWeek } from "date-fns";

import type { TrafficPoint } from "@/types";
import { formatBytes } from "@/utils";
import { seriesColors } from "./chart/chart-palette";
import { echarts } from "./chart/echarts";
import { TimeBarChart } from "./chart/time-bar-chart";
import type { TimeSeries } from "./chart/time-bar-chart";
import { useIsDarkMode } from "./chart/use-color-mode";

export type ActivityMetric = "billable" | "raw";
type ActivityMode = "daily" | "weekly" | "cumulative";

export type DailyActivity = {
  ms: number;
  isoDate: string;
  date: Date;
  downlink: number;
  uplink: number;
  total: number;
};

export type TrafficActivitySummary = {
  totalBytes: number;
  downlinkBytes: number;
  uplinkBytes: number;
  peakDay: { date: Date; bytes: number } | null;
  activeDays: number;
  totalDays: number;
  longestStreak: number;
  currentStreak: number;
  averageDailyBytes: number;
};

const GITHUB_HEATMAP_THEME: ThemeInput = {
  light: ["#ebedf0", "#9be9a8", "#40c463", "#30a14e", "#216e39"],
  dark: ["#161b22", "#0e4429", "#006d32", "#26a641", "#39d353"]
};

function pointVolume(point: TrafficPoint, metric: ActivityMetric): { downlink: number; uplink: number; total: number } {
  const downlink = metric === "raw" ? point.downlink_raw_bytes : point.downlink_billable_bytes;
  const uplink = metric === "raw" ? point.uplink_raw_bytes : point.uplink_billable_bytes;
  return { downlink, uplink, total: downlink + uplink };
}

export function normalizeDailyPoints(points: readonly TrafficPoint[], metric: ActivityMetric): DailyActivity[] {
  return points
    .map((point) => {
      const ms = Date.parse(point.bucket_start);
      const date = new Date(ms);
      const { downlink, uplink, total } = pointVolume(point, metric);
      return {
        ms,
        isoDate: Number.isFinite(ms) ? format(date, "yyyy-MM-dd") : "",
        date,
        downlink,
        uplink,
        total
      };
    })
    .filter((entry) => Number.isFinite(entry.ms))
    .sort((a, b) => a.ms - b.ms);
}

export function summarizeTrafficActivity(
  points: readonly TrafficPoint[],
  metric: ActivityMetric = "billable"
): TrafficActivitySummary {
  const days = normalizeDailyPoints(points, metric);
  let totalBytes = 0;
  let downlinkBytes = 0;
  let uplinkBytes = 0;
  let peakDay: { date: Date; bytes: number } | null = null;
  let activeDays = 0;
  let longestStreak = 0;
  let running = 0;

  for (const day of days) {
    totalBytes += day.total;
    downlinkBytes += day.downlink;
    uplinkBytes += day.uplink;
    if (day.total > 0) {
      activeDays += 1;
      running += 1;
      if (running > longestStreak) longestStreak = running;
      if (!peakDay || day.total > peakDay.bytes) {
        peakDay = { date: day.date, bytes: day.total };
      }
    } else {
      running = 0;
    }
  }

  let currentStreak = 0;
  let idx = days.length - 1;
  if (idx >= 0 && days[idx].total === 0) {
    idx -= 1;
  }
  while (idx >= 0 && days[idx].total > 0) {
    currentStreak += 1;
    idx -= 1;
  }

  return {
    totalBytes,
    downlinkBytes,
    uplinkBytes,
    peakDay,
    activeDays,
    totalDays: days.length,
    longestStreak,
    currentStreak,
    averageDailyBytes: activeDays > 0 ? Math.round(totalBytes / activeDays) : 0
  };
}

function buildCalendarActivities(days: readonly DailyActivity[]): {
  activities: Activity[];
  byDate: Map<string, DailyActivity>;
} {
  const byDate = new Map<string, DailyActivity>();
  const nonZero = days
    .map((d) => d.total)
    .filter((v) => v > 0)
    .sort((a, b) => a - b);

  const percentile = (p: number) => {
    if (nonZero.length === 0) return 1;
    const index = Math.min(nonZero.length - 1, Math.floor(p * (nonZero.length - 1)));
    return Math.max(1, nonZero[index]);
  };
  const q1 = percentile(0.25);
  const q2 = percentile(0.55);
  const q3 = percentile(0.85);

  const levelFor = (bytes: number): 0 | 1 | 2 | 3 | 4 => {
    if (bytes <= 0) return 0;
    if (bytes <= q1) return 1;
    if (bytes <= q2) return 2;
    if (bytes <= q3) return 3;
    return 4;
  };

  const activities: Activity[] = [];
  for (const day of days) {
    if (!day.isoDate) continue;
    // Deduplicate if a DST boundary or timezone edge emits the same yyyy-MM-dd twice.
    const existing = byDate.get(day.isoDate);
    if (existing) {
      const merged: DailyActivity = {
        ...existing,
        downlink: existing.downlink + day.downlink,
        uplink: existing.uplink + day.uplink,
        total: existing.total + day.total
      };
      byDate.set(day.isoDate, merged);
    } else {
      byDate.set(day.isoDate, day);
    }
  }

  for (const day of byDate.values()) {
    activities.push({
      date: day.isoDate,
      count: day.total,
      level: levelFor(day.total)
    });
  }
  activities.sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));

  return { activities, byDate };
}

function buildCumulativePoints(days: readonly DailyActivity[]): [number, number][] {
  const pts: [number, number][] = [];
  let running = 0;
  for (const day of days) {
    running += day.total;
    pts.push([day.ms, running]);
  }
  return pts;
}

export function TrafficActivityPanel({
  points,
  metric = "billable",
  title = "Traffic activity",
  loading = false
}: {
  points: readonly TrafficPoint[];
  metric?: ActivityMetric;
  title?: string;
  loading?: boolean;
}) {
  const [mode, setMode] = useState<ActivityMode>("daily");
  const isDark = useIsDarkMode();
  const colors = useMemo(() => seriesColors(isDark), [isDark]);

  const days = useMemo(() => normalizeDailyPoints(points, metric), [points, metric]);
  const summary = useMemo(() => summarizeTrafficActivity(points, metric), [points, metric]);
  const { activities, byDate } = useMemo(() => buildCalendarActivities(days), [days]);

  const weeklySeries = useMemo<TimeSeries[]>(() => {
    const buckets = new Map<number, { downlink: number; uplink: number }>();
    for (const day of days) {
      const weekMs = startOfWeek(day.date, { weekStartsOn: 1 }).getTime();
      const entry = buckets.get(weekMs) ?? { downlink: 0, uplink: 0 };
      entry.downlink += day.downlink;
      entry.uplink += day.uplink;
      buckets.set(weekMs, entry);
    }
    const keys = Array.from(buckets.keys()).sort((a, b) => a - b);
    return [
      { key: "downlink", label: "Downlink", points: keys.map((k) => [k, buckets.get(k)!.downlink]) },
      { key: "uplink", label: "Uplink", points: keys.map((k) => [k, buckets.get(k)!.uplink]) }
    ];
  }, [days]);

  const cumulativeData = useMemo(
    () => [{ name: "Cumulative", data: buildCumulativePoints(days), color: colors[0] }],
    [days, colors]
  );

  const hasTraffic = useMemo(() => days.some((d) => d.total > 0), [days]);

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-kumo-default">{title}</h2>
        <Tabs
          size="sm"
          aria-label="Activity view"
          tabs={[
            { value: "daily", label: "Daily" },
            { value: "weekly", label: "Weekly" },
            { value: "cumulative", label: "Cumulative" }
          ]}
          value={mode}
          onValueChange={(value) => {
            if (value === "daily" || value === "weekly" || value === "cumulative") {
              setMode(value);
            }
          }}
        />
      </div>

      {mode === "daily" ? (
        <div className="overflow-x-auto rounded-xl border border-kumo-hairline bg-kumo-base px-4 py-4">
          {!loading && activities.length === 0 ? (
            <div className="flex min-h-32 items-center justify-center">
              <Empty size="sm" title="No traffic activity in this window" />
            </div>
          ) : (
            <div className="flex justify-center">
              <ActivityCalendar
                data={activities}
                loading={loading}
                theme={GITHUB_HEATMAP_THEME}
                colorScheme={isDark ? "dark" : "light"}
                blockSize={13}
                blockMargin={4}
                blockRadius={3}
                fontSize={12}
                showWeekdayLabels={["mon", "wed", "fri"]}
                labels={{
                  totalCount: `${formatBytes(summary.totalBytes)} across ${summary.activeDays} active days`
                }}
                tooltips={{
                  activity: {
                    withArrow: true,
                    text: (activity) => {
                      const entry = byDate.get(activity.date);
                      if (!entry || entry.total <= 0) {
                        return `${activity.date} · No traffic`;
                      }
                      return `${activity.date} · ${formatBytes(entry.total)} (↓ ${formatBytes(entry.downlink)} · ↑ ${formatBytes(entry.uplink)})`;
                    }
                  }
                }}
              />
            </div>
          )}
        </div>
      ) : mode === "weekly" ? (
        <div className="rounded-xl border border-kumo-hairline bg-kumo-base p-4">
          {hasTraffic ? (
            <TimeBarChart
              series={weeklySeries}
              bucket="day"
              height={210}
              valueFormat={formatBytes}
              ariaDescription="Weekly traffic totals split by downlink and uplink."
            />
          ) : (
            <div className="flex min-h-40 items-center justify-center">
              <Empty size="sm" title="No traffic activity in this window" />
            </div>
          )}
        </div>
      ) : (
        <div className="rounded-xl border border-kumo-hairline bg-kumo-base p-4">
          {hasTraffic ? (
            <TimeseriesChart
              echarts={echarts}
              type="line"
              data={cumulativeData}
              height={210}
              isDarkMode={isDark}
              yAxisTickFormat={formatBytes}
              tooltipValueFormat={formatBytes}
              xAxisTickFormat={(v) => format(v, "MMM d")}
              tooltipFollowCursor="x"
              ariaDescription="Cumulative traffic volume over the selected window."
            />
          ) : (
            <div className="flex min-h-40 items-center justify-center">
              <Empty size="sm" title="No traffic activity in this window" />
            </div>
          )}
        </div>
      )}
    </section>
  );
}
