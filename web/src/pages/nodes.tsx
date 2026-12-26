import { Fragment, useEffect, useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { Link } from "react-router-dom";
import { z } from "zod";
import {
  ArrowCircleUpIcon,
  ArrowsClockwiseIcon,
  ArrowRightIcon,
  CheckCircleIcon,
  DownloadSimpleIcon,
  FunnelIcon,
  PencilSimpleIcon,
  PlusIcon,
  ProhibitIcon,
  TrashIcon
} from "@phosphor-icons/react";
import { Banner, Button, DropdownMenu, Input, Table, Tooltip } from "@cloudflare/kumo";

import type { AdminNode, AdminNodesResponse, AdminRelease, NodeUpdateCampaignDetail } from "../types";
import { formatRelativeTime, nodeHealth } from "./operations-common";
import { useAdminMutation } from "@/admin/use-admin-mutation";
import { useAdminApi } from "@/admin/api";
import { adminKeys, queryString, refreshIntervals } from "@/admin/query";
import { useUrlFilters } from "@/admin/use-url-filters";
import { AppPageHeader } from "@/components/app-page-header";
import { CountryFlag } from "@/components/country-flag";
import { NodeHostCell } from "@/components/node-ip-strip";
import { NodeResourcesCell } from "@/components/node-probe-panel";
import { NodeTrafficCell } from "@/components/node-traffic-quota";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { StatusBadge } from "@/components/status-badge";
import {
  AdminPagination,
  SortHead,
  TableCard,
  TableColgroup,
  TableEmpty,
  TableError,
  TableLoading,
  tableMinWidth
} from "@/components/admin-table";
import type { TableColumnWidth } from "@/components/admin-table";
import { DeleteNodeDialog, EditNodeDialog, EnrollNodeDialog, ReenrollNodeDialog } from "./node-dialogs";
import type { NodeDialogState } from "./node-dialogs";
import { NodeAddressesDialog } from "./node-addresses";
import { NodeUpdateDialog, phaseLabel, UpdateAllDialog, versionsEqual } from "./node-update-dialogs";

/**
 * Search, status facet, sort and pagination all live in the query string, so a
 * node view is linkable and survives a refresh — the same contract Network
 * Events established, via the shared `useUrlFilters` hook.
 *
 * `sort` and `direction` sit alongside the filters because the server sorts:
 * they are request inputs like any other, not view-local state.
 */
const filterSchema = z.object({
  search: z.string(),
  status: z.enum(["all", "active", "disabled", "degraded", "deleted"]),
  sort: z.enum(["name", "status", "public_host", "traffic", "last_seen_at", "sing_box_version"]),
  direction: z.enum(["asc", "desc"])
});

type NodeFilterValues = z.infer<typeof filterSchema>;
type NodeSort = NodeFilterValues["sort"];

const defaultFilters: NodeFilterValues = { search: "", status: "all", sort: "name", direction: "asc" };

// Module scope on purpose: `useUrlFilters` reads these every render, and inlining
// them would re-parse the URL each time and break `filters`' referential stability.
const nodeUrlFilters = { schema: filterSchema, defaults: defaultFilters };

/**
 * Column widths, in table order. The px values are each column's measured
 * max-content need — including the widest state, so an "0.4.1 → 0.5.0" upgrade
 * arrow still fits without truncating a version number. Node and public host
 * labels are the columns whose content has no ceiling, so they take
 * the leftover width and truncate.
 */
const nodeColumns: TableColumnWidth[] = [
  148, // Node
  112, // Status
  { min: 164 }, // Public host
  224, // Traffic
  88, // Resources (C/M/D vertical bars)
  96, // Agent
  104, // sing-box
  76, // Config
  106, // Last seen
  48 // Actions
];

type UpdateDialogState =
  | { mode: "node"; node: AdminNode; components?: Array<"agent" | "sing_box"> }
  | { mode: "all"; campaign?: NodeUpdateCampaignDetail }
  | null;

/**
 * Request parameters for the paged `/api/admin/nodes` endpoint.
 *
 * The one non-obvious mapping is "deleted": the server reads soft-deleted rows
 * through its own `deleted` parameter, and no node ever has `status=deleted`, so
 * that facet must clear `status` instead of forwarding it. Exported for tests.
 */
export function nodeQueryParams(filters: NodeFilterValues, perPage: number, offset: number) {
  return {
    limit: perPage,
    offset,
    search: filters.search,
    status: filters.status === "all" || filters.status === "deleted" ? undefined : filters.status,
    deleted: filters.status === "deleted" ? "true" : undefined,
    sort: filters.sort,
    direction: filters.direction
  };
}

function nodeTimestamp(node: AdminNode): string {
  return node.latest_heartbeat || node.last_seen_at;
}

function hasCapability(node: AdminNode, capability: string) {
  return node.capabilities?.includes(capability) ?? false;
}

function nodeIsOffline(node: AdminNode) {
  const value = nodeTimestamp(node);
  if (!value) return true;
  return Date.now() - new Date(value).getTime() > 3 * 60 * 1000;
}

function VersionTarget({
  current,
  target,
  onUpdate
}: {
  current?: string;
  target: string;
  onUpdate?: () => void;
}) {
  const displayCurrent = current?.match(/v?\d+\.\d+\.\d+(?:-[0-9a-z.-]+)?(?:\+[0-9a-z.-]+)?/i)?.[0] ?? current;
  if (!current || versionsEqual(current, target)) {
    return <span className="block truncate text-kumo-subtle" title={current}>{displayCurrent || "n/a"}</span>;
  }
  const tooltip = onUpdate
    ? `${displayCurrent} → ${target} · Click to update`
    : `${displayCurrent} → ${target}`;
  return (
    <span className="inline-flex max-w-full min-w-0 items-center gap-1 text-sm">
      <span className="min-w-0 truncate text-kumo-subtle" title={current}>{displayCurrent}</span>
      <Tooltip
        side="top"
        content={tooltip}
        render={
          onUpdate ? (
            <button
              type="button"
              onClick={onUpdate}
              aria-label={`Update from ${displayCurrent} to ${target}`}
              className="inline-flex shrink-0 items-center rounded text-kumo-link transition-colors hover:text-kumo-default focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand"
            >
              <ArrowCircleUpIcon className="size-3.5" weight="bold" />
            </button>
          ) : (
            <span className="inline-flex shrink-0 items-center text-kumo-inactive" tabIndex={0}>
              <ArrowCircleUpIcon className="size-3.5" />
            </span>
          )
        }
      />
    </span>
  );
}

// Current → target config version with the same arrow treatment as VersionTarget.
function ConfigVersion({ node }: { node: AdminNode }) {
  const current = node.current_version || "n/a";
  const target = node.target_version || current;
  if (current === target) {
    return <span className="block truncate text-kumo-subtle">{current}</span>;
  }
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-sm" title={`${current} → ${target}`}>
      <span className="min-w-0 truncate text-kumo-subtle">{current}</span>
      <ArrowRightIcon className="size-3.5 shrink-0 text-kumo-inactive" />
      <span className="min-w-0 truncate font-medium text-kumo-default">{target}</span>
    </span>
  );
}

