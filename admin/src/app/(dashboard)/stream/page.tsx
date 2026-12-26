"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { PageHeader, Notice, Button, FilterBar } from "@/components/DesignSystem";
import { EventNameSelect } from "@/components/EventNameSelect";
import { PageControls } from "@/components/PageControls";
import { BarBreakdown } from "@/components/Chart";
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
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const [anchor, setAnchor] = useState(0);
  const [eventName, setEventName] = useState("");
  const [events, setEvents] = useState<Event[]>([]);
  const [selected, setSelected] = useState<Event | null>(null);
  const [running, setRunning] = useState(true);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState(false);
  const [updated, setUpdated] = useState(0);
  const lastScope = useRef("");
  const counted = useRef({ scope: "", at: 0 });
  const { recent, observe } = useRecentItems();
  const suggestions = useMemo(() => {
    const counts = new Map<string, number>();
    events.forEach(event => counts.set(event.EventName, (counts.get(event.EventName) || 0) + 1));
    return [...counts].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([label, value]) => ({ label, value }));
  }, [events]);
  function filterEvent(name: string) { setPage(0); setAnchor(0); setEventName(name); }
  function changePage(next: number) {
    setAnchor(next === 0 ? 0 : anchor || Date.now());
    setPage(next);
  }
  const columns = useMemo(() => eventColumns(setSelected, true), []);

  useEffect(() => {
    const scope = JSON.stringify([tenantId, eventName, from, to]);
    if (lastScope.current !== scope) {
      lastScope.current = scope;
      setEvents([]);
      setUpdated(0);
      setError(false);
    }
    if ((!running && page === 0) || scopeLoading || !to) { setLoading(false); return; }
    let active = true;
    let timer: number | undefined;
    async function poll() {
      setLoading(true);
      const end = page ? anchor : Date.now();
      try {
        const filters = {
          tenant_id: tenantId || undefined, event_name: eventName || undefined,
          from_ts: end - (to - from), to_ts: end, sort: "desc" as const, limit: 25, offset: page * 25,
        };
        // Refresh the count less often than the live rows.
        const needsCount = page > 0 || counted.current.scope !== scope || Date.now() - counted.current.at > 30000;
        const result = needsCount ? await api.events.listPage(filters) : { items: await api.events.list(filters), total: undefined };
        if (needsCount) counted.current = { scope, at: Date.now() };
        if (active) {
          if (!page) observe(scope, result.items.map((row) => row.EventID));
          setEvents(result.items);
          if (result.total !== undefined) setTotal(result.total);
          setUpdated(Date.now());
          setError(false);
        }
      } catch {
        if (active) setError(true);
      } finally {
        if (active) {
          setLoading(false);
          if (running && !page) timer = window.setTimeout(poll, 2000);
        }
      }
    }
    void poll();
    return () => { active = false; window.clearTimeout(timer); };
  }, [running, tenantId, eventName, from, to, scopeLoading, observe, page, anchor]);

  return (
    <div className="space-y-4">
      <PageHeader title={t("Live Stream")} description={t("Recent events in the selected scope.")}
        actions={<Button variant="secondary" onClick={() => setRunning((value) => !value)}>{t(running ? "Pause" : "Resume")}</Button>} />
      <FilterBar filters={eventName ? [{ key: "event", label: "Event name", value: eventName, onRemove: () => filterEvent("") }] : []}
        onClear={() => filterEvent("")}>
        <div className="min-w-52 flex-1">
          <label htmlFor="stream-event" className="eye-field-label">{t("Event name")}</label>
          <EventNameSelect id="stream-event" value={eventName} onChange={filterEvent} tenant={tenantId} from={from} to={to} />
        </div>
        <span role="status" className="text-xs text-fg-muted">
          {t(running ? error ? "Reconnecting" : "Live" : "Paused")}{updated ? ` · ${new Date(updated).toLocaleTimeString(language)}` : ""}
        </span>
      </FilterBar>
      {error && running && <Notice tone="danger">{t("Could not load live events. Retrying while live.")}</Notice>}
      {suggestions.length > 0 && <details className="rounded-xl border border-border bg-surface p-4">
        <summary className="cursor-pointer text-sm font-medium">{t("Event insights")}</summary>
        <p className="mt-2 text-xs text-fg-muted">{t("Most frequent events on this page")}</p>
        <div className="my-3 flex flex-wrap gap-2">{suggestions.map(item =>
          <button key={item.label} type="button" className="rounded-full border border-border px-3 py-1 text-xs hover:bg-surface-2" onClick={() => filterEvent(item.label)}>{item.label} · {item.value}</button>
        )}</div>
        <BarBreakdown data={suggestions} />
      </details>}
      <DataTable columns={columns} rows={events} rowKey={(event) => event.EventID}
        rowClassName={(event) => recent.has(event.EventID) ? "eye-row-new" : undefined}
        showFilter={false} showActions={false} loading={loading && !events.length}
        emptyMessage={t("No events match the current filters.")} pageSize={25} />
      <PageControls page={page} total={total} size={25} onChange={changePage} />
      {selected && <EventExplorer event={selected} onClose={() => setSelected(null)} />}
    </div>
  );
}
