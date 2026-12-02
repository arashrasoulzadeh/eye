import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

afterEach(() => vi.unstubAllGlobals());

describe("legacy payload snapshot", () => {
  it("preserves nested payload and identity across failed admission and retry", async () => {
    const send = vi.fn().mockResolvedValueOnce(Response.json({ ID: "s" }))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(Response.json({ accepted: 1 }));
    vi.stubGlobal("fetch", send);
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", endpoint: "https://eye.test", apiKey: "k", batchSize: 0, flushIntervalMs: 0 });
    await c.ensureSession("https://eye.test", "k");
    const payload = { nested: { value: 1 }, items: [1, 2] };
    c.track("event", undefined, payload);
    payload.nested.value = 2;
    payload.items.push(3);
    await expect(c.flush()).rejects.toThrow(/HTTP 503/);
    payload.nested.value = 3;
    await c.flush();
    const first = JSON.parse(send.mock.calls[1][1].body);
    const second = JSON.parse(send.mock.calls[2][1].body);
    expect(first.events[0].payload).toEqual({ nested: { value: 1 }, items: [1, 2] });
    expect(second).toEqual(first);
  });

  it("rejects unserializable payloads without evicting previously queued events", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ ID: "s" })));
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", maxBufferSize: 1, batchSize: 0, flushIntervalMs: 0 });
    await c.ensureSession("https://eye.test", "k");
    c.track("keep");
    const circular: Record<string, unknown> = {};
    circular.self = circular;
    expect(() => c.track("invalid", undefined, circular)).toThrow();
    expect((c as any).buffer.map((event: any) => event.eventName)).toEqual(["keep"]);
  });
});
