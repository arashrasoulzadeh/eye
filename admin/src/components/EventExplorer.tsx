"use client";

import Link from "next/link";
import { Dialog } from "./Dialog";
import { IntelligenceTags } from "./IntelligenceTags";
import { JsonView } from "./JsonView";
import { translate, useLanguage } from "./LanguageContext";
import type { Event } from "@/lib/api";

export function EventExplorer({ event, onClose }: { event: Event; onClose: () => void }) {
  const { language } = useLanguage();
  const t = (value: string) => translate(value, language);
  const date = new Date(event.ClientTS);
  return <Dialog title={event.EventName} onClose={onClose}>
    <div className="space-y-4">
      <IntelligenceTags tags={event.intelligence_tags} />
      <dl className="grid gap-3 text-sm sm:grid-cols-2">
        <div><dt className="text-xs text-fg-muted">{t("Source")}</dt><dd>{event.Source || t("Client")}</dd></div>
        <div><dt className="text-xs text-fg-muted">{t("Client time")}</dt>
          <dd>{Number.isFinite(date.getTime()) ? date.toLocaleString(language === "fa" ? "fa-IR" : "en") : "—"}</dd></div>
      </dl>
      {([["Payload", event.Payload], ["Dimensions", event.Dims]] as const).map(([label, value]) =>
        <section key={label} className="space-y-1">
          <h3 className="text-xs font-medium text-fg-muted">{t(label)}</h3><JsonView value={value} />
        </section>)}
      <div className="flex flex-wrap gap-2 text-sm">
        <Link href={`/events/${encodeURIComponent(event.EventID)}`} onClick={onClose}
          className="rounded bg-accent px-3 py-2 text-accent-fg">{t("Full event")}</Link>
        {event.SessionID && <Link href={`/sessions/${encodeURIComponent(event.SessionID)}`} onClick={onClose}
          className="rounded border border-border px-3 py-2">{t("Session journey")}</Link>}
        <Link href={`/events?tenant_id=${encodeURIComponent(event.TenantID)}&event_name=${encodeURIComponent(event.EventName)}`}
          onClick={onClose} className="rounded border border-border px-3 py-2">{t("Explore event type")}</Link>
      </div>
    </div>
  </Dialog>;
}
