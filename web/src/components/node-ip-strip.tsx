import { useEffect, useRef, useState } from "react";
import {
  CheckCircleIcon,
  CheckIcon,
  GlobeIcon,
  HardDrivesIcon,
  SlidersHorizontalIcon,
  WarningIcon
} from "@phosphor-icons/react";
import { Tooltip } from "@cloudflare/kumo";

import type { AdminNode, NodeAddress, NodeNetwork } from "@/types";
import { formatRelativeTime } from "@/pages/operations-common";
import { CountryFlag } from "./country-flag";

export type NodeAddressSourceKind = "configured" | "observed" | "interface";

export type NodeAddressVerification = "verified" | "warning" | "none";

export type NodeAddressSource = {
  kind: NodeAddressSourceKind;
  label: string;
  detail?: string;
  stale?: boolean;
  /** True when an interface source has unhealthy flags (down, DAD failed, tentative, deprecated). */
  unhealthy?: boolean;
};

export type UnifiedNodeAddress = {
  address: string;
  family: 4 | 6 | "host";
  selected: boolean;
  configured: boolean;
  verification: NodeAddressVerification;
  verificationReason?: string;
  sources: NodeAddressSource[];
};

const IPV4_RE = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/;
const HEX_GROUP_RE = /^[0-9a-f]{1,4}$/;

/**
 * Parses an IPv6 literal (with optional `[...]` brackets) and returns its
 * RFC 5952 canonical compressed form, or `null` if the input is not valid IPv6.
 */
export function canonicalizeIPv6(raw: string): string | null {
  let s = raw.trim().toLowerCase();
  if (s.startsWith("[") && s.endsWith("]")) {
    s = s.slice(1, -1);
  }
  const zoneIdx = s.indexOf("%");
  if (zoneIdx !== -1) {
    s = s.slice(0, zoneIdx);
  }
  if (!s.includes(":")) return null;

  // Handle optional embedded IPv4 tail (e.g. ::ffff:192.0.2.128)
  const lastColon = s.lastIndexOf(":");
  const tail = s.slice(lastColon + 1);
  if (tail.includes(".")) {
    const m = IPV4_RE.exec(tail);
    if (!m) return null;
    const octets = m.slice(1).map(Number);
    if (octets.some((n) => n < 0 || n > 255)) return null;
    const hi = ((octets[0] << 8) | octets[1]).toString(16);
    const lo = ((octets[2] << 8) | octets[3]).toString(16);
    s = `${s.slice(0, lastColon + 1)}${hi}:${lo}`;
  }

  const parts = s.split("::");
  if (parts.length > 2) return null;

  let groups: number[];
  if (parts.length === 2) {
    const left = parts[0] ? parts[0].split(":") : [];
    const right = parts[1] ? parts[1].split(":") : [];
    const missing = 8 - (left.length + right.length);
    if (missing < 1) return null;
    if (!left.every((g) => HEX_GROUP_RE.test(g)) || !right.every((g) => HEX_GROUP_RE.test(g))) {
      return null;
    }
    groups = [
      ...left.map((g) => parseInt(g, 16)),
      ...Array<number>(missing).fill(0),
      ...right.map((g) => parseInt(g, 16))
    ];
  } else {
    const rawGroups = parts[0].split(":");
    if (rawGroups.length !== 8 || !rawGroups.every((g) => HEX_GROUP_RE.test(g))) {
      return null;
    }
    groups = rawGroups.map((g) => parseInt(g, 16));
  }

  // RFC 5952 §4.2: compress the longest run of >= 2 zero groups (leftmost wins ties).
  let bestStart = -1;
  let bestLen = 1;
  let curStart = -1;
  for (let i = 0; i <= 8; i++) {
    if (i < 8 && groups[i] === 0) {
      if (curStart === -1) curStart = i;
    } else if (curStart !== -1) {
      const len = i - curStart;
      if (len > bestLen) {
        bestStart = curStart;
        bestLen = len;
      }
      curStart = -1;
    }
  }

  const hex = groups.map((n) => n.toString(16));
  if (bestStart === -1) {
    return hex.join(":");
  }
  const head = hex.slice(0, bestStart).join(":");
  const rest = hex.slice(bestStart + bestLen).join(":");
  return `${head}::${rest}`;
}

