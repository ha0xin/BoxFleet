import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { getCoreRowModel, getPaginationRowModel, useReactTable, type ColumnDef } from "@tanstack/react-table";
import { Banner, Button, Checkbox, Dialog, DropdownMenu, Input, Switch, Table } from "@cloudflare/kumo";
import { ArchiveIcon, PencilSimpleIcon } from "@phosphor-icons/react";
import type { AdminRequest } from "@/admin/api";
import { adminKeys, refreshIntervals } from "@/admin/query";
import { useAdminMutation } from "@/admin/use-admin-mutation";
import { AdminPagination, TableCard, TableColgroup, TableEmpty, TableError, TableLoading, tableMinWidth, type TableColumnWidth } from "@/components/admin-table";
import { CountryFlag } from "@/components/country-flag";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { StatusBadge } from "@/components/status-badge";
import { UserAvatar } from "@/components/user-select";
import type { AdminNode, AdminPath, AdminUser } from "@/types";

export type PathGroup = {
  selected_user_count?: number;
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  revision: number;
  path_ids: string[];
  user_ids: string[];
};

type GroupChange = {
  operation: "save" | "delete";
  group_id?: string;
  name?: string;
  description?: string;
  enabled?: boolean;
  revision?: number;
  path_ids?: string[];
  user_ids?: string[];
};

type GroupImpact = {
  preview_token: string;
  group_id: string;
  node_ids: string[];
  users: Array<{ user_id: string; user_name: string; added: string[]; removed: string[]; retained: string[] }>;
};

export function usePathGroups(request: AdminRequest) {
  return useQuery({
    queryKey: adminKeys.pathGroups,
    queryFn: ({ signal }) => request<PathGroup[]>("/api/admin/path-groups", { signal }),
    refetchInterval: refreshIntervals.slow
  });
}

export function usePathGroupChange(request: AdminRequest, onSuccess?: () => void) {
  const queryClient = useQueryClient();
  return useAdminMutation<GroupChange, GroupImpact>(
    request,
    async (req, change) => {
      const preview = await req<GroupImpact>("/api/admin/path-groups/preview", {
        method: "POST",
        body: JSON.stringify(change)
      });
      return req<GroupImpact>("/api/admin/path-groups/changes", {
        method: "POST",
        body: JSON.stringify({ ...change, preview_token: preview.preview_token })
      });
    },
    {
      onSuccess: () => {
        void queryClient.invalidateQueries({ queryKey: adminKeys.pathGroups });
        void queryClient.invalidateQueries({ queryKey: adminKeys.configChanges });
        void queryClient.invalidateQueries({ queryKey: adminKeys.users(false) });
        onSuccess?.();
      },
      toastError: false
    }
  );
}

const groupSchema = z.object({
  name: z.string().trim().min(1, "Group name is required").max(100),
  description: z.string().max(2000),
  enabled: z.boolean(),
  path_ids: z.array(z.string()).max(200),
  user_ids: z.array(z.string())
});
type GroupValues = z.infer<typeof groupSchema>;

