import { describe, expect, it } from "vitest";

import type { NodeOperation, NodeOperationEvent } from "@/types";
import { buildOperationSteps } from "./node-update-dialogs";

function op(overrides: Partial<NodeOperation> = {}): NodeOperation {
  return {
    id: "op-1",
    node_id: "node-1",
    kind: "update.agent",
    status: "running",
    phase: "verifying",
    payload: {},
    result: {},
    idempotency_key: "k",
    required_capabilities: [],
    attempt: 1,
    cancel_requested: false,
    requested_at: "2026-12-25T14:00:00Z",
    updated_at: "2026-12-25T14:00:05Z",
    ...overrides
  };
}

function ev(phase: string, details: Record<string, unknown> = {}): NodeOperationEvent {
  return {
    id: `ev-${phase}-${Math.random()}`,
    operation_id: "op-1",
    attempt: 1,
    sequence: 1,
    status: "running",
    phase,
    details,
    result: {},
    reported_at: "2026-12-25T14:00:02Z"
  };
}

describe("buildOperationSteps", () => {
  it("tracks completed, active, and pending steps for update.agent", () => {
    const steps = buildOperationSteps(op({ kind: "update.agent", status: "running", phase: "verifying" }), [
      ev("starting"),
      ev("downloading", { size: 12 * 1024 * 1024 }),
      ev("verifying")
    ]);
    expect(steps.map((s) => [s.id, s.status, s.meta])).toEqual([
      ["download", "done", "12.0 MB"],
      ["verify", "active", undefined],
      ["install_agent", "pending", undefined],
      ["restart_agent", "pending", undefined]
    ]);
  });

  it("marks all steps done when operation succeeds", () => {
    const steps = buildOperationSteps(op({ kind: "update.bundle", status: "succeeded", phase: "completed" }), [
      ev("downloading", { size: 10 * 1024 * 1024 }),
      ev("installing_agent"),
      ev("agent_confirmed"),
      ev("downloading", { size: 50 * 1024 * 1024 }),
      ev("installing_sing_box")
    ]);
    expect(steps.every((s) => s.status === "done")).toBe(true);
    expect(steps[0].meta).toBe("10.0 MB");
    expect(steps[3].meta).toBe("50.0 MB");
  });

  it("highlights the exact failing step on error", () => {
    const steps = buildOperationSteps(
      op({ kind: "update.sing_box", status: "failed", phase: "verifying", error: "checksum mismatch" }),
      [ev("downloading"), ev("verifying")]
    );
    expect(steps.map((s) => s.status)).toEqual(["done", "error", "pending"]);
  });
});