export function normalizeAddress(raw: string): { canonical: string; family: 4 | 6 | "host" } {
  const trimmed = raw.trim();
  const v6 = canonicalizeIPv6(trimmed);
  if (v6 !== null) {
    return { canonical: v6, family: 6 };
  }
  const v4 = IPV4_RE.exec(trimmed);
  if (v4) {
    const octets = v4.slice(1).map(Number);
    if (octets.every((n) => n >= 0 && n <= 255)) {
      return { canonical: octets.join("."), family: 4 };
    }
  }
  return { canonical: trimmed.replace(/\.$/, ""), family: "host" };
}

export function addressFamily(address: string): 4 | 6 | "host" {
  return normalizeAddress(address).family;
}

/**
 * Returns true when an IP string is globally routable (excludes loopback,
 * RFC1918 private networks, CGNAT 100.64/10, link-local, ULA, and multicast).
 */
export function isPublicRoutableIP(address: string): boolean {
  const { canonical, family } = normalizeAddress(address);
  if (family === 4) {
    const [a, b] = canonical.split(".").map(Number);
    if (a === 0 || a === 10 || a === 127) return false;
    if (a === 100 && b >= 64 && b <= 127) return false; // RFC 6598 CGNAT
    if (a === 169 && b === 254) return false; // Link-local
    if (a === 172 && b >= 16 && b <= 31) return false; // RFC 1918
    if (a === 192 && b === 168) return false; // RFC 1918
    if (a >= 224) return false; // Multicast / reserved
    return true;
  }
  if (family === 6) {
    if (canonical === "::" || canonical === "::1") return false;
    if (
      canonical.startsWith("fe8") ||
      canonical.startsWith("fe9") ||
      canonical.startsWith("fea") ||
      canonical.startsWith("feb")
    ) {
      return false; // fe80::/10 link-local
    }
    if (canonical.startsWith("fc") || canonical.startsWith("fd")) return false; // fc00::/7 ULA
    if (canonical.startsWith("ff")) return false; // ff00::/8 multicast
    return true;
  }
  return false;
}

/**
 * Middle-truncates long IPv6 addresses (e.g. `2605:52c0…73e7`) so chips and
 * single-line table cells stay compact while keeping both prefix and suffix
 * recognizable. IPv4 and short hostnames are returned unchanged.
 */
export function formatCompactAddress(address: string): string {
  const { canonical, family } = normalizeAddress(address);
  if (family === 6 && canonical.length > 18) {
    return `${canonical.slice(0, 9)}…${canonical.slice(-4)}`;
  }
  return canonical;
}

function interfaceProblemFlags(addr: NodeAddress): string[] {
  const flags: string[] = [];
  if (!addr.interface_up) flags.push("down");
  if (addr.dad_failed) flags.push("DAD failed");
  if (addr.tentative) flags.push("tentative");
  if (addr.deprecated) flags.push("deprecated");
  return flags;
}

/**
 * Merges configured hosts, web-observed public IPs, and globally routable NIC
 * addresses into one canonically deduplicated list, preserving every source and
 * computing verification status for configured IPs.
 */
