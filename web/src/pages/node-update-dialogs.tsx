import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ArrowRightIcon,
  CaretDownIcon,
  CaretRightIcon,
  CheckCircleIcon,
  DownloadSimpleIcon,
  WarningCircleIcon,
  XCircleIcon
} from "@phosphor-icons/react";
import {
  Banner,
  Button,
  Checkbox,
  Collapsible,
  Dialog,
  Loader,
  Meter,
  Select,
  Table
} from "@cloudflare/kumo";

import { useAdminMutation } from "@/admin/use-admin-mutation";
import { adminKeys } from "@/admin/query";
import type { AdminRequest } from "@/admin/api";
import { CountryFlag } from "@/components/country-flag";
import { StatusBadge } from "@/components/status-badge";
import type { StatusTone } from "@/components/status-badge";
import { StepList } from "@/components/step-list";
import type { StepItem, StepStatus } from "@/components/step-list";
import type {
  AdminNode,
  AdminRelease,
  NodeOperation,
  NodeOperationDetail,
  NodeOperationEvent,
  NodeUpdateCampaignDetail
} from "@/types";
import { formatRelativeDistance } from "@/utils";

type UpdateComponent = "agent" | "sing_box";

const terminalOperationStatuses = new Set(["succeeded", "failed", "cancelled", "expired"]);
const terminalCampaignStatuses = new Set(["succeeded", "cancelled"]);

function idempotencyKey(prefix: string) {
  const suffix = globalThis.crypto?.randomUUID?.() ?? `${Date.now()}-${Math.random()}`;
  return `${prefix}:${suffix}`;
}

export function phaseLabel(value: string) {
  const labels: Record<string, string> = {
    queued: "Queued",
    claimed: "Claimed",
    starting: "Starting",
    downloading: "Downloading",
    verifying: "Verifying checksum",
    installing_agent: "Installing agent",
    restarting_agent: "Restarting agent",
    agent_confirmed: "Agent confirmed",
    installing_sing_box: "Installing sing-box",
    completed: "Completed",
    failed: "Failed",
    cancelled: "Cancelled"
  };
  return labels[value] ?? value.replaceAll("_", " ");
}

function statusTone(status: string): StatusTone {
  if (status === "succeeded") return "success";
  if (status === "failed" || status === "expired") return "error";
  if (status === "cancelled" || status === "skipped") return "warning";
  return "info";
}

function formatDurationSeconds(startIso?: string, endIso?: string): string {
  if (!startIso || !endIso) return "";
  const start = Date.parse(startIso);
  const end = Date.parse(endIso);
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return "";
  const seconds = Math.max(1, Math.round((end - start) / 1000));
  if (seconds < 60) return `${seconds}s`;
  const mins = Math.floor(seconds / 60);
  const rem = seconds % 60;
  return rem > 0 ? `${mins}m ${rem}s` : `${mins}m`;
}

function formatTimeHMS(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
}

function latestDownloadProgress(events: NodeOperationEvent[]) {
  for (let index = events.length - 1; index >= 0; index -= 1) {
    const details = events[index]?.details;
    const complete = Number(details?.bytes_complete);
    const size = Number(details?.size);
    if (Number.isFinite(complete) && Number.isFinite(size) && size > 0) {
      return { complete, size };
    }
  }
  return null;
}

/**
 * Maps a node update operation and its event stream onto a fixed, predictable
 * step pipeline so the user sees completed, active, and upcoming steps cleanly.
 */
