"use client";
import { PageHeader, Section, ControlInput, Notice } from "@/components/DesignSystem";

import { useRequestGate } from "@/lib/request-gate";
import { Suspense, useCallback, useEffect, useState } from "react";
import { useSearchParams } from "next/navigation";
import { translate, useLanguage } from "@/components/LanguageContext";
import { api, Event, Tenant, ApiError } from "@/lib/api";

import { DataTable, TableQuery } from "@/components/DataTable";
import { FormField } from "@/components/FormField";
import { FilterBar } from "@/components/FilterBar";
import { EventNameSelect } from "@/components/EventNameSelect";
import { RemoteSelect } from "@/components/RemoteSelect";
import { SmartSelect } from "@/components/SmartSelect";
import { updateFilterUrl } from "@/lib/filter-url";
import { Button } from "@/components/Button";
import { useToast } from "@/components/Toast";
import { useTenant } from "@/components/TenantContext";
import { formatTimeRange, useTimeRange } from "@/components/TimeRangeContext";
import { eventColumns } from "@/components/EventColumns";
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
  return <EventsExplorer query={query} />;
}

function EventsExplorer({
  query,
}: {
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
  const t = (value: string) => translate(value, language);
  const eventName = query.get("event_name") ?? "";
  const textSearch = query.get("search") ?? "";
  const sessionId = query.get("session_id") ?? "";
  const [searchDraft, setSearchDraft] = useState(textSearch);
  useEffect(() => { setSearchDraft(textSearch); }, [textSearch]);
  const [searchError, setSearchError] = useState("");
  const requestId = useRequestGate();
  const tenantId = query.get("tenant_id") ?? globalTenant;
  const [loading, setLoading] = useState(false);
  const [exploring, setExploring] = useState<Event | null>(null);

  const [tenants, setTenants] = useState<Tenant[]>([]);
  const { push } = useToast();
  const loadSessions = useCallback(async (search: string) => {
    const page = await api.sessions.list({ tenant_id: tenantId, filter: search, from_ts: globalFrom, to_ts: globalTo, limit: 50 });
    return page.items.map(session => ({ value: session.ID, label: session.ID }));
  }, [tenantId, globalFrom, globalTo]);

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
    return () => { requestId.invalidate(); };
  }, [load, requestId]);

  useEffect(() => {
    let active = true;
    api.tenants.list().then(rows => { if (active) setTenants(rows); })
      .catch(() => undefined);
    return () => { active = false; };
  }, []);

  function changeTenant(value: string) {
    updateFilterUrl({ tenant_id: "", session_id: "" });
    setGlobalTenant(value);
  }
  function applySearch() {
    const next = searchDraft.trim();
    if (next === textSearch) void load();
    else updateFilterUrl({ search: next });
  }
  const filters = [
    ...(eventName ? [{ key: "event", label: "Event name", value: eventName, onRemove: () => updateFilterUrl({ event_name: "" }) }] : []),
    ...(sessionId ? [{ key: "session", label: "Session ID", value: sessionId, onRemove: () => updateFilterUrl({ session_id: "" }) }] : []),
    ...(textSearch ? [{ key: "search", label: "Search", value: textSearch, onRemove: () => updateFilterUrl({ search: "" }) }] : []),
  ];
  const columns = eventColumns(setExploring);

  return (
    <div>
      <PageHeader
        title={t("Events")}
        description={t("Browse ingested events, filtered by name, tenant, or session.")}
      />

      <FilterBar filters={filters} onClear={() => {
        updateFilterUrl({ event_name: "", session_id: "", search: "" });
        setSearchDraft("");
      }} advanced={<>
        <div className="min-w-52 flex-1">
          <FormField label={t("Tenant ID")}>
            <SmartSelect searchable value={tenantId} onChange={event => changeTenant(event.target.value)}>
              <option value="">{t("All tenants")}</option>
              {tenantId && !tenants.some(item => item.ID === tenantId) && <option value={tenantId}>{tenantId}</option>}
              {tenants.map(item => <option key={item.ID} value={item.ID}>{item.Name}</option>)}
            </SmartSelect>
          </FormField>
        </div>
        <div className="min-w-52 flex-1">
          <FormField label={t("Session ID")}>
            <RemoteSelect value={sessionId} onChange={value => updateFilterUrl({ session_id: value })}
              loadOptions={loadSessions} placeholder={t("Search sessions")} />
          </FormField>
        </div>
        <div className="min-w-52 flex-1">
          <FormField label={t("Search event content")} hint={t("Literal text search requires a tenant and up to 31 days.")}>
            <ControlInput value={searchDraft} maxLength={256} placeholder={t("Name, payload or dimensions")}
              onChange={event => setSearchDraft(event.target.value)}
              onKeyDown={event => { if (event.key === "Enter") applySearch(); }} />
          </FormField>
        </div>
        <Button onClick={applySearch} loading={loading}>{t("Apply")}</Button>
      </>}>
        <div className="min-w-52 flex-1">
          <FormField label={t("Event name")}>
            <EventNameSelect value={eventName} onChange={value => updateFilterUrl({ event_name: value })}
              tenant={tenantId} from={globalFrom} to={globalTo} />
          </FormField>
        </div>
        <span className="pb-2 text-xs text-fg-muted">
          {t(linkedRange ? "Linked time range" : "Global range")} <bdi className="font-medium text-fg">{timeRangeLabel}</bdi>
        </span>
      </FilterBar>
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
        <Section title={`${t("Events")} (${totalEvents.toLocaleString(language)})`} className="mt-6">
          <DataTable
            key={JSON.stringify([tenantId, sessionId, eventName, textSearch, globalFrom, globalTo])}
            showFilter={false}
            columns={columns}
            rows={events}
            rowKey={(e) => e.EventID}
            emptyMessage={t("No events match these filters.")}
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