export function collectNodeAddresses(
  node: AdminNode,
  network?: NodeNetwork | null
): UnifiedNodeAddress[] {
  const byKey = new Map<string, UnifiedNodeAddress>();
  const ensure = (raw: string): UnifiedNodeAddress | null => {
    const trimmed = raw.trim();
    if (!trimmed) return null;
    const { canonical, family } = normalizeAddress(trimmed);
    const key = canonical.toLowerCase();
    let entry = byKey.get(key);
    if (!entry) {
      entry = {
        address: canonical,
        family,
        selected: false,
        configured: false,
        verification: "none",
        sources: []
      };
      byKey.set(key, entry);
    }
    return entry;
  };

  // 1. Configured hosts (selected/default first)
  const configuredHosts =
    node.hosts && node.hosts.length > 0
      ? [...node.hosts].sort((a, b) => Number(b.selected) - Number(a.selected))
      : node.public_host
        ? [{ id: "primary", host: node.public_host, tag: "", selected: true }]
        : [];

  const primaryKey = node.public_host ? normalizeAddress(node.public_host).canonical.toLowerCase() : "";

  for (const h of configuredHosts) {
    const entry = ensure(h.host);
    if (!entry) continue;
    entry.configured = true;
    if (h.selected || entry.address.toLowerCase() === primaryKey) {
      entry.selected = true;
    }
    const details: string[] = [];
    if (h.selected && configuredHosts.length > 1) details.push("default");
    if (h.tag) details.push(h.tag);
    entry.sources.push({
      kind: "configured",
      label: "Configured host",
      detail: details.length > 0 ? details.join(" · ") : undefined
    });
  }

  // 2. Web-observed public IPs
  const observedIPs = network?.observed_ips ?? node.network?.observed_ips ?? [];
  const seenObserved = new Set<string>();
  const isDisabled = node.status === "disabled";
  for (const ip of observedIPs) {
    const { canonical } = normalizeAddress(ip.address);
    const dedupeKey = `${ip.source}|${canonical.toLowerCase()}`;
    if (seenObserved.has(dedupeKey)) continue;
    seenObserved.add(dedupeKey);
    const entry = ensure(canonical);
    if (!entry) continue;
    const stale = Boolean(ip.stale && !isDisabled);
    const timeText = ip.observed_at ? formatRelativeTime(ip.observed_at) : "";
    const detailParts = [timeText, stale ? "stale" : ""].filter(Boolean);
    entry.sources.push({
      kind: "observed",
      label: ip.source === "cloudflare" ? "Web request · Cloudflare" : "Web request · direct",
      detail: detailParts.length > 0 ? detailParts.join(" · ") : undefined,
      stale
    });
  }

  // 3. NIC-reported globally routable public addresses (plus any NIC match for an already-known address)
  const nicAddresses = network?.addresses ?? [];
  const seenNic = new Set<string>();
  for (const addr of nicAddresses) {
    const { canonical } = normalizeAddress(addr.address);
    const key = canonical.toLowerCase();
    if (!key) continue;
    const alreadyKnown = byKey.has(key);
    if (!alreadyKnown && (addr.scope !== "global" || !isPublicRoutableIP(canonical))) {
      continue;
    }
    const dedupeKey = `${addr.interface}|${key}|${addr.prefix_length}`;
    if (seenNic.has(dedupeKey)) continue;
    seenNic.add(dedupeKey);
    const entry = ensure(canonical);
    if (!entry) continue;
    const problems = interfaceProblemFlags(addr);
    entry.sources.push({
      kind: "interface",
      label: `Interface ${addr.interface}`,
      detail: `${canonical}/${addr.prefix_length}${problems.length > 0 ? ` · ${problems.join(", ")}` : ""}`,
      unhealthy: problems.length > 0
    });
  }

  const allEntries = Array.from(byKey.values());
  const hasNicInventory = Boolean(network && network.revision > 0);
  const configuredKeysByFamily: Record<4 | 6, Set<string>> = {
    4: new Set(allEntries.filter((e) => e.configured && e.family === 4).map((e) => e.address.toLowerCase())),
    6: new Set(allEntries.filter((e) => e.configured && e.family === 6).map((e) => e.address.toLowerCase()))
  };

  // Compute verification status for configured IP addresses.
  for (const entry of allEntries) {
    if (!entry.configured || entry.family === "host") continue;

    const family = entry.family;
    const observedSources = entry.sources.filter((s) => s.kind === "observed");
    const nicSources = entry.sources.filter((s) => s.kind === "interface");

    const hasHealthyObserved = observedSources.some((s) => !s.stale);
    const hasHealthyNic = nicSources.some((s) => !s.unhealthy);
    const problemNic = nicSources.find((s) => s.unhealthy);

    const freshObservedSameFamily = allEntries.filter(
      (e) => e.family === family && e.sources.some((s) => s.kind === "observed" && !s.stale)
    );
    const anyObservedSameFamily = allEntries.some(
      (e) => e.family === family && e.sources.some((s) => s.kind === "observed")
    );
    const hasConflictingObserved =
      observedSources.length === 0 &&
      freshObservedSameFamily.length > 0 &&
      freshObservedSameFamily.every((e) => !configuredKeysByFamily[family].has(e.address.toLowerCase()));

    if (problemNic) {
      entry.verification = "warning";
      entry.verificationReason = `${problemNic.label} reported an issue (${problemNic.detail ?? "abnormal state"})`;
    } else if (hasConflictingObserved) {
      entry.verification = "warning";
      entry.verificationReason = `Web requests arrived from a different IPv${family} address`;
    } else if (hasHealthyObserved || hasHealthyNic) {
      entry.verification = "verified";
      entry.verificationReason = "Confirmed by live node telemetry";
    } else if (observedSources.length > 0 && observedSources.every((s) => s.stale)) {
      entry.verification = "warning";
      entry.verificationReason = "Observed web source is stale and not confirmed by interfaces";
    } else if (hasNicInventory || anyObservedSameFamily) {
      entry.verification = "warning";
      entry.verificationReason = "Not found in reported interfaces or web requests";
    }
  }

  const rank = (entry: UnifiedNodeAddress): number => {
    if (entry.selected) return 0;
    if (entry.configured) return 1;
    const hasObserved = entry.sources.some((s) => s.kind === "observed");
    if (hasObserved) return entry.family === 4 ? 2 : 3;
    return entry.family === 4 ? 4 : 5;
  };

  return allEntries.sort((a, b) => rank(a) - rank(b));
}

