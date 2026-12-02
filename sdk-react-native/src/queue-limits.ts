import type { RNEvent } from "./index";

// Count UTF-8 bytes without requiring TextEncoder on older native runtimes.
export function utf8Size(text: string): number {
  let bytes = 0;
  for (const char of text) {
    const cp = char.codePointAt(0)!;
    bytes += cp <= 0x7f ? 1 : cp <= 0x7ff ? 2 : cp <= 0xffff ? 3 : 4;
  }
  return bytes;
}

export function boundQueue(events: RNEvent[], maxCount: number, maxBytes?: number, maxAgeMs?: number, now = Date.now()): RNEvent[] {
  let kept = maxAgeMs === undefined ? events : events.filter(event =>
    Number.isFinite(event.client_ts) && now - event.client_ts < maxAgeMs);
  if (kept.length > maxCount) kept = kept.slice(-maxCount);
  if (maxBytes === undefined || !kept.length) return kept;
  // Exact UTF-8 JSON event-array size, excluding metadata and storage overhead.
  let bytes = 2;
  let start = kept.length;
  while (start > 0) {
    const size = utf8Size(JSON.stringify(kept[start - 1])) + (start === kept.length ? 0 : 1);
    if (bytes + size > maxBytes) break;
    bytes += size;
    start--;
  }
  return start === 0 ? kept : kept.slice(start);
}
