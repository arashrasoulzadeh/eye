import { describe, expect, it } from "vitest";
import { operationSummary } from "./operations-summary";

describe("operation summaries", () => {
  it("shows relevant fields without exposing payloads or credentials", () => {
    expect(operationSummary("deadLetters", { ID: "d1", URL: "https://secret.example", Payload: "private", Attempts: 3 }))
      .toEqual({ title: "d1", detail: "3" });
    expect(operationSummary("flags", { Key: "checkout", Enabled: false })).toEqual({ title: "checkout", detail: "Disabled" });
    expect(operationSummary("aggregations", { Name: "orders", OutputEvent: "order_total" }))
      .toEqual({ title: "orders", detail: "order_total" });
    expect(operationSummary("audit", { Action: "POST", Resource: "/alerts", BodySnippet: "secret" }))
      .toEqual({ title: "POST", detail: "/alerts" });
    expect(operationSummary("anomalies", { event_name: "click", count: 42, tenant_id: "a" }))
      .toEqual({ title: "click", detail: "a · 42" });
  });
});
