import type { Event } from "./index.js";

const MAX_RECEIPT_BYTES = 64 * 1024;
const transient = new Set([408, 429, 500, 502, 503, 504]);

async function readJSON(response: Response): Promise<unknown> {
  const reader = response.body?.getReader();
  if (!reader) throw new Error("missing receipt response body");
  const decoder = new TextDecoder();
  let bytes = 0, text = "";
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return JSON.parse(text + decoder.decode());
      bytes += value.byteLength;
      if (bytes > MAX_RECEIPT_BYTES) {
        void reader.cancel().catch(() => {});
        throw new Error("receipt response too large");
      }
      text += decoder.decode(value, { stream: true });
    }
  } finally {
    reader.releaseLock();
  }
}

function cancelBody(response: Response) {
  void response.body?.cancel().catch(() => {});
}

function observeHint(response: Response, onHint?: (deadline: number) => void): void {
  if (!transient.has(response.status)) return;
  const raw = response.headers.get("Retry-After")?.trim();
  if (!raw) return;
  const now = Date.now();
  const deadline = /^\d+$/.test(raw)
    ? now + Math.min(Number(raw), 86400) * 1000
    : /^[A-Za-z]{3}, \d{2} [A-Za-z]{3} \d{4} \d{2}:\d{2}:\d{2} GMT$/.test(raw) ? Date.parse(raw) : NaN;
  if (Number.isFinite(deadline) && deadline > now) onHint?.(deadline);
}

export async function confirmedReceiptIDs(endpoint: string, apiKey: string, fetcher: typeof globalThis.fetch, events: Event[], onHint?: (deadline: number) => void): Promise<Set<string>> {
  const ids = new Set<string>();
  const identities = events.map(event => {
    const { event_id, session_id } = event;
    if (typeof event_id !== "string" || typeof session_id !== "string" || !event_id || !session_id ||
        Buffer.byteLength(event_id) > 1024 || Buffer.byteLength(session_id) > 1024 || ids.has(event_id)) {
      throw new Error("invalid receipt lookup identities");
    }
    ids.add(event_id);
    return { event_id, session_id };
  });
  const lookup = JSON.stringify({ events: identities });
  if (Buffer.byteLength(lookup) > MAX_RECEIPT_BYTES) throw new Error("receipt lookup request too large");
  const admission = JSON.stringify({ events });
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  const post = (route: string, body: string) => fetcher(endpoint + route, {
    method:"POST", redirect:"manual",
    headers: { "content-type": "application/json", "x-api-key": apiKey },
    body, signal: controller.signal,
  });

  try {
    let response: Response | undefined;
    const checkActive = () => {
      if (controller.signal.aborted) throw new Error("receipt chunk deadline exceeded");
    };
    try {
      response = await post("/ingest", admission);
    } catch {
      // Admission transport errors are ambiguous.
    }
    if (response) {
      // Remember observed backpressure even when a custom transport returns late.
      observeHint(response, onHint);
      if (controller.signal.aborted) cancelBody(response);
      checkActive();
      if (response.status === 200) {
        let counts: { accepted?: unknown; rejected?: unknown } | null | undefined;
        try { counts = await readJSON(response) as typeof counts; }
        catch { /* malformed success requires receipt reconciliation */ }
        checkActive();
        if (counts?.accepted === events.length && counts?.rejected === 0) return ids;
      }
    }
    if (response && response.status !== 200) {
      cancelBody(response);
      if (!transient.has(response.status)) throw new Error("ingest failed: HTTP " + response.status);
    }
    checkActive();
    const result = await post("/ingest/receipts", lookup);
    observeHint(result, onHint);
    if (controller.signal.aborted) cancelBody(result);
    checkActive();
    if (result.status !== 200) {
      cancelBody(result);
      throw new Error("receipt lookup failed: HTTP " + result.status);
    }
    const body = await readJSON(result) as { admitted_event_ids?: unknown } | null;
    checkActive();
    if (!Array.isArray(body?.admitted_event_ids)) throw new Error("invalid receipt lookup response");
    const confirmed = new Set<string>();
    for (const id of body.admitted_event_ids) {
      if (typeof id !== "string" || !ids.has(id) || confirmed.has(id)) throw new Error("unexpected or duplicate receipt identity");
      confirmed.add(id);
    }
    return confirmed;
  } finally {
    clearTimeout(timer);
  }
}
