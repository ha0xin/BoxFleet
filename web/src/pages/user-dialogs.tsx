import { useEffect, useMemo, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { CopyIcon } from "@phosphor-icons/react";
import { Badge, Banner, Button, Checkbox, Dialog, Input, Loader, Select } from "@cloudflare/kumo";

import type {
  AdminNode,
  AdminPath,
  AdminPathAccess,
  AdminUser,
  UserConnectionInfo
} from "../types";
import type { AdminRequest } from "@/admin/api";
import { adminKeys } from "@/admin/query";
import { useAdminMutation } from "@/admin/use-admin-mutation";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCopyFeedback } from "@/admin/use-copy-feedback";
import { CountryFlag } from "@/components/country-flag";
import { usePathGroups } from "./path-groups";

export type UserDialogState =
  | { mode: "create" }
  | { mode: "edit"; user: AdminUser }
  | { mode: "access"; user: AdminUser }
  | { mode: "connection"; user: AdminUser }
  | null;

const GIB = 1024 ** 3;

function bytesToGib(bytes: number): number {
  if (!bytes) return 0;
  return Math.round((bytes / GIB) * 100) / 100;
}

function gibToBytes(gib: number): number {
  return Math.round(gib * GIB);
}

// datetime-local <input> works in the browser's local timezone; the API stores
// RFC3339 UTC. Convert at the boundary so the value round-trips.
function toLocalInput(iso: string): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (!Number.isFinite(date.getTime())) return "";
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function fromLocalInput(value: string): string {
  if (!value.trim()) return "";
  const date = new Date(value);
  return Number.isFinite(date.getTime()) ? date.toISOString() : "";
}

const userFormSchema = z.object({
  name: z.string().min(1, "Name is required").max(64),
  display_name: z.string(),
  // Registered with { valueAsNumber: true }; empty → NaN fails the min check.
  quota_gib: z.number({ error: "Required" }).min(0, "Must be ≥ 0"),
  expire_at: z.string(),
  status: z.enum(["active", "disabled"])
});

type UserFormValues = z.infer<typeof userFormSchema>;

function defaults(state: Extract<UserDialogState, { mode: "create" | "edit" }>): UserFormValues {
  if (state.mode === "edit") {
    const u = state.user;
    return {
      name: u.name,
      display_name: u.display_name,
      quota_gib: bytesToGib(u.global_quota_bytes),
      expire_at: toLocalInput(u.expire_at),
      status: u.status === "disabled" ? "disabled" : "active"
    };
  }
  return { name: "", display_name: "", quota_gib: 0, expire_at: "", status: "active" };
}

