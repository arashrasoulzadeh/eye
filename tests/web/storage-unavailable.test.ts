import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

afterEach(() => vi.unstubAllGlobals());

describe("legacy session storage resilience", () => {
  it("continues in memory when storage operations throw", async () => {
    const denied = () => { throw new DOMException("storage blocked", "SecurityError"); };
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied, removeItem: denied });
    const send = vi.fn().mockResolvedValueOnce(Response.json({ ID: "first" }))
      .mockResolvedValueOnce(Response.json({ ID: "second" }))
      .mockResolvedValueOnce(Response.json({ accepted: 1 }));
    vi.stubGlobal("fetch", send);
    const c = new EyeClient({ tenantId: "t", endpoint: "https://eye.test", apiKey: "k", batchSize: 0, flushIntervalMs: 0 });
    expect(await c.ensureSession("https://eye.test", "k")).toBe("first");
    expect(await c.ensureSession("https://eye.test", "k")).toBe("first");
    expect(await c.ensureSession("https://eye.test", "k", { forceNew: true })).toBe("second");
    c.track("event");
    await c.flush();
    expect(send).toHaveBeenCalledTimes(3);
    expect(JSON.parse(send.mock.calls[2][1].body).events[0].session_id).toBe("second");
  });

  it("does not reuse a whitespace-only cached ID", async () => {
    const setItem = vi.fn();
    vi.stubGlobal("localStorage", { getItem: () => "   ", setItem, removeItem: () => {} });
    const send = vi.fn().mockResolvedValue(Response.json({ ID: "valid" }));
    vi.stubGlobal("fetch", send);
    const c = new EyeClient({ tenantId: "t", flushIntervalMs: 0 });
    expect(c.getSessionId()).toBeNull();
    expect(await c.ensureSession("https://eye.test", "k")).toBe("valid");
    expect(setItem).toHaveBeenCalledWith('eye_session_id:v2:["t","https://eye.test"]', "valid");
  });
});
