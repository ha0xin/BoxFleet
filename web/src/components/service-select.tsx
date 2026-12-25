import { useMemo } from "react";
import { Combobox } from "@cloudflare/kumo";

import type { ServiceCatalogItem } from "@/types";
import { ServiceIcon } from "./service-icon";

type ServiceChoice = {
  value: string;
  label: string;
  category: string;
  searchText: string;
  isAll?: boolean;
};

export function ServiceSelect({
  services,
  value,
  onChange,
  allowAll = false,
  allValue = "all",
  allLabel = "All services",
  label = "Service",
  placeholder = "Select service",
  searchPlaceholder = "Search services (e.g. Adult, YouTube)",
  triggerClassName
}: {
  services: readonly ServiceCatalogItem[];
  value: string;
  onChange: (value: string) => void;
  allowAll?: boolean;
  allValue?: string;
  allLabel?: string;
  label?: string;
  placeholder?: string;
  searchPlaceholder?: string;
  triggerClassName?: string;
}) {
  const items = useMemo<ServiceChoice[]>(() => {
    const mapped = services.map((s) => ({
      value: s.key,
      label: s.label || s.key,
      category: s.category,
      searchText: `${s.label} ${s.key} ${s.category}`.trim()
    }));
    if (!allowAll) return mapped;
    return [
      {
        value: allValue,
        label: allLabel,
        category: "",
        searchText: allLabel,
        isAll: true
      },
      ...mapped
    ];
  }, [services, allowAll, allValue, allLabel]);

  const selected = useMemo<ServiceChoice | null>(() => {
    const match = items.find((item) => item.value === value);
    if (match) return match;
    if (allowAll && value === allValue) return items[0] ?? null;
    if (!value) return null;
    return { value, label: value, category: "", searchText: value };
  }, [items, value, allowAll, allValue]);

  return (
    <Combobox<ServiceChoice>
      label={label}
      items={items}
      value={selected}
      onValueChange={(next) => {
        const chosen = next as ServiceChoice | null;
        onChange(chosen ? chosen.value : allowAll ? allValue : "");
      }}
      itemToStringLabel={(item) => item.searchText}
      isItemEqualToValue={(a, b) => a.value === b.value}
    >
      <Combobox.TriggerValue placeholder={placeholder} className={triggerClassName}>
        {(item: ServiceChoice | null) => {
          if (!item) return <span className="text-kumo-subtle">{placeholder}</span>;
          if (item.isAll) return <span className="truncate text-kumo-default">{item.label}</span>;
          return (
            <span className="inline-flex min-w-0 items-center gap-2">
              <ServiceIcon serviceKey={item.value} category={item.category} size="xs" />
              <span className="truncate text-kumo-default">{item.label}</span>
            </span>
          );
        }}
      </Combobox.TriggerValue>
      <Combobox.Content>
        <Combobox.Input placeholder={searchPlaceholder} />
        <Combobox.Empty>No matching service</Combobox.Empty>
        <Combobox.List>
          {(item: ServiceChoice) => (
            <Combobox.Item key={item.value} value={item}>
              {item.isAll ? (
                <span className="text-kumo-default">{item.label}</span>
              ) : (
                <span className="flex min-w-0 flex-1 items-center justify-between gap-2">
                  <span className="flex min-w-0 items-center gap-2">
                    <ServiceIcon serviceKey={item.value} category={item.category} size="xs" />
                    <span className="truncate text-sm text-kumo-default">{item.label}</span>
                  </span>
                  {item.category ? (
                    <span className="shrink-0 text-xs text-kumo-subtle">{item.category}</span>
                  ) : null}
                </span>
              )}
            </Combobox.Item>
          )}
        </Combobox.List>
      </Combobox.Content>
    </Combobox>
  );
}

type CategoryChoice = {
  value: string;
  label: string;
  searchText: string;
  isAll?: boolean;
};

export function CategorySelect({
  categories,
  value,
  onChange,
  allowAll = false,
  allValue = "all",
  allLabel = "All categories",
  label = "Category",
  placeholder = "Select category",
  searchPlaceholder = "Search categories (e.g. adult, ai)",
  triggerClassName
}: {
  categories: readonly string[];
  value: string;
  onChange: (value: string) => void;
  allowAll?: boolean;
  allValue?: string;
  allLabel?: string;
  label?: string;
  placeholder?: string;
  searchPlaceholder?: string;
  triggerClassName?: string;
}) {
  const items = useMemo<CategoryChoice[]>(() => {
    const mapped = categories.map((cat) => ({
      value: cat,
      label: cat,
      searchText: cat
    }));
    if (!allowAll) return mapped;
    return [{ value: allValue, label: allLabel, searchText: allLabel, isAll: true }, ...mapped];
  }, [categories, allowAll, allValue, allLabel]);

  const selected = useMemo<CategoryChoice | null>(() => {
    const match = items.find((item) => item.value === value);
    if (match) return match;
    if (allowAll && value === allValue) return items[0] ?? null;
    if (!value) return null;
    return { value, label: value, searchText: value };
  }, [items, value, allowAll, allValue]);

  return (
    <Combobox<CategoryChoice>
      label={label}
      items={items}
      value={selected}
      onValueChange={(next) => {
        const chosen = next as CategoryChoice | null;
        onChange(chosen ? chosen.value : allowAll ? allValue : "");
      }}
      itemToStringLabel={(item) => item.searchText}
      isItemEqualToValue={(a, b) => a.value === b.value}
    >
      <Combobox.TriggerValue placeholder={placeholder} className={triggerClassName}>
        {(item: CategoryChoice | null) =>
          item ? (
            <span className="truncate text-kumo-default">{item.label}</span>
          ) : (
            <span className="text-kumo-subtle">{placeholder}</span>
          )
        }
      </Combobox.TriggerValue>
      <Combobox.Content>
        <Combobox.Input placeholder={searchPlaceholder} />
        <Combobox.Empty>No matching category</Combobox.Empty>
        <Combobox.List>
          {(item: CategoryChoice) => (
            <Combobox.Item key={item.value} value={item}>
              <span className="truncate text-sm text-kumo-default">{item.label}</span>
            </Combobox.Item>
          )}
        </Combobox.List>
      </Combobox.Content>
    </Combobox>
  );
}