export function PathGroupEditor({
  request,
  group,
  paths,
  onClose
}: {
  request: AdminRequest;
  group?: PathGroup;
  paths: AdminPath[];
  onClose: () => void;
}) {
  const save = usePathGroupChange(request, onClose);
  const usersQuery = useQuery({
    queryKey: adminKeys.users(false),
    queryFn: ({ signal }) => request<AdminUser[]>("/api/admin/users", { signal })
  });
  const nodesQuery = useQuery({
    queryKey: adminKeys.nodes,
    queryFn: ({ signal }) => request<AdminNode[]>("/api/admin/nodes", { signal })
  });
  const [userSearch, setUserSearch] = useState("");

  const form = useForm<GroupValues>({
    resolver: zodResolver(groupSchema),
    defaultValues: {
      name: group?.name ?? "",
      description: group?.description ?? "",
      enabled: group?.enabled ?? true,
      path_ids: group?.path_ids ?? [],
      user_ids: group?.user_ids ?? []
    }
  });
  const selectedPaths = form.watch("path_ids");
  const selectedUsers = form.watch("user_ids");
  const selectable = paths.filter((p) => p.visibility === "selectable" || selectedPaths.includes(p.id));
  const nodeByName = useMemo(
    () => new Map((nodesQuery.data ?? []).map((n) => [n.name, n])),
    [nodesQuery.data]
  );

  const filteredUsers = useMemo(() => {
    const q = userSearch.trim().toLowerCase();
    const list = (usersQuery.data ?? []).filter((u) => !u.deleted_at);
    if (!q) return list;
    return list.filter(
      (u) => u.name.toLowerCase().includes(q) || (u.display_name ?? "").toLowerCase().includes(q)
    );
  }, [usersQuery.data, userSearch]);

  return (
    <Dialog.Root open onOpenChange={(open) => { if (!open && !save.isPending) onClose(); }}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="mb-4 text-xl font-semibold text-kumo-default">
          {group ? "Edit Path group" : "Create Path group"}
        </Dialog.Title>
        {save.error ? <Banner variant="error" title={save.error.message} className="mb-4" /> : null}
        <form
          className="flex flex-col gap-4"
          onSubmit={form.handleSubmit((values) =>
            save.mutate({ operation: "save", group_id: group?.id, revision: group?.revision, ...values })
          )}
        >
          <Input label="Group name" {...form.register("name")} error={form.formState.errors.name?.message} />
          <Input label="Description" {...form.register("description")} error={form.formState.errors.description?.message} />
          <Switch
            label="Enabled"
            checked={form.watch("enabled")}
            onCheckedChange={(checked) => form.setValue("enabled", checked)}
          />

          <Checkbox.Group legend={`Member Paths (${selectedPaths.length})`} error={form.formState.errors.path_ids?.message}>
            <div className="flex max-h-52 flex-col gap-2.5 overflow-y-auto rounded-md border border-kumo-line p-3">
              {selectable.map((p) => {
                const node = nodeByName.get(p.node_name);
                return (
                  <div key={p.id} className="shrink-0">
                    <Checkbox
                      label={
                        <span className="inline-flex items-center gap-2">
                          <CountryFlag code={node?.country_code} size="xs" />
                          <span>{p.display_name || `${p.proxy_name} · ${p.name}`}</span>
                        </span>
                      }
                      disabled={!p.enabled}
                      checked={selectedPaths.includes(p.id)}
                      onCheckedChange={(checked) =>
                        form.setValue(
                          "path_ids",
                          checked ? [...selectedPaths, p.id] : selectedPaths.filter((id) => id !== p.id),
                          { shouldValidate: true }
                        )
                      }
                    />
                  </div>
                );
              })}
              {!selectable.length ? (
                <p className="text-sm text-kumo-subtle">Create a selectable Path first, or save an empty group.</p>
              ) : null}
            </div>
          </Checkbox.Group>

          <Checkbox.Group legend={`Subscribed users (${selectedUsers.length})`}>
            <div className="flex flex-col gap-2 rounded-md border border-kumo-line p-3">
              <Input
                size="sm"
                placeholder="Filter users by name or display name"
                value={userSearch}
                onChange={(e) => setUserSearch(e.target.value)}
              />
              <div className="flex max-h-48 flex-col gap-2 overflow-y-auto pt-1">
                {filteredUsers.map((u) => (
                  <div key={u.id} className="shrink-0">
                    <Checkbox
                      label={
                        <span className="inline-flex items-center gap-2">
                          <UserAvatar name={u.name} displayName={u.display_name} size="xs" />
                          <span>{u.display_name || u.name}</span>
                          {u.display_name && u.display_name !== u.name ? (
                            <span className="font-mono text-xs text-kumo-subtle">@{u.name}</span>
                          ) : null}
                        </span>
                      }
                      checked={selectedUsers.includes(u.id)}
                      onCheckedChange={(checked) =>
                        form.setValue(
                          "user_ids",
                          checked ? [...selectedUsers, u.id] : selectedUsers.filter((id) => id !== u.id)
                        )
                      }
                    />
                  </div>
                ))}
                {!filteredUsers.length ? (
                  <p className="text-sm text-kumo-subtle">No matching users.</p>
                ) : null}
              </div>
            </div>
          </Checkbox.Group>

          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <span className="text-xs text-kumo-subtle">
              {selectedUsers.length > 0
                ? `Auto-syncs to ${selectedUsers.length} subscribed user${selectedUsers.length === 1 ? "" : "s"}.`
                : "No subscribed users yet."}
            </span>
            <div className="flex gap-2">
              <Button type="button" variant="ghost" disabled={save.isPending} onClick={onClose}>
                Cancel
              </Button>
              <Button type="submit" loading={save.isPending}>
                {group ? "Save & sync" : "Create group"}
              </Button>
            </div>
          </div>
        </form>
      </Dialog>
    </Dialog.Root>
  );
}

