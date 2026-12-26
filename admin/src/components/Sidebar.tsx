"use client";

import Link from "next/link";
import { EyeMark, NavigationGlyph } from "@/components/NavigationGlyph";
import { useEffect, useId, useState } from "react";
import { usePathname, useRouter } from "next/navigation";
import { Combobox } from "@/components/DesignSystem";
import { useTenant } from "@/components/TenantContext";
import { TimeRangeSelector } from "@/components/TimeRangeContext";
import { LanguageSwitcher, translate, useLanguage } from "@/components/LanguageContext";
import { DASHBOARD, NAVIGATION_GROUPS, navigationItemForPath } from "@/lib/navigation";

export function Sidebar() {
  const pathname = usePathname() || "/dashboard";
  const router = useRouter();
  const navId = useId();
  const [mobile, setMobile] = useState<{ path: string; open: boolean }>();
  const [selection, setSelection] = useState<{ path: string; group: string | null }>();
  const [logoutError, setLogoutError] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const { tenants, tenantId, setTenantId, loading, error, refreshTenants } = useTenant();
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const current = navigationItemForPath(pathname);
  const activeGroup = NAVIGATION_GROUPS.find((group) =>
    group.items.some((item) => item.href === current?.href),
  )?.label;
  const expanded = selection?.path === pathname ? selection.group : (activeGroup ?? null);
  const mobileOpen = mobile?.path === pathname && mobile.open;
  const [release, setRelease] = useState("development");
  useEffect(() => {
    const controller = new AbortController();
    fetch("/api/release", { signal: controller.signal }).then(r => r.ok ? r.json() : null)
      .then(data => {
        if (!controller.signal.aborted && typeof data?.release === "string")
          setRelease(data.release.replace(/^sha-/, "").slice(0, 12));
      }).catch(() => undefined);
    return () => controller.abort();
  }, []);

  async function logout() {
    setLoggingOut(true);
    setLogoutError(false);
    try {
      const result = await fetch("/api/logout", { method: "POST" });
      if (!result.ok) throw new Error("logout failed");
      router.push("/login");
    } catch {
      setLogoutError(true);
    } finally {
      setLoggingOut(false);
    }
  }

  function navLink(item: { href: string; label: string }) {
    const active = current?.href === item.href;
    return (
      <Link
        key={item.href}
        href={item.href}
        aria-current={active ? "page" : undefined}
        onClick={() => setMobile({ path: pathname, open: false })}
        className="eye-nav-link"
      >
        {item.href === "/dashboard" && <NavigationGlyph name="/dashboard" />}
        {t(item.label)}
      </Link>
    );
  }

  return (
    <aside className="eye-shell-sidebar relative z-10 flex w-full shrink-0 flex-col border-b md:sticky md:top-0 md:h-dvh md:w-64 md:border-b-0 md:border-e print:hidden">
      <div className="flex items-center justify-between gap-2 px-4 py-4">
        <Link href="/dashboard" aria-label="Eye" className="flex items-center gap-2.5">
          <span
            aria-hidden="true"
            className="flex size-10 items-center justify-center rounded-xl bg-accent text-accent-fg"
          >
            <EyeMark />
          </span>
          <span className="text-xl font-semibold tracking-tight text-fg">eye</span>
        </Link>
        <div className="flex items-center gap-1">
          <LanguageSwitcher />
          <button
            type="button"
            aria-controls={navId}
            aria-expanded={mobileOpen}
            onClick={() => setMobile({ path: pathname, open: !mobileOpen })}
            className="rounded-md border px-2.5 py-1.5 text-xs font-medium text-fg md:hidden"
          >
            {t("Navigation")}
          </button>
        </div>
      </div>
      <div className="grid gap-3 border-b px-4 pb-4 sm:grid-cols-2 md:grid-cols-1">
        <div className="min-w-0">
          <label className="mb-1.5 block text-xs font-medium text-fg-muted">{t("Tenant scope")}</label>
          <Combobox
            selectionOnly
            disabled={loading || error}
            ariaLabel={t("Tenant scope")}
            value={tenantId}
            onChange={setTenantId}
            options={[
              { value: "", label: t("All tenants") },
              ...tenants.map((item) => ({ value: item.ID, label: item.Name })),
            ]}
            placeholder={t(loading ? "Loading tenants…" : "Search tenants")}
            emptyMessage={t("No results")}
          />
          {loading && (
            <p role="status" className="mt-1 text-xs text-fg-muted">
              {t("Loading tenants…")}
            </p>
          )}
          {error && (
            <div role="alert" className="mt-1 text-xs text-fg-muted">
              {t("Could not load tenants")}{" "}
              <button type="button" onClick={refreshTenants} className="text-accent underline">
                {t("Retry loading tenants")}
              </button>
            </div>
          )}
        </div>
        <div className="min-w-0">
          <label className="mb-1.5 block text-xs font-medium text-fg-muted">{t("Global time")}</label>
          <TimeRangeSelector />
        </div>
      </div>
      <div id={navId} className={`${mobileOpen ? "flex" : "hidden"} min-h-0 flex-1 flex-col md:flex`}>
        <nav
          aria-label={t("Navigation")}
          className="min-h-0 flex-1 space-y-1 overflow-y-auto px-3 py-3 max-md:max-h-[45dvh]"
        >
          {navLink(DASHBOARD)}
          {NAVIGATION_GROUPS.map((group, index) => {
            const open = expanded === group.label;
            const groupActive = activeGroup === group.label;
            const groupId = `${navId}-group-${index}`;
            return (
              <div key={group.label}>
                <button
                  type="button"
                  aria-expanded={open}
                  aria-controls={groupId}
                  onClick={() => setSelection({ path: pathname, group: open ? null : group.label })}
                  className={`flex w-full items-center justify-between gap-2 rounded-md px-3 py-2 text-start text-sm font-medium hover:bg-surface-2 ${groupActive ? "text-accent" : "text-fg"}`}
                >
                  <span className="flex items-center gap-2.5">
                    <NavigationGlyph name={group.label} />
                    {t(group.label)}
                  </span>
                  <span aria-hidden="true" className="text-xs text-fg-muted">
                    {open ? "−" : "+"}
                  </span>
                </button>
                <div id={groupId} hidden={!open} className="ms-3 space-y-0.5 border-s ps-2">
                  {group.items.map(navLink)}
                </div>
              </div>
            );
          })}
        </nav>
        <footer className="border-t px-4 py-3">
          <button
            type="button"
            disabled={loggingOut}
            onClick={logout}
            className="w-full rounded-md px-2 py-2 text-start text-sm text-fg-muted hover:bg-surface-2 hover:text-fg disabled:opacity-50"
          >
            {t("Log out")}
          </button>
          {logoutError && (
            <p role="alert" className="px-2 text-xs text-danger">
              {t("Could not log out. Try again.")}
            </p>
          )}
          <div className="flex items-center justify-between gap-2 px-2 pt-2 text-xs text-fg-muted">
            <span>{t("Release")}</span>
            <code dir="ltr" className="truncate">
              {release === "development" ? t("Development") : release}
            </code>
          </div>
        </footer>
      </div>
    </aside>
  );
}
