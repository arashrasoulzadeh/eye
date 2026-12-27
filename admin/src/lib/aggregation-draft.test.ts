import { describe, expect, it } from "vitest";
import { validateAggregationDraft } from "./aggregation-draft";

describe("aggregation draft", () => {
  it("requires an event name in an object and a supported window", () => {
    expect(validateAggregationDraft('{"event_name":"click"}', "1h")).toBeNull();
    expect(validateAggregationDraft("{", "1h")).toBe("Rule must be valid JSON.");
    expect(validateAggregationDraft("[]", "1h")).toBe("Rule must include a nonempty event_name.");
    expect(validateAggregationDraft('{"event_name":""}', "1h")).toBe("Rule must include a nonempty event_name.");
    expect(validateAggregationDraft('{"event_name":"click"}', "2h")).toBe("Choose a supported window.");
  });
});
