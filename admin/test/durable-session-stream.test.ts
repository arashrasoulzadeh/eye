import { afterEach, describe, expect, it, vi } from "vitest";
import { startDurableSessionStream } from "@/lib/durable-session-stream";
import type { Event } from "@/lib/api";

class FakeSource {
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: globalThis.Event) => void) | null = null;
  reset: ((ev?: MessageEvent) => void) | null = null;
  closed = false;
  constructor(readonly url: string) {}
  addEventListener(name: string, handler: (ev?: MessageEvent) => void) { if (name === "reset-required") this.reset = handler; }
  close() { this.closed = true; }
  frame(id: string, events: Event[]) {
    this.onmessage?.(new MessageEvent("message", { data: JSON.stringify({events}), lastEventId: id }));
  }
  fail() { this.onerror?.(new globalThis.Event("error")); }
}

const event = (id: string, tenant = "tenant-a", session = "session-a") =>
  ({ EventID: id, TenantID: tenant, SessionID: session, ClientTS: 200 } as Event);
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(r => { resolve = r; });
  return { promise, resolve };
};
const history = (rows: Event[]) => ({ rows, tableRows: rows, total: rows.length });
const tick = async () => { await Promise.resolve(); await Promise.resolve(); };

function fixture(loadHistory = vi.fn().mockResolvedValue(history([]))) {
  const sources: FakeSource[] = [];
  const onRows = vi.fn(), onHistory = vi.fn(), onReset = vi.fn(), onStatus = vi.fn(), onUnavailable = vi.fn();
  const stop = startDurableSessionStream({
    tenantId: "tenant-a", sessionId: "session-a", from: 100,
    loadHistory, onRows, onHistory, onReset, onStatus, onUnavailable,
    createSource(url) {
      const source = new FakeSource(url); sources.push(source);
      return source as unknown as EventSource;
    },
  });
  return { sources, loadHistory, onRows, onHistory, onReset, onStatus, onUnavailable, stop };
}

afterEach(() => vi.useRealTimers());

describe("durable session stream", () => {
  it("takes a checkpoint before loading history and merges concurrent frames without duplicates", async () => {
    const pending = deferred<ReturnType<typeof history>>();
    const f = fixture(vi.fn(() => pending.promise));
    try {
      expect(f.loadHistory).not.toHaveBeenCalled();
      expect(new URL(f.sources[0].url, "http://localhost").searchParams.get("mode")).toBe("durable");
      f.sources[0].frame("cursor-1", []);
      expect(f.loadHistory).toHaveBeenCalledTimes(1);
      f.sources[0].frame("cursor-2", [event("live"), event("shared")]);
      expect(f.onRows).not.toHaveBeenCalled();
      pending.resolve(history([event("shared"), event("old")]));
      await tick();
      expect(f.onRows.mock.lastCall?.[0].map((e: Event) => e.EventID)).toEqual(["live","shared","old"]);
      expect(f.onHistory).toHaveBeenCalledTimes(1);
      expect(f.onStatus).toHaveBeenLastCalledWith("live");
    } finally { f.stop(); }
  });

  it("resumes the last validated checkpoint after disconnect and rejects duplicate events", async () => {
    vi.useFakeTimers();
    const f = fixture();
    try {
      f.sources[0].frame("cursor-1", [event("one")]); await tick();
      f.sources[0].frame("cursor-2", [event("two")]);
      f.sources[0].fail();
      expect(f.sources[0].closed).toBe(true);
      await vi.advanceTimersByTimeAsync(1000);
      expect(new URL(f.sources[1].url,"http://localhost").searchParams.get("after")).toBe("cursor-2");
      f.sources[1].frame("cursor-3", [event("two"),event("three")]);
      expect(f.onRows.mock.lastCall?.[0].map((e: Event)=>e.EventID)).toEqual(["two","three","one"]);
      expect(f.loadHistory).toHaveBeenCalledTimes(1);
    } finally { f.stop(); }
  });

  it("discards stale history and restarts without a cursor after reset-required", async () => {
    vi.useFakeTimers();
    const pending = deferred<ReturnType<typeof history>>();
    const load = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValueOnce(history([event("replacement")]));
    const f = fixture(load);
    try {
      f.sources[0].frame("expired", []);
      f.sources[0].reset?.();
      expect(f.onReset).toHaveBeenCalledTimes(1);
      pending.resolve(history([event("erased")]));
      await tick();
      expect(f.onRows).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(1000);
      expect(new URL(f.sources[1].url,"http://localhost").searchParams.has("after")).toBe(false);
      f.sources[1].frame("new-tail", []);
      await tick();
      expect(f.onRows.mock.lastCall?.[0].map((e: Event)=>e.EventID)).toEqual(["replacement"]);
      expect(load).toHaveBeenCalledTimes(2);
    } finally { f.stop(); }
  });

  it("terminates a deleted-session stream and cannot restore a delayed history response", async () => {
    vi.useFakeTimers();
    const pending = deferred<ReturnType<typeof history>>();
    const f = fixture(vi.fn(() => pending.promise));
    try {
      f.sources[0].frame("cursor", []);
      f.sources[0].reset?.(new MessageEvent("reset-required", {data: JSON.stringify({reason:"session_unavailable",events:[]})}));
      expect(f.onReset).toHaveBeenCalledTimes(1);
      expect(f.onUnavailable).toHaveBeenCalledTimes(1);
      expect(f.sources[0].closed).toBe(true);
      pending.resolve(history([event("deleted")]));
      await tick();
      await vi.advanceTimersByTimeAsync(30000);
      expect(f.onRows).not.toHaveBeenCalled();
      expect(f.onHistory).not.toHaveBeenCalled();
      expect(f.sources).toHaveLength(1);
    } finally { f.stop(); }
  });

  it("does not advance an invalid or foreign-scope frame and cancels delayed retries", async () => {
    vi.useFakeTimers();
    const f = fixture();
    f.sources[0].frame("good", []); await tick();
    f.sources[0].frame("foreign", [event("leak","tenant-b")]);
    await vi.advanceTimersByTimeAsync(1000);
    expect(new URL(f.sources[1].url,"http://localhost").searchParams.get("after")).toBe("good");
    f.sources[1].fail();
    f.stop();
    await vi.advanceTimersByTimeAsync(30000);
    expect(f.sources).toHaveLength(2);
    expect(f.onRows.mock.calls.flat(2)).not.toContainEqual(event("leak","tenant-b"));
  });
});
