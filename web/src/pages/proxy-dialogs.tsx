import { useEffect, useMemo } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useQuery } from "@tanstack/react-query";
import { Banner, Button, Dialog, Input, Select, Switch } from "@cloudflare/kumo";

import type { AdminNode, AdminProxy } from "../types";
import type { AdminRequest } from "@/admin/api";
import { adminKeys } from "@/admin/query";
import { useAdminMutation } from "@/admin/use-admin-mutation";

export type ProxyDialogState =
  | { mode: "create" }
  | { mode: "edit"; proxy: AdminProxy }
  | null;

const proxyFormSchema = z.object({
  node_name: z.string().min(1, "Select a node"),
  name: z.string().min(1, "Name is required"),
  protocol: z.enum(["vless_reality", "shadowsocks_2022"]),
  // Inputs registered with { valueAsNumber: true }, so these are already numbers
  // (empty → NaN, which fails the min check).
  listen_port: z.number({ error: "Required" }).int().min(1, "1-65535").max(65535, "1-65535"),
  server_name: z.string(),
  ss_method: z.enum(["2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm"]),
  short_id: z
    .string()
    .trim()
    .refine((value) => /^(?:[0-9a-fA-F]{2}){0,4}$/.test(value), {
      message: "Use 0–8 hexadecimal characters with an even length"
    }),
  // Backend rewrites 0 → 1.0, so reject 0 here to avoid a silent mismatch.
  traffic_multiplier: z.number({ error: "Required" }).gt(0, "Must be greater than 0"),
  direct_publish: z.boolean(),
  enabled: z.boolean()
});

type ProxyFormValues = z.infer<typeof proxyFormSchema>;

function parseServerName(settingsJSON: string): string {
  try {
    const parsed = JSON.parse(settingsJSON) as { server_name?: string };
    return parsed?.server_name ?? "";
  } catch {
    return "";
  }
}

function parseSSMethod(settingsJSON: string): ProxyFormValues["ss_method"] {
  try {
    const parsed = JSON.parse(settingsJSON) as { method?: string };
    if (parsed.method === "2022-blake3-aes-256-gcm") return parsed.method;
  } catch {
    // Fall back to the default method.
  }
  return "2022-blake3-aes-128-gcm";
}

function parseShortID(proxy: AdminProxy): string {
  if (typeof proxy.short_id === "string") return proxy.short_id;
  try {
    const parsed = JSON.parse(proxy.settings_json) as { short_id?: string };
    return parsed?.short_id ?? "";
  } catch {
    return "";
  }
}

// Malformed stored settings must not throw out of the mutation and make the
// proxy uneditable; fall back to an empty object instead.
function parseSettings(settingsJSON: string): Record<string, unknown> {
  try {
    const parsed = JSON.parse(settingsJSON || "{}");
    // typeof [] === "object", so guard against arrays: assigning fields to an
    // array would be dropped by JSON.stringify and silently lose them.
    if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // Fall through to the empty object.
  }
  return {};
}

// Preserve the existing settings (Reality keys, short_id, handshake) and only
// override server_name. Returns a JSON string for the PATCH payload.
function mergeServerName(settingsJSON: string, serverName: string): string {
  const settings = parseSettings(settingsJSON);
  if (serverName) {
    settings.server_name = serverName;
  } else {
    delete settings.server_name;
  }
  return JSON.stringify(settings);
}

function defaults(state: Exclude<ProxyDialogState, null>): ProxyFormValues {
  if (state.mode === "edit") {
    const p = state.proxy;
    return {
      node_name: p.node_name,
      name: p.name,
      protocol: p.protocol as ProxyFormValues["protocol"],
      listen_port: p.listen_port,
      server_name: parseServerName(p.settings_json),
      ss_method: parseSSMethod(p.settings_json),
      short_id: parseShortID(p),
      traffic_multiplier: p.traffic_multiplier,
      direct_publish: p.direct_publish,
      enabled: p.enabled
    };
  }
  return {
    node_name: "",
    name: "",
    protocol: "vless_reality",
    listen_port: 443,
    server_name: "",
    ss_method: "2022-blake3-aes-128-gcm",
    short_id: "",
    traffic_multiplier: 1,
    direct_publish: true,
    enabled: true
  };
}

