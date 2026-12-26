"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { PageHeader, Notice } from "@/components/DesignSystem";
import { Button } from "@/components/Button";
import { Combobox } from "@/components/Combobox";
import { DataTable } from "@/components/DataTable";
import { EventExplorer } from "@/components/EventExplorer";
import { eventColumns } from "@/components/EventColumns";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, type Event, type EventOption } from "@/lib/api";

export default function StreamPage() {
  const { tenantId, loading: scopeLoading } = useTenant();
  const { from, to } = useTimeRange();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const [eventName, setEventName] = useState("");
  const [search, setSearch] = useState("");
  const [options, setOptions] = useState<EventOption[]>([]);
  const [events, setEvents] = useState<Event[]>([]);
  const [selected, setSelected] = useState<Event | null>(null);
  const [running, setRunning] = useState(true);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);
  const [updated, setUpdated] = useState(0);
  const lastScope = useRef("");
  const columns = useMemo(() => eventColumns(setSelected, true), []);

  useEffect(() => {
    if (scopeLoading || !to) return;
    let active = true;
    const timer = window.setTimeout(() => {
      api.eventOptions(tenantId, search, false, { from_ts: from, to_ts: to })
        .then((rows) => { if (active) setOptions(rows); })
        .catch(() => { if (active) setOptions([]); });
    }, 250);
    return () => { active = false; window.clearTimeout(timer); };
  }, [tenantId, search, from, to, scopeLoading]);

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
        if (active) { setEvents(rows); setUpdated(Date.now()); setError(false); }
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
  }, [running, tenantId, eventName, from, to, scopeLoading]);

  return (
    <div className="space-y-4">
      <PageHeader title={t("Live Stream")} description={t("Recent events in the selected scope.")}
        actions={<Button variant="secondary" onClick={() => setRunning((value) => !value)}>{t(running ? "Pause" : "Resume")}</Button>} />
      <div className="eye-filter-bar">
        <Combobox selectionOnly value={eventName} onChange={(value) => { setEventName(value); setSearch(""); }}
          options={options.map((option) => ({ value: option.value }))} onSearch={setSearch}
          placeholder={t("All events")} ariaLabel={t("Event name")} />
        {eventName && <Button variant="ghost" onClick={() => { setEventName(""); setSearch(""); }}>{t("Clear filter")}</Button>}
        <span role="status" className="text-xs text-fg-muted">
          {t(running ? error ? "Reconnecting" : "Live" : "Paused")}{updated ? ` · ${new Date(updated).toLocaleTimeString(language)}` : ""}
        </span>
      </div>
      {error && running && <Notice tone="danger">{t("Could not load live events. Retrying while live.")}</Notice>}
      <DataTable columns={columns} rows={events} rowKey={(event) => event.EventID}
        showFilter={false} showActions={false} loading={loading && !events.length}
        emptyMessage={t("No events match the current filters.")} pageSize={25} />
      {selected && <EventExplorer event={selected} onClose={() => setSelected(null)} />}
    </div>
  );
}
