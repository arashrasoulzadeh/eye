"use client";

import { ControlInput } from "@/components/DesignSystem";
import { SmartSelect as ControlSelect } from "@/components/SmartSelect";
import { useState } from "react";
import { Button } from "@/components/Button";
import { Card, CardHeader } from "@/components/Card";
import { translate, useLanguage } from "@/components/LanguageContext";

type Result = {
  version: string;
  events: { event: string; probability: number }[];
  gap_bucket: number;
  seed: number;
};

export function JourneyGeneration() {
  const { language } = useLanguage();
  const t = (key: string) => translate(key, language);
  const [prefix, setPrefix] = useState("navigation");
  const [steps, setSteps] = useState("4");
  const [gap, setGap] = useState("1");
  const [seed, setSeed] = useState("42");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<Result>();
  const inputStyle = "w-full rounded border border-border bg-transparent px-3 py-2 text-sm";
  async function generate() {
    setBusy(true);
    setError("");
    setResult(undefined);
    try {
      const response = await fetch("/api/proxy/intelligence/users?action=generate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          events: prefix.split(",").map((event) => event.trim()),
          steps: Number(steps),
          gap_bucket: Number(gap),
          seed: Number(seed),
        }),
      });
      if (!response.ok) {
        setError(
          response.status === 400
            ? "Invalid generation inputs."
            : response.status === 429
              ? "Generation is busy. Try again."
              : "Installed GRU is unavailable.",
        );
        return;
      }
      setResult((await response.json()) as Result);
    } catch {
      setError("Could not generate a journey.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Card>
      <CardHeader title={t("Journey generation")} />
      <div className="space-y-4 px-5 pb-5 text-sm">
        <p className="text-fg-muted">
          {t(
            "Simulate possible events using the installed global GRU. This does not predict session endings or an actual user's future.",
          )}
        </p>
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            void generate();
          }}
        >
          <label className="block space-y-1">
            <span>{t("Synthetic starting events (comma separated)")}</span>
            <ControlInput
              className={inputStyle}
              value={prefix}
              onChange={(event) => setPrefix(event.target.value)}
              required
              maxLength={1024}
              disabled={busy}
              dir="ltr"
            />
          </label>
          <p className="text-xs text-fg-muted">
            {t("Use 1–16 normalized model event names, not personal data or raw event payloads.")}
          </p>
          <div className="grid gap-3 sm:grid-cols-3">
            <label className="block space-y-1">
              <span>{t("Generated steps")}</span>
              <ControlInput
                className={inputStyle}
                type="number"
                min={1}
                max={8}
                required
                value={steps}
                onChange={(event) => setSteps(event.target.value)}
                disabled={busy}
              />
            </label>
            <label className="block space-y-1">
              <span>{t("Assumed time gap")}</span>
              <ControlSelect searchable
                className={inputStyle}
                value={gap}
                onChange={(event) => setGap(event.target.value)}
                disabled={busy}
              >
                <option value="0">{t("Under 1 second")}</option>
                <option value="1">{t("1–10 seconds")}</option>
                <option value="2">{t("10–60 seconds")}</option>
                <option value="3">{t("60 seconds or more")}</option>
              </ControlSelect>
            </label>
            <label className="block space-y-1">
              <span>{t("Random seed")}</span>
              <ControlInput
                className={inputStyle}
                type="number"
                min={0}
                max={2147483647}
                required
                value={seed}
                onChange={(event) => setSeed(event.target.value)}
                disabled={busy}
              />
            </label>
          </div>
          <Button type="submit" loading={busy} disabled={busy}>
            {t("Generate journey")}
          </Button>
        </form>
        {error && (
          <p role="alert" className="text-danger">
            {t(error)}
          </p>
        )}
        {result && (
          <div role="status" className="space-y-2">
            <p>
              {t("Model version")} · {result.version} · {t("Random seed")}: {result.seed}
            </p>
            <p className="text-fg-muted">
              {t("Probabilities are conditional model estimates, not calibrated guarantees.")}
            </p>
            <ol className="list-decimal space-y-1 ps-6">
              {result.events.map((event, index) => (
                <li key={index}>
                  <span dir="ltr">{event.event}</span> ·{" "}
                  {new Intl.NumberFormat(language === "fa" ? "fa-IR" : "en", {
                    style: "percent",
                    maximumFractionDigits: 1,
                  }).format(event.probability)}
                </li>
              ))}
            </ol>
          </div>
        )}
      </div>
    </Card>
  );
}
