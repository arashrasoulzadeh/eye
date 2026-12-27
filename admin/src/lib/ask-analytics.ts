export type AskAnswer = {
  tenant_id: string;
  from_ts: number;
  to_ts: number;
  kind: "events" | "sessions" | "users" | "events_per_session";
  event: string;
  count: number;
  sessions?: number;
};

type AskRequest = { tenant: string; from: number; to: number; question: string };

// Validate the echoed scope and metric before presenting an answer. Only the
// server executes the question; this check never generates a database query.
export function validateAskAnswer(value: unknown, request: AskRequest): AskAnswer | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null;
  const result = value as Record<string, unknown>;
  const { tenant_id, from_ts, to_ts, kind, event, count } = result;
  if (tenant_id !== request.tenant || from_ts !== request.from || to_ts !== request.to ||
      (kind !== "events" && kind !== "sessions" && kind !== "users" && kind !== "events_per_session") || typeof event !== "string" ||
      (event !== "" && !/[^\p{White_Space}]/u.test(event)) || /["\r\n\x00]/.test(event) ||
      typeof count !== "number" || !Number.isSafeInteger(count) || count < 0) return null;
  // Match Go strings.TrimSpace rather than JavaScript's BOM-trimming semantics.
  const question = request.question.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "");
  if (kind === "events_per_session") {
    const sessions = result.sessions;
    if (event !== "" || typeof sessions !== "number" || !Number.isSafeInteger(sessions) ||
        sessions < 0 || sessions > count || (sessions === 0 && count !== 0) ||
        !["What was the average number of events per session?", "میانگین تعداد رویداد در هر نشست چقدر بود؟"].includes(question)) return null;
    return { tenant_id: request.tenant, from_ts: request.from, to_ts: request.to, kind, event, count, sessions };
  }
  const allQuestions = kind === "events"
    ? ["How many events were recorded?", "چند رویداد ثبت شد؟"]
    : kind === "sessions"
      ? ["How many sessions were active?", "چند نشست فعال بود؟"]
      : ["How many identified users were active?", "چند کاربر دارای شناسه فعال بود؟"];
  const expected = event === "" ? allQuestions : kind === "events"
    ? [`How many events named "${event}"?`, `چند رویداد با نام "${event}"؟`]
    : kind === "sessions"
      ? [`How many sessions had "${event}"?`, `چند نشست دارای "${event}" بود؟`]
      : [`How many identified users had "${event}"?`, `چند کاربر دارای شناسه رویداد "${event}" داشتند؟`];
  if (!expected.includes(question)) return null;
  return { tenant_id: request.tenant, from_ts: request.from, to_ts: request.to, kind, event, count };
}
