import type { RNEvent } from "./index";
import { utf8Size } from "./queue-limits";

const LIMIT = 64 * 1024;
const transient = new Set([408, 429, 500, 502, 503, 504]);

async function readJSON(response: Response): Promise<unknown> {
  const reader = response.body?.getReader?.();
  if (reader && typeof TextDecoder !== "undefined") {
    const decoder = new TextDecoder();
    let bytes = 0, text = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) return JSON.parse(text + decoder.decode());
        bytes += value.byteLength;
        if (bytes > LIMIT) {
          void reader.cancel().catch(() => {});
          throw new Error("receipt response too large");
        }
        text += decoder.decode(value, { stream: true });
      }
    } finally { reader.releaseLock(); }
  }
  reader?.releaseLock();
  // Non-streaming RN transports buffer the body; this caps parsing, not allocation.
  const length = response.headers.get("content-length");
  if (length !== null && Number(length) > LIMIT) throw new Error("receipt response too large");
  const text = await response.text();
  if (utf8Size(text) > LIMIT) throw new Error("receipt response too large");
  return JSON.parse(text);
}

function cancelBody(response: Response) { void response.body?.cancel?.().catch(() => {}); }

export class RetryableReceiptError extends Error {}

export class ReceiptRetryDeferredError extends Error {
  constructor(public readonly notBefore: number) {
    super("receipt retry deferred until " + new Date(notBefore).toISOString());
    this.name = "ReceiptRetryDeferredError";
  }
}

export function checkCancellation(signal?: AbortSignal): void {
  if (signal?.aborted) throw new Error("receipt flush cancelled");
}

function retryAfter(response: Response): number | undefined {
  if (!transient.has(response.status)) return;
  const raw = response.headers.get("Retry-After")?.trim();
  if (!raw) return;
  const now = Date.now();
  const deadline = /^\d+$/.test(raw)
    ? Math.min(8640000000000000, now + Number(raw) * 1000)
    : /^[A-Za-z]{3}, \d{2} [A-Za-z]{3} \d{4} \d{2}:\d{2}:\d{2} GMT$/.test(raw) ? Date.parse(raw) : NaN;
  if (Number.isFinite(deadline) && deadline > now) return deadline;
}

export async function confirmedReceiptIDs(endpoint: string, apiKey: string, fetcher: typeof globalThis.fetch, events: RNEvent[], onRetryAfter: (notBefore: number) => void | Promise<void>, signal?: AbortSignal): Promise<Set<string>> {
  checkCancellation(signal);
  const ids = new Set<string>();
  const identities = events.map(({event_id, session_id}) => {
    if (typeof event_id !== "string" || typeof session_id !== "string" || !event_id || !session_id || utf8Size(event_id) > 1024 || utf8Size(session_id) > 1024 || ids.has(event_id)) throw new Error("invalid receipt lookup identities");
    ids.add(event_id);
    return {event_id, session_id};
  });
  const lookup = JSON.stringify({events: identities});
  if (utf8Size(lookup) > LIMIT) throw new Error("receipt lookup request too large");
  const body = JSON.stringify({events});
  const controller = new AbortController();
  const abort = () => controller.abort();
  signal?.addEventListener("abort", abort, { once: true });
  if (signal?.aborted) abort();
  const timer = setTimeout(abort, 10000);
  const checkActive = () => {
    checkCancellation(signal);
    if (controller.signal.aborted) throw new Error("receipt chunk deadline exceeded");
  };
  const observe = async (response: Response) => {
    const deadline = retryAfter(response);
    if (deadline !== undefined) await onRetryAfter(deadline);
  };
  const post = (route: string, content: string) => fetcher(endpoint + route, {method:"POST", redirect:"manual", headers:{"content-type":"application/json", "x-api-key":apiKey}, body:content, signal:controller.signal});
  try {
    let response: Response | undefined;
    try {
      checkActive();
      response = await post("/ingest", body);
    } catch { /* Admission may have committed before the connection failed. */ }
    if (response) {
      // Storage errors must not be classified as ambiguous HTTP admission.
      // Persist backpressure even if caller cancellation arrives meanwhile.
      await observe(response);
      checkActive();
      if (response.status === 200) {
        try {
          const counts = await readJSON(response) as {accepted?: unknown; rejected?: unknown} | null;
          checkActive();
          if (counts?.accepted === events.length && counts?.rejected === 0) return ids;
        } catch { /* Unreadable success requires receipt reconciliation. */ }
      }
    }
    checkActive();
    if (response && response.status !== 200) {
      cancelBody(response);
      if (!transient.has(response.status)) throw new Error("ingest failed: HTTP " + response.status);
    }
    checkActive();
    let receipt: Response;
    try { receipt = await post("/ingest/receipts", lookup); }
    catch {
      checkActive();
      throw new RetryableReceiptError("receipt lookup transport failure");
    }
    await observe(receipt);
    checkActive();
    if (receipt.status !== 200) {
      cancelBody(receipt);
      if (transient.has(receipt.status)) throw new RetryableReceiptError("receipt lookup failed: HTTP " + receipt.status);
      throw new Error("receipt lookup failed: HTTP " + receipt.status);
    }
    const result = await readJSON(receipt) as {admitted_event_ids?: unknown} | null;
    checkActive();
    if (!Array.isArray(result?.admitted_event_ids)) throw new Error("invalid receipt lookup response");
    const confirmed = new Set<string>();
    for (const id of result.admitted_event_ids) {
      if (typeof id !== "string" || !ids.has(id) || confirmed.has(id)) throw new Error("unexpected or duplicate receipt identity");
      confirmed.add(id);
    }
    return confirmed;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener("abort", abort);
  }
}
