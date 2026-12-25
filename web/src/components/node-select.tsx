import { useMemo } from "react";
import { Combobox } from "@cloudflare/kumo";

import { CountryFlag, countryName } from "./country-flag";

export type NodeSelectOption = {
  id?: string;
  name: string;
  public_host?: string;
  country_code?: string;
};

type NodeChoice = {
  value: string;
  name: string;
  publicHost: string;
  countryCode: string;
  searchText: string;
  isAll?: boolean;
};

export function NodeSelect({
  nodes,
  value,
  onChange,
  valueKey = "name",
  allowAll = false,
  allValue = "all",
  allLabel = "All nodes",
  label,
  placeholder = "Select node",
  searchPlaceholder = "Search nodes",
  size = "base",
  triggerClassName
}: {
  nodes: readonly NodeSelectOption[];
  value: string;
  onChange: (value: string) => void;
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
  const items = useMemo<NodeChoice[]>(() => {
    const mapped = nodes.map((n) => {
      const key = valueKey === "id" ? (n.id ?? n.name) : n.name;
      const code = n.country_code ?? "";
      return {
        value: key,
        name: n.name,
        publicHost: n.public_host ?? "",
        countryCode: code,
        searchText: `${n.name} ${n.public_host ?? ""} ${code} ${countryName(code)}`.trim()
      };
    });
    if (!allowAll) return mapped;
    return [
      {
        value: allValue,
        name: allLabel,
        publicHost: "",
        countryCode: "",
        searchText: allLabel,
        isAll: true
      },
      ...mapped
    ];
  }, [nodes, valueKey, allowAll, allValue, allLabel]);

  const selected = useMemo<NodeChoice | null>(() => {
    const match = items.find((item) => item.value === value);
    if (match) return match;
    if (allowAll && value === allValue) return items[0] ?? null;
    if (!value) return null;
    return {
      value,
      name: value,
      publicHost: "",
      countryCode: "",
      searchText: value
    };
  }, [items, value, allowAll, allValue]);

  return (
    <Combobox<NodeChoice>
      label={label}
      size={size}
      items={items}
      value={selected}
      onValueChange={(next) => {
        const picked = next as NodeChoice | null;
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
        {(item: NodeChoice | null) => {
          if (!item) return <span className="text-kumo-subtle">{placeholder}</span>;
          if (item.isAll) return <span>{item.name}</span>;
          return (
            <span className="inline-flex min-w-0 items-center gap-2">
              <CountryFlag code={item.countryCode} size="xs" showFallback />
              <span className="truncate text-kumo-default">{item.name}</span>
            </span>
          );
        }}
      </Combobox.TriggerValue>
      <Combobox.Content>
        <Combobox.Input placeholder={searchPlaceholder} />
        <Combobox.Empty>No matching nodes</Combobox.Empty>
        <Combobox.List>
          {(item: NodeChoice) => (
            <Combobox.Item key={item.value} value={item}>
              {item.isAll ? (
                <span>{item.name}</span>
              ) : (
                <span className="flex min-w-0 flex-1 items-center gap-2 py-0.5">
                  <CountryFlag code={item.countryCode} size="xs" showFallback />
                  <span className="flex min-w-0 flex-col">
                    <span className="truncate text-sm font-medium leading-tight text-kumo-default">
                      {item.name}
                    </span>
                    {item.publicHost ? (
                      <span className="truncate font-mono text-xs leading-tight text-kumo-subtle">
                        {item.publicHost}
                      </span>
                    ) : null}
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
