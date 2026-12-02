import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";
import { parseReceiptRetryAfter, receiptBackoff } from "../../web-sdk/src/receipt-flush";

function client(attempts=3) {
  const c=new EyeClient({tenantId:"t",endpoint:"http://api",apiKey:"key",batchSize:0,flushIntervalMs:0,receiptAwareFlush:true,receiptMaxAttempts:attempts});
  (c as any).sessionId="s";
  return c;
}
function res(status:number,body:unknown,headers:Record<string,string>={}) {
  return new Response(JSON.stringify(body),{status,headers});
}
function events(call:any[]) {return JSON.parse(call[1].body).events;}
afterEach(()=>{vi.unstubAllGlobals();vi.restoreAllMocks();vi.useRealTimers();});

describe("bounded receipt retries",()=>{
  it("uses Retry-After and resends only unresolved IDs",async()=>{
    vi.useFakeTimers();
    const fetcher=vi.fn().mockResolvedValueOnce(res(429,{},{"Retry-After":"1"}))
      .mockImplementationOnce(async()=>res(200,{admitted_event_ids:[events(fetcher.mock.calls[0])[0].event_id]}))
      .mockResolvedValueOnce(res(200,{accepted:1,rejected:0}));
    vi.stubGlobal("fetch",fetcher);
    const c=client();c.track("a");c.track("b");
    const done=c.flush();
    await vi.advanceTimersByTimeAsync(999);
    expect(fetcher).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(1);await done;
    expect(events(fetcher.mock.calls[2])).toEqual(events(fetcher.mock.calls[0]).slice(1));
    expect((c as any).buffer).toHaveLength(0);
  });
  it("enforces the attempt budget and requeues only the unresolved IDs",async()=>{
    vi.useFakeTimers();
    const fetcher=vi.fn().mockResolvedValueOnce(res(200,{accepted:1,rejected:1}))
      .mockImplementationOnce(async()=>res(200,{admitted_event_ids:[events(fetcher.mock.calls[0])[0].event_id]}))
      .mockResolvedValueOnce(res(503,{})).mockResolvedValueOnce(res(200,{admitted_event_ids:[]}))
      .mockResolvedValueOnce(res(503,{})).mockResolvedValueOnce(res(200,{admitted_event_ids:[]}));
    vi.stubGlobal("fetch",fetcher);
    const c=client();c.track("a");c.track("b");
    const done=expect(c.flush()).rejects.toThrow();
    await vi.advanceTimersByTimeAsync(1000);await done;
    expect(fetcher).toHaveBeenCalledTimes(6);
    expect(events(fetcher.mock.calls[4])).toEqual(events(fetcher.mock.calls[0]).slice(1));
    expect((c as any).buffer.map((e:any)=>e.eventName)).toEqual(["b"]);
  });
  it.each([[401,200,0],[400,200,0],[503,404,1],[429,200,1],[503,429,1]])(
    "stops on permanent errors or Retry-After beyond budget (%s/%s)",async(admission,lookup,lookups)=>{
      const fetcher=vi.fn().mockResolvedValueOnce(res(admission,{},{"Retry-After":"120"}))
        .mockResolvedValueOnce(res(lookup,{admitted_event_ids:[]},{"Retry-After":"120"}));
      vi.stubGlobal("fetch",fetcher);const c=client(5);c.track("a");
      await expect(c.flush()).rejects.toThrow();
      expect(fetcher).toHaveBeenCalledTimes(1+lookups);
      expect((c as any).buffer).toHaveLength(1);
    });
  it("cancels during backoff without retrying",async()=>{
    vi.useFakeTimers();
    const fetcher=vi.fn().mockResolvedValueOnce(res(429,{},{"Retry-After":"2"}))
      .mockResolvedValueOnce(res(200,{admitted_event_ids:[]}));
    vi.stubGlobal("fetch",fetcher);const c=client(5);c.track("a");
    const controller=new AbortController();
    const done=expect(c.flush(undefined,undefined,controller.signal)).rejects.toThrow();
    await vi.advanceTimersByTimeAsync(100);controller.abort();await done;
    await vi.advanceTimersByTimeAsync(3000);
    expect(fetcher).toHaveBeenCalledTimes(2);
    expect((c as any).buffer).toHaveLength(1);
  });
  it("does not discard earlier confirmations if a later lookup is malformed",async()=>{
    vi.useFakeTimers();
    const fetcher=vi.fn().mockResolvedValueOnce(res(200,{accepted:1,rejected:1}))
      .mockImplementationOnce(async()=>res(200,{admitted_event_ids:[events(fetcher.mock.calls[0])[0].event_id]}))
      .mockResolvedValueOnce(res(503,{})).mockResolvedValueOnce(res(200,{admitted_event_ids:["foreign"]}));
    vi.stubGlobal("fetch",fetcher);const c=client();c.track("a");c.track("b");
    const done=expect(c.flush()).rejects.toThrow(/unexpected/);
    await vi.advanceTimersByTimeAsync(1000);await done;
    expect(fetcher).toHaveBeenCalledTimes(4);
    expect((c as any).buffer.map((e:any)=>e.eventName)).toEqual(["b"]);
  });
  it("parses Retry-After and bounds exponential jitter",()=>{
    const now=Date.UTC(2026,11,2,12);
    expect(parseReceiptRetryAfter("3",now)).toBe(now+3000);
    expect(parseReceiptRetryAfter(new Date(now+60000).toUTCString(),now)).toBe(now+60000);
    for(const bad of ["-1","1.5","garbage",new Date(now-60000).toUTCString()]) expect(parseReceiptRetryAfter(bad,now)).toBe(0);
    for(let i=1;i<=5;i++) {
      const cap=100*2**(i-1);
      for(let j=0;j<20;j++){const d=receiptBackoff(i);expect(d).toBeGreaterThanOrEqual(cap/2);expect(d).toBeLessThanOrEqual(cap);}
    }
  });
});
