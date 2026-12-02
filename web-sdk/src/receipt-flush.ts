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

type ChunkResult = { pending: Event[]; error?: Error };
type AttemptResult = ChunkResult & { retryable?: boolean; notBefore?: number };

function transientStatus(status: number): boolean {
  return [408, 429, 500, 502, 503, 504].includes(status);
}

export function parseReceiptRetryAfter(header: string | null, now: number): number {
  const value = header?.trim() ?? "";
  if (/^\d+$/.test(value)) return now + Math.min(Number(value), 86400) * 1000;
  if (!/^(?:[A-Za-z]{3,9}, |[A-Za-z]{3} [A-Za-z]{3} )/.test(value)) return 0;
  const date = Date.parse(value);
  return Number.isFinite(date) && date > now ? date : 0;
}

export function receiptBackoff(attempt: number): number {
  const cap = 100 * 2 ** (Math.max(1, Math.min(5, attempt)) - 1);
  return cap / 2 + Math.random() * cap / 2;
}

function waitForRetry(delay: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(new Error("[eye] flush cancelled or deadline exceeded")); return; }
    const onAbort = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", onAbort);
      reject(new Error("[eye] flush cancelled or deadline exceeded"));
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", onAbort);
      resolve();
    }, delay);
    signal.addEventListener("abort", onAbort, {once:true});
  });
}

async function flushReceiptAttempt(endpoint: string, apiKey: string, events: Event[], signal: AbortSignal, onHint?: (notBefore: number) => void): Promise<AttemptResult> {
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
  const post = (route:string, body:string) => fetch(endpoint + route, {
    method:"POST", redirect:"manual", headers:{"content-type":"application/json","x-api-key":apiKey},
    body, signal,
  });

  let response:Response | undefined;
  let notBefore = 0;
  try {
    response = await post("/ingest", body);
    notBefore = parseReceiptRetryAfter(response.headers.get("Retry-After"), Date.now());
    if (transientStatus(response.status) && notBefore > Date.now()) onHint?.(notBefore);
    if (response.status === 200) {
      const counts = await readJSON(response);
      if (counts?.accepted === events.length && counts?.rejected === 0) return {pending:[]};
    }
  } catch {
    // Transport failures and unreadable admission responses are ambiguous.
  }
  if (response && response.status !== 200) {
    void response.body?.cancel().catch(() => {});
    if (!transientStatus(response.status)) return {pending:events,error:new Error(`[eye] flush failed: HTTP ${response.status}`)};
  }
  if (signal.aborted) return {pending:events,error:new Error("[eye] flush cancelled or deadline exceeded")};

  let lookup: Response;
  try {
    lookup = await post("/ingest/receipts",lookupBody);
  } catch {
    return {pending:events,error:new Error("[eye] receipt lookup transport failure"),retryable:true,notBefore};
  }
  const lookupHint = parseReceiptRetryAfter(lookup.headers.get("Retry-After"),Date.now());
  if (transientStatus(lookup.status) && lookupHint > Date.now()) onHint?.(lookupHint);
  notBefore = Math.max(notBefore,lookupHint);
  if (lookup.status !== 200) {
    void lookup.body?.cancel().catch(() => {});
    return {pending:events,error:new Error(`[eye] receipt lookup failed: HTTP ${lookup.status}`),retryable:transientStatus(lookup.status),notBefore};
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
  const pending = events.filter(e => !confirmed.has(e.eventId));
  return {pending,retryable:pending.length>0,notBefore};
}

export async function flushReceiptChunk(endpoint: string, apiKey: string, events: Event[], maxAttempts = 1, callerSignal?: AbortSignal, onHint?: (notBefore: number) => void): Promise<ChunkResult> {
  const controller = new AbortController();
  const cancel = () => controller.abort();
  if (callerSignal?.aborted) cancel();
  else callerSignal?.addEventListener("abort",cancel,{once:true});
  const deadline = Date.now() + CHUNK_TIMEOUT_MS;
  const timer = setTimeout(cancel,CHUNK_TIMEOUT_MS);
  let pending = events;
  try {
    for (let attempt = 1; attempt <= maxAttempts; attempt++) {
      if (controller.signal.aborted) throw new Error("[eye] flush cancelled or deadline exceeded");
      const result = await flushReceiptAttempt(endpoint,apiKey,pending,controller.signal,onHint);
      pending = result.pending;
      if (!pending.length || !result.retryable || attempt === maxAttempts) return result;
      const delay = Math.max(receiptBackoff(attempt),(result.notBefore ?? 0)-Date.now());
      if (delay >= deadline-Date.now()) return result;
      await waitForRetry(delay,controller.signal);
    }
    return {pending};
  } catch (error) {
    return {pending,error:error instanceof Error ? error : new Error(String(error))};
  } finally {
    clearTimeout(timer);
    callerSignal?.removeEventListener("abort",cancel);
  }
}
