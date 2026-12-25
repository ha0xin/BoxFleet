import { useMemo } from "react";
import type { ReactNode } from "react";
import { Empty, SkeletonLine, Tooltip } from "@cloudflare/kumo";

import { formatShare } from "@/utils";

export type RankedBarRow = {
  key: string;
  label: string;
  value: number;
  /** Optional context rendered before the value, e.g. "37 hosts". */
  secondary?: string;
  /** Optional leading icon rendered before the label. */
  icon?: ReactNode;
};

export type RankedBarListProps = {
  rows: RankedBarRow[];
  /** Denominator for the share column; pass the unclipped total, not the sum of `rows`. */
  total: number;
  /** Optional server-computed remainder row appended at the end as a non-clickable "Other" bar. */
  otherRow?: {
    label?: string;
    value: number;
    secondary?: string;
  };
  valueFormat?: (value: number) => string;
  /** When provided, each row becomes a button; the folded "Other" row stays inert. */
  onSelect?: (key: string) => void;
  /** Rows kept before the remainder folds into "Other". */
  maxRows?: number;
  emptyLabel?: string;
  loading?: boolean;
};

/** Reserved key for the folded remainder row; never collides with a service name. */
const OTHER_KEY = "__other__";

const SKELETON_ROWS = 5;

const defaultValueFormat = (value: number) => value.toLocaleString();

/**
 * Ranked breakdown drawn in the DOM rather than on a canvas.
 *
 * Magnitude is encoded by bar length, so a single hue is correct and there is no
 * colour-vision exposure at all; every row is directly labelled with its name,
 * value and share, so nothing is colour-alone. DOM also buys real focus order
 * and a real click target for drill-down, which a canvas would have to fake.
 *
 * Bar length is relative to the largest visible row so the ranking stays legible
 * when one row dominates; the share column is relative to `total`.
 */
export function RankedBarList({
  rows,
  total,
  otherRow,
  valueFormat = defaultValueFormat,
  onSelect,
  maxRows = 10,
  emptyLabel = "No activity in this range",
  loading = false
}: RankedBarListProps) {
  const ranked = useMemo(() => {
    const sorted = rows.toSorted((a, b) => b.value - a.value);
    const hasServerOther = Boolean(otherRow && otherRow.value > 0);
    if (sorted.length <= maxRows) {
      if (!hasServerOther || !otherRow) return sorted;
      return [
        ...sorted,
        {
          key: OTHER_KEY,
          label: otherRow.label ?? "Other",
          value: otherRow.value,
          secondary: otherRow.secondary
        }
      ];
    }
    const rest = sorted.slice(maxRows);
    const restValue = rest.reduce((sum, row) => sum + row.value, 0) + (hasServerOther && otherRow ? otherRow.value : 0);
    return [
      ...sorted.slice(0, maxRows),
      { key: OTHER_KEY, label: otherRow?.label ?? "Other", value: restValue, secondary: `${rest.length} more` }
    ];
  }, [rows, maxRows, otherRow]);

  if (loading) {
    return (
      <div className="flex flex-col gap-1.5 px-2 py-1.5" aria-busy="true">
        {Array.from({ length: SKELETON_ROWS }, (_, index) => (
          <SkeletonLine key={index} blockHeight={20} />
        ))}
      </div>
    );
  }

  if (ranked.length === 0) {
    return (
      <div className="flex min-h-36 items-center justify-center p-4">
        <Empty size="sm" title={emptyLabel} />
      </div>
    );
  }

  const peak = ranked.reduce((max, row) => Math.max(max, row.value), 0);

  return (
    <ul className="flex flex-col">
      {ranked.map((row) => {
        const share = formatShare(row.value, total);
        const width = peak > 0 && row.value > 0 ? Math.max((row.value / peak) * 100, 1) : 0;
        const selectable = Boolean(onSelect) && row.key !== OTHER_KEY;
        const body = (
          <>
            <span
              aria-hidden="true"
              className="bf-ranked-bar-fill absolute inset-y-0.5 left-0 rounded-sm bg-kumo-info/15"
              style={{ width: `${width}%` }}
            />
            <span className="relative flex min-w-0 items-center gap-2 text-kumo-default">
              {row.icon ? <span className="shrink-0">{row.icon}</span> : null}
              <span className="truncate">{row.label}</span>
            </span>
            <span className="relative ml-auto flex shrink-0 items-baseline gap-2 tabular-nums">
              {row.secondary ? <span className="text-xs text-kumo-subtle">{row.secondary}</span> : null}
              <span className="text-kumo-default">{valueFormat(row.value)}</span>
              {share ? <span className="w-11 text-right text-xs text-kumo-subtle">{share}</span> : null}
            </span>
          </>
        );
        const layout = "relative flex w-full items-center gap-3 overflow-hidden rounded-sm px-2 py-1.5 text-left text-sm";
        return (
          <li key={row.key}>
            {selectable ? (
              <Tooltip
                content={<span aria-hidden="true">{row.label}</span>}
                render={
                  <button
                    type="button"
                    onClick={() => onSelect?.(row.key)}
                    className={`${layout} transition-colors hover:bg-kumo-tint focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-kumo-brand`}
                  />
                }
              >
                {body}
              </Tooltip>
            ) : (
              <div className={layout}>{body}</div>
            )}
          </li>
        );
      })}
    </ul>
  );
}
