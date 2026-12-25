import { expect, it } from "vitest";
import { createRequestGate } from "./request-gate";

it("allows only the latest request and invalidates outstanding work on scope changes", () => {
  const gate = createRequestGate();
  const first = gate.begin();
  const second = gate.begin();
  expect(gate.isCurrent(first)).toBe(false);
  expect(gate.isCurrent(second)).toBe(true);
  gate.invalidate();
  expect(gate.isCurrent(second)).toBe(false);
  expect(gate.isCurrent(gate.begin())).toBe(true);
});

it("keeps request sequences independent between resources", () => {
  const a = createRequestGate(), b = createRequestGate();
  const first = a.begin();
  b.begin();
  b.invalidate();
  expect(a.isCurrent(first)).toBe(true);
});