// Shared eligibility for component updates in the row actions menu.
export function nodeUpdateStatus(node: AdminNode, release?: AdminRelease): {
  label: string;
  available: boolean;
  canUpdateAgent: boolean;
  canUpdateSingBox: boolean;
} {
  const none = { available: false, canUpdateAgent: false, canUpdateSingBox: false };
  if (node.active_operation) {
    if (node.active_operation.status === "queued" && nodeIsOffline(node)) {
      return { ...none, label: "Queued — waiting for node" };
    }
    return { ...none, label: phaseLabel(node.active_operation.phase) };
  }
  if (!release?.updates_enabled || node.deleted_at || node.has_active_token === false) {
    return { ...none, label: "Unavailable" };
  }
  if (!hasCapability(node, "operations.v1")) {
    return { ...none, label: "Manual agent upgrade required" };
  }
  const agentOutdated = !versionsEqual(node.agent_version, release.agent_version);
  const singBoxOutdated = !versionsEqual(node.sing_box_version, release.sing_box_version);
  const canUpdateAgent = agentOutdated && hasCapability(node, "update.agent.v1");
  const canUpdateSingBox = singBoxOutdated && hasCapability(node, "update.sing_box.v1");
  if (canUpdateAgent || canUpdateSingBox) {
    return { available: true, canUpdateAgent, canUpdateSingBox, label: "Update available" };
  }
  if (agentOutdated || singBoxOutdated) {
    return { ...none, label: "Manual component upgrade required" };
  }
  return { ...none, label: "Up to date" };
}