export function buildOperationSteps(operation: NodeOperation, events: NodeOperationEvent[]): StepItem[] {
  const kind = operation.kind;
  const templates: Array<{ id: string; label: string }> =
    kind === "update.sing_box"
      ? [
          { id: "download", label: "Download sing-box" },
          { id: "verify", label: "Verify checksum" },
          { id: "install_sb", label: "Install & restart sing-box" }
        ]
      : kind === "update.bundle"
        ? [
            { id: "dl_agent", label: "Download & verify agent" },
            { id: "install_agent", label: "Install agent" },
            { id: "restart_agent", label: "Restart & confirm agent" },
            { id: "dl_sb", label: "Download & verify sing-box" },
            { id: "install_sb", label: "Install & restart sing-box" }
          ]
        : [
            { id: "download", label: "Download agent" },
            { id: "verify", label: "Verify checksum" },
            { id: "install_agent", label: "Install agent" },
            { id: "restart_agent", label: "Restart & confirm agent" }
          ];

  const sizeByStep = new Map<number, number>();
  let activeIdx = -1;
  let seenAgentStage = false;

  const mapPhase = (phase: string): number => {
    if (kind === "update.sing_box") {
      if (phase === "downloading") return 0;
      if (phase === "verifying") return 1;
      if (phase === "installing_sing_box") return 2;
      return -1;
    }
    if (kind === "update.bundle") {
      if (phase === "installing_agent") {
        seenAgentStage = true;
        return 1;
      }
      if (phase === "restarting_agent" || phase === "agent_confirmed") {
        seenAgentStage = true;
        return 2;
      }
      if (phase === "installing_sing_box") {
        seenAgentStage = true;
        return 4;
      }
      if (phase === "downloading" || phase === "verifying") {
        return seenAgentStage ? 3 : 0;
      }
      return -1;
    }
    if (phase === "downloading") return 0;
    if (phase === "verifying") return 1;
    if (phase === "installing_agent") return 2;
    if (phase === "restarting_agent" || phase === "agent_confirmed") return 3;
    return -1;
  };

  for (const event of events) {
    const idx = mapPhase(event.phase);
    if (idx >= 0) {
      if (idx > activeIdx) activeIdx = idx;
      const size = Number(event.details?.size);
      if (Number.isFinite(size) && size > 0) {
        sizeByStep.set(idx, size);
      }
    }
  }

  // Fallback to operation.phase if events haven't loaded yet.
  if (activeIdx < 0 && operation.phase) {
    activeIdx = mapPhase(operation.phase);
  }

  return templates.map((tpl, idx) => {
    let status: StepStatus = "pending";
    if (operation.status === "succeeded") {
      status = "done";
    } else if (operation.status === "failed" || operation.status === "expired" || operation.status === "cancelled") {
      const failIdx = activeIdx >= 0 ? activeIdx : 0;
      if (idx < failIdx) status = "done";
      else if (idx === failIdx) status = "error";
      else status = "pending";
    } else if (operation.status === "running") {
      const curIdx = activeIdx >= 0 ? activeIdx : 0;
      if (idx < curIdx) status = "done";
      else if (idx === curIdx) status = "active";
      else status = "pending";
    }

    const bytes = sizeByStep.get(idx);
    const meta = bytes ? `${(bytes / 1024 / 1024).toFixed(1)} MB` : undefined;
    return {
      id: tpl.id,
      label: tpl.label,
      status,
      meta
    };
  });
}

