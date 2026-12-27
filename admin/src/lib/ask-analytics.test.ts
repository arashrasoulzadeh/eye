import { describe, expect, it } from "vitest";
import { validateAskAnswer } from "./ask-analytics";

const request = { tenant: "tenant-a", from: 0, to: 3600000, question: 'How many sessions had "view"?' };
const answer = { tenant_id: "tenant-a", from_ts: 0, to_ts: 3600000, kind: "sessions", event: "view", count: 2 };

describe("validateAskAnswer", () => {
  it("preserves valid English and Persian answers including zero", () => {
    expect(validateAskAnswer(answer, request)).toEqual(answer);
    const persian = { ...answer, kind: "events", count: 0 };
    expect(validateAskAnswer(persian, { ...request, question: ' چند رویداد با نام "view"؟ ' })).toEqual(persian);
  });

  it.each([
    null, [], {}, { ...answer, tenant_id: "tenant-b" }, { ...answer, from_ts: 1 },
    { ...answer, to_ts: 3600001 }, { ...answer, kind: "events" }, { ...answer, event: "other" },
    { ...answer, count: -1 }, { ...answer, count: 0.5 }, { ...answer, count: "2" },
    { ...answer, count: Infinity }, { ...answer, count: Number.MAX_SAFE_INTEGER + 1 },
    { ...answer, kind: "unsupported" }, { ...answer, event: null }, { ...answer, event: "" },
    { ...answer, event: "\n" }, { ...answer, event: 'view"?' },
  ].map(value => [value]))("rejects malformed or mismatched answer %j", (value) => {
    expect(validateAskAnswer(value, request)).toBeNull();
  });

  it("matches the server whitespace contract", () => {
    const event = "\ufeff";
    expect(validateAskAnswer({ ...answer, event }, { ...request, question: 'How many sessions had "\ufeff"?' }))
      .toEqual({ ...answer, event });
    expect(validateAskAnswer(answer, { ...request, question: "\ufeff" + request.question })).toBeNull();
  });
});

describe("identified user counts", () => {
  it("accepts scope-wide counts only for their exact supported questions", () => {
    const result = { ...answer, kind: "sessions", event: "" };
    expect(validateAskAnswer(result, { ...request, question: "How many sessions were active?" })).toEqual(result);
    expect(validateAskAnswer(result, request)).toBeNull();
    expect(validateAskAnswer({ ...result, kind: "events" }, { ...request, question: "How many sessions were active?" })).toBeNull();
  });
  const result = { ...answer, kind: "users", count: 0 };
  const english = 'How many identified users had "view"?';
  const persian = 'چند کاربر دارای شناسه رویداد "view" داشتند؟';
  it.each([english, persian])("accepts the exact user question %s", question => {
    expect(validateAskAnswer(result, { ...request, question })).toEqual(result);
    expect(validateAskAnswer(answer, { ...request, question })).toBeNull();
  });
  it("rejects a user count for a session question or another event", () => {
    expect(validateAskAnswer(result, request)).toBeNull();
    expect(validateAskAnswer({ ...result, event: "other" }, { ...request, question: english })).toBeNull();
    expect(validateAskAnswer(result, { ...request, question: 'How many users had "view"?' })).toBeNull();
  });
});

describe("events per session", () => {
  const question = "What was the average number of events per session?";
  const result = { ...answer, kind: "events_per_session", event: "", count: 3, sessions: 2 };
  it("accepts scoped numerator and denominator for the matching question", () => {
    expect(validateAskAnswer(result, { ...request, question })).toEqual(result);
    expect(validateAskAnswer(result, { ...request, question: "میانگین تعداد رویداد در هر نشست چقدر بود؟" })).toEqual(result);
  });
  it("rejects invalid denominators and mismatched questions", () => {
    expect(validateAskAnswer({ ...result, sessions: 0 }, { ...request, question })).toBeNull();
    expect(validateAskAnswer({ ...result, sessions: -1 }, { ...request, question })).toBeNull();
    expect(validateAskAnswer(result, request)).toBeNull();
    expect(validateAskAnswer({ ...result, count: 0, sessions: 0 }, { ...request, question })).toEqual({ ...result, count: 0, sessions: 0 });
  });
});
