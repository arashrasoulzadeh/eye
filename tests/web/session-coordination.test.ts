import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

afterEach(() => vi.unstubAllGlobals());

describe("session creation coordination", () => {
  it("shares one session request and rejects conflicting concurrent operations", async () => {
    let finish!: (response: Response) => void;
    const send = vi.fn(() => new Promise<Response>(resolve => { finish = resolve; }));
    vi.stubGlobal("fetch", send);
    const setItem = vi.fn();
    vi.stubGlobal("localStorage", { getItem: () => null, setItem, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", flushIntervalMs: 0 });
    const first = c.ensureSession("https://eye.test", "k");
    const second = c.ensureSession("https://eye.test", "k");
    try {
      await expect(c.ensureSession("https://other.test", "k")).rejects.toThrow(/session creation already active/);
      await expect(c.ensureSession("https://eye.test", "k", { forceNew: true })).rejects.toThrow(/session creation already active/);
      expect(send).toHaveBeenCalledTimes(1);
    } finally {
      finish(Response.json({ ID: "s" }));
    }
    expect(await Promise.all([first, second])).toEqual(["s", "s"]);
    expect(setItem).toHaveBeenCalledTimes(1);
  });

  it("allows a fresh session attempt after a shared failure", async () => {
    const send = vi.fn().mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(Response.json({ ID: "recovered" }));
    vi.stubGlobal("fetch", send);
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", flushIntervalMs: 0 });
    const results = await Promise.allSettled([c.ensureSession("https://eye.test", "k"), c.ensureSession("https://eye.test", "k")]);
    expect(results.map(r => r.status)).toEqual(["rejected", "rejected"]);
    expect(send).toHaveBeenCalledTimes(1);
    expect(await c.ensureSession("https://eye.test", "k")).toBe("recovered");
  });
});