export function ProxyFormDialog({
  request,
  state,
  onClose
}: {
  request: AdminRequest;
  state: Extract<ProxyDialogState, { mode: "create" | "edit" }>;
  onClose: () => void;
}) {
  const isEdit = state.mode === "edit";

  const form = useForm<ProxyFormValues>({
    resolver: zodResolver(proxyFormSchema),
    defaultValues: defaults(state)
  });
  // Reset whenever the dialog target changes.
  useEffect(() => {
    form.reset(defaults(state));
  }, [form, state]);

  const nodesQuery = useQuery({
    queryKey: adminKeys.nodes,
    queryFn: ({ signal }) => request<AdminNode[]>("/api/admin/nodes", { signal }),
    enabled: !isEdit
  });
  const nodeItems = useMemo(
    () => (nodesQuery.data ?? []).map((n) => ({ value: n.name, label: n.name })),
    [nodesQuery.data]
  );

  // Default the node select to the first node once the list loads.
  const nodeName = form.watch("node_name");
  useEffect(() => {
    if (!isEdit && !nodeName && nodeItems.length > 0) {
      form.setValue("node_name", nodeItems[0].value, { shouldValidate: true });
    }
  }, [form, isEdit, nodeItems, nodeName]);

  const mutation = useAdminMutation<ProxyFormValues, AdminProxy>(
    request,
    (req, values) => {
      const sni = values.server_name.trim();
      if (!isEdit) {
        // Server generates Reality and Shadowsocks keys.
        const settings_json = values.protocol === "vless_reality"
          ? (sni ? JSON.stringify({ server_name: sni }) : undefined)
          : JSON.stringify({ method: values.ss_method });
        return req(`/api/admin/nodes/${encodeURIComponent(values.node_name)}/proxies`, {
          method: "POST",
          body: JSON.stringify({
            name: values.name.trim(),
            protocol: values.protocol,
            short_id: values.short_id.trim().toLowerCase(),
            listen_port: values.listen_port,
            traffic_multiplier: values.traffic_multiplier,
            direct_publish: values.direct_publish,
            enabled: values.enabled,
            settings_json
          })
        });
      }
      // Merge the edited SNI into the existing settings so the server keeps the
      // current Reality key pair / short_id instead of regenerating them.
      const settings_json = values.protocol === "vless_reality"
        ? mergeServerName(state.proxy.settings_json, sni)
        : JSON.stringify({ ...parseSettings(state.proxy.settings_json), method: values.ss_method });
      return req(
        `/api/admin/nodes/${encodeURIComponent(values.node_name)}/proxies/${encodeURIComponent(state.proxy.id)}`,
        {
          method: "PATCH",
          body: JSON.stringify({
            name: values.name.trim(),
            short_id: values.short_id.trim().toLowerCase(),
            listen_port: values.listen_port,
            traffic_multiplier: values.traffic_multiplier,
            direct_publish: values.direct_publish,
            enabled: values.enabled,
            settings_json
          })
        }
      );
    },
    { onSuccess: onClose, toastError: false }
  );

  const enabled = form.watch("enabled");
  const directPublish = form.watch("direct_publish");
  const protocol = form.watch("protocol");
  const errors = form.formState.errors;

  return (
    <Dialog.Root open onOpenChange={(open) => (open || mutation.isPending ? undefined : onClose())}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="text-xl font-semibold text-kumo-default">
          {isEdit ? `Edit ${state.proxy.name}` : "Create proxy"}
        </Dialog.Title>
        <Dialog.Description className="mb-4 text-kumo-subtle">
          {isEdit
            ? "Update the inbound. Reality keys and Shadowsocks secrets are preserved."
            : "Create a VLESS-Reality or Shadowsocks 2022 inbound. Secret keys are generated server-side."}
        </Dialog.Description>

        {!isEdit && nodesQuery.error ? (
          <Banner
            variant="error"
            title={nodesQuery.error instanceof Error ? nodesQuery.error.message : "Failed to load nodes."}
            className="mb-4"
          />
        ) : null}
        {mutation.isError ? (
          <Banner variant="error" title={mutation.error.message} className="mb-4" />
        ) : null}

        <form
          className="flex flex-col gap-4"
          onSubmit={form.handleSubmit((values) => mutation.mutate(values))}
        >
          {isEdit ? (
            <Input label="Node" value={state.proxy.node_name} disabled readOnly />
          ) : (
            <Select
              label="Node"
              value={nodeName || null}
              loading={nodesQuery.isLoading}
              onValueChange={(value) => form.setValue("node_name", (value as string) ?? "", { shouldValidate: true })}
              items={nodeItems}
              error={errors.node_name?.message}
            />
          )}

          <Input
            label="Name"
            placeholder="tokyo-reality"
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            error={errors.name?.message}
            {...form.register("name")}
          />

          <Select
            label="Protocol"
            value={protocol}
            disabled={isEdit}
            onValueChange={(value) => form.setValue("protocol", value as ProxyFormValues["protocol"])}
            items={[
              { value: "vless_reality", label: "VLESS-Reality" },
              { value: "shadowsocks_2022", label: "Shadowsocks 2022" }
            ]}
          />

          <div className="grid grid-cols-2 gap-3">
            <Input
              label="Listen port"
              className="min-w-0 w-full"
              type="number"
              min={1}
              max={65535}
              error={errors.listen_port?.message}
              {...form.register("listen_port", { valueAsNumber: true })}
            />
            <Input
              label="Traffic multiplier"
              className="min-w-0 w-full"
              type="number"
              // "any": existing arbitrary multipliers (e.g. 1.25) must not fail
              // native step validation and block edits to other fields.
              step="any"
              error={errors.traffic_multiplier?.message}
              {...form.register("traffic_multiplier", { valueAsNumber: true })}
            />
          </div>

          {protocol === "vless_reality" ? (
            <Input
              label="Reality SNI"
              placeholder="www.amazon.com"
              labelTooltip="Server name presented in the Reality handshake. Defaults to www.amazon.com."
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              {...form.register("server_name")}
            />
          ) : (
            <Select
              label="Shadowsocks 2022 method"
              value={form.watch("ss_method")}
              onValueChange={(value) => form.setValue("ss_method", value as ProxyFormValues["ss_method"])}
              items={[
                { value: "2022-blake3-aes-128-gcm", label: "2022 BLAKE3 AES-128-GCM" },
                { value: "2022-blake3-aes-256-gcm", label: "2022 BLAKE3 AES-256-GCM" }
              ]}
            />
          )}

          {isEdit && protocol === "vless_reality" ? (
            <Input
              label="Reality short ID"
              placeholder="01234567 (optional)"
              labelTooltip="Empty or an even-length hexadecimal value of at most 8 characters."
              autoCorrect="off"
              autoCapitalize="none"
              spellCheck={false}
              error={errors.short_id?.message}
              {...form.register("short_id")}
            />
          ) : null}

          <div>
            <Switch
              label="Publish direct Paths"
              controlFirst={false}
              checked={directPublish}
              onCheckedChange={(value) => form.setValue("direct_publish", Boolean(value))}
            />
            <p className="mt-1 text-xs text-kumo-subtle">
              Creates one managed direct Path per selected Host. Disable this when the Proxy should only be used through custom chains.
            </p>
          </div>

          <Switch
            label="Enabled"
            controlFirst={false}
            checked={enabled}
            onCheckedChange={(value) => form.setValue("enabled", Boolean(value))}
          />

          <div className="mt-2 flex justify-end gap-2">
            <Button type="button" variant="ghost" disabled={mutation.isPending} onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={mutation.isPending}>
              {isEdit ? "Save changes" : "Create proxy"}
            </Button>
          </div>
        </form>
      </Dialog>
    </Dialog.Root>
  );
}
