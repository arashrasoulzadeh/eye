import type { RNEvent } from "./index";

const MAX_RECEIPT_BYTES = 64 * 1024;
const transient = new Set([408, 429, 500, 502, 503, 504]);

function utf8Length(value: string): number {
  let count = 0;
  for (const char of value) {
    const code = char.codePointAt(0)!;
    count += code <= 0x7f ? 1 : code <= 0x7ff ? 2 : code <= 0xffff ? 3 : 4;
  }
  return count;
}

async function readJSON(response: Response): Promise<unknown> {
  // React Native fetch implementations need not expose a readable stream.
  // Validate the received body before parsing; native buffering is platform-owned.
  if (!response.body?.getReader || typeof TextDecoder === "undefined") {
    const text = await response.text();
    if (utf8Length(text) > MAX_RECEIPT_BYTES) throw new Error("receipt response too large");
    return JSON.parse(text);
  }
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
  void response.body?.cancel?.().catch(() => {});
}

export async function confirmedReceiptIDs(endpoint: string, apiKey: string, fetcher: typeof globalThis.fetch, events: RNEvent[]): Promise<Set<string>> {
  const ids = new Set<string>();
  const identities = events.map(event => {
    const { event_id, session_id } = event;
    if (typeof event_id !== "string" || typeof session_id !== "string" || !event_id || !session_id ||
        utf8Length(event_id) > 1024 || utf8Length(session_id) > 1024 || ids.has(event_id)) {
      throw new Error("invalid receipt lookup identities");
    }
    ids.add(event_id);
    return { event_id, session_id };
  });
  const lookup = JSON.stringify({ events: identities });
  if (utf8Length(lookup) > MAX_RECEIPT_BYTES) throw new Error("receipt lookup request too large");
  const admission = JSON.stringify({ events });
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  const post = (route: string, body: string) => fetcher(endpoint + route, {
    method: "POST",
    headers: { "content-type": "application/json", "x-api-key": apiKey },
    body, signal: controller.signal,
  });

  try {
    let response: Response | undefined;
    try {
      response = await post("/ingest", admission);
      if (response.status === 200) {
        const counts = await readJSON(response) as { accepted?: unknown; rejected?: unknown } | null;
        if (counts?.accepted === events.length && counts?.rejected === 0) return ids;
      }
    } catch {
      // Admission transport errors or malformed success responses are ambiguous.
    }
    if (response && response.status !== 200) {
      cancelBody(response);
      if (!transient.has(response.status)) throw new Error("ingest failed: HTTP " + response.status);
    }
    if (controller.signal.aborted) throw new Error("receipt chunk deadline exceeded");
    const result = await post("/ingest/receipts", lookup);
    if (result.status !== 200) {
      cancelBody(result);
      throw new Error("receipt lookup failed: HTTP " + result.status);
    }
    const body = await readJSON(result) as { admitted_event_ids?: unknown } | null;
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
