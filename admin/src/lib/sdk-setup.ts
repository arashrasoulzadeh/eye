type Probe = {
  tenant_id: string; session_id: string; event_name: string;
  from_ts: number; to_ts: number; limit: number; offset: number;
  sort: "desc"; fresh: true;
};

type ObservedEvent = {
  EventID: string; TenantID: string; SessionID: string;
  EventName: string; ClientTS: number; IsAggregated: boolean;
};

export type SDKProbeResult = { kind: "not-observed" } | { kind: "observed"; eventId: string; clientTs: number };

export function buildSDKProbe(tenant: string, session: string, event: string, now: number): Probe | null {
  const size = (value: string) => new TextEncoder().encode(value).length;
  if (!tenant.trim() || !session.trim() || !event.trim() ||
      size(tenant) > 256 || size(session) > 256 || size(event) > 1024 ||
      !Number.isSafeInteger(now) || now < 3600000) return null;
  return { tenant_id: tenant, session_id: session, event_name: event,
    from_ts: now - 3600000, to_ts: now, limit: 20, offset: 0, sort: "desc", fresh: true };
}

export function classifySDKProbe(probe: Probe, events: readonly ObservedEvent[]): SDKProbeResult {
  const row = events.find(event => event.TenantID === probe.tenant_id &&
    event.SessionID === probe.session_id && event.EventName === probe.event_name &&
    event.IsAggregated === false && typeof event.EventID === "string" && !!event.EventID.trim() &&
    Number.isSafeInteger(event.ClientTS) && event.ClientTS >= probe.from_ts && event.ClientTS <= probe.to_ts);
  return row ? { kind: "observed", eventId: row.EventID, clientTs: row.ClientTS } : { kind: "not-observed" };
}
