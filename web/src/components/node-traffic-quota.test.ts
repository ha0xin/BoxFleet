import { describe, expect, it } from "vitest";

import {
  GIB,
  TIB,
  bytesToQuotaInput,
  localInputToRfc3339,
  quotaInputToBytes,
  rfc3339ToLocalInput
} from "./node-traffic-quota";

describe("node-traffic-quota helpers", () => {
  it("converts between bytes and GB/TB input cleanly", () => {
    expect(bytesToQuotaInput(0)).toEqual({ amount: "", unit: "GB" });
    expect(bytesToQuotaInput(500 * GIB)).toEqual({ amount: "500", unit: "GB" });
    expect(bytesToQuotaInput(2 * TIB)).toEqual({ amount: "2", unit: "TB" });
    expect(bytesToQuotaInput(1.5 * TIB)).toEqual({ amount: "1.5", unit: "TB" });

    expect(quotaInputToBytes("", "GB")).toBe(0);
    expect(quotaInputToBytes("500", "GB")).toBe(500 * GIB);
    expect(quotaInputToBytes("1.5", "TB")).toBe(Math.round(1.5 * TIB));
    expect(quotaInputToBytes("-10", "GB")).toBeNull();
    expect(quotaInputToBytes("abc", "TB")).toBeNull();
  });

  it("round-trips second-precision local datetime inputs with timezone offset", () => {
    const rfc = localInputToRfc3339("2026-12-15T14:32:19");
    expect(rfc).toMatch(/^2026-12-15T14:32:19(Z|[+-]\d{2}:\d{2})$/);
    expect(rfc3339ToLocalInput(rfc ?? "")).toBe("2026-12-15T14:32:19");

    // Minute-only values pad :00 seconds.
    const padded = localInputToRfc3339("2026-12-15T14:32");
    expect(padded).toMatch(/^2026-12-15T14:32:00(Z|[+-]\d{2}:\d{2})$/);

    expect(localInputToRfc3339("")).toBe("");
    expect(localInputToRfc3339("invalid")).toBeNull();
  });
});