function OperationProgress({
  detail,
  showDetails,
  onShowDetailsChange
}: {
  detail: NodeOperationDetail;
  showDetails: boolean;
  onShowDetailsChange: (open: boolean) => void;
}) {
  const { operation, events } = detail;
  const terminal = terminalOperationStatuses.has(operation.status);
  const progress = !terminal ? latestDownloadProgress(events) : null;
  const steps = useMemo(() => buildOperationSteps(operation, events), [operation, events]);

  const duration = terminal
    ? formatDurationSeconds(operation.started_at || operation.requested_at, operation.finished_at || operation.updated_at)
    : "";
  const updatedRel = operation.updated_at
    ? formatRelativeDistance(operation.updated_at, { pastUnderMinute: "just now" })
    : "";
  const metaText = [duration, updatedRel].filter(Boolean).join(" · ");

  const headerConfig = (() => {
    switch (operation.status) {
      case "succeeded":
        return {
          surface: "border-kumo-success/35 bg-kumo-success-tint/50",
          icon: <CheckCircleIcon className="size-4 shrink-0 text-kumo-success" weight="fill" />,
          title: "Update complete",
          titleClass: "text-kumo-success"
        };
      case "failed":
      case "expired":
        return {
          surface: "border-kumo-danger/40 bg-kumo-danger-tint/40",
          icon: <XCircleIcon className="size-4 shrink-0 text-kumo-danger" weight="fill" />,
          title: operation.status === "expired" ? "Update timed out" : "Update failed",
          titleClass: "text-kumo-danger"
        };
      case "cancelled":
        return {
          surface: "border-kumo-warning/40 bg-kumo-warning-tint/50",
          icon: <WarningCircleIcon className="size-4 shrink-0 text-kumo-warning" weight="fill" />,
          title: "Update cancelled",
          titleClass: "text-kumo-warning"
        };
      default:
        return {
          surface: "border-kumo-hairline bg-kumo-recessed",
          icon: <Loader size="sm" />,
          title: operation.status === "queued" ? "Waiting for node…" : `${phaseLabel(operation.phase)}…`,
          titleClass: "text-kumo-default"
        };
    }
  })();

  return (
    <div className="flex flex-col gap-4">
      <div className={`rounded-lg border px-3.5 py-2.5 ${headerConfig.surface}`}>
        <div className="flex items-center justify-between gap-3">
          <span className={`inline-flex items-center gap-2 text-sm font-medium ${headerConfig.titleClass}`}>
            {headerConfig.icon}
            {headerConfig.title}
          </span>
          {metaText ? (
            <span className="shrink-0 text-xs text-kumo-subtle tabular-nums">{metaText}</span>
          ) : null}
        </div>
        {operation.error ? (
          <p className="mt-1.5 text-xs leading-relaxed text-kumo-danger">{operation.error}</p>
        ) : null}
      </div>

      {progress ? (
        <Meter
          label="Downloading"
          value={progress.complete}
          max={progress.size}
          customValue={`${Math.round(progress.complete / 1024 / 1024)} / ${Math.round(progress.size / 1024 / 1024)} MiB`}
        />
      ) : null}

      <div className="rounded-lg border border-kumo-hairline bg-kumo-base px-4 py-3.5">
        <StepList items={steps} />
      </div>

      {events.length > 0 ? (
        <Collapsible.Root open={showDetails} onOpenChange={onShowDetailsChange}>
          <Collapsible.Trigger className="inline-flex items-center gap-1 rounded px-1 py-0.5 text-xs text-kumo-subtle transition-colors hover:bg-kumo-tint hover:text-kumo-default">
            {showDetails ? <CaretDownIcon className="size-3.5" /> : <CaretRightIcon className="size-3.5" />}
            <span>Details ({events.length})</span>
          </Collapsible.Trigger>
          <Collapsible.Panel>
            <div className="mt-2 max-h-44 overflow-y-auto rounded-lg border border-kumo-hairline bg-kumo-recessed px-3 py-2 font-mono text-xs text-kumo-subtle">
              {events.map((event) => (
                <div key={event.id} className="flex gap-2 py-0.5 leading-snug">
                  <span className="shrink-0 text-kumo-inactive tabular-nums">{formatTimeHMS(event.reported_at)}</span>
                  <span className="shrink-0 text-kumo-default">{event.phase}</span>
                  <span className="min-w-0 break-words">{event.error || event.message || ""}</span>
                </div>
              ))}
            </div>
          </Collapsible.Panel>
        </Collapsible.Root>
      ) : null}
    </div>
  );
}

