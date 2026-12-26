"use client";

import { ControlInput } from "@/components/DesignSystem";
import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { buildSDKProbe, classifySDKProbe, type SDKProbeResult } from "@/lib/sdk-setup";
import { Card, CardHeader } from "./DesignSystem";
import { translate, useLanguage } from "./LanguageContext";

const repository = "https://github.com/arashrasoulzadeh/eye/blob/main/";
const guides = [
  ["Web / JavaScript", "docs/sdk/web-sdk"],
  ["Go", "docs/sdk/go-sdk"],
  ["Python", "sdk-python/README"],
  ["Node.js", "sdk-node/README"],
  ["React Native", "sdk-react-native/README"],
  ["Flutter", "sdk-flutter/README"],
  ["Android / Kotlin", "sdk-android/README"],
  ["Swift / iOS", "sdk-swift/README"],
] as const;

export function SDKSetupDiagnostics({ tenantId }: { tenantId: string }) {
  return <SDKSetupCheck key={tenantId} tenantId={tenantId} />;
}

function SDKSetupCheck({ tenantId }: { tenantId: string }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [session, setSession] = useState("");
  const [event, setEvent] = useState("");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<SDKProbeResult | { kind: "error" } | null>(null);
  const generation = useRef(0);
  useEffect(
    () => () => {
      generation.current++;
    },
    [],
  );
  const valid = buildSDKProbe(tenantId, session, event, 3600000) !== null;

  function reset() {
    generation.current++;
    setBusy(false);
    setResult(null);
  }

  async function check() {
    const probe = buildSDKProbe(tenantId, session, event, Date.now());
    if (!probe || busy) return;
    const id = ++generation.current;
    setBusy(true);
    setResult(null);
    try {
      const events = await api.events.list(probe);
      if (id === generation.current) setResult(classifySDKProbe(probe, events));
    } catch {
      if (id === generation.current) setResult({ kind: "error" });
    } finally {
      if (id === generation.current) setBusy(false);
    }
  }

  return (
    <Card className="mt-6">
      <CardHeader title={t("SDK setup diagnostics")} />
      <div className="space-y-4 p-5 text-sm">
        <ol className="list-decimal space-y-2 ps-5 text-fg-muted">
          <li>
            {t(
              "Choose your SDK guide and configure the endpoint, tenant ID and tenant API key in your application.",
            )}
          </li>
          <li>
            {t(
              "Create or reuse an SDK session, send a permitted test event and flush the SDK queue. Use a development tenant.",
            )}
          </li>
          <li>{t("Enter the SDK session ID and exact event name below to check for a stored raw event.")}</li>
        </ol>
        <p className="text-xs text-fg-muted">
          {t("Never paste an API key here. This check is read-only and does not send events.")}
        </p>
        <div className="flex flex-wrap gap-2">
          {guides.map(([label, path]) => (
            <a
              key={path}
              href={
                repository +
                path +
                (language === "fa" ? (path.startsWith("docs/") ? ".fa.md" : ".md#فارسی") : ".md")
              }
              target="_blank"
              rel="noopener noreferrer"
              className="rounded border border-border px-3 py-1 text-accent"
            >
              <bdi>{label}</bdi>
            </a>
          ))}
        </div>
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            void check();
          }}
        >
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="block min-w-0 font-medium">
              {t("SDK session ID")}
              <ControlInput
                dir="ltr"
                value={session}
                maxLength={256}
                onChange={(e) => {
                  reset();
                  setSession(e.target.value);
                }}
                autoComplete="off"
                className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2 text-fg"
              />
            </label>
            <label className="block min-w-0 font-medium">
              {t("Expected event name")}
              <ControlInput
                dir="auto"
                value={event}
                maxLength={1024}
                onChange={(e) => {
                  reset();
                  setEvent(e.target.value);
                }}
                autoComplete="off"
                className="mt-1 block w-full rounded border border-border bg-surface px-3 py-2 text-fg"
              />
            </label>
          </div>
          <p className="text-xs text-fg-muted">
            {t(
              "Checks up to 20 matching events in the last hour by client timestamp, independent of the global time range.",
            )}
          </p>
          <button
            type="submit"
            disabled={!valid || busy}
            className="rounded bg-accent px-3 py-2 text-accent-fg disabled:opacity-50"
          >
            {t("Check SDK event")}
          </button>
        </form>
        {busy && <p role="status">{t("Checking SDK event…")}</p>}
        {result?.kind === "error" && (
          <p role="alert" className="text-danger">
            {t("SDK check unavailable.")}
          </p>
        )}
        {result?.kind === "not-observed" && (
          <div role="status" className="space-y-1">
            <p className="font-medium">{t("No matching raw event in this sample.")}</p>
            <p className="text-fg-muted">
              {t(
                "Check the session, exact event name, client clock, schema policy and flush result. Queued or older events may not appear yet.",
              )}
            </p>
          </div>
        )}
        {result?.kind === "observed" && (
          <div role="status" className="space-y-1">
            <p className="font-medium text-success">{t("Matching raw event observed.")}</p>
            <p className="break-all">
              {t("Event ID")}: <bdi>{result.eventId}</bdi>
            </p>
            <p>
              {t("Client timestamp")}: <bdi>{new Date(result.clientTs).toLocaleString(language)}</bdi>
            </p>
            <p className="text-xs text-fg-muted">
              {t("This confirms one stored observation, not delivery of every event or the SDK’s identity.")}
            </p>
          </div>
        )}
      </div>
    </Card>
  );
}
