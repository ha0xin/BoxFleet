import { describe, expect, it } from "vitest";

import type { AdminNode, NodeAddress, NodeNetwork } from "@/types";
import {
  canonicalizeIPv6,
  collectNodeAddresses,
  formatCompactAddress,
  hasObservedIPv4Mismatch,
  isPublicRoutableIP
} from "./node-ip-strip";

function sampleNode(overrides: Partial<AdminNode> = {}): AdminNode {
  return {
    id: "n-1",
    name: "edge-1",
    public_host: "154.64.232.224",
    status: "active",
    sing_box_version: "1.14.2",
    last_seen_at: new Date().toISOString(),
    deleted_at: "",
    ...overrides
  };
}

function nic(overrides: Partial<NodeAddress> & { address: string }): NodeAddress {
  return {
    family: overrides.address.includes(":") ? 6 : 4,
    prefix_length: overrides.address.includes(":") ? 64 : 24,
    interface: "eth0",
    interface_index: 2,
    interface_up: true,
    scope: "global",
    flags_known: true,
    temporary: false,
    deprecated: false,
    tentative: false,
    dad_failed: false,
    ...overrides
  };
}

describe("canonicalizeIPv6", () => {
  it("normalizes expanded, uppercase, and bracketed IPv6 into RFC 5952 canonical form", () => {
    expect(canonicalizeIPv6("2401:b60:14:0000:0000:0000:c9cf:759e")).toBe("2401:b60:14::c9cf:759e");
    expect(canonicalizeIPv6("[2401:0B60:0014::C9CF:759E]")).toBe("2401:b60:14::c9cf:759e");
    expect(canonicalizeIPv6("2001:db8:0:1:1:1:1:1")).toBe("2001:db8:0:1:1:1:1:1");
    expect(canonicalizeIPv6("0:0:0:0:0:0:0:1")).toBe("::1");
    expect(canonicalizeIPv6("example.com:443")).toBeNull();
  });
});

describe("isPublicRoutableIP", () => {
  it("accepts public IPv4 and IPv6 addresses", () => {
    expect(isPublicRoutableIP("154.64.232.224")).toBe(true);
    expect(isPublicRoutableIP("2605:52c0:2:72f9:be24:11ff:fe64:73e7")).toBe(true);
  });

  it("rejects loopback, RFC1918, CGNAT, link-local, and ULA addresses", () => {
    expect(isPublicRoutableIP("127.0.0.1")).toBe(false);
    expect(isPublicRoutableIP("10.10.3.210")).toBe(false);
    expect(isPublicRoutableIP("172.17.0.1")).toBe(false);
    expect(isPublicRoutableIP("192.168.1.171")).toBe(false);
    expect(isPublicRoutableIP("100.64.20.83")).toBe(false);
    expect(isPublicRoutableIP("::1")).toBe(false);
    expect(isPublicRoutableIP("fe80::be24:11ff:fe1d:cc35")).toBe(false);
    expect(isPublicRoutableIP("fd00::1")).toBe(false);
  });
});

describe("formatCompactAddress", () => {
  it("middle-truncates long IPv6 addresses while keeping IPv4 intact", () => {
    expect(formatCompactAddress("154.64.232.224")).toBe("154.64.232.224");
    expect(formatCompactAddress("2605:52c0:2:72f9:be24:11ff:fe64:73e7")).toBe("2605:52c0…73e7");
  });
});

