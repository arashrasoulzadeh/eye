import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient, ReceiptRetryDeferredError } from "../../web-sdk/src/index";

function makeClient() {
  const client = new EyeClient({tenantId:"t", endpoint:"http://api", apiKey:"key", batchSize:0, flushIntervalMs:0, receiptAwareFlush:true});
  (client as any).sessionId = "s1";
  return client;
}
function response(status:number, body:unknown, retryAfter?:string) {
  const headers:Record<string,string> = {"content-type":"application/json"};
  if (retryAfter) headers["Retry-After"] = retryAfter;
  return new Response(JSON.stringify(body), {status, headers});
}
function bodyOf(call:any[]) { return JSON.parse(call[1].body).events; }
afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });

describe("receipt retry coordination", () => {
  it.each<[number, unknown]>([[200,{admitted_event_ids:[]}],[200,{}],[404,{}]])(
    "retains advisory deadline even after lookup %s / %j", async (status, result) => {
      const fetcher = vi.fn().mockResolvedValueOnce(response(429,{}, "120"))
        .mockResolvedValueOnce(response(status,result))
        .mockResolvedValueOnce(response(200,{accepted:1,rejected:0}));
      vi.stubGlobal("fetch",fetcher);
      const c = makeClient(); c.track("a");
      await expect(c.flush()).rejects.toThrow();
      await expect(c.flush()).rejects.toBeInstanceOf(ReceiptRetryDeferredError);
      expect(fetcher).toHaveBeenCalledTimes(2);
      expect((c as any).buffer).toHaveLength(1);
      expect(bodyOf(fetcher.mock.calls[0])[0].event_id).toBe((c as any).buffer[0].eventId);
    }
  );

  it("defers later chunks even if the first chunk is completely confirmed by receipt", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
    const fetcher = vi.fn().mockResolvedValueOnce(response(429,{}, "2"))
      .mockImplementationOnce(async () => response(200,{admitted_event_ids:[bodyOf(fetcher.mock.calls[0])[0].event_id]}))
      .mockResolvedValueOnce(response(200,{accepted:1,rejected:0}));
    vi.stubGlobal("fetch",fetcher);
    const c = makeClient();
    c.track("a"); (c as any).sessionId = "s2"; c.track("b");
    await expect(c.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError",notBefore:Date.now()+2000});
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect((c as any).buffer.map((e:any)=>e.eventName)).toEqual(["b"]);
    vi.setSystemTime(Date.now()+2000);
    await c.flush();
    expect(bodyOf(fetcher.mock.calls[2])[0].event_name).toBe("b");
    expect((c as any).buffer).toHaveLength(0);
  });

  it("retains a longer transient receipt lookup deadline", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-01-01T00:00:00Z"));
    const fetcher = vi.fn().mockResolvedValueOnce(response(429,{},"1"))
      .mockResolvedValueOnce(response(503,{},"5"))
      .mockResolvedValueOnce(response(200,{accepted:1,rejected:0}));
    vi.stubGlobal("fetch",fetcher);
    const c = makeClient(); c.track("a");
    await expect(c.flush()).rejects.toThrow();
    vi.setSystemTime(Date.now()+1000);
    await expect(c.flush()).rejects.toBeInstanceOf(ReceiptRetryDeferredError);
    expect(fetcher).toHaveBeenCalledTimes(2);
    vi.setSystemTime(Date.now()+4000);
    await c.flush();
    expect(fetcher).toHaveBeenCalledTimes(3);
    expect(bodyOf(fetcher.mock.calls[2])).toEqual(bodyOf(fetcher.mock.calls[0]));
  });
});
