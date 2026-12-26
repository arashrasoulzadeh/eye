"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { PageHeader, Notice } from "@/components/DesignSystem";
import { Button } from "@/components/Button";
import { EventNameSelect } from "@/components/EventNameSelect";
import { FilterBar } from "@/components/FilterBar";
import { DataTable } from "@/components/DataTable";
import { EventExplorer } from "@/components/EventExplorer";
import { eventColumns } from "@/components/EventColumns";
import { useRecentItems } from "@/components/useRecentItems";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, type Event } from "@/lib/api";

export default function StreamPage() {
  const { tenantId, loading: scopeLoading } = useTenant();
  const { from, to } = useTimeRange();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [eventName, setEventName] = useState("");
  const [events, setEvents] = useState<Event[]>([]);
  const [selected, setSelected] = useState<Event | null>(null);
  const [running, setRunning] = useState(true);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);
  const [updated, setUpdated] = useState(0);
  const lastScope = useRef("");
  const { recent, observe } = useRecentItems();
  const columns = useMemo(() => eventColumns(setSelected, true), []);

  useEffect(() => {
    const scope = JSON.stringify([tenantId, eventName, from, to]);
    if (lastScope.current !== scope) {
      lastScope.current = scope;
      setEvents([]);
      setUpdated(0);
      setError(false);
    }
    if (!running || scopeLoading || !to) { setLoading(false); return; }
    let active = true;
    let timer: number | undefined;
    async function poll() {
      setLoading(true);
      const end = Date.now();
      try {
        const rows = await api.events.list({
          tenant_id: tenantId || undefined, event_name: eventName || undefined,
          from_ts: end - (to - from), to_ts: end, sort: "desc", limit: 100, offset: 0,
        });
        if (active) {
          observe(scope, rows.map((row) => row.EventID));
          setEvents(rows);
          setUpdated(Date.now());
          setError(false);
        }
      } catch {
        if (active) setError(true);
      } finally {
        if (active) {
          setLoading(false);
          timer = window.setTimeout(poll, 2000);
        }
      }
    }
    void poll();
    return () => { active = false; window.clearTimeout(timer); };
  }, [running, tenantId, eventName, from, to, scopeLoading, observe]);

  return (
    <div className="space-y-4">
      <PageHeader title={t("Live Stream")} description={t("Recent events in the selected scope.")}
        actions={<Button variant="secondary" onClick={() => setRunning((value) => !value)}>{t(running ? "Pause" : "Resume")}</Button>} />
      <FilterBar filters={eventName ? [{ key: "event", label: "Event name", value: eventName, onRemove: () => setEventName("") }] : []}
        onClear={() => setEventName("")}>
        <div className="min-w-52 flex-1">
          <label htmlFor="stream-event" className="eye-field-label">{t("Event name")}</label>
          <EventNameSelect id="stream-event" value={eventName} onChange={setEventName} tenant={tenantId} from={from} to={to} />
        </div>
        <span role="status" className="text-xs text-fg-muted">
          {t(running ? error ? "Reconnecting" : "Live" : "Paused")}{updated ? ` · ${new Date(updated).toLocaleTimeString(language)}` : ""}
        </span>
      </FilterBar>
      {error && running && <Notice tone="danger">{t("Could not load live events. Retrying while live.")}</Notice>}
      <DataTable columns={columns} rows={events} rowKey={(event) => event.EventID}
        rowClassName={(event) => recent.has(event.EventID) ? "eye-row-new" : undefined}
        showFilter={false} showActions={false} loading={loading && !events.length}
        emptyMessage={t("No events match the current filters.")} pageSize={25} />
      {selected && <EventExplorer event={selected} onClose={() => setSelected(null)} />}
    </div>
  );
}
