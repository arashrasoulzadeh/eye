"use client";

import { Badge } from "./Badge";
import { EntityLink } from "./EntityLink";
import { IntelligenceTags } from "./IntelligenceTags";
import { JsonView } from "./JsonView";
import type { Column } from "./DataTable";
import type { Event } from "@/lib/api";

export function eventColumns(onInspect: (event: Event) => void, compact = false): Column<Event>[] {
  const columns: Column<Event>[] = [
    {
      key: "name", header: "Event",
      render: (e) => <div><EntityLink kind="event" id={e.EventID} label={e.EventName} />
        <IntelligenceTags tags={e.intelligence_tags} compact /></div>,
      sortValue: (e) => e.EventName,
    },
    { key: "source", header: "Source", render: (e) => <Badge tone={e.Source === "system" ? "warning" : "accent"}>{e.Source || "client"}</Badge> },
    { key: "session", header: "Session", render: (e) => <EntityLink kind="session" id={e.SessionID} /> },
    { key: "tenant", header: "Tenant", render: (e) => <EntityLink kind="tenant" id={e.TenantID} /> },
  ];
  if (!compact) columns.push(
    { key: "payload", header: "Payload", render: (e) => <JsonView value={e.Payload} /> },
    { key: "dims", header: "Dims", render: (e) => <JsonView value={e.Dims} /> },
  );
  columns.push(
    { key: "time", header: "Ingested", render: (e) => e.IngestTS ? new Date(e.IngestTS).toLocaleString() : new Date(e.ClientTS).toLocaleString(), sortValue: (e) => e.IngestTS || e.ClientTS },
    { key: "actions", header: "Actions", render: (e) => <button type="button" onClick={() => onInspect(e)} className="text-xs text-accent">Inspect</button> },
  );
  return columns;
}
