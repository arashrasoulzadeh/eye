"use client";
import { PageHeader, Section, ControlTextarea, Button } from "@/components/DesignSystem";

import { useState } from "react";
import Link from "next/link";

import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { useLanguage, translate } from "@/components/LanguageContext";

import { validateAskAnswer, type AskAnswer } from "@/lib/ask-analytics";

export default function AskAnalyticsPage() {
  const { tenantId, loading } = useTenant();
  const { from, to } = useTimeRange();
  const { language } = useLanguage();
  const t = (key: string) => translate(key, language);
  return (
    <div className="space-y-4">
      <Link href="/analytics" className="text-sm text-accent">
        {t("Analytics")}
      </Link>
      <PageHeader
        title={<>{t("Ask analytics")}</>}
        description={
          <>
            {t(
              "Ask a supported question about the selected tenant and time range. No external AI service is used.",
            )}
          </>
        }
      />
      {loading || !to ? (
        <p role="status">{t("Loading…")}</p>
      ) : !tenantId ? (
        <p>{t("Select tenant")}</p>
      ) : (
        <QuestionEditor key={JSON.stringify([tenantId, from, to])} tenant={tenantId} from={from} to={to} />
      )}
    </div>
  );
}

function QuestionEditor({ tenant, from, to }: { tenant: string; from: number; to: number }) {
  const { language } = useLanguage();
  const t = (key: string) => translate(key, language);
  const [question, setQuestion] = useState("");
  const [busy, setBusy] = useState(false);
  const [answer, setAnswer] = useState<AskAnswer>();
  const [error, setError] = useState("");
  const valid = from >= 0 && to >= from && to - from <= 31 * 86400000;
  async function ask() {
    setBusy(true);
    setAnswer(undefined);
    setError("");
    try {
      const response = await fetch("/api/proxy/analytics/ask", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ tenant_id: tenant, from_ts: from, to_ts: to, question }),
      });
      if (!response.ok) {
        setError(
          response.status === 400
            ? "Unsupported question. Use one of the examples."
            : "Analytics answer unavailable.",
        );
        return;
      }
      const result = validateAskAnswer(await response.json(), { tenant, from, to, question });
      if (!result) {
        setError("Analytics answer unavailable.");
        return;
      }
      setAnswer(result);
    } catch {
      setError("Analytics answer unavailable.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Section title={t("Analytics question")}>
      <div className="space-y-3 p-4 text-sm">
        <p>{t("Supported question examples")}</p>
        <div className="flex flex-wrap gap-2">
          {[
            "What was the average number of events per session?",
            "How many events were recorded?",
            "How many sessions were active?",
            "How many identified users were active?",
            'How many events named "view"?',
            'How many sessions had "view"?',
            'How many identified users had "view"?',
          ].map((example) => (
            <Button
              key={example}
              type="button"
              variant="secondary"
              disabled={busy}
              onClick={() => {
                setQuestion(t(example));
                setAnswer(undefined);
                setError("");
              }}
            >
              {t(example)}
            </Button>
          ))}
        </div>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            void ask();
          }}
        >
          <label className="block space-y-1">
            <span>{t("Your analytics question")}</span>
            <ControlTextarea
              className="block w-full rounded border border-border bg-surface p-2"
              dir="auto"
              required
              maxLength={1024}
              value={question}
              disabled={busy}
              onChange={(e) => {
                setQuestion(e.target.value);
                setAnswer(undefined);
                setError("");
              }}
            />
          </label>
          {!valid && <p role="alert">{t("Metrics require a time range of at most 31 days.")}</p>}
          <Button type="submit" disabled={!valid || !question.trim() || busy} loading={busy}>
            {t("Ask question")}
          </Button>
        </form>
        {error && <p role="alert">{t(error)}</p>}
        {answer && (
          <div role="status" className="space-y-2 rounded border border-border p-3">
            <p className="text-xl font-semibold">{answer.kind === "events_per_session"
              ? answer.sessions ? (answer.count / answer.sessions).toLocaleString(language, { maximumFractionDigits: 2 }) : t("Not available")
              : answer.count.toLocaleString(language)}</p>
            <p>
              {t(
                answer.kind === "events_per_session"
                  ? "Average events per session"
                  : answer.kind === "users"
                  ? "Distinct identified users"
                  : answer.kind === "sessions"
                    ? "Distinct sessions"
                    : "Event count",
              )}{" "}
              · <bdi>{answer.event || t("All events")}</bdi>
            </p>
            <p>
              {t("Tenant ID")} · <bdi>{answer.tenant_id}</bdi>
            </p>
            <p>
              <bdi>{new Date(answer.from_ts).toLocaleString(language)}</bdi> –{" "}
              <bdi>{new Date(answer.to_ts).toLocaleString(language)}</bdi>
            </p>
            <p className="text-fg-muted">
              {t(
                answer.kind === "users"
                  ? "Counts include retained, nonaggregated events only."
                  : "Counts include retained, nonaggregated events only. Session counts exclude empty session IDs.",
              )}
            </p>
            {answer.kind === "events_per_session" && <p className="text-fg-muted">
              {t("Events with session IDs")}: {answer.count.toLocaleString(language)} / {t("Distinct sessions")}: {(answer.sessions ?? 0).toLocaleString(language)}
            </p>}
            {answer.kind === "users" && (
              <p className="text-fg-muted">
                {t("User counts exclude empty user IDs and do not estimate distinct people.")}
              </p>
            )}
          </div>
        )}
      </div>
    </Section>
  );
}
