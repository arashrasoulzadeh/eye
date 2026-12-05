import type { Event, Session } from "@/lib/api";

export type DurableSessionStatus = "connecting" | "loading" | "live" | "reconnecting" | "resetting";
export type SessionHistory = { rows: Event[]; tableRows: Event[]; total: number; session?: Session };

type Options = {
  tenantId: string;
  sessionId: string;
  from: number;
  loadHistory: () => Promise<SessionHistory>;
  onRows: (rows: Event[]) => void;
  onHistory: (history: SessionHistory) => void;
  onReset: () => void;
  onUnavailable?: () => void;
  onStatus: (status: DurableSessionStatus) => void;
  createSource?: (url: string) => EventSource;
};

const MAX_ROWS = 500;
function mergeRows(first: Event[], second: Event[]): Event[] {
  const seen = new Set<string>();
  const result: Event[] = [];
  for (const row of [...first, ...second]) {
    if (seen.has(row.EventID)) continue;
    seen.add(row.EventID);
    result.push(row);
    if (result.length === MAX_ROWS) break;
  }
  return result;
}

/** Start the tail first, then reconcile history behind its acknowledged cursor.
 * A retry is scoped to the same logical stream; reset starts a new generation
 * so neither old frames nor a delayed history response can resurrect data.
 */
export function startDurableSessionStream(options: Options): () => void {
  const { tenantId, sessionId, from } = options;
  const createSource = options.createSource ?? (url => new EventSource(url));
  let active = true;
  let generation = 0;
  let source: EventSource | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let backoff = 1000;
  let cursor = "";
  let rows: Event[] = [];
  let historyStarted = false;
  let historyReady = false;
  let connected = false;

  function scoped(row: Event): boolean {
    return Boolean(row && typeof row.EventID === "string" && row.EventID &&
      row.TenantID === tenantId && row.SessionID === sessionId &&
      Number.isFinite(row.ClientTS) && (!from || row.ClientTS >= from));
  }

  function disconnect() {
    connected = false;
    const previous = source;
    source = undefined;
    previous?.close();
  }

  function retry(status: DurableSessionStatus) {
    disconnect();
    if (!active) return;
    clearTimeout(timer);
    options.onStatus(status);
    timer = setTimeout(connect, backoff);
    backoff = Math.min(15000, backoff * 2);
  }

  function reset() {
    generation++;
    cursor = "";
    rows = [];
    historyStarted = false;
    historyReady = false;
    options.onReset();
    retry("resetting");
  }

  function beginHistory() {
    if (historyStarted) return;
    historyStarted = true;
    const started = generation;
    options.onStatus("loading");
    // Use the acknowledged baseline, not a history fetch started before it.
    options.loadHistory().then(history => {
      if (!active || started !== generation) return;
      rows = mergeRows(rows, history.rows.filter(scoped));
      historyReady = true;
      options.onHistory({ ...history, tableRows: history.tableRows.filter(scoped) });
      options.onRows(rows);
      options.onStatus(connected ? "live" : "reconnecting");
    }).catch(() => {
      if (!active || started !== generation) return;
      // A new baseline is necessary if history never loaded successfully.
      reset();
    });
  }

  function stop() {
    active = false;
    generation++;
    clearTimeout(timer);
    disconnect();
  }

  function connect() {
    if (!active) return;
    const params = new URLSearchParams({ mode: "durable", tenant_id: tenantId, session_id: sessionId });
    if (from) params.set("from_ts", String(from));
    if (cursor) params.set("after", cursor);
    let current: EventSource;
    try {
      current = createSource(`/api/proxy-stream/live-events?${params}`);
    } catch {
      retry("reconnecting");
      return;
    }
    source = current;
    current.onmessage = event => {
      if (!active || source !== current) return;
      try {
        const payload = JSON.parse(event.data) as { events?: Event[] };
        // Do not advance to an unvalidated cursor or a different scope.
        if (!event.lastEventId || !Array.isArray(payload.events) || !payload.events.every(scoped)) {
          retry("reconnecting");
          return;
        }
        cursor = event.lastEventId;
        connected = true;
        backoff = 1000;
        rows = mergeRows(payload.events, rows);
        if (!historyStarted) beginHistory();
        if (historyReady) {
          options.onRows(rows);
          options.onStatus("live");
        }
      } catch {
        retry("reconnecting");
      }
    };
    current.onerror = () => {
      if (active && source === current) retry("reconnecting");
    };
    current.addEventListener("reset-required", event => {
      if (!active || source !== current) return;
      let unavailable = false;
      try {
        unavailable = JSON.parse((event as MessageEvent).data).reason === "session_unavailable";
      } catch { /* An unknown reset reason still requires reconciliation. */ }
      if (unavailable) {
        stop();
        rows = [];
        cursor = "";
        options.onReset();
        options.onUnavailable?.();
        return;
      }
      reset();
    });
  }

  options.onStatus("connecting");
  connect();
  return stop;
}