export function NodeUpdateDialog({
  request,
  node,
  release,
  initialComponents,
  initialOperation,
  onClose
}: {
  request: AdminRequest;
  node: AdminNode;
  release: AdminRelease;
  initialComponents?: UpdateComponent[];
  initialOperation?: NodeOperation;
  onClose: () => void;
}) {
  const agentOutdated = !versionsEqual(node.agent_version, release.agent_version);
  const singBoxOutdated = !versionsEqual(node.sing_box_version, release.sing_box_version);
  const agentSupported = node.capabilities?.includes("update.agent.v1") ?? false;
  const singBoxSupported = node.capabilities?.includes("update.sing_box.v1") ?? false;
  const defaults = initialComponents ?? [
    ...(agentOutdated && agentSupported ? (["agent"] as UpdateComponent[]) : []),
    ...(singBoxOutdated && singBoxSupported ? (["sing_box"] as UpdateComponent[]) : [])
  ];
  const [components, setComponents] = useState<UpdateComponent[]>(defaults);
  const [operationID, setOperationID] = useState(initialOperation?.id ?? "");
  const [showDetails, setShowDetails] = useState(false);

  const operationQuery = useQuery({
    queryKey: adminKeys.nodeOperation(node.name, operationID),
    queryFn: () =>
      request<NodeOperationDetail>(
        `/api/admin/nodes/${encodeURIComponent(node.id)}/operations/${encodeURIComponent(operationID)}`
      ),
    enabled: operationID !== "",
    refetchInterval: (query) =>
      terminalOperationStatuses.has(query.state.data?.operation.status ?? "") ? false : 2000
  });
  const mutation = useAdminMutation<UpdateComponent[], NodeOperation>(
    request,
    (req, selected) =>
      req(`/api/admin/nodes/${encodeURIComponent(node.id)}/updates`, {
        method: "POST",
        body: JSON.stringify({
          components: selected,
          idempotency_key: idempotencyKey(`node-update:${node.name}`)
        })
      }),
    { onSuccess: (operation) => setOperationID(operation.id), toastError: false }
  );
  const cancelMutation = useAdminMutation<void, NodeOperation>(
    request,
    (req) =>
      req(`/api/admin/nodes/${encodeURIComponent(node.id)}/operations/${encodeURIComponent(operationID)}/cancel`, {
        method: "POST"
      }),
    { toastError: false }
  );

  // The first poll has not returned right after a successful submit. Fall back
  // to the mutation's own response so the form (and its enabled submit button)
  // never reappears in that gap — idempotencyKey() mints a fresh UUID per call,
  // so a second click would enqueue a second operation instead of deduplicating.
  const detail = operationQuery.data ??
    (mutation.data && mutation.data.id === operationID ? { operation: mutation.data, events: [] } : null) ??
    (initialOperation && operationID === initialOperation.id ? { operation: initialOperation, events: [] } : null);
  const terminal = detail ? terminalOperationStatuses.has(detail.operation.status) : false;
  const canSubmit = components.length > 0 && !mutation.isPending;

  function toggle(component: UpdateComponent, checked: boolean) {
    setComponents((current) =>
      checked ? [...new Set([...current, component])] : current.filter((value) => value !== component)
    );
  }

  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="mb-4 flex items-center gap-2 text-lg font-semibold text-kumo-default">
          <CountryFlag code={node.country_code} size="xs" />
          <span>Update {node.name}</span>
        </Dialog.Title>

        {mutation.isError ? <Banner variant="error" title={mutation.error.message} className="mb-4" /> : null}
        {cancelMutation.isError ? <Banner variant="error" title={cancelMutation.error.message} className="mb-4" /> : null}

        {detail ? (
          <OperationProgress
            detail={detail}
            showDetails={showDetails}
            onShowDetailsChange={setShowDetails}
          />
        ) : (
          <div className="flex flex-col gap-3">
            <Checkbox
              checked={components.includes("agent")}
              disabled={!agentOutdated || !agentSupported}
              onCheckedChange={(checked) => toggle("agent", checked)}
              label={
                <span className="inline-flex items-center gap-2">
                  Agent <span className="font-mono text-xs text-kumo-subtle">{node.agent_version || "unknown"}</span>
                  <ArrowRightIcon className="size-3.5 text-kumo-inactive" />
                  <span className="font-mono text-xs">{release.agent_version}</span>
                </span>
              }
            />
            <Checkbox
              checked={components.includes("sing_box")}
              disabled={!singBoxOutdated || !singBoxSupported}
              onCheckedChange={(checked) => toggle("sing_box", checked)}
              label={
                <span className="inline-flex items-center gap-2">
                  sing-box <span className="font-mono text-xs text-kumo-subtle">{node.sing_box_version || "unknown"}</span>
                  <ArrowRightIcon className="size-3.5 text-kumo-inactive" />
                  <span className="font-mono text-xs">{release.sing_box_version}</span>
                </span>
              }
            />
            {(agentOutdated && !agentSupported) || (singBoxOutdated && !singBoxSupported) ? (
              <Banner
                variant="alert"
                title="Manual upgrade required"
              />
            ) : null}
          </div>
        )}

        <div className="mt-5 flex items-center justify-between gap-2">
          <div>
            {detail && !terminal ? (
              <Button
                variant="secondary-destructive"
                loading={cancelMutation.isPending}
                disabled={detail.operation.cancel_requested}
                onClick={() => cancelMutation.mutate()}
              >
                {detail.operation.cancel_requested ? "Cancelling…" : "Cancel update"}
              </Button>
            ) : null}
          </div>
          <div className="flex items-center gap-2">
            <Button variant="secondary" onClick={onClose}>
              {!detail ? "Cancel" : terminal ? "Done" : "Run in background"}
            </Button>
            {!detail ? (
              <Button
                icon={DownloadSimpleIcon}
                loading={mutation.isPending}
                disabled={!canSubmit}
                onClick={() => mutation.mutate(components)}
              >
                Update
              </Button>
            ) : detail.operation.status === "failed" || detail.operation.status === "expired" ? (
              <Button
                icon={DownloadSimpleIcon}
                loading={mutation.isPending}
                disabled={!canSubmit}
                onClick={() => {
                  setOperationID("");
                  mutation.mutate(components);
                }}
              >
                Retry
              </Button>
            ) : null}
          </div>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}

