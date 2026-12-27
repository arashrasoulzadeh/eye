import { describe, expect, it } from "vitest";
import { readReplayRecovery } from "./replay-recovery";

const operation = { tenant: "tenant-a", from: 100, to: 200, id: "0123456789abcdef0123456789abcdef", status: "uncertain" };
describe("readReplayRecovery", () => {
  it("restores the frozen scope and preserves unconfirmed responses", () => {
    expect(readReplayRecovery(JSON.stringify(operation))).toEqual(operation);
    expect(readReplayRecovery(JSON.stringify({ ...operation, status: "unconfirmed" }))?.status).toBe("unconfirmed");
  });
  it("rejects malformed or unsafe stored operations", () => {
    for (const value of [null, "", "{", JSON.stringify({ ...operation, id: "" }),
      JSON.stringify({ ...operation, tenant: "" }), JSON.stringify({ ...operation, to: 99 }),
      JSON.stringify({ ...operation, status: "done" }), JSON.stringify({ ...operation, from: -1 })]) {
      expect(readReplayRecovery(value)).toBeNull();
    }
  });
});
