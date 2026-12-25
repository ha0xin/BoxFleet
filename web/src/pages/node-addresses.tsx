import { useQuery } from "@tanstack/react-query";
import { Banner, Button, Dialog, Loader } from "@cloudflare/kumo";

import type { AdminNode } from "../types";
import { getNodeNetwork, useAdminApi } from "@/admin/api";
import { adminKeys, refreshIntervals } from "@/admin/query";
import { NodeIPStrip } from "@/components/node-ip-strip";
import { formatRelativeTime } from "./operations-common";

export function NodeAddressesDialog({ node, onClose }: { node: AdminNode; onClose: () => void }) {
  const { request } = useAdminApi();
  const query = useQuery({
    queryKey: adminKeys.nodeAddresses(node.id),
    queryFn: () => getNodeNetwork(request, node.id),
    staleTime: 0,
    refetchInterval: refreshIntervals.live
  });
  const network = query.data;

  return (
    <Dialog.Root open onOpenChange={(open) => { if (!open) onClose(); }}>
      <Dialog size="lg" className="max-h-[calc(100dvh-2rem)] overflow-y-auto p-6">
        <div className="mb-4 flex items-baseline justify-between gap-3">
          <Dialog.Title className="text-lg font-semibold text-kumo-default">
            IP addresses · {node.name}
          </Dialog.Title>
          {network?.received_at ? (
            <span className="shrink-0 text-xs text-kumo-subtle">
              Updated {formatRelativeTime(network.received_at)}
            </span>
          ) : null}
        </div>
        <div className="flex flex-col gap-4">
          {query.isError ? <Banner variant="error">{query.error.message}</Banner> : null}
          {network?.error ? (
            <Banner variant="error">
              Collection failed: {network.error}. Showing the last successful inventory.
            </Banner>
          ) : null}
          <NodeIPStrip node={node} network={network} />
          {query.isPending ? (
            <div className="flex items-center gap-2 text-xs text-kumo-subtle" role="status">
              <Loader size="sm" />
              <span>Loading interface addresses…</span>
            </div>
          ) : null}
          <div className="flex justify-end">
            <Button onClick={onClose}>Close</Button>
          </div>
        </div>
      </Dialog>
    </Dialog.Root>
  );
}
