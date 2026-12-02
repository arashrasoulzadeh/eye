import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

afterEach(() => vi.unstubAllGlobals());

describe("legacy flush coordination", () => {
  it("joins an active flush and retains failed events in enqueue order", async () => {
    let finish!: (response: Response) => void;
    const fetcher = vi.fn().mockResolvedValueOnce(Response.json({ ID: "s" }))
      .mockImplementationOnce(() => new Promise<Response>(resolve => { finish = resolve; }))
      .mockResolvedValueOnce(Response.json({ accepted: 2 }));
    vi.stubGlobal("fetch", fetcher);
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", endpoint: "https://eye.test", apiKey: "k", batchSize: 0, flushIntervalMs: 0 });
    await c.ensureSession("https://eye.test", "k");
    c.track("first");
    const first = c.flush();
    c.track("second");
    const joined = c.flush();
    const outcomes = Promise.allSettled([first, joined]);
    expect(fetcher).toHaveBeenCalledTimes(2);
    finish(new Response(null, { status: 503 }));
    expect((await outcomes).map(result => result.status)).toEqual(["rejected", "rejected"]);
    await c.flush();
    expect(fetcher).toHaveBeenCalledTimes(3);
    expect(JSON.parse(fetcher.mock.calls[2][1].body).events.map((event: any) => event.event_name)).toEqual(["first", "second"]);
  });

  it("rejects concurrent flushes with different credentials", async () => {
    let finish!: (response: Response) => void;
    const fetcher = vi.fn().mockResolvedValueOnce(Response.json({ ID: "s" }))
      .mockImplementationOnce(() => new Promise<Response>(resolve => { finish = resolve; }));
    vi.stubGlobal("fetch", fetcher);
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: () => {}, removeItem: () => {} });
    const c = new EyeClient({ tenantId: "t", endpoint: "https://eye.test", apiKey: "k", batchSize: 0, flushIntervalMs: 0 });
    await c.ensureSession("https://eye.test", "k");
    c.track("first");
    const active = c.flush();
    c.track("second");
    try {
      await expect(c.flush("https://other.test", "other")).rejects.toThrow(/different endpoint or key/);
      expect(fetcher).toHaveBeenCalledTimes(2);
    } finally {
      finish(Response.json({ accepted: 1 }));
      await active;
    }
  });
});
