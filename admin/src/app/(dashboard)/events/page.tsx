"use client";
import { PageHeader, Section, ControlInput, Notice } from "@/components/DesignSystem";

import { useRequestGate } from "@/lib/request-gate";
import { IntelligenceTags } from "@/components/IntelligenceTags";
import { Suspense, useCallback, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, Event, Tenant, Session, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { Label } from "@/components/Input";
import { Combobox, ComboOption } from "@/components/Combobox";
import { Button } from "@/components/Button";
import { Badge } from "@/components/Badge";
import { JsonView } from "@/components/JsonView";
import { EntityLink } from "@/components/EntityLink";
import { useToast } from "@/components/Toast";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";
import { EventExplorer } from "@/components/EventExplorer";

export default function EventsPage() {
  return (
    <Suspense>
      <LinkedEvents />
    </Suspense>
  );
}

function LinkedEvents() {
  const query = useSearchParams();
  const eventName = query.get("event_name") ?? "";
  return <EventsExplorer key={eventName} initialEventName={eventName} query={query} />;
}

function EventsExplorer({
  initialEventName,
  query,
}: {
  initialEventName: string;
  query: ReturnType<typeof useSearchParams>;
}) {
  const { tenantId: globalTenant, loading: scopeLoading, setTenantId: setGlobalTenant } = useTenant();
  const { from, to, hours } = useTimeRange();
  const { language } = useLanguage();
  const linkedFrom = Number(query.get("from_ts"));
  const linkedTo = Number(query.get("to_ts"));
  const linkedRange =
    Number.isSafeInteger(linkedFrom) &&
    Number.isSafeInteger(linkedTo) &&
    linkedFrom > 0 &&
    linkedFrom < linkedTo &&
    linkedTo <= 8.64e15;
  const globalFrom = linkedRange ? linkedFrom : from;
  const globalTo = linkedRange ? linkedTo : to;
  const dateFormat = new Intl.DateTimeFormat(language, { dateStyle: "short", timeStyle: "medium" });
  const timeRangeLabel = linkedRange ? dateFormat.formatRange(globalFrom, globalTo) : formatTimeRange(hours);
  const [events, setEvents] = useState<Event[]>([]);
  const [totalEvents, setTotalEvents] = useState(0);
  const [eventName, setEventName] = useState(initialEventName);
  const [searchDraft, setSearchDraft] = useState("");
  const [textSearch, setTextSearch] = useState("");
  const [searchError, setSearchError] = useState("");
  const requestId = useRequestGate();
  const tenantId = query.get("tenant_id") ?? globalTenant;
  const [sessionId, setSessionId] = useState("");
  const [loading, setLoading] = useState(false);
  const [exploring, setExploring] = useState<Event | null>(null);

  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [sessions, setSessions] = useState<Session[]>([]);
  const [eventNameOptions, setEventNameOptions] = useState<ComboOption[]>([]);
  const { push } = useToast();
  useEffect(() => {
    setSessionId("");
  }, [tenantId]);

  useEffect(() => {
    function clearLinkedFilters(keys: string[]) {
      const url = new URL(window.location.href);
      if (!keys.some((key) => url.searchParams.has(key))) return;
      keys.forEach((key) => url.searchParams.delete(key));
      window.history.replaceState(null, "", url);
    }
    const clearTenant = () => clearLinkedFilters(["tenant_id"]);
    const clearTime = () => clearLinkedFilters(["from_ts", "to_ts"]);
    window.addEventListener("eye-tenant-change", clearTenant);
    window.addEventListener("eye-time-range-change", clearTime);
    return () => {
      window.removeEventListener("eye-tenant-change", clearTenant);
      window.removeEventListener("eye-time-range-change", clearTime);
    };
  }, []);

  const invalidSearch =
    !!textSearch &&
    (!tenantId ||
      globalFrom < 0 ||
      globalTo < globalFrom ||
      globalTo - globalFrom > 31 * 86400000 ||
      new TextEncoder().encode(textSearch).length > 256);
  const load = useCallback(async () => {
    if (scopeLoading || !globalTo) return;
    const id = requestId.begin();
    setSearchError("");
    setEvents([]);
    setTotalEvents(0);
    if (invalidSearch) {
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const page = await api.events.listPage({
        event_name: eventName,
        search: textSearch,
        tenant_id: tenantId,
        session_id: sessionId,
        from_ts: globalFrom,
        to_ts: globalTo,
        sort: "desc",
        limit: 10,
        offset: 0,
      });
      if (requestId.isCurrent(id)) {
        setEvents(page.items);
        setTotalEvents(page.total);
      }
    } catch (e) {
      if (requestId.isCurrent(id)) {
        if (textSearch) setSearchError("Could not search events.");
        else push("error", e instanceof ApiError ? e.message : "Failed to load events");
      }
    } finally {
      if (requestId.isCurrent(id)) setLoading(false);
    }
  }, [
    eventName,
    push,
    sessionId,
    tenantId,
    globalFrom,
    globalTo,
    scopeLoading,
    textSearch,
    invalidSearch,
    requestId,
  ]);

  async function loadTable(query: TableQuery) {
    if (scopeLoading || !globalTo || invalidSearch) return;
    const id = requestId.begin();
    setSearchError("");
    setLoading(true);
    try {
      const page = await api.events.listPage({
        event_name: eventName,
        search: textSearch,
        tenant_id: tenantId,
        session_id: sessionId,
        from_ts: globalFrom,
        to_ts: globalTo,
        sort: query.sortDir,
        limit: 10,
        offset: query.page * 10,
      });
      if (requestId.isCurrent(id)) {
        setEvents(page.items);
        setTotalEvents(page.total);
      }
    } catch (e) {
      if (requestId.isCurrent(id)) {
        if (textSearch) setSearchError("Could not search events.");
        else push("error", e instanceof ApiError ? e.message : "Failed to load events");
      }
    } finally {
      if (requestId.isCurrent(id)) setLoading(false);
    }
  }

  useEffect(() => {
    void load();
    api.tenants
      .list()
      .then(setTenants)
      .catch((e) => push("error", e instanceof ApiError ? e.message : "Failed to load tenants"));
    if (scopeLoading || !globalTo) return;
    api.sessions
      .list({ tenant_id: tenantId, from_ts: globalFrom, to_ts: globalTo })
      .then((page) => setSessions(page.items))
      .catch((e) => push("error", e instanceof ApiError ? e.message : "Failed to load sessions"));
    return () => {
      requestId.invalidate();
    };
  }, [load, push, scopeLoading, tenantId, globalFrom, globalTo, requestId]);

  useEffect(() => {
    if (!scopeLoading && globalTo)
      api
        .eventOptions(tenantId, "", false, { from_ts: globalFrom, to_ts: globalTo })
        .then((options) =>
          setEventNameOptions(
            (Array.isArray(options) ? options : []).map((option) => ({ value: option.value })),
          ),
        )
        .catch((e) => push("error", e instanceof ApiError ? e.message : "Failed to load event names"));
  }, [tenantId, push, globalFrom, globalTo, scopeLoading]);

  const tenantOptions: ComboOption[] = tenants.map((t) => ({ value: t.ID, label: t.Name }));
  const sessionOptions: ComboOption[] = sessions
    .filter((s) => !tenantId || s.TenantID === tenantId)
    .map((s) => ({ value: s.ID, label: `${s.EventCount} events` }));

  const columns: Column<Event>[] = [
    {
      key: "name",
      header: "Event",
      render: (e) => (
        <div>
          <EntityLink kind="event" id={e.EventID} label={e.EventName} />
          <IntelligenceTags tags={e.intelligence_tags} compact />
        </div>
      ),
      sortValue: (e) => e.EventName,
    },
    {
      key: "source",
      header: "Source",
      render: (e) => (
        <Badge tone={e.Source === "system" ? "warning" : "accent"}>{e.Source || "client"}</Badge>
      ),
    },
    { key: "session", header: "Session", render: (e) => <EntityLink kind="session" id={e.SessionID} /> },
    { key: "tenant", header: "Tenant", render: (e) => <EntityLink kind="tenant" id={e.TenantID} /> },
    { key: "payload", header: "Payload", render: (e) => <JsonView value={e.Payload} /> },
    { key: "dims", header: "Dims", render: (e) => <JsonView value={e.Dims} /> },
    {
      key: "time",
      header: "Ingested",
      render: (e) => (e.IngestTS ? new Date(e.IngestTS).toLocaleString() : "—"),
      sortValue: (e) => e.IngestTS,
    },
    {
      key: "actions",
      header: "Actions",
      render: (e) => (
        <button type="button" onClick={() => setExploring(e)} className="text-xs text-accent">
          Inspect
        </button>
      ),
    },
  ];

  return (
    <div>
      <PageHeader
        title={<>Events</>}
        description={<>Browse ingested events, filtered by name, tenant, or session.</>}
      />
      <details className="mt-4 rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm">
        <summary className="cursor-pointer font-medium text-fg">How event browsing works</summary>
        <p className="mt-2 text-fg-muted">
          Filters and sorting are sent to the API. Results are newest first by default and limited to the
          current page so large tenants remain responsive.
        </p>
      </details>

      <Section title="Filters" className="mt-6">
        <div className="flex flex-wrap items-end gap-3 p-5">
          <div className="min-w-[160px] flex-1">
            <Label>Event name</Label>
            <Combobox
              value={eventName}
              onChange={setEventName}
              options={eventNameOptions}
              placeholder="click"
            />
          </div>
          <div className="min-w-[160px] flex-1">
            <Label>Tenant ID</Label>
            <Combobox
              value={tenantId}
              onChange={setGlobalTenant}
              options={tenantOptions}
              placeholder="tenant id"
            />
          </div>
          <div className="min-w-[160px] flex-1">
            <Label>Session ID</Label>
            <Combobox
              value={sessionId}
              onChange={setSessionId}
              options={sessionOptions}
              placeholder="session id"
            />
          </div>
          <div className="min-w-[220px] flex-1">
            <label htmlFor="event-text-search" className="block text-sm">
              {translate("Search event content", language)}
            </label>
            <ControlInput
              id="event-text-search"
              value={searchDraft}
              maxLength={256}
              onChange={(event) => setSearchDraft(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") setTextSearch(searchDraft.trim());
              }}
              placeholder={translate("Name, payload or dimensions", language)}
              className="w-full rounded-md border border-border bg-surface px-3 py-2 text-sm text-fg"
            />
            <p className="mt-1 text-xs text-fg-muted">
              {translate("Literal text search requires a tenant and up to 31 days.", language)}
            </p>
          </div>
          <span className="text-xs text-fg-muted">
            {translate(linkedRange ? "Linked time range" : "Global range", language)}{" "}
            <bdi className="font-medium text-fg">{timeRangeLabel}</bdi>
          </span>
          <Button
            onClick={() => {
              const next = searchDraft.trim();
              if (next === textSearch) void load();
              else setTextSearch(next);
            }}
            loading={loading}
          >
            Apply
          </Button>
        </div>
      </Section>
      {invalidSearch && (
        <Notice tone="danger">
          {translate(
            "Select a tenant, a range of at most 31 days and a search term of at most 256 bytes.",
            language,
          )}
        </Notice>
      )}
      {searchError && <Notice tone="danger">{translate(searchError, language)}</Notice>}
      {exploring && <EventExplorer event={exploring} onClose={() => setExploring(null)} />}

      {!invalidSearch && !searchError && (
        <Section title={`Events (${totalEvents})`} className="mt-6">
          <DataTable
            key={JSON.stringify([tenantId, sessionId, eventName, textSearch, globalFrom, globalTo])}
            showFilter={false}
            columns={columns}
            rows={events}
            rowKey={(e) => e.EventID}
            emptyMessage="No events match these filters."
            serverSide
            totalRows={totalEvents}
            loading={loading}
            onQueryChange={loadTable}
          />
        </Section>
      )}
    </div>
  );
}