export function UpdateAllDialog({
  request,
  release,
  initialCampaign,
  onClose
}: {
  request: AdminRequest;
  release: AdminRelease;
  initialCampaign?: NodeUpdateCampaignDetail;
  onClose: () => void;
}) {
  const [components, setComponents] = useState<UpdateComponent[]>(["agent", "sing_box"]);
  const [batchSize, setBatchSize] = useState("2");
  const [campaignID, setCampaignID] = useState(initialCampaign?.campaign.id ?? "");
  const campaignQuery = useQuery({
    queryKey: adminKeys.nodeUpdateCampaign(campaignID),
    queryFn: () => request<NodeUpdateCampaignDetail>(`/api/admin/node-update-campaigns/${encodeURIComponent(campaignID)}`),
    enabled: campaignID !== "",
    refetchInterval: (query) =>
      terminalCampaignStatuses.has(query.state.data?.campaign.status ?? "") ? false : 2000
  });
  const mutation = useAdminMutation<void, NodeUpdateCampaignDetail>(
    request,
    (req) =>
      req("/api/admin/node-updates/bulk", {
        method: "POST",
        body: JSON.stringify({
          components,
          batch_size: Number(batchSize),
          idempotency_key: idempotencyKey("update-all")
        })
      }),
    { onSuccess: (detail) => setCampaignID(detail.campaign.id), toastError: false }
  );
  const cancelMutation = useAdminMutation<void, NodeUpdateCampaignDetail>(
    request,
    (req) => req(`/api/admin/node-update-campaigns/${encodeURIComponent(campaignID)}/cancel`, { method: "POST" }),
    { toastError: false }
  );
  const resumeMutation = useAdminMutation<void, NodeUpdateCampaignDetail>(
    request,
    (req) => req(`/api/admin/node-update-campaigns/${encodeURIComponent(campaignID)}/resume`, { method: "POST" }),
    { toastError: false }
  );
  // As in NodeUpdateDialog: the mutation response covers the gap before the
  // first poll returns, so the rollout cannot be started twice.
  const detail =
    campaignQuery.data ??
    (mutation.data && mutation.data.campaign.id === campaignID ? mutation.data : null) ??
    initialCampaign ??
    null;
  const completed = detail?.members.filter((member) => member.status === "succeeded" || member.status === "skipped").length ?? 0;
  const terminal = detail ? terminalCampaignStatuses.has(detail.campaign.status) : false;
  const grouped = useMemo(() => {
    const groups = new Map<number, NonNullable<typeof detail>["members"]>();
    for (const member of detail?.members ?? []) {
      const current = groups.get(member.batch_number) ?? [];
      current.push(member);
      groups.set(member.batch_number, current);
    }
    return [...groups.entries()];
  }, [detail]);

  function toggle(component: UpdateComponent, checked: boolean) {
    setComponents((current) =>
      checked ? [...new Set([...current, component])] : current.filter((value) => value !== component)
    );
  }

  return (
    <Dialog.Root open onOpenChange={(open) => (open ? undefined : onClose())}>
      <Dialog size="xl" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <Dialog.Title className="mb-4 text-lg font-semibold text-kumo-default">Update all nodes</Dialog.Title>

        {mutation.isError ? <Banner variant="error" title={mutation.error.message} className="mb-4" /> : null}
        {cancelMutation.isError ? <Banner variant="error" title={cancelMutation.error.message} className="mb-4" /> : null}
        {resumeMutation.isError ? <Banner variant="error" title={resumeMutation.error.message} className="mb-4" /> : null}

        {detail ? (
          <div className="flex flex-col gap-4">
            {detail.campaign.status === "paused" ? (
              <Banner
                variant="error"
                icon={<WarningCircleIcon weight="fill" />}
                title="Rollout paused"
                description={detail.campaign.error || "A node failed. Later batches were not released."}
              />
            ) : detail.campaign.status === "succeeded" ? (
              <Banner
                icon={<CheckCircleIcon weight="fill" />}
                title="Rollout complete"
                description={`${detail.members.filter((member) => member.status === "succeeded").length} updated, ${detail.members.filter((member) => member.status === "skipped").length} skipped.`}
              />
            ) : null}
            <Meter
              label={`Batch ${Math.max(detail.campaign.current_batch, 0)} · ${detail.campaign.status}`}
              value={completed}
              max={Math.max(detail.members.length, 1)}
              customValue={`${completed} / ${detail.members.length} nodes`}
            />
            <div className="max-h-80 overflow-auto rounded-lg border border-kumo-line">
              <Table>
                <Table.Header variant="compact">
                  <Table.Row>
                    <Table.Head>Batch</Table.Head>
                    <Table.Head>Node</Table.Head>
                    <Table.Head>Components</Table.Head>
                    <Table.Head>Status</Table.Head>
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {grouped.flatMap(([batch, members]) =>
                    members.map((member) => (
                      <Table.Row key={member.node_id}>
                        <Table.Cell className="text-kumo-subtle">{batch === 0 ? "Canary" : batch}</Table.Cell>
                        <Table.Cell className="font-medium text-kumo-default">{member.node_name}</Table.Cell>
                        <Table.Cell className="text-kumo-subtle">{member.kind.replace("update.", "").replace("bundle", "agent + sing-box")}</Table.Cell>
                        <Table.Cell>
                          <StatusBadge tone={statusTone(member.status)}>{member.status}</StatusBadge>
                          {member.error ? <span className="ml-2 text-xs text-kumo-danger">{member.error}</span> : null}
                        </Table.Cell>
                      </Table.Row>
                    ))
                  )}
                </Table.Body>
              </Table>
            </div>
          </div>
        ) : (
          <div className="flex flex-col gap-4">
            <Checkbox
              checked={components.includes("agent")}
              onCheckedChange={(checked) => toggle("agent", checked)}
              label={`Agent → ${release.agent_version}`}
            />
            <Checkbox
              checked={components.includes("sing_box")}
              onCheckedChange={(checked) => toggle("sing_box", checked)}
              label={`sing-box → ${release.sing_box_version}`}
            />
            <Select
              label="Batch size"
              hideLabel={false}
              className="w-40"
              value={batchSize}
              onValueChange={(value) => setBatchSize(value ?? "2")}
              items={{ "1": "1 node", "2": "2 nodes" }}
            />
          </div>
        )}

        <div className="mt-5 flex items-center justify-between gap-2">
          <div>
            {detail && !terminal && detail.campaign.status !== "paused" ? (
              <Button
                variant="secondary-destructive"
                loading={cancelMutation.isPending}
                onClick={() => cancelMutation.mutate()}
              >
                Cancel rollout
              </Button>
            ) : null}
          </div>
          <div className="flex items-center gap-2">
            <Button variant="secondary" onClick={onClose}>
              {!detail ? "Cancel" : terminal ? "Done" : "Run in background"}
            </Button>
            {!detail ? (
              <Button
                loading={mutation.isPending}
                disabled={components.length === 0}
                onClick={() => mutation.mutate()}
              >
                Start rollout
              </Button>
            ) : detail.campaign.status === "paused" ? (
              <Button loading={resumeMutation.isPending} onClick={() => resumeMutation.mutate()}>
                Retry failed batch
              </Button>
            ) : null}
          </div>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}

export function versionsEqual(actual?: string, expected?: string) {
  const normalize = (value?: string) => value?.match(/v?\d+\.\d+\.\d+(?:-[0-9a-z.-]+)?(?:\+[0-9a-z.-]+)?/i)?.[0]?.replace(/^v/i, "") ?? "";
  const a = normalize(actual);
  const b = normalize(expected);
  return a !== "" && b !== "" && a === b;
}