export function UserFormDialog({
  request,
  state,
  onClose
}: {
  request: AdminRequest;
  state: Extract<UserDialogState, { mode: "create" | "edit" }>;
  onClose: () => void;
}) {
  const isEdit = state.mode === "edit";

  const form = useForm<UserFormValues>({
    resolver: zodResolver(userFormSchema),
    defaultValues: defaults(state)
  });
  useEffect(() => {
    form.reset(defaults(state));
  }, [form, state]);

  const mutation = useAdminMutation<UserFormValues, AdminUser>(
    request,
    (req, values) => {
      // bytesToGib rounds to 2 decimals, so converting back would drift the
      // stored byte count. Only re-send the quota when the field actually moved
      // off its initial (rounded) value; otherwise keep the exact original bytes.
      const global_quota_bytes =
        isEdit && values.quota_gib === bytesToGib(state.user.global_quota_bytes)
          ? state.user.global_quota_bytes
          : gibToBytes(values.quota_gib);
      // toLocalInput truncates to minute precision, so converting an untouched
      // value back would drift the stored RFC3339 expiry (and possibly its UTC
      // offset). Keep the exact original unless the field actually moved.
      const expire_at =
        isEdit && values.expire_at === toLocalInput(state.user.expire_at)
          ? state.user.expire_at
          : fromLocalInput(values.expire_at);
      if (!isEdit) {
        return req("/api/admin/users", {
          method: "POST",
          body: JSON.stringify({
            name: values.name.trim(),
            display_name: values.display_name.trim(),
            global_quota_bytes,
            expire_at
          })
        });
      }
      return req(`/api/admin/users/${encodeURIComponent(state.user.id)}`, {
        method: "PATCH",
        body: JSON.stringify({
          display_name: values.display_name.trim(),
          status: values.status,
          global_quota_bytes,
          expire_at
        })
      });
    },
    { onSuccess: onClose, toastError: false }
  );

  const status = form.watch("status");
  const errors = form.formState.errors;

  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="text-xl font-semibold text-kumo-default">
          {isEdit ? `Edit ${state.user.name}` : "Create user"}
        </Dialog.Title>
        <Dialog.Description className="mb-4 text-kumo-subtle">
          {isEdit
            ? "Disabling a user removes its Paths from the rendered config on the next publish."
            : "Quota and expiry are optional. Grant Paths after the user is created."}
        </Dialog.Description>

        {mutation.isError ? <Banner variant="error" title={mutation.error.message} className="mb-4" /> : null}

        <form className="flex flex-col gap-4" onSubmit={form.handleSubmit((values) => mutation.mutate(values))}>
          <Input
            label="Name"
            placeholder="alice"
            autoFocus={!isEdit}
            autoCorrect="off"
            autoCapitalize="none"
            spellCheck={false}
            disabled={isEdit}
            readOnly={isEdit}
            error={errors.name?.message}
            {...form.register("name")}
          />
          <Input
            label="Display name"
            placeholder="Alice (optional)"
            error={errors.display_name?.message}
            {...form.register("display_name")}
          />
          <div className="grid grid-cols-2 gap-3">
            <Input
              label="Quota (GiB)"
              className="min-w-0 w-full"
              type="number"
              // "any": a prefilled 2-decimal GiB value (e.g. 46.57) must not fail
              // native step validation and block submits that only edit other fields.
              step="any"
              labelTooltip="Global traffic quota. 0 means unlimited."
              error={errors.quota_gib?.message}
              {...form.register("quota_gib", { valueAsNumber: true })}
            />
            <Input
              label="Expires"
              className="min-w-0 w-full"
              type="datetime-local"
              labelTooltip="Local time. Leave empty for no expiry."
              {...form.register("expire_at")}
            />
          </div>
          {isEdit ? (
            <Select
              label="Status"
              value={status}
              onValueChange={(value) => form.setValue("status", (value as UserFormValues["status"]) ?? "active")}
              items={[
                { value: "active", label: "Active" },
                { value: "disabled", label: "Disabled" }
              ]}
            />
          ) : null}

          <div className="mt-2 flex justify-end gap-2">
            <Button type="button" variant="ghost" disabled={mutation.isPending} onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={mutation.isPending}>
              {isEdit ? "Save changes" : "Create user"}
            </Button>
          </div>
        </form>
      </Dialog>
    </Dialog.Root>
  );
}