const groupColumns: TableColumnWidth[] = [{ min: 180 }, 88, 108, 116, 52];

export function PathGroupsPanel({ request, paths }: { request: AdminRequest; paths: AdminPath[] }) {
  const groups = usePathGroups(request);
  const [editor, setEditor] = useState<{ group?: PathGroup } | null>(null);
  const archive = usePathGroupChange(request);
  const [page, setPage] = useState(1);
  const [perPage, setPerPage] = useState(10);
  const columns = useMemo<ColumnDef<PathGroup>[]>(() => [{ accessorKey: "name" }], []);
  const data = groups.data ?? [];
  const currentPage = Math.min(page, Math.max(1, Math.ceil(data.length / perPage)));
  const table = useReactTable({
    data,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    state: { pagination: { pageIndex: currentPage - 1, pageSize: perPage } }
  });

  return (
    <section className="flex flex-col gap-3" aria-label="Path groups">
      {archive.error ? <Banner variant="error" title={archive.error.message} /> : null}
      <TableCard tableId="path-groups" widths={groupColumns}>
        <Table layout="fixed" style={{ minWidth: tableMinWidth(groupColumns) }}>
          <TableColgroup widths={groupColumns} />
          <Table.Header variant="compact">
            <Table.Row>
              <Table.Head>Group</Table.Head>
              <Table.Head>Paths</Table.Head>
              <Table.Head>Subscribers</Table.Head>
              <Table.Head>Status</Table.Head>
              <Table.Head className="text-right">
                <span className="sr-only">Actions</span>
              </Table.Head>
            </Table.Row>
          </Table.Header>
          <Table.Body>
            {groups.error ? (
              <TableError colSpan={5}>{groups.error.message}</TableError>
            ) : groups.isLoading ? (
              <TableLoading colSpan={5} />
            ) : !data.length ? (
              <TableEmpty colSpan={5}>No Path groups yet</TableEmpty>
            ) : (
              table.getRowModel().rows.map(({ original: g }) => (
                <Table.Row key={g.id}>
                  <Table.Cell>
                    <Button variant="ghost" className="bf-resource-link" title={g.name} onClick={() => setEditor({ group: g })}>
                      {g.name}
                    </Button>
                  </Table.Cell>
                  <Table.Cell className="tabular-nums">{g.path_ids.length}</Table.Cell>
                  <Table.Cell className="tabular-nums">{g.user_ids?.length ?? g.selected_user_count ?? 0}</Table.Cell>
                  <Table.Cell>
                    <StatusBadge tone={g.enabled ? "success" : "neutral"}>
                      {g.enabled ? "Enabled" : "Disabled"}
                    </StatusBadge>
                  </Table.Cell>
                  <Table.Cell className="text-right">
                    <RowActionsMenu label={`Actions for ${g.name}`}>
                      <DropdownMenu.Item icon={PencilSimpleIcon} onClick={() => setEditor({ group: g })}>
                        Edit
                      </DropdownMenu.Item>
                      <DropdownMenu.Separator />
                      <DropdownMenu.Item
                        variant="danger"
                        icon={ArchiveIcon}
                        disabled={archive.isPending}
                        onClick={() => archive.mutate({ operation: "delete", group_id: g.id, revision: g.revision })}
                      >
                        Archive group
                      </DropdownMenu.Item>
                    </RowActionsMenu>
                  </Table.Cell>
                </Table.Row>
              ))
            )}
          </Table.Body>
        </Table>
      </TableCard>
      <AdminPagination page={currentPage} setPage={setPage} perPage={perPage} setPerPage={setPerPage} total={data.length} />
      {editor ? (
        <PathGroupEditor request={request} group={editor.group} paths={paths} onClose={() => setEditor(null)} />
      ) : null}
    </section>
  );
}
