"use client";

import { usePathname } from "next/navigation";
import { HelpIcon } from "@/components/HelpIcon";
import { CommandPalette } from "@/components/CommandPalette";
import { navigationItemForPath } from "@/lib/navigation";
import { translate, useLanguage } from "@/components/LanguageContext";

const HELP: Record<string, string> = {
  "/dashboard": "Track ingestion volume, session activity and technical metrics for the selected scope.",
  "/stream":
    "Live Stream polls recent events continuously. Start without filters for a broad view, then narrow by tenant, event, or time range.",
  "/analytics":
    "Build shareable API-backed queries with event filters, grouping, aggregations, and relative or absolute time ranges.",
  "/graphs":
    "Use this page for a focused chart from a question and time range. Graph data is loaded from the API, not calculated only in the browser.",
  "/tenants":
    "Tenants isolate customer data and API keys. Open a tenant for usage, quotas, rotation, and related sessions.",
  "/sessions":
    "Sessions are ordered newest first. Open a session to inspect its compact journey, metadata, and event timeline.",
  "/events":
    "Events are ordered newest first. Open an event for its complete payload, dimensions, source, and linked session.",
  "/alerts":
    "Alerts are server-evaluated rules. Test destinations carefully; failed deliveries are retried and eventually appear in Dead Letters.",
  "/replay":
    "Replay a relative or absolute event range into the ingest pipeline. Verify the tenant and range before starting because this creates downstream traffic.",
  "/schemas":
    "Schemas are versioned and immutable. Registering the same name creates a new version without rewriting historical events.",
  "/cohorts":
    "Cohorts store reusable membership rules. Materialize recomputes the current matching session snapshot.",
};

export function AdminTopbar() {
  const pathname = usePathname() || "/dashboard";
  const current = navigationItemForPath(pathname);
  const title = current?.label || "Admin";
  const detail = current && pathname !== current.href ? pathname.slice(current.href.length + 1) : "";
  const help = current ? HELP[current.href] : undefined;
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  return (
    <header className="eye-shell-topbar sticky top-0 z-20 flex min-h-16 items-center justify-between gap-3 border-b px-4 sm:px-6 lg:px-8 print:hidden">
      <div className="flex min-w-0 items-center gap-2 text-sm">
        <span className="truncate font-medium text-fg">{t(title)}</span>
        {detail && (
          <>
            <span aria-hidden="true" className="text-fg-muted">
              /
            </span>
            <bdi className="truncate text-fg-muted">{detail}</bdi>
          </>
        )}
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <CommandPalette />
        {help && <HelpIcon title={t(title)}>{t(help)}</HelpIcon>}
      </div>
    </header>
  );
}