export function hasObservedIPv4Mismatch(entries: UnifiedNodeAddress[]): boolean {
  const configuredV4 = new Set(
    entries.filter((e) => e.configured && e.family === 4).map((e) => e.address.toLowerCase())
  );
  if (configuredV4.size === 0) return false;
  const freshObservedV4 = entries.filter(
    (e) => e.family === 4 && e.sources.some((s) => s.kind === "observed" && !s.stale)
  );
  if (freshObservedV4.length === 0) return false;
  return freshObservedV4.every((e) => !configuredV4.has(e.address.toLowerCase()));
}

function SourceIcon({ kind }: { kind: NodeAddressSourceKind }) {
  switch (kind) {
    case "configured":
      return <SlidersHorizontalIcon className="size-3.5 shrink-0 text-kumo-subtle" />;
    case "observed":
      return <GlobeIcon className="size-3.5 shrink-0 text-kumo-subtle" />;
    case "interface":
      return <HardDrivesIcon className="size-3.5 shrink-0 text-kumo-subtle" />;
  }
}

function chipToneClasses(verification: NodeAddressVerification): string {
  switch (verification) {
    case "verified":
      return "border-kumo-success/40 bg-kumo-success-tint/70 text-kumo-success hover:bg-kumo-success-tint";
    case "warning":
      return "border-kumo-warning/50 bg-kumo-warning-tint/70 text-kumo-warning hover:bg-kumo-warning-tint";
    case "none":
      return "border-kumo-hairline bg-kumo-base text-kumo-default hover:border-kumo-line hover:bg-kumo-tint";
  }
}

function AddressTooltipBody({
  entry,
  copied
}: {
  entry: UnifiedNodeAddress;
  copied: boolean;
}) {
  return (
    <div className="flex max-w-xs flex-col gap-1.5 text-xs">
      <div className="break-all font-mono font-medium">{entry.address}</div>
      {entry.verification === "verified" ? (
        <div className="flex items-center gap-1.5 text-kumo-success">
          <CheckCircleIcon className="size-3.5 shrink-0" weight="fill" />
          <span>{entry.verificationReason}</span>
        </div>
      ) : entry.verification === "warning" ? (
        <div className="flex items-start gap-1.5 text-kumo-warning">
          <WarningIcon className="mt-0.5 size-3.5 shrink-0" weight="fill" />
          <span className="leading-snug">{entry.verificationReason}</span>
        </div>
      ) : null}
      <ul className="flex flex-col gap-1">
        {entry.sources.map((src, idx) => (
          <li key={`${src.kind}-${idx}`} className="flex items-start gap-1.5">
            <span className="mt-0.5">
              <SourceIcon kind={src.kind} />
            </span>
            <span className="min-w-0 leading-snug">
              <span>{src.label}</span>
              {src.detail ? (
                <span className="text-kumo-subtle"> · {src.detail}</span>
              ) : null}
            </span>
          </li>
        ))}
      </ul>
      <div className="text-[11px] text-kumo-subtle">
        {copied ? "Copied to clipboard" : "Click to copy"}
      </div>
    </div>
  );
}

