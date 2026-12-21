"use client";
import Link from "next/link";
import { useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { Combobox } from "@/components/Combobox";
import { useTenant } from "@/components/TenantContext";
import { TimeRangeSelector } from "@/components/TimeRangeContext";
import { LanguageSwitcher, translate, useLanguage } from "@/components/LanguageContext";

const NAV = [
  { href: "/dashboard", label: "Dashboard", icon: "⌂" },
  { href: "/query", label: "Query Explorer", icon: "⌘" },
  { href: "/dimensions", label: "Dimensions Explorer", icon: "▦" },
  { href: "/stream", label: "Live Stream", icon: "◉" },
  { href: "/analytics", label: "Analytics", icon: "▥" },
  { href: "/analytics/funnel", label: "Funnels", icon: "↘" },
  { href: "/analytics/retention", label: "Retention", icon: "↺" },
  { href: "/health", label: "Health Center", icon: "♥" },
  { href: "/tenants", label: "Tenants", icon: "◆" },
  { href: "/sessions", label: "Sessions", icon: "⎘" },
  { href: "/users", label: "Users", icon: "♙" },
  { href: "/intelligence", label: "Intelligence", icon: "✦" },
  { href: "/leaderboards", label: "Leaderboards", icon: "♜" },
  { href: "/events", label: "Events", icon: "▤" },
  { href: "/alerts", label: "Alerts", icon: "!" },
  { href: "/operations", label: "Operations", icon: "⚑" },
  { href: "/admin-users", label: "Admin Users", icon: "♙" },
  { href: "/admin-teams", label: "Admin Teams", icon: "♧" },
  { href: "/graphs", label: "Graphs", icon: "◒" },
  { href: "/questions", label: "Questions", icon: "?" },
  { href: "/test-event", label: "Test Event", icon: "▶" },
  { href: "/cdn-test", label: "CDN Test", icon: "⧉" },
  { href: "/schemas", label: "Schemas", icon: "{ }" },
  { href: "/cohorts", label: "Cohorts", icon: "◔" },
  { href: "/feature-flags", label: "Feature Flags", icon: "⚙" },
  { href: "/compression", label: "Compression & Storage", icon: "▣" },
  { href: "/aggregations", label: "Aggregations", icon: "Σ" },
  { href: "/anomalies", label: "Anomalies", icon: "△" },
  { href: "/audit-log", label: "Audit Log", icon: "≡" },
  { href: "/dead-letters", label: "Dead Letters", icon: "!" },
  { href: "/replay", label: "Replay", icon: "↻" },
  { href: "/experiments", label: "Experiments", icon: "◈" },
  { href: "/settings", label: "Settings", icon: "⚙" },
  { href: "/slo", label: "SLO & Error Budget", icon: "◷" },
];

export function Sidebar() {
  const pathname = usePathname();
  const router = useRouter();
  const [moreOpen, setMoreOpen] = useState(false);
  const { tenants, tenantId, setTenantId, loading, error, refreshTenants } = useTenant();
  const { language } = useLanguage();
  const primary = NAV.slice(0, 12);
  const secondary = NAV.slice(12);
  // Analytics has dedicated child routes. Keep the parent exact-match only so
  // Funnel and Retention never appear selected at the same time as Analytics.
  const isActive = (href: string) => pathname === href || (href !== "/analytics" && pathname?.startsWith(href + "/"));
  const secondaryActive = secondary.some((item) => isActive(item.href));
  const release = (process.env.NEXT_PUBLIC_RELEASE || "development").replace(/^sha-/, "").slice(0, 12);

  async function logout() {
    await fetch("/api/logout", { method: "POST" });
    router.push("/login");
  }

  return (
    <aside className="flex w-full shrink-0 flex-col border-b border-border bg-surface md:sticky md:top-0 md:h-screen md:w-56 md:border-b-0 md:border-e">
      <div className="flex items-center justify-between gap-2 px-4 py-3">
        <div className="flex items-center gap-2">
        <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-accent text-sm font-bold text-accent-fg">
          e
        </div>
        <span className="text-sm font-semibold text-fg">eye</span>
        </div>
        <LanguageSwitcher />
      </div>
      <div className="px-3 pb-3">
        <label className="mb-1 block px-2 text-[10px] font-medium uppercase tracking-wide text-fg-muted">{translate("Tenant scope", language)}</label>
        <Combobox selectionOnly disabled={loading || error} ariaLabel={translate("Tenant scope", language)}
          value={tenantId} onChange={setTenantId}
          options={[{ value: "", label: translate("All tenants", language) }, ...tenants.map((item) => ({ value: item.ID, label: item.Name }))]}
          placeholder={translate(loading ? "Loading tenants…" : "Search tenants", language)}
          emptyMessage={translate("No results", language)} />
        {loading && <p role="status" className="mt-1 px-2 text-xs text-fg-muted">{translate("Loading tenants…", language)}</p>}
        {error && <div role="alert" className="mt-1 px-2 text-xs text-fg-muted">
          {translate("Could not load tenants", language)}{" "}
          <button type="button" onClick={refreshTenants} className="text-accent underline">{translate("Retry loading tenants", language)}</button>
        </div>}
        <label className="mb-1 mt-3 block px-2 text-[10px] font-medium uppercase tracking-wide text-fg-muted">{translate("Global time", language)}</label>
        <TimeRangeSelector />
      </div>
      <nav className="min-h-0 flex-1 space-y-0.5 overflow-y-auto px-3 max-md:max-h-52">
        {primary.map((item) => {
          const active = isActive(item.href);
          return (
            <Link
              key={item.href}
              aria-current={active ? "page" : undefined}
              onClick={() => setMoreOpen(false)}
              href={item.href}
              className={`flex items-center gap-3 rounded-md px-3 py-1.5 text-sm transition-colors ${
                active ? "bg-accent/10 text-accent font-medium" : "text-fg-muted hover:bg-surface-2 hover:text-fg"
              }`}
            >
              <span className="w-4 text-center text-xs">{item.icon}</span>
              {translate(item.label, language)}
            </Link>
          );
        })}
        <button type="button" aria-expanded={moreOpen} onClick={() => setMoreOpen((open) => !open)} className={`flex w-full items-center justify-between rounded-md px-3 py-1.5 text-sm ${secondaryActive ? "bg-accent/10 text-accent font-medium" : "text-fg-muted hover:bg-surface-2 hover:text-fg"}`}>
          <span className="flex items-center gap-3"><span className="w-4 text-center text-xs">⋯</span>{translate("More", language)} </span>
          <span className="text-xs">{moreOpen ? "▴" : "▾"}</span>
        </button>
        {moreOpen && <div data-testid="sidebar-more-items" className="mt-1 border-s border-border ps-2">{secondary.map((item) => {
          const active = isActive(item.href);
          return <Link key={item.href} href={item.href} aria-current={active ? "page" : undefined} onClick={() => setMoreOpen(false)} className={`flex items-center gap-3 rounded-md px-3 py-1.5 text-sm transition-colors ${active ? "bg-accent/10 text-accent font-medium" : "text-fg-muted hover:bg-surface-2 hover:text-fg"}`}><span className="w-4 text-center text-xs">{item.icon}</span>{translate(item.label, language)}</Link>;
        })}</div>}
      </nav>
      <div className="border-t border-border p-3">
        <div className="mb-1 flex items-center justify-between gap-2 px-3 py-1 text-[11px] text-fg-muted" title="Current release commit">
          <div className="text-fg-muted">Release</div>
          <code className="font-mono text-accent">{release}</code>
        </div>
        <button
          onClick={logout}
          className="flex w-full items-center gap-3 rounded-md px-3 py-1.5 text-sm text-fg-muted hover:bg-surface-2 hover:text-fg"
        >
          <span className="w-4 text-center text-xs">↩</span>
          Log out
        </button>
      </div>
    </aside>
  );
}