export function ManageAccessDialog({
  request,
  user,
  onClose
}: {
  request: AdminRequest;
  user: AdminUser;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const accessQuery = useQuery({
    queryKey: adminKeys.userAccess(user.name),
    queryFn: () => request<AdminPathAccess[]>(`/api/admin/users/${encodeURIComponent(user.id)}/paths`)
  });
  const pathsQuery = useQuery({
    queryKey: adminKeys.paths,
    queryFn: () => request<AdminPath[]>("/api/admin/paths")
  });
  const nodesQuery = useQuery({
    queryKey: adminKeys.nodes,
    queryFn: () => request<AdminNode[]>("/api/admin/nodes")
  });
  const groupsQuery = usePathGroups(request);

  type AccessMutationPayload = {
    changes?: Array<{ path_id: string; enabled: boolean }>;
    group_changes?: Array<{ group_id: string; enabled: boolean }>;
    detach_group_ids?: string[];
  };
  const mutation = useAdminMutation<AccessMutationPayload>(
    request,
    (req, payload) =>
      req(`/api/admin/users/${encodeURIComponent(user.id)}/paths`, {
        method: "PATCH",
        body: JSON.stringify(payload)
      }),
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.userAccess(user.name) });
        void queryClient.invalidateQueries({ queryKey: adminKeys.user(user.id) });
        void queryClient.invalidateQueries({ queryKey: adminKeys.pathGroups });
        void queryClient.invalidateQueries({ queryKey: adminKeys.configChanges });
        onClose();
      },
      toastError: false
    }
  );

  const initialDirect = useMemo(
    () => new Set((accessQuery.data ?? []).filter((a) => a.direct_grant).map((a) => a.path_id)),
    [accessQuery.data]
  );
  const initialGroups = useMemo(
    () => new Set((groupsQuery.data ?? []).filter((g) => g.user_ids?.includes(user.id)).map((g) => g.id)),
    [groupsQuery.data, user.id]
  );

  const [draft, setDraft] = useState<{
    direct: Set<string>;
    groups: Set<string>;
    detached: Set<string>;
  } | null>(null);

  const pending = mutation.isPending;
  const directSelected = draft?.direct ?? initialDirect;
  const groupsSelected = draft?.groups ?? initialGroups;
  const detachedGroups = draft?.detached ?? new Set<string>();

  const paths = useMemo(
    () => (pathsQuery.data ?? []).filter((p) => p.visibility === "selectable"),
    [pathsQuery.data]
  );
  const nodeByName = useMemo(
    () => new Map((nodesQuery.data ?? []).map((n) => [n.name, n])),
    [nodesQuery.data]
  );
  const groups = useMemo(() => groupsQuery.data ?? [], [groupsQuery.data]);

  const groupProvidersByPath = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const g of groups) {
      if (!g.enabled || !groupsSelected.has(g.id)) continue;
      for (const pid of g.path_ids) {
        const list = map.get(pid) ?? [];
        list.push(g.name);
        map.set(pid, list);
      }
    }
    return map;
  }, [groups, groupsSelected]);

  const loading = accessQuery.isLoading || pathsQuery.isLoading || groupsQuery.isLoading;
  const error = accessQuery.error ?? pathsQuery.error ?? groupsQuery.error ?? mutation.error;
  const loadError = accessQuery.error ?? pathsQuery.error ?? groupsQuery.error;

  const directChanges = paths
    .filter((p) => p.enabled && directSelected.has(p.id) !== initialDirect.has(p.id))
    .map((p) => ({ path_id: p.id, enabled: directSelected.has(p.id) }));
  const groupChanges = groups
    .filter((g) => {
      if (detachedGroups.has(g.id)) return false;
      return groupsSelected.has(g.id) !== initialGroups.has(g.id);
    })
    .map((g) => ({ group_id: g.id, enabled: groupsSelected.has(g.id) }));
  const detachGroupIds = Array.from(detachedGroups);
  const dirty = directChanges.length > 0 || groupChanges.length > 0 || detachGroupIds.length > 0;

  function ensureDraft() {
    return draft ?? {
      direct: new Set(initialDirect),
      groups: new Set(initialGroups),
      detached: new Set<string>()
    };
  }

  function toggleGroup(groupId: string, checked: boolean) {
    if (pending) return;
    mutation.reset();
    const next = ensureDraft();
    const nextGroups = new Set(next.groups);
    const nextDetached = new Set(next.detached);
    if (checked) {
      nextGroups.add(groupId);
      nextDetached.delete(groupId);
    } else {
      nextGroups.delete(groupId);
    }
    setDraft({ direct: new Set(next.direct), groups: nextGroups, detached: nextDetached });
  }

  function detachGroup(groupId: string, groupPathIds: string[]) {
    if (pending) return;
    mutation.reset();
    const next = ensureDraft();
    const nextGroups = new Set(next.groups);
    const nextDirect = new Set(next.direct);
    const nextDetached = new Set(next.detached);
    nextGroups.delete(groupId);
    nextDetached.add(groupId);
    for (const pid of groupPathIds) {
      nextDirect.add(pid);
    }
    setDraft({ direct: nextDirect, groups: nextGroups, detached: nextDetached });
  }

  function toggleDirectPath(pathId: string, checked: boolean) {
    if (pending) return;
    mutation.reset();
    const next = ensureDraft();
    const nextDirect = new Set(next.direct);
    if (checked) nextDirect.add(pathId);
    else nextDirect.delete(pathId);
    setDraft({ direct: nextDirect, groups: new Set(next.groups), detached: new Set(next.detached) });
  }

  return (
    <Dialog.Root open onOpenChange={(open) => { if (!open && !pending && !dirty) onClose(); }}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="text-xl font-semibold text-kumo-default">Manage access</Dialog.Title>
        <Dialog.Description className="mb-4 text-kumo-subtle">
          {user.display_name ? `${user.display_name} (@${user.name})` : user.name}
        </Dialog.Description>
        {error ? <Banner variant="error" title={error.message} className="mb-4" /> : null}
        {loading ? (
          <Loader size={20} />
        ) : loadError ? null : (
          <div className="flex max-h-[62dvh] flex-col gap-4 overflow-y-auto pr-1">
            {groups.length > 0 ? (
              <section className="flex flex-col gap-2">
                <h3 className="text-xs font-semibold uppercase tracking-wide text-kumo-subtle">
                  Subscribed groups (auto-sync)
                </h3>
                <div className="divide-y divide-kumo-line rounded-md border border-kumo-line">
                  {groups.map((g) => {
                    const checked = groupsSelected.has(g.id);
                    const wasSubscribed = initialGroups.has(g.id) && checked;
                    return (
                      <div key={g.id} className="flex items-center justify-between gap-2 px-3 py-2">
                        <Checkbox
                          label={
                            <span className="inline-flex items-center gap-2">
                              <span className="font-medium text-kumo-default">{g.name}</span>
                              <span className="text-xs text-kumo-subtle tabular-nums">
                                {g.path_ids.length} paths
                              </span>
                            </span>
                          }
                          checked={checked}
                          disabled={pending || (!g.enabled && !checked)}
                          onCheckedChange={(val) => toggleGroup(g.id, Boolean(val))}
                        />
                        {wasSubscribed ? (
                          <Button
                            type="button"
                            size="xs"
                            variant="ghost"
                            disabled={pending}
                            onClick={() => detachGroup(g.id, g.path_ids)}
                          >
                            Detach
                          </Button>
                        ) : null}
                      </div>
                    );
                  })}
                </div>
              </section>
            ) : null}

            <section className="flex flex-col gap-2">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-kumo-subtle">
                Individual paths
              </h3>
              <div className="flex flex-col gap-2 rounded-md border border-kumo-line p-3">
                {paths.map((p) => {
                  const providers = groupProvidersByPath.get(p.id) ?? [];
                  const viaGroup = providers.length > 0;
                  const isDirect = directSelected.has(p.id);
                  const node = nodeByName.get(p.node_name);
                  return (
                    <div key={p.id} className="flex items-center justify-between gap-2">
                      <Checkbox
                        label={
                          <span className="inline-flex items-center gap-2">
                            <CountryFlag code={node?.country_code} size="xs" />
                            <span className="break-all">{p.display_name || `${p.proxy_name} · ${p.name}`}</span>
                          </span>
                        }
                        checked={viaGroup || isDirect}
                        disabled={pending || !p.enabled || (viaGroup && !isDirect)}
                        onCheckedChange={(checked) => toggleDirectPath(p.id, Boolean(checked))}
                      />
                      <div className="flex shrink-0 items-center gap-1">
                        {providers.map((name) => (
                          <Badge key={name} variant="secondary">
                            via {name}
                          </Badge>
                        ))}
                        {isDirect && viaGroup ? <Badge variant="outline">Direct</Badge> : null}
                      </div>
                    </div>
                  );
                })}
                {!paths.length ? <p className="text-sm text-kumo-subtle">No Paths yet.</p> : null}
              </div>
            </section>
          </div>
        )}
        <div className="mt-4 flex items-center justify-end gap-2">
          <Button variant="ghost" disabled={pending} onClick={onClose}>
            Cancel
          </Button>
          <Button
            variant="primary"
            loading={pending}
            disabled={loading || Boolean(loadError) || !dirty || pending}
            onClick={() =>
              mutation.mutate({
                changes: directChanges,
                group_changes: groupChanges,
                detach_group_ids: detachGroupIds
              })
            }
          >
            Save
          </Button>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}

