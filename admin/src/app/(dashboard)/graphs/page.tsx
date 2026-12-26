"use client";
import { PageHeader, Section, Card, Combobox, Button } from "@/components/DesignSystem";

import { useEffect, useState } from "react";
import { api, GraphResult, Question, Tenant } from "@/lib/api";
import { LineTrend, BarBreakdown } from "@/components/Chart";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";
import { translate, useLanguage } from "@/components/LanguageContext";

export default function GraphsPage() {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const { tenantId: globalTenant } = useTenant();
  const { from: globalFrom, to: globalTo, hours } = useTimeRange();
  const timeRangeLabel = formatTimeRange(hours);
  void timeRangeLabel;
  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState("");
  const [questions, setQuestions] = useState<Question[]>([]),
    [questionTotal, setQuestionTotal] = useState(0),
    [questionPage, setQuestionPage] = useState(0),
    [results, setResults] = useState<Record<string, GraphResult>>({});
  const [loadingQuestions, setLoadingQuestions] = useState(false),
    [loadingGraph, setLoadingGraph] = useState("");
  const [chart, setChart] = useState("saved");
  const [rangeMode, setRangeMode] = useState("saved");
  const [error, setError] = useState("");
  function resultKey(question: Question) {
    return JSON.stringify([tenant, question.ID, rangeMode, rangeMode === "global"
      ? [globalFrom, globalTo] : [question.RangeMode, question.RelativeDays, question.FromTS, question.ToTS]]);
  }
  useEffect(() => {
    if (globalTenant && globalTenant !== tenant) setTenant(globalTenant);
  }, [globalTenant, tenant]);

  useEffect(() => {
    api.tenants
      .list()
      .then((items) => {
        setTenants(items);
        if (items[0]) setTenant(items[0].ID);
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    if (!tenant) return;
    setLoadingQuestions(true);
    setError("");
    setResults({});
    api.questions
      .listPage(tenant, { limit: 10, offset: questionPage * 10 })
      .then((page) => {
        setQuestions(page.items);
        setQuestionTotal(page.total);
      })
      .catch((e) => setError(e.message))
      .finally(() => setLoadingQuestions(false));
  }, [tenant, questionPage]);

  async function run(question: Question) {
    const fromTs = globalFrom;
    const toTs = globalTo;
    if (rangeMode === "global" && (!Number.isFinite(fromTs) || !Number.isFinite(toTs) || fromTs >= toTs)) {
      setError("Choose a valid graph time range.");
      return;
    }
    setLoadingGraph(question.ID);
    setError("");
    try {
      const result = await api.questions.results(tenant, question.ID, rangeMode === "global" ? { from_ts: fromTs, to_ts: toTs } : undefined);
      setResults((current) => ({ ...current, [resultKey(question)]: result }));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoadingGraph("");
    }
  }

  return (
    <div>
      <PageHeader
        title={<>Graphs</>}
        description={
          <>Load saved questions with a shared time range and visualization. Query data comes from the API.</>
        }
      />
      <Section title="Graph controls" className="mt-5">
        <div className="flex flex-wrap gap-3 p-5">
          <Combobox
            value={tenant}
            onChange={(value) => {
              setTenant(value);
              setQuestionPage(0);
            }}
            options={tenants.map((item) => ({ value: item.ID, label: item.Name }))}
            placeholder="Select tenant"
          />
          <Combobox selectionOnly
            value={chart}
            onChange={setChart}
            options={[
              { value: "saved", label: t("Saved visualization") },
              { value: "line", label: "Line chart" },
              { value: "bar", label: "Bar chart" },
            ]}
            placeholder="Chart type"
          />
          <Combobox selectionOnly value={rangeMode} onChange={(value) => { setRangeMode(value); setResults({}); }}
            options={[{ value: "saved", label: t("Saved time range") }, { value: "global", label: t("Global time range") }]} />
          <span className="text-sm text-fg-muted">
            Global: <span className="font-medium text-fg">{timeRangeLabel}</span>
          </span>
        </div>
      </Section>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <div className="mt-5 grid gap-5 lg:grid-cols-2">
        {loadingQuestions ? (
          <Card>
            <p className="p-5 text-sm text-fg-muted">Loading questions…</p>
          </Card>
        ) : questions.length === 0 ? (
          <Card>
            <p className="p-5 text-sm text-fg-muted">
              No questions exist for this tenant. Create one on the Questions page first.
            </p>
          </Card>
        ) : (
          questions.map((question) => {
            const result = results[resultKey(question)];
            return (
              <Section
                title={question.Name}
                action={
                  <Button onClick={() => void run(question)} loading={loadingGraph === question.ID}>
                    Load graph
                  </Button>
                }
                key={question.ID}
              >
                <div className="p-5">
                  <p className="mb-3 text-xs text-fg-muted">
                    {(question.EventNames || question.EventName).split(",").join(" · ")}
                    {" · "}{t(question.ChartType === "bar" ? "Bar chart" : "Line chart")} · {question.RangeMode === "absolute"
                      ? `${new Date(question.FromTS).toLocaleString(language)} – ${new Date(question.ToTS).toLocaleString(language)}`
                      : `${question.RelativeDays || 1} ${t("days")}`}
                  </p>
                  {result ? (
                    (chart === "bar" || (chart === "saved" && question.ChartType === "bar")) ? (
                      <BarBreakdown data={result.points} />
                    ) : (
                      <LineTrend data={result.points} />
                    )
                  ) : (
                    <p className="text-sm text-fg-muted">Click Load graph to fetch this question’s data.</p>
                  )}
                </div>
              </Section>
            );
          })
        )}
      </div>
      {questionTotal > 10 && (
        <div className="mt-5 flex items-center justify-between text-sm text-fg-muted">
          <span>
            Page {questionPage + 1} of {Math.ceil(questionTotal / 10)}
          </span>
          <div className="flex gap-2">
            <Button
              variant="secondary"
              disabled={questionPage === 0 || loadingQuestions}
              onClick={() => setQuestionPage((page) => page - 1)}
            >
              Previous
            </Button>
            <Button
              variant="secondary"
              disabled={(questionPage + 1) * 10 >= questionTotal || loadingQuestions}
              onClick={() => setQuestionPage((page) => page + 1)}
            >
              Next
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
