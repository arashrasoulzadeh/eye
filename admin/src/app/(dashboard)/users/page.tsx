"use client";
import { Section, PageHeader, StatCard, Combobox, Badge, JsonView } from "@/components/DesignSystem";

import { PageControls } from "@/components/PageControls";
import { translate, useLanguage } from "@/components/LanguageContext";
import { IntelligenceTags } from "@/components/IntelligenceTags";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, Event, Session, Tenant, ApiError } from "@/lib/api";
import { LineTrend, BarBreakdown } from "@/components/Chart";
import { EntityLink } from "@/components/EntityLink";
import { useTenant } from "@/components/TenantContext";
import { useTimeRange } from "@/components/TimeRangeContext";

type UserRow = {
  id: string;
  sessions: number;
  events: number;
  lastSeen: string;
  online: boolean;
  browser: string;
  location: string;
  ip: string;
  userAgent: string;
};

function location(session: Session): string {
  const persisted = [session.City, session.Region, session.Country]
    .filter((item) => item && item.trim())
    .join(", ");
  if (persisted) return persisted;
  try {
    const device = JSON.parse(session.DeviceInfo || "{}") as Record<string, unknown>;
    const nested = (device.location || device.geo) as Record<string, unknown> | undefined;
    const value = (key: string) => device[key] ?? nested?.[key];
    return (
      [value("city"), value("region"), value("country")]
        .filter((item) => item !== undefined && item !== null && String(item).trim() !== "")
        .map(String)
        .join(", ") || "Location not provided"
    );
  } catch {
    return "Location not provided";
  }
}
function browser(ua: string): string {
  if (/edg\//i.test(ua)) return "Edge";
  if (/chrome|crios/i.test(ua)) return "Chrome";
  if (/firefox|fxios/i.test(ua)) return "Firefox";
  if (/safari/i.test(ua) && !/chrome/i.test(ua)) return "Safari";
  if (/android/i.test(ua)) return "Android WebView";
  return ua ? "Other" : "Unknown";
}

export default function UsersPage() {
  const { language } = useLanguage();
  const t = (s: string) => translate(s, language);
  const [profilePage, setProfilePage] = useState(0), [eventPage, setEventPage] = useState(0);
  const [search, setSearch] = useState(""), [profileFilter, setProfileFilter] = useState("");
  const request = useRef(0);
  const invalidateRequests = useCallback(() => { request.current++; }, []);
  useEffect(() => {
    const timer = window.setTimeout(() => setProfileFilter(search.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [search]);
  const [profileTotal, setProfileTotal] = useState(0), [eventTotal, setEventTotal] = useState(0);
  const { tenantId: globalTenant, loading: scopeLoading, setTenantId: setGlobalTenant } = useTenant();
  const { from: globalFrom, to: globalTo } = useTimeRange();
  const [tenants, setTenants] = useState<Tenant[]>([]),
    [tenant, setTenant] = useState(""),
    [sessions, setSessions] = useState<Session[]>([]),
    [events, setEvents] = useState<Event[]>([]),
    [loading, setLoading] = useState(true),
    [error, setError] = useState("");
  useEffect(() => { setProfilePage(0); setEventPage(0); }, [globalTenant, globalFrom, globalTo]);
  const load = useCallback(async () => {
    if (scopeLoading || !globalTo) return;
    const id = ++request.current;
    setLoading(true);
    setError("");
    try {
      const [sessionPage, recent] = await Promise.all([
        api.sessions.list({
          include_user_tags: true,
          profiles: true,
          filter: profileFilter,
          ...(tenant ? { tenant_id: tenant } : {}),
          limit: 25,
          offset: profilePage * 25,
          sort: "last_seen",
          dir: "desc",
          from_ts: globalFrom,
          to_ts: globalTo,
        }),
        api.events.listPage({
          ...(tenant ? { tenant_id: tenant } : {}),
          limit: 25,
          offset: eventPage * 25,
          sort: "desc",
          from_ts: globalFrom,
          to_ts: globalTo,
        }),
      ]);
      if (id !== request.current) return;
      setSessions(sessionPage.items);
      setProfileTotal(sessionPage.total);
      setEvents(recent.items);
      setEventTotal(recent.total);
    } catch (e) {
      if (id === request.current) setError(e instanceof ApiError ? e.message : "Failed to load users");
    } finally {
      if (id === request.current) setLoading(false);
    }
  }, [scopeLoading, globalFrom, globalTo, tenant, profilePage, eventPage, profileFilter]);
  useEffect(() => {
    api.tenants
      .list()
      .then((items) => {
        const available = Array.isArray(items) ? items : [];
        setTenants([{ ID: "", Name: "All tenants", APIKey: "", CreatedAt: "" }, ...available]);
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    setTenant(globalTenant);
  }, [globalTenant]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 15000);
    return () => { window.clearInterval(timer); invalidateRequests(); };
  }, [load, invalidateRequests]);

  const tagsByUser = new Map<string, Set<string>>();
  sessions.forEach((session) => {
    const id = `${session.IP || "unknown"}|${session.UserAgent || "unknown"}`;
    const values = tagsByUser.get(id) ?? new Set<string>();
    session.user_intelligence_tags?.forEach((tag) => values.add(tag));
    tagsByUser.set(id, values);
  });
  const users = useMemo<UserRow[]>(() => {
    const grouped = new Map<string, UserRow>();
    const safeSessions = Array.isArray(sessions) ? sessions : [];
    safeSessions.forEach((session) => {
      const id = `${session.IP || "unknown"}|${session.UserAgent || "unknown"}`;
      const current = grouped.get(id) || {
        id,
        sessions: 0,
        events: 0,
        lastSeen: session.LastSeen,
        online: false,
        browser: browser(session.UserAgent),
        location: location(session),
        ip: session.IP || "Unknown",
        userAgent: session.UserAgent || "Unknown",
      };
      current.sessions += session.ProfileSessions ?? 1;
      current.events += session.ProfileEvents ?? session.EventCount ?? 0;
      current.lastSeen =
        new Date(current.lastSeen).getTime() > new Date(session.LastSeen).getTime()
          ? current.lastSeen
          : session.LastSeen;
      current.online = new Date(current.lastSeen).getTime() >= Date.now() - 5 * 60 * 1000;
      grouped.set(id, current);
    });
    return [...grouped.values()].sort(
      (a, b) => new Date(b.lastSeen).getTime() - new Date(a.lastSeen).getTime(),
    );
  }, [sessions]);
  const browserChart = useMemo(
    () =>
      [
        ...users.reduce(
          (m, user) => m.set(user.browser, (m.get(user.browser) || 0) + 1),
          new Map<string, number>(),
        ),
      ].map(([label, value]) => ({ label, value })),
    [users],
  );
  const locationChart = useMemo(
    () =>
      [
        ...users.reduce(
          (m, user) => m.set(user.location, (m.get(user.location) || 0) + 1),
          new Map<string, number>(),
        ),
      ]
        .sort((a, b) => b[1] - a[1])
        .slice(0, 8)
        .map(([label, value]) => ({ label, value })),
    [users],
  );
  const activityChart = useMemo(() => {
    const counts = new Map<string, number>();
    const safeEvents = Array.isArray(events) ? events : [];
    safeEvents.forEach((event) => {
      const label = new Date(event.ClientTS).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
      counts.set(label, (counts.get(label) || 0) + 1);
    });
    return [...counts.entries()].map(([label, value]) => ({ label, value }));
  }, [events]);
  const eventBreakdown = useMemo(() => {
    const counts = new Map<string, number>();
    events.forEach(event => counts.set(event.EventName, (counts.get(event.EventName) || 0) + 1));
    return [...counts].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([label, value]) => ({ label, value }));
  }, [events]);
  const statusChart = useMemo(() => [
    { label: translate("Online", language), value: users.filter(user => user.online).length },
    { label: translate("Offline", language), value: users.filter(user => !user.online).length },
  ], [users, language]);
  const copy = (value: unknown) =>
    void navigator.clipboard?.writeText(typeof value === "string" ? value : JSON.stringify(value, null, 2));

  return (
    <div>
      <div className="flex flex-wrap items-end justify-between gap-4">
        <PageHeader
          title={<>Users</>}
          description={
            <>
              Tenant-scoped user intelligence built from session fingerprints. Data refreshes every 15
              seconds.
            </>
          }
        />
        <Combobox
          value={tenant}
          onChange={setGlobalTenant}
          options={tenants.map((item) => ({ value: item.ID, label: item.Name }))}
          placeholder="Select tenant"
        />
      </div>
      {error && (
        <p className="mt-4 rounded border border-danger/30 bg-danger/5 p-3 text-sm text-danger">{error}</p>
      )}
      <div className="mt-6 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-5">
        <StatCard label="Users" value={profileTotal.toLocaleString()} hint={t("Unique fingerprints")} />
        <StatCard
          label="Online"
          value={users.filter((user) => user.online).length.toLocaleString()}
          hint="Last 5 minutes"
        />
        <StatCard label="Sessions" value={sessions.length.toLocaleString()} hint={t("Profiles on this page")} />
        <StatCard
          label="Events"
          value={users.reduce((sum, user) => sum + user.events, 0).toLocaleString()}
          hint="Across loaded sessions"
        />
        <StatCard
          label="Browsers"
          value={new Set(users.map((user) => user.browser)).size.toLocaleString()}
          hint="Detected families"
        />
      </div>
      <div className="mt-6 grid gap-6 lg:grid-cols-3">
        <Section title={t("Recent event activity")}>
          <div className="p-4">
            <LineTrend data={activityChart} />
          </div>
        </Section>
        <Section title={t("Browsers on this page")}>
          <div className="p-4">
            <BarBreakdown data={browserChart} />
          </div>
        </Section>
        <Section title={t("Locations on this page")}>
          <div className="p-4">
            <BarBreakdown data={locationChart} />
          </div>
        </Section>
      </div>
      <details className="mt-6 rounded-xl border border-border bg-surface p-4">
        <summary className="cursor-pointer text-sm font-medium">{t("User insights")}</summary>
        <div className="mt-4 grid gap-5 md:grid-cols-2">
          <div><h3 className="mb-2 text-sm text-fg-muted">{t("Status on this page")}</h3><BarBreakdown data={statusChart} /></div>
          <div><h3 className="mb-2 text-sm text-fg-muted">{t("Most frequent events on this page")}</h3><BarBreakdown data={eventBreakdown} /></div>
        </div>
      </details>
      <Section
        title={`${t("User profiles")} (${profileTotal})`}
        action={<span className="text-xs text-fg-muted">{loading ? "Refreshing…" : "Live snapshot"}</span>}
        className="mt-6"
      >
        <div className="border-b border-border p-4">
          <label className="block space-y-1 text-sm">
            <span>{t("Search user profiles")}</span>
            <input type="search" value={search} onChange={e => { setSearch(e.target.value); setProfilePage(0); }}
              placeholder={t("Search IP or browser")} className="w-full max-w-sm rounded-lg border border-border bg-surface px-3 py-2" />
          </label>
        </div>
        {!users.length && !loading ? (
          <p className="p-5 text-sm text-fg-muted">No users found for this tenant.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead>
                <tr className="border-b border-border text-xs uppercase text-fg-muted">
                  <th className="px-5 py-3">Status</th>
                  <th className="px-5 py-3">Location</th>
                  <th className="px-5 py-3">Browser / IP</th>
                  <th className="px-5 py-3">Sessions</th>
                  <th className="px-5 py-3">Events</th>
                  <th className="px-5 py-3">Last seen</th>
                  <th className="px-5 py-3 text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {users.map((user) => (
                  <tr key={user.id} className="border-b border-border last:border-0 hover:bg-surface-2/60">
                    <td className="px-5 py-3">
                      <Badge tone={user.online ? "success" : "neutral"}>
                        {user.online ? "Online" : "Offline"}
                      </Badge>
                    </td>
                    <td className="px-5 py-3">
                      <div className="font-medium text-fg">{user.location}</div>
                      <IntelligenceTags tags={[...(tagsByUser.get(user.id) ?? [])].sort()} compact />
                    </td>
                    <td className="px-5 py-3">
                      <div>{user.browser}</div>
                      <div className="font-mono text-xs text-fg-muted">{user.ip}</div>
                    </td>
                    <td className="px-5 py-3">{user.sessions}</td>
                    <td className="px-5 py-3">{user.events}</td>
                    <td className="px-5 py-3 text-xs text-fg-muted">
                      {user.lastSeen ? new Date(user.lastSeen).toLocaleString() : "—"}
                    </td>
                    <td className="px-5 py-3 text-right">
                      <a
                        className="mr-3 text-xs text-accent hover:underline"
                        href={`/users/${encodeURIComponent(user.id)}`}
                      >
                        View
                      </a>
                      <button className="text-xs text-accent" onClick={() => copy(user.userAgent)}>
                        Copy UA
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <PageControls page={profilePage} total={profileTotal} size={25} onChange={setProfilePage} disabled={loading} />
      </Section>
      <Section title={t("Recent tenant events")} className="mt-6">
        <div className="divide-y divide-border">
          {events.length ? (
            events.map((event, index) => (
              <div
                key={event.EventID || `${event.EventName}-${event.ClientTS}-${index}`}
                className="flex items-center justify-between gap-3 px-5 py-3 text-sm"
              >
                <div>
                  <EntityLink
                    kind="event"
                    id={event.EventID}
                    label={event.EventName}
                    tags={event.intelligence_tags}
                  />
                  <p className="text-xs text-fg-muted">
                    Session <EntityLink kind="session" id={event.SessionID} />
                  </p>
                </div>
                <span className="text-xs text-fg-muted">{new Date(event.ClientTS).toLocaleString()}</span>
                <JsonView value={event.Payload} />
              </div>
            ))
          ) : (
            <p className="p-5 text-sm text-fg-muted">No recent events.</p>
          )}
        </div>
        <PageControls page={eventPage} total={eventTotal} size={25} onChange={setEventPage} disabled={loading} />
      </Section>
    </div>
  );
}
