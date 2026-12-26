"use client";
import { useEffect, useState } from "react";
import { Card } from "@/components/DesignSystem";
import { translate, useLanguage } from "@/components/LanguageContext";

type ConnState = "connecting" | "live" | "error";
type CounterState = { tenant: string; count: number | null; state: ConnState; pulse: boolean };

/** Replacement snapshots of the tenant's retained, committed event count. */
export function LiveCounter({ tenantId }: { tenantId: string }) {
  const { language } = useLanguage();
  const [snapshot, setSnapshot] = useState<CounterState>({ tenant: tenantId, count: null, state: "connecting", pulse: false });
  const { count, state, pulse } = snapshot.tenant === tenantId
    ? snapshot : { count: null, state: "connecting" as ConnState, pulse: false };

  useEffect(() => {
    let previous: number | null = null;
    let active = true;
    let pulseTimer: ReturnType<typeof setTimeout> | undefined;
    let reconnectTimer: ReturnType<typeof setTimeout> | undefined;
    let es: EventSource | undefined;
    let retryDelay = 1000;

    function connect() {
      if (!active) return;
      es = new EventSource(`/api/proxy-stream/live-counters?tenant_id=${encodeURIComponent(tenantId)}&mode=committed`);
      es.onmessage = (ev) => {
        if (!active) return;
        try {
          const data = JSON.parse(ev.data) as { count: number };
          if (!Number.isSafeInteger(data.count) || data.count < 0) return;
          const changed = previous !== null && data.count > previous;
          previous = data.count;
          retryDelay = 1000;
          setSnapshot({ tenant: tenantId, count: data.count, state: "live", pulse: changed });
          clearTimeout(pulseTimer);
          if (changed) {
            pulseTimer = setTimeout(() => {
              if (active) setSnapshot((s) => s.tenant === tenantId ? { ...s, pulse: false } : s);
            }, 400);
          }
        } catch {
          // Ignore malformed snapshots without fabricating a count.
        }
      };
      es.onerror = () => {
        if (!active) return;
        setSnapshot({ tenant: tenantId, count: null, state: "error", pulse: false });
        previous = null;
        clearTimeout(pulseTimer);
        // Native EventSource reconnects on transient disconnections. Retry
        // closed streams ourselves (e.g. mixed-version backend returns 503).
        if (es?.readyState === EventSource.CLOSED) {
          es.close();
          reconnectTimer = setTimeout(connect, retryDelay);
          retryDelay = Math.min(retryDelay * 2, 15000);
        }
      };
    }

    setSnapshot({ tenant: tenantId, count: null, state: "connecting", pulse: false });
    connect();
    return () => {
      active = false;
      es?.close();
      clearTimeout(pulseTimer);
      clearTimeout(reconnectTimer);
    };
  }, [tenantId]);

  return (
    <Card className="px-5 py-4">
      <div className="flex items-center justify-between">
        <p className="text-xs font-medium uppercase tracking-wide text-fg-muted">{translate("Committed event count", language)}</p>
        <span
          className={`flex items-center gap-1.5 text-xs ${
            state === "live" ? "text-green-600" : state === "error" ? "text-red-600" : "text-fg-muted"
          }`}
        >
          <span
            className={`h-1.5 w-1.5 rounded-full ${
              state === "live" ? "bg-green-500" : state === "error" ? "bg-red-500" : "bg-fg-muted"
            }`}
          />
          {translate(state === "live" ? "Counter live" : state === "error" ? "Counter disconnected" : "Counter connecting", language)}
        </span>
      </div>
      <p className={`mt-2 text-3xl font-semibold text-fg transition-transform ${pulse ? "scale-110" : ""}`}>
        {count === null ? "—" : count.toLocaleString(language === "fa" ? "fa-IR" : "en-US")}
      </p>
      <p className="mt-1 text-xs text-fg-muted">{translate("Retained events committed to storage; retention and erasure can reduce this count.", language)}</p>
    </Card>
  );
}