type ConnectionProxy = UserConnectionInfo["nodes"][number]["proxies"][number];

// Credential fields differ per protocol, so emit only the ones the server
// actually populated. A VLESS-shaped payload for a Shadowsocks 2022 Path would
// be empty and unusable as a client profile.
export function proxyDetails(node: string, proxy: ConnectionProxy): string {
  return JSON.stringify(
    {
      name: proxy.name,
      proxy_name: proxy.proxy_name,
      host_tag: proxy.host_tag,
      node,
      type: proxy.type,
      server: proxy.server,
      port: proxy.server_port,
      ...(proxy.type === "shadowsocks_2022"
        ? { cipher: proxy.cipher ?? "", password: proxy.password ?? "" }
        : {
            uuid: proxy.uuid,
            flow: proxy.flow,
            server_name: proxy.server_name,
            reality_public_key: proxy.public_key,
            reality_short_id: proxy.short_id
          }),
      ...(proxy.dialer_proxy ? { dialer_proxy: proxy.dialer_proxy } : {})
    },
    null,
    2
  );
}

export function proxySummary(proxy: ConnectionProxy): string {
  const credential = proxy.type === "shadowsocks_2022" ? proxy.cipher : proxy.flow;
  return [`${proxy.server}:${proxy.server_port}`, proxy.type, credential].filter(Boolean).join(" · ");
}