describe("collectNodeAddresses", () => {
  it("deduplicates uncompressed vs compressed IPv6 (hytron) and marks verified configured IPs green", () => {
    const now = new Date().toISOString();
    const node = sampleNode({
      name: "hytron",
      public_host: "45.196.220.26",
      hosts: [
        { id: "h1", host: "45.196.220.26", tag: "v4", selected: true },
        { id: "h2", host: "2401:b60:14:0000:0000:0000:c9cf:759e", tag: "v6", selected: true }
      ]
    });
    const network: NodeNetwork = {
      revision: 10,
      address_count: 4,
      collected_at: now,
      received_at: now,
      attempted_at: now,
      error: "",
      stale: false,
      observed_ips: [
        { address: "2401:b60:14::c9cf:759e", family: 6, source: "cloudflare", observed_at: now, stale: false }
      ],
      addresses: [
        nic({ address: "127.0.0.1", prefix_length: 8, interface: "lo", scope: "host" }),
        nic({ address: "45.196.220.26", prefix_length: 25 }),
        nic({ address: "2401:b60:14::c9cf:759e", prefix_length: 48 }),
        nic({ address: "172.17.0.1", prefix_length: 16, interface: "docker0" })
      ]
    };

    const entries = collectNodeAddresses(node, network);
    expect(entries).toHaveLength(2);
    expect(entries.map((e) => e.address)).toEqual(["45.196.220.26", "2401:b60:14::c9cf:759e"]);
    expect(entries[0].sources.map((s) => s.kind)).toEqual(["configured", "interface"]);
    expect(entries[1].sources.map((s) => s.kind)).toEqual(["configured", "observed", "interface"]);
    expect(entries[0].verification).toBe("verified");
    expect(entries[1].verification).toBe("verified");
  });

  it("marks configured IP yellow when missing from NIC/observed or when interface flags are abnormal", () => {
    const now = new Date().toISOString();
    const node = sampleNode({
      public_host: "1.1.1.1",
      hosts: [
        { id: "h1", host: "1.1.1.1", tag: "missing", selected: true },
        { id: "h2", host: "2a0a:d687:f004::c", tag: "v6", selected: false }
      ]
    });
    const network: NodeNetwork = {
      revision: 5,
      address_count: 2,
      collected_at: now,
      received_at: now,
      attempted_at: now,
      error: "",
      stale: false,
      observed_ips: [{ address: "8.8.8.8", family: 4, source: "direct", observed_at: now, stale: false }],
      addresses: [
        nic({ address: "8.8.8.8" }),
        nic({ address: "2a0a:d687:f004::c", deprecated: true })
      ]
    };

    const entries = collectNodeAddresses(node, network);
    const missing = entries.find((e) => e.address === "1.1.1.1")!;
    const deprecated = entries.find((e) => e.address === "2a0a:d687:f004::c")!;
    const unconfigured = entries.find((e) => e.address === "8.8.8.8")!;

    expect(missing.verification).toBe("warning");
    expect(deprecated.verification).toBe("warning");
    expect(unconfigured.verification).toBe("none");
  });

  it("keeps distinct observed IPv6 neutral alongside configured IPv4 and suppresses stale flag on disabled nodes", () => {
    const now = new Date().toISOString();
    const node = sampleNode({
      status: "disabled",
      public_host: "179.255.137.119",
      network: {
        revision: 1,
        address_count: 2,
        collected_at: now,
        received_at: now,
        attempted_at: now,
        error: "",
        stale: true,
        observed_ips: [
          { address: "2605:52c0:2:72f9:be24:11ff:fe64:73e7", family: 6, source: "cloudflare", observed_at: now, stale: true }
        ]
      }
    });

    const entries = collectNodeAddresses(node);
    expect(entries.map((e) => e.address)).toEqual([
      "179.255.137.119",
      "2605:52c0:2:72f9:be24:11ff:fe64:73e7"
    ]);
    expect(entries[0].verification).toBe("none");
    expect(entries[1].verification).toBe("none");
    expect(entries[1].sources[0].stale).toBe(false);
    expect(entries[1].sources[0].detail).not.toContain("stale");
  });

  it("detects fresh observed IPv4 mismatch against configured IPv4", () => {
    const now = new Date().toISOString();
    const entries = collectNodeAddresses(
      sampleNode({
        public_host: "1.1.1.1",
        network: {
          revision: 1,
          address_count: 1,
          collected_at: now,
          received_at: now,
          attempted_at: now,
          error: "",
          stale: false,
          observed_ips: [{ address: "8.8.8.8", family: 4, source: "direct", observed_at: now, stale: false }]
        }
      })
    );
    expect(hasObservedIPv4Mismatch(entries)).toBe(true);
    expect(entries[0].verification).toBe("warning");
  });
});
