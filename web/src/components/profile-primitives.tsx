import { useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowSquareOutIcon } from "@phosphor-icons/react";
import { Button, Tooltip } from "@cloudflare/kumo";

import type { ServiceUsageRow } from "@/types";
import { formatShare } from "@/utils";
import { ServiceIcon } from "./service-icon";

export type StatStripItem = {
  label: string;
  value: ReactNode;
  sublabel?: string;
};

/**
 * Single rounded multi-metric bar inspired by modern profile headers:
 * compact, hairline-divided, tabular numbers, no heavy card-per-metric grid.
 */
export function StatStrip({ items }: { items: readonly StatStripItem[] }) {
  return (
    <div className="grid grid-cols-2 divide-y divide-kumo-hairline overflow-hidden rounded-xl border border-kumo-hairline bg-kumo-base sm:grid-cols-5 sm:divide-x sm:divide-y-0">
      {items.map((item) => (
        <div key={item.label} className="flex flex-col items-center justify-center px-3 py-3 text-center">
          <div className="text-base font-semibold tracking-tight text-kumo-default tabular-nums">
            {item.value}
          </div>
          <div className="mt-0.5 text-xs text-kumo-subtle">{item.label}</div>
          {item.sublabel ? (
            <div className="mt-0.5 text-[11px] text-kumo-subtle tabular-nums">{item.sublabel}</div>
          ) : null}
        </div>
      ))}
    </div>
  );
}

export type InsightRow = {
  label: string;
  value: ReactNode;
};

/**
 * Minimalist left-label / right-value key-value insight list.
 */
export function InsightList({
  title = "Insights",
  rows
}: {
  title?: string;
  rows: readonly InsightRow[];
}) {
  if (rows.length === 0) return null;
  return (
    <section className="flex flex-col gap-2">
      <h2 className="text-sm font-semibold text-kumo-default">{title}</h2>
      <dl className="divide-y divide-kumo-hairline/70 rounded-xl border border-kumo-hairline bg-kumo-base px-4">
        {rows.map((row) => (
          <div
            key={row.label}
            className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2.5 text-sm"
          >
            <dt className="text-kumo-subtle">{row.label}</dt>
            <dd className="text-right font-medium text-kumo-default tabular-nums">{row.value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

const DEFAULT_VISIBLE_SERVICES = 8;

export function ServiceIconStrip({
  title = "Top services",
  rows,
  other,
  totalConnections,
  allServicesHref,
  onSelect
}: {
  title?: string;
  rows: readonly ServiceUsageRow[];
  other?: ServiceUsageRow;
  totalConnections?: number;
  allServicesHref?: string;
  onSelect?: (service: ServiceUsageRow) => void;
}) {
  const [expanded, setExpanded] = useState(false);

  if (rows.length === 0) return null;

  const canExpand = rows.length > DEFAULT_VISIBLE_SERVICES;
  const visibleRows = expanded ? rows : rows.slice(0, DEFAULT_VISIBLE_SERVICES);
  const hasOther = Boolean(other && other.connections > 0);
  const otherShare =
    hasOther && totalConnections && totalConnections > 0
      ? formatShare(other!.connections, totalConnections)
      : "";

  return (
    <section className="flex flex-col gap-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-kumo-default">{title}</h2>
        <div className="flex items-center gap-3 text-xs text-kumo-subtle">
          <span>By connections (30d)</span>
          {allServicesHref ? (
            <Link
              to={allServicesHref}
              className="inline-flex items-center gap-1 hover:text-kumo-default"
            >
              All services
              <ArrowSquareOutIcon className="size-3.5" />
            </Link>
          ) : null}
        </div>
      </div>
      <div className="flex flex-wrap gap-2.5">
        {visibleRows.map((row) => {
          const content = (
            <div className="flex flex-col gap-0.5 text-xs tabular-nums">
              <span className="font-medium">{row.label}</span>
              <span>{row.connections.toLocaleString()} connections</span>
              <span className="text-kumo-subtle">
                {row.hosts.toLocaleString()} {row.hosts === 1 ? "host" : "hosts"} · {row.category}
              </span>
            </div>
          );
          const tileClass =
            "group flex w-24 flex-col items-center gap-1.5 rounded-xl border border-kumo-hairline bg-kumo-base px-2.5 py-2.5 text-center transition-colors hover:border-kumo-line hover:bg-kumo-tint focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand";
          return (
            <Tooltip
              key={row.key}
              content={content}
              render={
                onSelect ? (
                  <button type="button" onClick={() => onSelect(row)} className={tileClass}>
                    <ServiceIcon serviceKey={row.key} category={row.category} size="md" />
                    <span className="w-full truncate text-xs font-medium text-kumo-default">
                      {row.label}
                    </span>
                    <span className="text-[11px] text-kumo-subtle tabular-nums">
                      {row.connections.toLocaleString()}
                    </span>
                  </button>
                ) : (
                  <div tabIndex={0} className={tileClass}>
                    <ServiceIcon serviceKey={row.key} category={row.category} size="md" />
                    <span className="w-full truncate text-xs font-medium text-kumo-default">
                      {row.label}
                    </span>
                    <span className="text-[11px] text-kumo-subtle tabular-nums">
                      {row.connections.toLocaleString()}
                    </span>
                  </div>
                )
              }
            />
          );
        })}
      </div>
      {canExpand || hasOther ? (
        <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
          <div>
            {canExpand ? (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setExpanded((current) => !current)}
              >
                {expanded ? "Show less" : `Show all (${rows.length})`}
              </Button>
            ) : null}
          </div>
          {hasOther && other ? (
            <span className="text-xs text-kumo-subtle tabular-nums">
              +{other.connections.toLocaleString()} more connections across{" "}
              {other.hosts.toLocaleString()} other {other.hosts === 1 ? "host" : "hosts"}
              {otherShare ? ` (${otherShare})` : ""}
            </span>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
