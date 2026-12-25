import { CheckIcon, XIcon } from "@phosphor-icons/react";
import { Loader } from "@cloudflare/kumo";

export type StepStatus = "done" | "active" | "error" | "pending";

export type StepItem = {
  id: string;
  label: string;
  status: StepStatus;
  meta?: string;
  description?: string;
};

function StepIndicator({ status, index }: { status: StepStatus; index: number }) {
  switch (status) {
    case "done":
      return (
        <span
          aria-hidden="true"
          className="flex size-5 shrink-0 items-center justify-center rounded-full bg-kumo-success-tint text-kumo-success ring-1 ring-kumo-success/40"
        >
          <CheckIcon className="size-3" weight="bold" />
        </span>
      );
    case "active":
      return (
        <span
          aria-hidden="true"
          className="flex size-5 shrink-0 items-center justify-center rounded-full bg-kumo-info-tint text-kumo-info ring-1 ring-kumo-info/40"
        >
          <Loader size="sm" className="size-3" />
        </span>
      );
    case "error":
      return (
        <span
          aria-hidden="true"
          className="flex size-5 shrink-0 items-center justify-center rounded-full bg-kumo-danger-tint text-kumo-danger ring-1 ring-kumo-danger/40"
        >
          <XIcon className="size-3" weight="bold" />
        </span>
      );
    case "pending":
      return (
        <span
          aria-hidden="true"
          className="flex size-5 shrink-0 items-center justify-center rounded-full bg-kumo-base font-mono text-[11px] font-medium text-kumo-inactive ring-1 ring-kumo-line tabular-nums"
        >
          {index + 1}
        </span>
      );
  }
}

/**
 * Vertical step progress indicator built with Kumo semantic tokens.
 */
export function StepList({ items, className = "" }: { items: StepItem[]; className?: string }) {
  const allDone = items.length > 0 && items.every((item) => item.status === "done");

  return (
    <ol className={`flex flex-col ${className}`}>
      {items.map((item, index) => {
        const isLast = index === items.length - 1;
        const railClass = item.status === "done" ? "bg-kumo-success/40" : "bg-kumo-hairline";
        const labelClass =
          item.status === "error"
            ? "font-medium text-kumo-danger"
            : item.status === "active"
              ? "font-medium text-kumo-default"
              : item.status === "done"
                ? allDone
                  ? "text-kumo-default"
                  : "text-kumo-subtle"
                : "text-kumo-inactive";

        return (
          <li key={item.id} className="relative flex gap-3 pb-4 last:pb-0">
            {!isLast ? (
              <span
                aria-hidden="true"
                className={`absolute bottom-0 left-[9.5px] top-6 w-px ${railClass}`}
              />
            ) : null}
            <StepIndicator status={item.status} index={index} />
            <div className="min-w-0 flex-1 pt-0.5">
              <div className="flex items-baseline justify-between gap-3">
                <span className={`truncate text-sm leading-tight ${labelClass}`}>{item.label}</span>
                {item.meta ? (
                  <span className="shrink-0 font-mono text-xs text-kumo-inactive tabular-nums">
                    {item.meta}
                  </span>
                ) : null}
              </div>
              {item.description ? (
                <p className="mt-1 text-xs leading-relaxed text-kumo-subtle">{item.description}</p>
              ) : null}
            </div>
          </li>
        );
      })}
    </ol>
  );
}