export function NodesPage() {
 const [addressesNode, setAddressesNode] = useState<AdminNode | null>(null);
  const { request } = useAdminApi();
  const { filters, page, perPage, offset, setFilters, setPage, setPerPage } = useUrlFilters(nodeUrlFilters);
  const [dialog, setDialog] = useState<NodeDialogState>(null);
  const [updateDialog, setUpdateDialog] = useState<UpdateDialogState>(null);

  // react-hook-form stays the draft layer for the search box: the URL only takes
  // the committed value, and `values: filters` re-syncs the input when the URL
  // moves underneath it (Back/Forward, or opening a shared link).
  const form = useForm<NodeFilterValues>({ resolver: zodResolver(filterSchema), values: filters });

  const toggleStatus = useAdminMutation<AdminNode>(request, (req, node) =>
    req(`/api/admin/nodes/${encodeURIComponent(node.id)}`, {
      method: "PATCH",
      body: JSON.stringify({ status: node.status === "disabled" ? "active" : "disabled" })
    })
  );

  // The updater form reads the committed filters rather than this render's
  // closure, and `setFilters` returns to page 1 for free.
  function setSort(column: NodeSort) {
    setFilters((current) =>
      current.sort === column
        ? { direction: current.direction === "asc" ? "desc" : "asc" }
        : { sort: column, direction: column === "last_seen_at" || column === "traffic" ? "desc" : "asc" }
    );
  }

  const path = "/api/admin/nodes" + queryString(nodeQueryParams(filters, perPage, offset));
  const nodesQuery = useQuery({
    queryKey: adminKeys.nodesPage(perPage, offset, filters.search, filters.status, filters.sort, filters.direction),
    queryFn: ({ signal }) => request<AdminNodesResponse>(path, { signal }),
    placeholderData: (previous) => previous,
    refetchInterval: (query) =>
      query.state.data?.nodes.some((node) => node.active_operation) ? 2000 : refreshIntervals.live
  });
  const releaseQuery = useQuery({
    queryKey: adminKeys.release,
    queryFn: ({ signal }) => request<AdminRelease>("/api/admin/release", { signal }),
    staleTime: 5 * 60 * 1000
  });
  const campaignQuery = useQuery({
    queryKey: adminKeys.nodeUpdateCampaign("current"),
    queryFn: async ({ signal }) =>
      (await request<NodeUpdateCampaignDetail | undefined>("/api/admin/node-update-campaigns/current", { signal })) ?? null,
    refetchInterval: (query) => (query.state.data ? 2000 : refreshIntervals.live)
  });
  const pageData = nodesQuery.data;
  const nodes = pageData?.nodes ?? [];
  const maxCycleBytes = nodes.reduce((maxVal, item) => {
    const used = item.traffic_cycle?.used_bytes ?? 0;
    return used > maxVal ? used : maxVal;
  }, 0);
  const total = pageData?.total ?? 0;
  const error = nodesQuery.error instanceof Error ? nodesQuery.error.message : "Request failed.";
  const release = releaseQuery.data;
  const campaign = campaignQuery.data ?? undefined;

  // The hook never sees a row count, so the upper clamp lives here — and in an
  // effect, not the render body, because writing the URL is a navigation. It
  // waits for a real response: a fresh `?page=3` link must not be rewritten to
  // page 1 by the `total = 0` of a request that has not landed yet.
  const lastPage = Math.max(1, Math.ceil(total / perPage));
  useEffect(() => {
    if (pageData && page > lastPage) setPage(lastPage, "replace");
  }, [lastPage, page, pageData, setPage]);

  return (
    // `min-w-0`: this div is a grid item, and without it the table's min-width
    // becomes the page's min-width and the whole page scrolls sideways instead
    // of the table.
    <div className="flex min-h-full min-w-0 flex-col bg-kumo-canvas">
      <AppPageHeader
        title="Nodes"
        actions={
          <Fragment>
            <Button
              variant="secondary"
              icon={DownloadSimpleIcon}
              disabled={!release?.updates_enabled}
              onClick={() => setUpdateDialog({ mode: "all", campaign })}
            >
              Update all
            </Button>
            <Button variant="primary" icon={PlusIcon} onClick={() => setDialog({ mode: "enroll" })}>
              Enroll
            </Button>
          </Fragment>
        }
      />
      <div className="w-full grow bg-kumo-canvas">
        <div className="mx-auto flex w-full min-w-0 flex-col gap-4 px-4 pb-8">
          {campaign ? (
            <Banner
              variant={campaign.campaign.status === "paused" ? "error" : "default"}
              title={campaign.campaign.status === "paused" ? "Update rollout paused" : `Update rollout · batch ${Math.max(campaign.campaign.current_batch, 0)}`}
              description={campaign.campaign.error || `${campaign.members.filter((member) => member.status === "succeeded").length} of ${campaign.members.length} nodes completed.`}
              action={
                <Button variant="secondary" size="sm" onClick={() => setUpdateDialog({ mode: "all", campaign })}>
                  View rollout
                </Button>
              }
            />
          ) : release?.update_error ? (
            <Banner variant="alert" title="Managed updates unavailable" description={release.update_error} />
          ) : null}
          <section className="flex flex-col gap-3">

            <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
              <search className="flex min-w-0 flex-1">
                <form
                  className="flex min-w-0 flex-1 gap-2"
                  onSubmit={form.handleSubmit((values) => setFilters({ search: values.search.trim() }))}
                >
                  <Input
                    type="search"
                    placeholder="Search by node name, host, or status"
                    aria-label="Search nodes"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
                    className="min-w-0 flex-1"
                    {...form.register("search")}
                  />
                  <Button type="submit" variant="secondary">
                    Search
                  </Button>
                </form>
              </search>
              <DropdownMenu>
                <DropdownMenu.Trigger
                  render={
                    <Button variant="secondary" icon={FunnelIcon}>
                      Filter
                    </Button>
                  }
                />
                <DropdownMenu.Content>
                  <DropdownMenu.Group>
                    <DropdownMenu.Label>Status</DropdownMenu.Label>
                    <DropdownMenu.RadioGroup
                      value={filters.status}
                      onValueChange={(value) => setFilters({ status: value as NodeFilterValues["status"] })}
                    >
                      <DropdownMenu.RadioItem value="all">
                        All
                        <DropdownMenu.RadioItemIndicator />
                      </DropdownMenu.RadioItem>
                      <DropdownMenu.RadioItem value="active">
                        Active
                        <DropdownMenu.RadioItemIndicator />
                      </DropdownMenu.RadioItem>
                      <DropdownMenu.RadioItem value="disabled">
                        Disabled
                        <DropdownMenu.RadioItemIndicator />
                      </DropdownMenu.RadioItem>
                      <DropdownMenu.RadioItem value="degraded">
                        Degraded
                        <DropdownMenu.RadioItemIndicator />
                      </DropdownMenu.RadioItem>
                      <DropdownMenu.RadioItem value="deleted">
                        Deleted
                        <DropdownMenu.RadioItemIndicator />
                      </DropdownMenu.RadioItem>
                    </DropdownMenu.RadioGroup>
                  </DropdownMenu.Group>
                </DropdownMenu.Content>
              </DropdownMenu>
            </div>

            <TableCard tableId="nodes-v2">
              <Table layout="fixed" style={{ minWidth: tableMinWidth(nodeColumns) }}>
                <TableColgroup widths={nodeColumns} />
                <Table.Header variant="compact">
                  <Table.Row>
                    <SortHead label="Node" column="name" sort={filters.sort} direction={filters.direction} setSort={setSort} sticky="left" />
                    <SortHead label="Status" column="status" sort={filters.sort} direction={filters.direction} setSort={setSort} />
                    <SortHead label="Public host" column="public_host" sort={filters.sort} direction={filters.direction} setSort={setSort} />
                    <SortHead label="Traffic" column="traffic" sort={filters.sort} direction={filters.direction} setSort={setSort} />
                    <Table.Head>Resources</Table.Head>
                    <Table.Head>Agent</Table.Head>
                    <SortHead label="sing-box" column="sing_box_version" sort={filters.sort} direction={filters.direction} setSort={setSort} />
                    <Table.Head>Config</Table.Head>
                    <SortHead label="Last seen" column="last_seen_at" sort={filters.sort} direction={filters.direction} setSort={setSort} />
                    <Table.Head className="text-right">
                      <span className="sr-only">Actions</span>
                    </Table.Head>
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {nodesQuery.error ? (
                    <TableError colSpan={10} onRetry={() => { void nodesQuery.refetch(); }} retrying={nodesQuery.isFetching}>{error}</TableError>
                  ) : nodesQuery.isLoading ? (
                    <TableLoading colSpan={10} />
                  ) : nodes.length > 0 ? (
                    nodes.map((node) => {
                      const health = node.deleted_at
                        ? { label: "Deleted", badgeTone: "error" as const }
                        : nodeHealth(node);
                      const updateStatus = nodeUpdateStatus(node, release);
                      return (
                        <Table.Row key={node.id}>
                          <Table.Cell sticky="left">
                            <div className="flex min-w-0 items-center gap-2">
                              <CountryFlag code={node.country_code} size="xs" showFallback />
                              {node.deleted_at ? (
                                <span className="truncate text-kumo-subtle" title={node.name}>{node.name}</span>
                              ) : (
                                <Link
                                  to={`/nodes/${encodeURIComponent(node.id)}`}
                                  className="bf-resource-link truncate font-medium text-kumo-default hover:underline"
                                  title={node.name}
                                >
                                  {node.name}
                                </Link>
                              )}
                            </div>
                          </Table.Cell>
                          <Table.Cell>
                            <StatusBadge tone={health.badgeTone}>{health.label}</StatusBadge>
                          </Table.Cell>
                          <Table.Cell>
                            <NodeHostCell node={node} onOpenAddresses={setAddressesNode} />
                          </Table.Cell>
                          <Table.Cell>
                            <NodeTrafficCell
                              cycle={node.traffic_cycle}
                              provider={node.traffic_provider}
                              maxCycleBytes={maxCycleBytes}
                            />
                          </Table.Cell>
                          <Table.Cell>
                            <NodeResourcesCell metrics={node.live_metrics} specs={node.host_specs} />
                          </Table.Cell>
                          <Table.Cell>
                            <VersionTarget
                              current={node.agent_version}
                              target={release?.agent_version ?? node.agent_version ?? "n/a"}
                              onUpdate={
                                !node.deleted_at && (node.active_operation || updateStatus.canUpdateAgent)
                                  ? () =>
                                      setUpdateDialog(
                                        node.active_operation
                                          ? { mode: "node", node }
                                          : { mode: "node", node, components: ["agent"] }
                                      )
                                  : undefined
                              }
                            />
                          </Table.Cell>
                          <Table.Cell>
                            <VersionTarget
                              current={node.sing_box_version}
                              target={release?.sing_box_version ?? node.sing_box_version ?? "n/a"}
                              onUpdate={
                                !node.deleted_at && (node.active_operation || updateStatus.canUpdateSingBox)
                                  ? () =>
                                      setUpdateDialog(
                                        node.active_operation
                                          ? { mode: "node", node }
                                          : { mode: "node", node, components: ["sing_box"] }
                                      )
                                  : undefined
                              }
                            />
                          </Table.Cell>
                          <Table.Cell>
                            <ConfigVersion node={node} />
                          </Table.Cell>
                          <Table.Cell>
                            <span className="block truncate text-kumo-subtle" title={nodeTimestamp(node) || undefined}>
                              {formatRelativeTime(nodeTimestamp(node))}
                            </span>
                          </Table.Cell>
                          <Table.Cell className="text-right">
                            <RowActionsMenu label={`Actions for ${node.name}`}>
                              {node.deleted_at ? (
                                <DropdownMenu.Item disabled>Deleted</DropdownMenu.Item>
                              ) : (
                                <>
                                  {node.active_operation ? (
                                    <>
                                      <DropdownMenu.Item icon={DownloadSimpleIcon} onClick={() => setUpdateDialog({ mode: "node", node })}>
                                        View update
                                      </DropdownMenu.Item>
                                      <DropdownMenu.Separator />
                                    </>
                                  ) : updateStatus.available ? (
                                    <>
                                      {updateStatus.canUpdateAgent ? (
                                        <DropdownMenu.Item icon={DownloadSimpleIcon} onClick={() => setUpdateDialog({ mode: "node", node, components: ["agent"] })}>
                                          Update agent
                                        </DropdownMenu.Item>
                                      ) : null}
                                      {updateStatus.canUpdateSingBox ? (
                                        <DropdownMenu.Item icon={DownloadSimpleIcon} onClick={() => setUpdateDialog({ mode: "node", node, components: ["sing_box"] })}>
                                          Update sing-box
                                        </DropdownMenu.Item>
                                      ) : null}
                                      <DropdownMenu.Separator />
                                    </>
                                  ) : null}
                                  <DropdownMenu.Item icon={PencilSimpleIcon} onClick={() => setDialog({ mode: "edit", node })}>
                                    Edit
                                  </DropdownMenu.Item>
                                  {node.status === "pending" ? (
                                    // Pending: the one-time bootstrap may have been lost before the
                                    // agent checked in. Let the operator re-show the install command.
                                    <DropdownMenu.Item icon={DownloadSimpleIcon} onClick={() => setDialog({ mode: "reenroll", node })}>
                                      Show install command
                                    </DropdownMenu.Item>
                                  ) : null}
                                  {node.status === "disabled" && node.has_active_token === false ? (
                                    // Decommissioned: tokens were revoked, so Enable would yield an
                                    // active node whose agent can never authenticate. Re-enroll issues
                                    // a fresh token + bootstrap to bring it back online.
                                    <DropdownMenu.Item icon={ArrowsClockwiseIcon} onClick={() => setDialog({ mode: "reenroll", node })}>
                                      Re-enroll
                                    </DropdownMenu.Item>
                                  ) : (
                                    <>
                                      <DropdownMenu.Item
                                        icon={node.status === "disabled" ? CheckCircleIcon : ProhibitIcon}
                                        disabled={toggleStatus.isPending}
                                        onClick={() => toggleStatus.mutate(node)}
                                      >
                                        {node.status === "disabled" ? "Enable" : "Disable"}
                                      </DropdownMenu.Item>
                                      <DropdownMenu.Separator />
                                      <DropdownMenu.Item variant="danger" icon={TrashIcon} onClick={() => setDialog({ mode: "delete", node })}>
                                        Delete
                                      </DropdownMenu.Item>
                                    </>
                                  )}
                                </>
                              )}
                            </RowActionsMenu>
                          </Table.Cell>
                        </Table.Row>
                      );
                    })
                  ) : (
                    <TableEmpty colSpan={10}>No nodes match this filter.</TableEmpty>
                  )}
                </Table.Body>
              </Table>
            </TableCard>

            <AdminPagination page={page} setPage={setPage} perPage={perPage} setPerPage={setPerPage} total={total} />
          </section>
        </div>
      </div>

      {dialog?.mode === "enroll" ? (
        <EnrollNodeDialog request={request} onClose={() => setDialog(null)} />
      ) : null}
      {dialog?.mode === "edit" ? (
        <EditNodeDialog request={request} node={dialog.node} onClose={() => setDialog(null)} />
      ) : null}
      {dialog?.mode === "delete" ? (
        <DeleteNodeDialog request={request} node={dialog.node} onClose={() => setDialog(null)} />
      ) : null}
      {addressesNode ? <NodeAddressesDialog node={addressesNode} onClose={() => setAddressesNode(null)} /> : null}
      {dialog?.mode === "reenroll" ? (
        <ReenrollNodeDialog request={request} node={dialog.node} onClose={() => setDialog(null)} />
      ) : null}
      {updateDialog?.mode === "node" && release ? (
        <NodeUpdateDialog
          request={request}
          node={updateDialog.node}
          release={release}
          initialComponents={updateDialog.components}
          initialOperation={updateDialog.node.active_operation}
          onClose={() => setUpdateDialog(null)}
        />
      ) : null}
      {updateDialog?.mode === "all" && release ? (
        <UpdateAllDialog
          request={request}
          release={release}
          initialCampaign={updateDialog.campaign}
          onClose={() => setUpdateDialog(null)}
        />
      ) : null}
    </div>
  );
}
