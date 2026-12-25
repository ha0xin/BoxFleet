import { useMemo } from "react";
import { Combobox } from "@cloudflare/kumo";

export type UserSelectOption = {
  id?: string;
  name: string;
  display_name?: string;
};

type UserChoice = {
  value: string;
  name: string;
  displayName: string;
  searchText: string;
  isAll?: boolean;
};

const AVATAR_TONES = [
  "bg-kumo-info/15 text-kumo-info ring-kumo-info/25",
  "bg-kumo-brand/15 text-kumo-brand ring-kumo-brand/25",
  "bg-kumo-success/15 text-kumo-success ring-kumo-success/25",
  "bg-kumo-warning/15 text-kumo-warning ring-kumo-warning/25",
  "bg-kumo-tint text-kumo-default ring-kumo-line"
] as const;

export function userInitials(name: string, displayName?: string): string {
  const source = (displayName?.trim() || name.trim()).replace(/^@+/, "");
  if (!source) return "?";
  const parts = source.split(/[\s._-]+/).filter(Boolean);
  if (parts.length >= 2) {
    return `${Array.from(parts[0])[0] ?? ""}${Array.from(parts[1])[0] ?? ""}`.toUpperCase();
  }
  const chars = Array.from(source);
  return chars.slice(0, 2).join("").toUpperCase();
}

function avatarToneFor(seed: string): string {
  let hash = 0;
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return AVATAR_TONES[hash % AVATAR_TONES.length];
}

export function UserAvatar({
  name,
  displayName,
  size = "sm",
  className = ""
}: {
  name: string;
  displayName?: string;
  size?: "xs" | "sm" | "md" | "lg";
  className?: string;
}) {
  const sizeClass =
    size === "xs"
      ? "size-5 text-[10px]"
      : size === "sm"
        ? "size-6 text-[11px]"
        : size === "md"
          ? "size-8 text-xs"
          : "size-10 text-sm";

  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 items-center justify-center rounded-full font-semibold ring-1 ${avatarToneFor(name)} ${sizeClass} ${className}`}
    >
      {userInitials(name, displayName)}
    </span>
  );
}

/**
 * Reusable searchable user picker built on Kumo's `Combobox`.
 *
 * Displays both `display_name` and `name` (`@name`) in each option and matches
 * search input against both fields. Supports either direct user selection
 * (`allowAll = false`) or filter-style selection with an "All users" entry
 * (`allowAll = true`, `allValue = "all"`).
 */
export function UserSelect({
  users,
  value,
  onChange,
  valueKey = "name",
  allowAll = false,
  allValue = "all",
  allLabel = "All users",
  label,
  placeholder = "Select user",
  searchPlaceholder = "Search by name or display name",
  size = "base",
  triggerClassName
}: {
  users: readonly UserSelectOption[];
  value: string;
  onChange: (value: string) => void;
  /** Which field `value` and `onChange` carry: `"name"` (default) or `"id"`. */
  valueKey?: "name" | "id";
  allowAll?: boolean;
  allValue?: string;
  allLabel?: string;
  label?: string;
  placeholder?: string;
  searchPlaceholder?: string;
  size?: "xs" | "sm" | "base" | "lg";
  triggerClassName?: string;
}) {
  const items = useMemo<UserChoice[]>(() => {
    const mapped = users.map((u) => {
      const displayName = u.display_name?.trim() || "";
      const key = valueKey === "id" ? (u.id ?? u.name) : u.name;
      return {
        value: key,
        name: u.name,
        displayName,
        searchText: displayName ? `${displayName} ${u.name} @${u.name}` : `${u.name} @${u.name}`
      };
    });
    if (!allowAll) return mapped;
    return [
      {
        value: allValue,
        name: allLabel,
        displayName: allLabel,
        searchText: allLabel,
        isAll: true
      },
      ...mapped
    ];
  }, [users, valueKey, allowAll, allValue, allLabel]);

  const selected = useMemo<UserChoice | null>(() => {
    const match = items.find((item) => item.value === value);
    if (match) return match;
    if (allowAll && value === allValue) return items[0] ?? null;
    if (!value) return null;
    return {
      value,
      name: value,
      displayName: "",
      searchText: value
    };
  }, [items, value, allowAll, allValue]);

  return (
    <Combobox<UserChoice>
      label={label}
      size={size}
      items={items}
      value={selected}
      onValueChange={(next) => {
        const picked = next as UserChoice | null;
        if (!picked) {
          onChange(allowAll ? allValue : "");
          return;
        }
        onChange(picked.value);
      }}
      itemToStringLabel={(item) => item.searchText}
      isItemEqualToValue={(a, b) => a.value === b.value}
    >
      <Combobox.TriggerValue placeholder={placeholder} className={triggerClassName}>
        {(item: UserChoice | null) => {
          if (!item) return <span className="text-kumo-subtle">{placeholder}</span>;
          if (item.isAll) return <span>{item.displayName}</span>;
          return (
            <span className="inline-flex min-w-0 items-center gap-2">
              <UserAvatar name={item.name} displayName={item.displayName} size="xs" />
              <span className="truncate text-kumo-default">
                {item.displayName || item.name}
              </span>
              {item.displayName && item.displayName !== item.name ? (
                <span className="truncate font-mono text-xs text-kumo-subtle">@{item.name}</span>
              ) : null}
            </span>
          );
        }}
      </Combobox.TriggerValue>
      <Combobox.Content>
        <Combobox.Input placeholder={searchPlaceholder} />
        <Combobox.Empty>No matching users</Combobox.Empty>
        <Combobox.List>
          {(item: UserChoice) => (
            <Combobox.Item key={item.value} value={item}>
              {item.isAll ? (
                <span>{item.displayName}</span>
              ) : (
                <span className="flex min-w-0 flex-1 items-center gap-2 py-0.5">
                  <UserAvatar name={item.name} displayName={item.displayName} size="xs" />
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate text-sm font-medium leading-tight text-kumo-default">
                      {item.displayName || item.name}
                    </span>
                    <span className="truncate font-mono text-xs leading-tight text-kumo-subtle">
                      @{item.name}
                    </span>
                  </span>
                </span>
              )}
            </Combobox.Item>
          )}
        </Combobox.List>
      </Combobox.Content>
    </Combobox>
  );
}
