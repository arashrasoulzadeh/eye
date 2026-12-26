"use client";
import { PageHeader, Section, PageTitle } from "@/components/DesignSystem";

import { useRequestGate } from "@/lib/request-gate";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";
import { IntelligenceTags } from "@/components/IntelligenceTags";
import { useEffect, useMemo, useRef, useState } from "react";
import { useParams } from "next/navigation";
import Link from "next/link";
import { api, Session, Event, Tenant, ApiError } from "@/lib/api";

import { DataTable, Column, TableQuery } from "@/components/DataTable";
import { Badge } from "@/components/Badge";
import { EntityLink } from "@/components/EntityLink";
import { JsonView } from "@/components/JsonView";
import { useToast } from "@/components/Toast";
import { translate, useLanguage } from "@/components/LanguageContext";
import { startDurableSessionStream, type DurableSessionStatus } from "@/lib/durable-session-stream";

function uniqueEvents(events: Event[]): Event[] {
  const seen = new Set<string>();
  return events.filter((event) => {
    if (!event.EventID || seen.has(event.EventID)) return false;
    seen.add(event.EventID);
    return true;
  });
}

export default function SessionDetailClient() {
  const params = useParams<{ id: string }>();
  const sessionId = params.id;
  const { tenantId, loading: scopeLoading } = useTenant();
  const { from, to } = useTimeRange();
  const { push } = useToast();
  const { language } = useLanguage();
  const scopeKey = JSON.stringify([sessionId, tenantId, from, to]);

  const [session, setSession] = useState<Session | null>(null);
  const [detailsVerified, setDetailsVerified] = useState(false);
  const resolvedTenant = session?.TenantID;
  const resolvedSessionId = session?.ID;
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [events, setEvents] = useState<Event[]>([]);
  const [tableEvents, setTableEvents] = useState<Event[]>([]);
  const [eventTotal, setEventTotal] = useState(0);
  const [tableLoading, setTableLoading] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [notFound, setNotFound] = useState(false);
  const [loadedScope, setLoadedScope] = useState("");
  const [streamStatus, setStreamStatus] = useState<DurableSessionStatus>("connecting");
  const [tableGeneration, setTableGeneration] = useState(0);
  const tableRequest = useRequestGate();
  const journeyRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (scopeLoading) return;
    let cancelled = false;
    async function load() {
      tableRequest.invalidate();
      setLoading(true);
      setLoadError("");
      setEvents([]);
      setTableEvents([]);
      setEventTotal(0);
      setTableLoading(false);
      setStreamStatus("connecting");
      setDetailsVerified(false);
      try {
        const [s, tenants] = await Promise.all([api.sessions.get(sessionId, tenantId), api.tenants.list()]);
        if (cancelled) return;
        if (!s || s.ID !== sessionId || (tenantId && s.TenantID !== tenantId)) {
          setSession(null);
          setTenant(null);
          setNotFound(true);
          return;
        }
        // Render a bounded historical view while durable support is negotiated.
        // Never query session history without its actual tenant scope.
        const filters = {
          session_id: sessionId,
          tenant_id: s.TenantID,
          from_ts: from || undefined,
          to_ts: to || undefined,
          fresh: true,
        };
        const [sessionEvents, firstEventPage] = await Promise.all([
          api.events.list({ ...filters, limit: 100, offset: 0, sort: "desc" }),
          api.events.listPage({ ...filters, limit: 10, offset: 0, sort: "asc" }),
        ]);
        if (cancelled) return;
        setSession(s);
        setDetailsVerified(true);
        setNotFound(false);
        setTenant(tenants.find((t) => t.ID === s.TenantID) || null);
        const matches = (e: Event) => e.TenantID === s.TenantID && e.SessionID === sessionId;
        setEvents(uniqueEvents(sessionEvents.filter(matches)));
        setTableEvents(uniqueEvents(firstEventPage.items.filter(matches)));
        setEventTotal(firstEventPage.total);
      } catch (e) {
        if (!cancelled) {
          const message = e instanceof ApiError ? e.message : "Failed to load session";
          setLoadError(message);
          push("error", message);
        }
      } finally {
        if (!cancelled) {
          setLoadedScope(scopeKey);
          setLoading(false);
        }
      }
    }
    void load();
    return () => {
      cancelled = true;
      tableRequest.invalidate();
    };
  }, [sessionId, push, tenantId, scopeLoading, from, to, scopeKey, tableRequest]);

  async function loadEventTable(query: TableQuery) {
    if (!session || loadedScope !== scopeKey || streamStatus === "resetting") return;
    const request = tableRequest.begin();
    setTableLoading(true);
    try {
      const page = await api.events.listPage({
        session_id: sessionId,
        tenant_id: session.TenantID,
        from_ts: from || undefined,
        fresh: true,
        limit: 10,
        offset: query.page * 10,
        sort: query.sortDir,
      });
      if (!tableRequest.isCurrent(request)) return;
      setTableEvents(
        uniqueEvents(page.items.filter((e) => e.TenantID === session.TenantID && e.SessionID === sessionId)),
      );
      setEventTotal(page.total);
    } catch (e) {
      if (!tableRequest.isCurrent(request)) return;
      const message = e instanceof ApiError ? e.message : "Failed to load session events";
      setLoadError(message);
      push("error", message);
    } finally {
      if (tableRequest.isCurrent(request)) setTableLoading(false);
    }
  }

  // Acknowledge a durable checkpoint before reloading history. Concurrent
  // committed frames are buffered and merged by EventID by the controller.
  useEffect(() => {
    if (
      !sessionId ||
      scopeLoading ||
      loading ||
      loadedScope !== scopeKey ||
      !resolvedTenant ||
      resolvedSessionId !== sessionId ||
      (tenantId && resolvedTenant !== tenantId)
    )
      return;
    const actualTenant = resolvedTenant;
    const stop = startDurableSessionStream({
      tenantId: actualTenant,
      sessionId,
      from,
      loadHistory: async () => {
        const filters = {
          session_id: sessionId,
          tenant_id: actualTenant,
          from_ts: from || undefined,
          fresh: true,
        };
        const [rows, page, freshSession] = await Promise.all([
          api.events.list({ ...filters, limit: 500, offset: 0, sort: "desc" }),
          api.events.listPage({ ...filters, limit: 10, offset: 0, sort: "asc" }),
          api.sessions.get(sessionId, actualTenant),
        ]);
        if (!freshSession || freshSession.ID !== sessionId || freshSession.TenantID !== actualTenant) {
          throw new Error("session changed during reconciliation");
        }
        return { rows, tableRows: page.items, total: page.total, session: freshSession };
      },
      onRows: setEvents,
      onHistory: ({ tableRows, total, session: freshSession }) => {
        if (freshSession) {
          setSession(freshSession);
          setDetailsVerified(true);
        }
        tableRequest.invalidate();
        setTableEvents(uniqueEvents(tableRows));
        setEventTotal(total);
        setTableLoading(false);
        setTableGeneration((n) => n + 1);
      },
      onReset: () => {
        setDetailsVerified(false);
        tableRequest.invalidate();
        setEvents([]);
        setTableEvents([]);
        setEventTotal(0);
        setTableLoading(false);
        setTableGeneration((n) => n + 1);
      },
      onUnavailable: () => {
        setSession(null);
        setTenant(null);
        setLoadError("");
        setNotFound(true);
      },
      onStatus: setStreamStatus,
    });
    return stop;
  }, [
    sessionId,
    resolvedTenant,
    resolvedSessionId,
    tenantId,
    scopeLoading,
    from,
    scopeKey,
    loadedScope,
    loading,
    tableRequest,
  ]);

  const deviceEntries = useMemo(() => {
    if (!session) return [];
    const persisted = Object.entries({
      country: session.Country,
      region: session.Region,
      city: session.City,
      latitude: session.Latitude,
      longitude: session.Longitude,
      timezone: session.Timezone,
    }).filter(([, value]) => value !== undefined && value !== null && value !== "");
    if (!session.DeviceInfo) return persisted;
    try {
      const parsed = JSON.parse(session.DeviceInfo) as Record<string, unknown>;
      return [...persisted, ...Object.entries(parsed)].filter(
        ([, v]) => v !== undefined && v !== null && v !== "",
      );
    } catch {
      return [];
    }
  }, [session]);

  const columns: Column<Event>[] = [
    {
      key: "name",
      header: "Event",
      render: (e) => (
        <EntityLink kind="event" id={e.EventID} label={e.EventName} tags={e.intelligence_tags} />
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
    { key: "payload", header: "Payload", render: (e) => <JsonView value={e.Payload} /> },
    { key: "dims", header: "Dims", render: (e) => <JsonView value={e.Dims} /> },
    {
      key: "time",
      header: "Ingested",
      render: (e) => (e.IngestTS ? new Date(e.IngestTS).toLocaleString() : "—"),
      sortValue: (e) => e.IngestTS,
    },
  ];

  const journey = useMemo(() => {
    type JourneyItem = Event & { repeatCount: number; lastTS: number };
    const ordered = [...events].sort((a, b) => a.ClientTS - b.ClientTS);
    return ordered.reduce<JourneyItem[]>((items, event) => {
      const previous = items.find((item) => item.EventName === event.EventName);
      if (previous) {
        previous.repeatCount += 1;
        previous.lastTS = Math.max(previous.lastTS, event.ClientTS);
        return items;
      }
      items.push({ ...event, repeatCount: 1, lastTS: event.ClientTS });
      return items;
    }, []);
  }, [events]);

  useEffect(() => {
    const container = journeyRef.current;
    if (container && typeof container.scrollTo === "function") {
      container.scrollTo({ left: container.scrollWidth, behavior: "smooth" });
    }
  }, [journey.length, events.length]);

  if (scopeLoading || loading || loadedScope !== scopeKey) {
    return <p className="text-sm text-fg-muted">Loading session…</p>;
  }

  if (loadError) {
    return (
      <div>
        <PageTitle>Unable to load session</PageTitle>
        <p className="mt-2 text-sm text-danger">{loadError}</p>
        <Link href="/sessions" className="mt-4 inline-block text-sm text-accent hover:underline">
          Back to sessions
        </Link>
      </div>
    );
  }

  if (notFound || !session) {
    return (
      <div>
        <PageHeader
          title={<>Session not found</>}
          description={
            <>
              No session with id <span className="font-mono">{sessionId}</span>.
            </>
          }
        />
        <Link href="/sessions" className="mt-4 inline-block text-sm text-accent hover:underline">
          Back to sessions
        </Link>
      </div>
    );
  }

  return (
    <div>
      <div>
        <PageHeader
          title={<>Session</>}
          description={
            <>
              <span className="font-mono text-xs">{session.ID}</span>
              <span>·</span>
              <span>tenant</span>
              {tenant ? (
                <a href={`/tenants/${tenant.ID}`} className="text-accent hover:underline">
                  {tenant.Name}
                </a>
              ) : (
                <EntityLink kind="tenant" id={session.TenantID} />
              )}
            </>
          }
        />
        {detailsVerified && <IntelligenceTags tags={session.intelligence_tags} />}
        <p role="status" aria-live="polite" className="mt-2 text-xs text-fg-muted">
          {translate(
            {
              connecting: "Connecting to durable events",
              loading: "Reconciling event history",
              live: "Durable event stream live",
              reconnecting: "Event stream disconnected; reconnecting",
              resetting: "Event checkpoint expired; reloading history",
            }[streamStatus],
            language,
          )}
        </p>
        <details className="mt-4 rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm">
          <summary className="cursor-pointer font-medium text-fg">Session detail help</summary>
          <p className="mt-2 text-fg-muted">
            This view combines server session metadata with a deduplicated journey and live event updates.
            Event rows link to their complete payload and dimensions.
          </p>
        </details>
      </div>

      {detailsVerified && (
        <Section title="Device" className="mt-6">
          <div className="grid grid-cols-1 gap-x-6 gap-y-2 p-5 text-sm sm:grid-cols-2">
            <div>
              <div className="text-xs font-medium text-fg-muted">IP</div>
              <div className="font-mono text-fg">{session.IP || "—"}</div>
            </div>
            <div>
              <div className="text-xs font-medium text-fg-muted">User agent</div>
              <div className="break-all font-mono text-xs text-fg">{session.UserAgent || "—"}</div>
            </div>
            {deviceEntries.length > 0 ? (
              deviceEntries.map(([k, v]) => (
                <div key={k}>
                  <div className="text-xs font-medium text-fg-muted">{k}</div>
                  <div className="font-mono text-fg">{String(v)}</div>
                </div>
              ))
            ) : (
              <div className="text-fg-muted sm:col-span-2">
                No client-supplied device info for this session.
              </div>
            )}
          </div>
        </Section>
      )}

      <Section
        title="Session journey"
        action={<span className="text-xs text-fg-muted">aggregated timeline</span>}
        className="mt-6"
      >
        <div className="p-5">
          {journey.length === 0 ? (
            <p className="text-sm text-fg-muted">No events yet.</p>
          ) : (
            <div ref={journeyRef} className="overflow-x-auto pb-3">
              <div className="flex min-w-max items-center px-4">
                {journey.map((event, index) => {
                  return (
                    <div key={event.EventID} className="flex items-center">
                      <div className="relative w-44 rounded-xl border border-accent/30 bg-surface-2 px-3 py-3 text-center shadow-sm">
                        <div className="mx-auto mb-2 h-3 w-3 rounded-full bg-accent ring-4 ring-accent/10" />
                        <div className="truncate font-medium text-fg" title={event.EventName}>
                          {event.EventName + "\u200b"}
                        </div>
                        <div className="mt-1 text-xs font-semibold text-accent">×{event.repeatCount}</div>
                        <div className="mt-1 text-[11px] text-fg-muted">
                          {new Date(event.ClientTS).toLocaleTimeString([], {
                            hour: "2-digit",
                            minute: "2-digit",
                          })}
                          {event.repeatCount > 1 &&
                            ` → ${new Date(event.lastTS).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`}
                        </div>
                        <div className="mt-2">
                          <EntityLink
                            kind="event"
                            id={event.EventID}
                            label="Open"
                            tags={event.intelligence_tags}
                          />
                        </div>
                      </div>
                      {index < journey.length - 1 && (
                        <div className="h-0.5 w-12 bg-gradient-to-r from-accent to-accent/30" />
                      )}
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </div>
      </Section>

      <Section title={`Events in this session (${eventTotal})`} className="mt-6">
        <DataTable
          key={tableGeneration}
          columns={columns}
          rows={tableEvents}
          rowKey={(e) => e.EventID}
          emptyMessage="No events recorded for this session yet."
          pageSize={10}
          defaultSortKey="time"
          serverSide
          totalRows={eventTotal}
          loading={tableLoading}
          onQueryChange={(query) => void loadEventTable(query)}
        />
      </Section>
    </div>
  );
}
