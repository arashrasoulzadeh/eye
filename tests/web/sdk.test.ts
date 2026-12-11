import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

function makeStorage() {
  const store = new Map<string, string>();
  return {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
    clear: () => store.clear(),
  } as unknown as Storage;
}

describe("EyeClient", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    (globalThis as any).localStorage = makeStorage();
  });

  afterEach(() => {
    vi.useRealTimers();
    delete (globalThis as any).localStorage;
    vi.restoreAllMocks();
  });

  it("buffers events", () => {
    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    (c as any).sessionId = "s1";
    c.track("page_view", { page: "/home" });
    expect((c as any).buffer.length).toBe(1);
  });

  it("drops the oldest event once the ring buffer exceeds its cap", () => {
    const c = new EyeClient({ tenantId: "t1", maxBufferSize: 3, batchSize: 1000, flushIntervalMs: 0 });
    (c as any).sessionId = "s1";
    c.track("e1");
    c.track("e2");
    c.track("e3");
    c.track("e4");
    const buffer = (c as any).buffer as { eventName: string }[];
    expect(buffer.length).toBe(3);
    expect(buffer.map((e) => e.eventName)).toEqual(["e2", "e3", "e4"]);
  });

  it("reuses the persisted session id from storage instead of creating a new one", async () => {
    (globalThis as any).localStorage.setItem('eye_session_id:v2:["t1","http://api"]', "existing-session");
    const fetchMock = vi.fn();
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    const id = await c.ensureSession("http://api", "key");

    expect(id).toBe("existing-session");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("creates and persists a new session id when none is stored", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200,
      json: async () => ({ session_id: "new-session" }),
    });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    const id = await c.ensureSession("http://api", "key");

    expect(id).toBe("new-session");
    expect(fetchMock).toHaveBeenCalledWith(
      "http://api/sessions",
      expect.objectContaining({ method: "POST" })
    );
    expect((globalThis as any).localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBe("new-session");
  });

  it.each([{}, null, { ID: 123 }, { session_id: "" }, { id: "   " }])("rejects malformed session response %j without caching it", async (body) => {
    const fetchMock = vi.fn().mockResolvedValueOnce(Response.json(body)).mockResolvedValueOnce(Response.json({ ID: "valid-session" }));
    vi.stubGlobal("fetch", fetchMock);
    try {
      const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
      await expect(c.ensureSession("http://api", "key")).rejects.toThrow(/session creation returned no id/);
      expect(c.getSessionId()).toBeNull();
      expect(localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBeNull();
      expect(await c.ensureSession("http://api", "key")).toBe("valid-session");
      expect(fetchMock).toHaveBeenCalledTimes(2);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("does not restore a superseded session after client teardown", async () => {
    let finishOld!: (response: Response) => void;
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => new Promise<Response>(resolve => { finishOld = resolve; }))
      .mockResolvedValueOnce(Response.json({ ID: "replacement-session" }));
    (globalThis as any).fetch = fetchMock;
    const opts = { tenantId: "t1", endpoint: "http://api", flushIntervalMs: 0 };
    const old = new EyeClient(opts);
    const pending = old.ensureSession("http://api", "key");
    const rejected = expect(pending).rejects.toThrow(/session creation superseded/);
    old.destroy();
    const replacement = new EyeClient(opts);
    expect(await replacement.ensureSession("http://api", "key", { forceNew: true })).toBe("replacement-session");
    finishOld(Response.json({ ID: "old-session" }));
    await rejected;
    expect(old.getSessionId()).toBeNull();
    expect(replacement.getSessionId()).toBe("replacement-session");
    expect(localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBe("replacement-session");
  });

  it("allows explicit session creation after teardown without stale cleanup clearing the new request", async () => {
    const finish: Array<(response: Response) => void> = [];
    const fetchMock = vi.fn().mockImplementation(() => new Promise<Response>(resolve => { finish.push(resolve); }));
    (globalThis as any).fetch = fetchMock;
    const client = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    const old = client.ensureSession("http://api", "key");
    const rejected = expect(old).rejects.toThrow(/session creation superseded/);
    client.destroy();
    const current = client.ensureSession("http://api", "key");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    finish[0](Response.json({ ID: "old-session" }));
    await rejected;
    const joined = client.ensureSession("http://api", "key");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    finish[1](Response.json({ ID: "new-session" }));
    expect(await current).toBe("new-session");
    expect(await joined).toBe("new-session");
    expect(localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBe("new-session");
    client.destroy();
    expect(await client.ensureSession("http://api", "key")).toBe("new-session");
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("invalidates session responses still decoding their body at teardown", async () => {
    let finishBody!: (body: { ID: string }) => void;
    const body = new Promise<{ ID: string }>(resolve => { finishBody = resolve; });
    const json = vi.fn(() => body);
    (globalThis as any).fetch = vi.fn().mockResolvedValue({ ok: true, json });
    const client = new EyeClient({ tenantId: "t1", flushIntervalMs: 0, persistSession: false });
    const pending = client.ensureSession("http://api", "key");
    const rejected = expect(pending).rejects.toThrow(/session creation superseded/);
    await Promise.resolve();
    expect(json).toHaveBeenCalledTimes(1);
    client.destroy();
    finishBody({ ID: "late-body" });
    await rejected;
    expect(client.getSessionId()).toBeNull();
    expect(localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBeNull();
  });

  it("sends a device object in the session-creation body", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ session_id: "s1" }) });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    await c.ensureSession("http://api", "key");

    const [, init] = fetchMock.mock.calls[0];
    const body = JSON.parse(init.body);
    expect(body.tenant_id).toBe("t1");
    expect(body.device).toBeTypeOf("object");
  });

  it("forceNew discards a cached/persisted session and creates a fresh one", async () => {
    (globalThis as any).localStorage.setItem('eye_session_id:v2:["t1","http://api"]', "stale-session");
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ session_id: "brand-new-session" }) });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    const id = await c.ensureSession("http://api", "key", { forceNew: true });

    expect(id).toBe("brand-new-session");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect((globalThis as any).localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBe("brand-new-session");
  });

  it("accepts the real backend's response shape ({ ID }, not { session_id })", async () => {
    // SessionsHandler returns the raw model.Session (capitalized ID, no
    // json tags) — this was a real contract mismatch the CDN build
    // surfaced: ensureSession() must handle this shape, not just a
    // hypothetical { session_id } one.
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200,
      json: async () => ({ ID: "real-backend-session", TenantID: "t1" }),
    });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
    const id = await c.ensureSession("http://api", "key");

    expect(id).toBe("real-backend-session");
    expect((globalThis as any).localStorage.getItem('eye_session_id:v2:["t1","http://api"]')).toBe("real-backend-session");
  });

  it("flush sends buffered events and empties the buffer", async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", endpoint: "http://api", apiKey: "key", flushIntervalMs: 0 });
    (c as any).sessionId = "s1";
    c.track("e1");
    c.track("e2");

    await c.flush();

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("http://api/ingest");
    const body = JSON.parse(init.body);
    expect(body.events.length).toBe(2);
    expect((c as any).buffer.length).toBe(0);
  });

  it("auto-flushes once the buffer reaches the batch size threshold", () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", endpoint: "http://api", apiKey: "key", batchSize: 3, flushIntervalMs: 0 });
    (c as any).sessionId = "s1";
    c.track("e1");
    c.track("e2");
    expect(fetchMock).not.toHaveBeenCalled();
    c.track("e3");
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("auto-flushes on a time interval even under the batch size", () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
    (globalThis as any).fetch = fetchMock;

    const c = new EyeClient({ tenantId: "t1", endpoint: "http://api", apiKey: "key", batchSize: 1000, flushIntervalMs: 5000 });
    (c as any).sessionId = "s1";
    c.track("e1");
    expect(fetchMock).not.toHaveBeenCalled();

    vi.advanceTimersByTime(5000);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    c.destroy();
  });

  describe("debug mode", () => {
    it("logs verbose info for track and flush when debug is true", async () => {
      const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
      (globalThis as any).fetch = fetchMock;
      const infoSpy = vi.spyOn(console, "info").mockImplementation(() => {});

      const c = new EyeClient({ tenantId: "t1", endpoint: "http://api", apiKey: "key", flushIntervalMs: 0, debug: true });
      (c as any).sessionId = "s1";
      c.track("page_view", { page: "/home" });
      await c.flush();

      expect(infoSpy).toHaveBeenCalledWith("[eye] track");
      expect(infoSpy).toHaveBeenCalledWith("[eye] flushing", 1, "events");
    });

    it("keeps raw identifiers, endpoints and event content out of debug logs", async () => {
      const session = "private-session-fixture";
      const endpoint = "https://private-collector.example";
      const info = vi.spyOn(console, "info").mockImplementation(() => {});
      const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
      const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ session_id: session }) });
      (globalThis as any).fetch = fetchMock;
      const c = new EyeClient({ tenantId: "private-tenant-fixture", endpoint, apiKey: "private-key-fixture", flushIntervalMs: 0, debug: true });
      expect(await c.ensureSession(endpoint, "private-key-fixture")).toBe(session);
      c.track("private-event-fixture", { privateDimension: "private-dimension-fixture" }, { privatePayload: "private-payload-fixture" });
      await c.flush();
      await c.flush();
      const invalid = { value: "private-invalid-payload" } as Record<string, any>;
      invalid.self = invalid;
      expect(() => c.track("private-invalid-name", undefined, invalid)).toThrow(/payload is not JSON-serializable/);
      const logs = JSON.stringify([info.mock.calls, warn.mock.calls]);
      expect(logs).not.toContain("private-");
      expect(info).toHaveBeenCalledWith("[eye] session established");
      expect(info).toHaveBeenCalledWith("[eye] flush complete");
      expect(warn).toHaveBeenCalledWith("[eye] invalid event", { problems: ["payload is not JSON-serializable"] });
      const sent = JSON.parse(fetchMock.mock.calls[1][1].body);
      expect(sent.events[0]).toMatchObject({
        session_id: session,
        event_name: "private-event-fixture",
        dims: { privateDimension: "private-dimension-fixture" },
        payload: { privatePayload: "private-payload-fixture" },
      });
    });

    it("does not log when debug is false (default)", async () => {
      const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
      (globalThis as any).fetch = fetchMock;
      const infoSpy = vi.spyOn(console, "info").mockImplementation(() => {});

      const c = new EyeClient({ tenantId: "t1", endpoint: "http://api", apiKey: "key", flushIntervalMs: 0 });
      (c as any).sessionId = "s1";
      c.track("page_view");
      await c.flush();

      expect(infoSpy).not.toHaveBeenCalled();
    });

    it("throws on a missing event name when debug is true", () => {
      const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0, debug: true });
      (c as any).sessionId = "s1";
      expect(() => c.track("")).toThrow(/invalid event/);
    });

    it("throws on a non-serializable payload when debug is true", () => {
      const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0, debug: true });
      (c as any).sessionId = "s1";
      const circular: Record<string, any> = {};
      circular.self = circular;
      expect(() => c.track("click", undefined, circular)).toThrow(/invalid event/);
    });

    it("does not validate when debug is false, even for a bad event name", () => {
      const fetchMock = vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) });
      (globalThis as any).fetch = fetchMock;
      const c = new EyeClient({ tenantId: "t1", flushIntervalMs: 0 });
      (c as any).sessionId = "s1";
      expect(() => c.track("")).not.toThrow();
    });
  });
});
