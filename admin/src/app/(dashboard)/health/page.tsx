"use client";
import { Section, PageHeader } from "@/components/DesignSystem";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { StatCard } from "@/components/Card";
import { Badge } from "@/components/Badge";

export default function HealthPage() {
  const [slo, setSlo] = useState<{
    availability: number;
    error_budget_remaining: number;
    within_slo: boolean;
  } | null>(null);
  const [anomalies, setAnomalies] = useState<unknown[]>([]),
    [deadLetters, setDeadLetters] = useState(0),
    [alerts, setAlerts] = useState(0),
    [error, setError] = useState("");
  useEffect(() => {
    Promise.all([
      api.slo(),
      api.operations.anomalies(),
      api.operations.deadLetters({ limit: 1 }),
      api.alerts.list(""),
    ])
      .then(([sloValue, anomalyValue, deadValue, alertValue]) => {
        setSlo(sloValue);
        setAnomalies(Array.isArray(anomalyValue) ? anomalyValue : []);
        setDeadLetters(deadValue?.total || 0);
        setAlerts(Array.isArray(alertValue) ? alertValue.filter((item) => item.Enabled).length : 0);
      })
      .catch((e) => setError(e.message));
  }, []);
  return (
    <div>
      <div className="flex items-start justify-between">
        <PageHeader
          title={<>Health Center</>}
          description={<>One compact view of reliability, anomalies, alerts, and delivery backlog.</>}
        />
        {slo && (
          <Badge tone={slo.within_slo ? "success" : "danger"}>
            {slo.within_slo ? "Within SLO" : "Action required"}
          </Badge>
        )}
      </div>
      {error && <p className="mt-4 rounded border border-danger/30 p-3 text-sm text-danger">{error}</p>}
      <div className="mt-6 grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatCard
          label="Availability"
          value={slo ? `${(slo.availability * 100).toFixed(2)}%` : "—"}
          hint="Current SLO window"
        />
        <StatCard
          label="Error budget"
          value={slo ? `${(slo.error_budget_remaining * 100).toFixed(1)}%` : "—"}
          hint="Remaining"
        />
        <StatCard label="Anomalies" value={anomalies.length.toLocaleString()} hint="Detected now" />
        <StatCard
          label="Dead letters"
          value={deadLetters.toLocaleString()}
          hint={`${alerts} active alerts`}
        />
      </div>
      <Section title="Recommended workflow" className="mt-6">
        <div className="grid gap-3 p-5 text-sm text-fg-muted sm:grid-cols-3">
          <div>
            <p className="font-medium text-fg">1. Check SLO</p>
            <p className="mt-1">Confirm availability and error budget before investigating details.</p>
          </div>
          <div>
            <p className="font-medium text-fg">2. Review anomalies</p>
            <p className="mt-1">Open unusual event volume and compare it with the global time range.</p>
          </div>
          <div>
            <p className="font-medium text-fg">3. Clear delivery debt</p>
            <p className="mt-1">Inspect dead letters and replay only after verifying the destination.</p>
          </div>
        </div>
      </Section>
    </div>
  );
}