export function NodeIPStrip({
  node,
  network,
  emptyLabel = "No addresses detected yet."
}: {
  node: AdminNode;
  network?: NodeNetwork | null;
  emptyLabel?: string;
}) {
  const entries = collectNodeAddresses(node, network);
  const [copiedAddr, setCopiedAddr] = useState<string | null>(null);
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
    };
  }, []);

  async function handleCopy(address: string) {
    try {
      await navigator.clipboard.writeText(address);
      setCopiedAddr(address);
      if (timerRef.current !== null) window.clearTimeout(timerRef.current);
      timerRef.current = window.setTimeout(() => setCopiedAddr(null), 1500);
    } catch {
      // Clipboard API unavailable in insecure context; ignore silently.
    }
  }

  if (entries.length === 0) {
    return <p className="text-sm text-kumo-subtle">{emptyLabel}</p>;
  }

  return (
    <div className="flex flex-wrap gap-2">
      {entries.map((entry) => {
        const copied = copiedAddr === entry.address;
        return (
          <Tooltip
            key={entry.address.toLowerCase()}
            side="top"
            content={<AddressTooltipBody entry={entry} copied={copied} />}
            render={
              <button
                type="button"
                onClick={() => { void handleCopy(entry.address); }}
                aria-label={`Copy ${entry.address}`}
                className={`inline-flex items-center gap-2 rounded-lg border px-3 py-1.5 text-left font-mono text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand ${chipToneClasses(entry.verification)}`}
              >
                <CountryFlag code={node.country_code} size="xs" showFallback />
                <span className="tabular-nums">{formatCompactAddress(entry.address)}</span>
                {copied ? <CheckIcon className="size-3.5 shrink-0 text-kumo-success" /> : null}
              </button>
            }
          />
        );
      })}
    </div>
  );
}

/**
 * Single-line host cell for the Nodes table: shows the primary public host plus
 * an inline `+N` indicator when additional distinct addresses exist, with hover
 * source attribution and click-through to the unified address dialog.
 */
export function NodeHostCell({
  node,
  onOpenAddresses
}: {
  node: AdminNode;
  onOpenAddresses: (node: AdminNode) => void;
}) {
  const entries = collectNodeAddresses(node);
  const primary = entries[0];
  const extraCount = Math.max(0, entries.length - 1);
  const hasWarning =
    node.status !== "disabled" &&
    (entries.some((e) => e.verification === "warning") || hasObservedIPv4Mismatch(entries));

  if (node.deleted_at) {
    const label = node.public_host ? formatCompactAddress(node.public_host) : "n/a";
    return (
      <span className="block truncate font-mono text-xs text-kumo-subtle" title={node.public_host || undefined}>
        {label}
      </span>
    );
  }

  const tooltipContent = (
    <div className="flex max-w-xs flex-col gap-1.5 text-xs">
      {entries.length > 0 ? (
        <ul className="flex flex-col gap-1.5">
          {entries.map((entry) => (
            <li key={entry.address.toLowerCase()} className="flex flex-col gap-0.5">
              <span className="break-all font-mono font-medium">{entry.address}</span>
              <span className="text-kumo-subtle">
                {entry.sources
                  .map((s) => (s.detail ? `${s.label} · ${s.detail}` : s.label))
                  .join(" / ")}
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <span className="text-kumo-subtle">No public host configured</span>
      )}
      <span className="text-[11px] text-kumo-subtle">Click to inspect all addresses</span>
    </div>
  );

  return (
    <Tooltip
      side="top"
      content={tooltipContent}
      render={
        <button
          type="button"
          onClick={() => onOpenAddresses(node)}
          aria-label={`View addresses for ${node.name}`}
          className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded px-1 -mx-1 py-0.5 text-left transition-colors hover:bg-kumo-tint focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-kumo-brand"
        >
          <span className="min-w-0 truncate font-mono text-xs text-kumo-default">
            {primary ? formatCompactAddress(primary.address) : "n/a"}
          </span>
          {extraCount > 0 ? (
            <span
              className={`shrink-0 rounded border px-1 py-0.5 font-mono text-[10px] leading-none tabular-nums ${
                hasWarning
                  ? "border-kumo-warning/50 bg-kumo-warning-tint/70 text-kumo-warning"
                  : "border-kumo-hairline bg-kumo-tint text-kumo-subtle"
              }`}
            >
              +{extraCount}
            </span>
          ) : null}
        </button>
      }
    />
  );
}
