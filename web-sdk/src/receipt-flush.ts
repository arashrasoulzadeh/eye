import type { Event } from "./index";

const MAX_RECEIPT_BYTES = 64 * 1024;
const MAX_ID_BYTES = 1024;
const CHUNK_TIMEOUT_MS = 10000;
const encoder = new TextEncoder();

// Limit the response body before decoding; cancel oversized streams.
async function readJSON(response: Response): Promise<any> {
  const reader = response.body?.getReader();
  if (!reader) throw new Error("[eye] missing response body");
  const decoder = new TextDecoder();
  let bytes = 0, text = "";
  try {
    for (;;) {
      const {done, value} = await reader.read();
      if (done) break;
      bytes += value.byteLength;
      if (bytes > MAX_RECEIPT_BYTES) {
        void reader.cancel().catch(() => {});
        throw new Error("[eye] response body too large");
      }
      text += decoder.decode(value, {stream:true});
    }
    return JSON.parse(text + decoder.decode());
  } finally {
    reader.releaseLock();
  }
}

export async function flushReceiptChunk(endpoint: string, apiKey: string, events: Event[]): Promise<Event[]> {
  const requested = new Set<string>();
  const identities = events.map(e => {
    if (!e.sessionId || !e.eventId || encoder.encode(e.sessionId).length > MAX_ID_BYTES ||
      encoder.encode(e.eventId).length > MAX_ID_BYTES || requested.has(e.eventId)) {
      throw new Error("[eye] invalid receipt lookup identities");
    }
    requested.add(e.eventId);
    return {session_id:e.sessionId, event_id:e.eventId};
  });
  const lookupBody = JSON.stringify({events:identities});
  if (encoder.encode(lookupBody).length > MAX_RECEIPT_BYTES) throw new Error("[eye] receipt lookup body too large");
  const body = JSON.stringify({events:events.map(e => ({
    session_id:e.sessionId, event_id:e.eventId, event_name:e.eventName,
    client_ts:e.clientTs, payload:e.payload, dims:e.dims,
  }))});
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), CHUNK_TIMEOUT_MS);
  const post = (route:string, body:string) => fetch(endpoint + route, {
    method:"POST", headers:{"content-type":"application/json","x-api-key":apiKey},
    body, signal:controller.signal,
  });

  try {
    let response:Response | undefined;
    try {
      response = await post("/ingest", body);
      if (response.status === 200) {
        const counts = await readJSON(response);
        if (counts?.accepted === events.length && counts?.rejected === 0) return [];
      }
    } catch {
      // Transport failures and unreadable admission responses are ambiguous.
      // Only a valid receipt lookup can establish individual confirmation.
    }
    if (response && response.status >= 400 && response.status < 500 && response.status !== 429) {
      void response.body?.cancel().catch(() => {});
      throw new Error(`[eye] flush failed: HTTP ${response.status}`);
    }
    if (response && response.status !== 200) void response.body?.cancel().catch(() => {});
    if (controller.signal.aborted) throw new Error("[eye] flush deadline exceeded");
    const lookup = await post("/ingest/receipts",lookupBody);
    if (lookup.status !== 200) {
      void lookup.body?.cancel().catch(() => {});
      throw new Error(`[eye] receipt lookup failed: HTTP ${lookup.status}`);
    }
    const result = await readJSON(lookup);
    if (!Array.isArray(result?.admitted_event_ids)) throw new Error("[eye] invalid receipt lookup response");
    const confirmed = new Set<string>();
    for (const id of result.admitted_event_ids) {
      if (typeof id !== "string" || !requested.has(id) || confirmed.has(id)) {
        throw new Error("[eye] unexpected or duplicate receipt identity");
      }
      confirmed.add(id);
    }
    return events.filter(e => !confirmed.has(e.eventId));
  } finally {
    clearTimeout(timer);
  }
}