export function ConnectionInfoDialog({
  request,
  user,
  onClose
}: {
  request: AdminRequest;
  user: AdminUser;
  onClose: () => void;
}) {
  const { copiedKey: copied, statusMessage: copyStatus, error: copyError, copy: copyText } = useCopyFeedback();
  const encodedUser = encodeURIComponent(user.id);

  const connectionQuery = useQuery({
    queryKey: adminKeys.userConnection(user.name),
    queryFn: () =>
      request<UserConnectionInfo>(`/api/admin/users/${encodedUser}/connection-info`)
  });

  const nodes = connectionQuery.data?.nodes ?? [];
  const proxyCount = nodes.reduce((total, node) => total + node.proxies.length, 0);
  const requestError = connectionQuery.error;

  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog size="xl" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="text-xl font-semibold text-kumo-default">
          Connection info
        </Dialog.Title>
        <Dialog.Description className="mb-4 text-kumo-subtle">
          Connection details for{" "}
          <span className="font-medium text-kumo-default">{user.name}</span>.
        </Dialog.Description>

        {requestError ? (
          <Banner
            variant="error"
            title={requestError instanceof Error ? requestError.message : "Request failed."}
            className="mb-4"
          />
        ) : null}
        {copyError ? <Banner variant="error" title={copyError} className="mb-4" /> : null}
        <span role="status" className="sr-only">{copyStatus}</span>

        <section className="mt-4">
          <div className="mb-3 flex items-end justify-between gap-3">
            <div>
              <h3 className="font-semibold text-kumo-default">Connection profiles</h3>
              <p className="text-sm text-kumo-subtle">
                {proxyCount} {proxyCount === 1 ? "proxy" : "proxies"} across {nodes.length}{" "}
                {nodes.length === 1 ? "node" : "nodes"}
              </p>
            </div>
          </div>

          {connectionQuery.isLoading ? (
            <div className="flex min-h-32 items-center justify-center">
              <Loader size={20} />
            </div>
          ) : proxyCount > 0 ? (
            <div className="flex max-h-80 flex-col gap-3 overflow-y-auto">
              {nodes.map((node) =>
                node.proxies.length > 0 ? (
                  <div
                    key={node.node}
                    className="rounded-lg border border-kumo-line bg-kumo-canvas p-3"
                  >
                    <h4 className="mb-2 text-sm font-semibold text-kumo-default">{node.node}</h4>
                    <div className="flex flex-col gap-2">
                      {node.proxies.map((proxy) => {
                        const key = `${node.node}/${proxy.name}/${proxy.server}`;
                        return (
                          <div
                            key={key}
                            className="flex flex-col gap-2 rounded-md bg-kumo-base px-3 py-2 sm:flex-row sm:items-center sm:justify-between"
                          >
                            <div className="min-w-0">
                              <div className="truncate text-sm font-medium text-kumo-default">
                                {proxy.name}
                              </div>
                              <div className="truncate font-mono text-xs text-kumo-subtle">
                                {proxySummary(proxy)}
                              </div>
                            </div>
                            <Button
                              variant="secondary"
                              size="sm"
                              icon={CopyIcon}
                              aria-label={copied === `proxy:${key}` ? `Copied details for ${proxy.name}` : `Copy details for ${proxy.name}`}
                              onClick={() =>
                                void copyText(proxyDetails(node.node, proxy), `proxy:${key}`, proxy.name)
                              }
                            >
                              {copied === `proxy:${key}` ? "Copied" : "Copy details"}
                            </Button>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                ) : null
              )}
            </div>
          ) : (
            <div className="flex min-h-28 items-center justify-center rounded-lg border border-kumo-line bg-kumo-canvas text-sm text-kumo-subtle">
              No active connection profiles.
            </div>
          )}
        </section>

        <div className="mt-2 flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            Done
          </Button>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}
