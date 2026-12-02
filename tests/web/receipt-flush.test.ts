import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient, type EyeClientOptions } from "../../web-sdk/src/index";
import Eye from "../../web-sdk/src/cdn";

function makeClient(options: Partial<EyeClientOptions> = {}) {
  const c = new EyeClient({tenantId:"t", endpoint:"http://api", apiKey:"key", batchSize:0, flushIntervalMs:0, receiptAwareFlush:true, ...options});
  (c as any).sessionId = "s1";
  return c;
}
function response(status:number, body:unknown) {
  return new Response(JSON.stringify(body), {status,headers:{"content-type":"application/json"}});
}
function bodyOf(call:any[]) { return JSON.parse(call[1].body).events; }
afterEach(() => {vi.unstubAllGlobals();vi.useRealTimers();});

describe("receipt-aware web SDK", () => {
  it("retries only unconfirmed original events after partial admission", async () => {
    const fetcher = vi.fn()
      .mockResolvedValueOnce(response(200,{accepted:1,rejected:2}))
      .mockImplementationOnce(async () => response(200,{admitted_event_ids:[bodyOf(fetcher.mock.calls[0])[1].event_id]}))
      .mockResolvedValueOnce(response(200,{accepted:2,rejected:0}));
    vi.stubGlobal("fetch",fetcher);
    const c=makeClient();
    for(const name of ["a","b","c"]) c.track(name,{}, {value:name});
    await expect(c.flush()).rejects.toThrow(/not confirmed/);
    const initial=bodyOf(fetcher.mock.calls[0]);
    expect(fetcher.mock.calls[1][0]).toBe("http://api/ingest/receipts");
    expect(bodyOf(fetcher.mock.calls[1])).toEqual(initial.map((e:any)=>({event_id:e.event_id,session_id:e.session_id})));
    await c.flush();
    expect(bodyOf(fetcher.mock.calls[2])).toEqual([initial[0],initial[2]]);
    expect((c as any).buffer).toHaveLength(0);
  });

  it("confirms a committed batch after a transport failure",async()=>{
    const fetcher=vi.fn().mockRejectedValueOnce(new Error("network"))
      .mockImplementationOnce(async()=>response(200,{admitted_event_ids:[bodyOf(fetcher.mock.calls[0])[0].event_id]}));
    vi.stubGlobal("fetch",fetcher);
    const c=makeClient();c.track("a");
    await c.flush();
    expect((c as any).buffer).toHaveLength(0);
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it.each([
    [404, {error:"unsupported"}],
    [503, {}],
    [200, {}],
    [200, {admitted_event_ids:null}],
    [200, {admitted_event_ids:["foreign"]}],
    [200, {admitted_event_ids:[]}],
  ])("retains unresolved events for lookup status %s / %j",async(status,result)=>{
    const fetcher=vi.fn().mockResolvedValueOnce(response(503,{})).mockResolvedValueOnce(response(status,result));
    vi.stubGlobal("fetch",fetcher);
    const c=makeClient();c.track("a");
    const initial=[...(c as any).buffer];
    await expect(c.flush()).rejects.toThrow();
    expect((c as any).buffer).toEqual(initial);
  });

  it("rejects duplicate receipt IDs without dropping buffered events",async()=>{
    const fetcher=vi.fn().mockResolvedValueOnce(response(200,{accepted:0,rejected:1}))
      .mockImplementationOnce(async()=>{const id=bodyOf(fetcher.mock.calls[0])[0].event_id;return response(200,{admitted_event_ids:[id,id]});});
    vi.stubGlobal("fetch",fetcher);const c=makeClient();c.track("a");
    await expect(c.flush()).rejects.toThrow();
    expect((c as any).buffer).toHaveLength(1);
  });

  it("chunks by session and the 100-event bound",async()=>{
    const fetcher=vi.fn().mockImplementation(async(_url,init)=>response(200,{accepted:JSON.parse(init.body).events.length,rejected:0}));
    vi.stubGlobal("fetch",fetcher);
    const c=makeClient();for(let i=0;i<101;i++)c.track("a");
    (c as any).sessionId="s2";c.track("b");c.track("c");
    await c.flush();
    expect(fetcher.mock.calls.map(x=>bodyOf(x).length)).toEqual([100,1,2]);
    for(const call of fetcher.mock.calls)expect(new Set(bodyOf(call).map((e:any)=>e.session_id)).size).toBe(1);
  });

  it("preserves later chunks after an incomplete first chunk",async()=>{
    const fetcher=vi.fn().mockResolvedValueOnce(response(429,{})).mockResolvedValueOnce(response(200,{admitted_event_ids:[]}));
    vi.stubGlobal("fetch",fetcher);const c=makeClient();
    for(let i=0;i<101;i++)c.track("a");
    const initial=[...(c as any).buffer];
    await expect(c.flush()).rejects.toThrow();
    expect((c as any).buffer).toEqual(initial);
    expect(fetcher).toHaveBeenCalledTimes(2);
  });

  it("coalesces overlapping flushes without resending the active batch",async()=>{
    let release!:(r:Response)=>void;
    const fetcher=vi.fn().mockImplementationOnce(()=>new Promise<Response>(resolve=>{release=resolve;}))
      .mockResolvedValueOnce(response(200,{accepted:1,rejected:0}));
    vi.stubGlobal("fetch",fetcher);const c=makeClient();c.track("a");
    const first=c.flush();c.track("b");const overlapping=c.flush();
    expect(fetcher).toHaveBeenCalledTimes(1);
    release(response(200,{accepted:1,rejected:0}));await Promise.all([first,overlapping]);
    expect((c as any).buffer.map((e:any)=>e.eventName)).toEqual(["b"]);
    await c.flush();expect(bodyOf(fetcher.mock.calls[1])[0].event_name).toBe("b");
  });

  it("maintains bounded requeue when new events arrive during failure",async()=>{
    let release!:(r:Response)=>void;
    const fetcher=vi.fn().mockImplementationOnce(()=>new Promise<Response>(resolve=>{release=resolve;}));
    vi.stubGlobal("fetch",fetcher);const c=makeClient({maxBufferSize:2});c.track("a");c.track("b");
    const first=c.flush();c.track("c");c.track("d");
    release(response(400,{}));await expect(first).rejects.toThrow();
    expect((c as any).buffer.map((e:any)=>e.eventName)).toEqual(["c","d"]);
  });

  it("aborts a stalled chunk and retains its original events",async()=>{
    vi.useFakeTimers();
    const fetcher=vi.fn().mockImplementation((_url,init)=>new Promise((_resolve,reject)=>{
      init.signal.addEventListener("abort",()=>reject(new Error("aborted")),{once:true});
    }));
    vi.stubGlobal("fetch",fetcher);const c=makeClient();c.track("a");
    const first=c.flush();const check=expect(first).rejects.toThrow();
    await vi.advanceTimersByTimeAsync(10000);await check;
    expect((c as any).buffer).toHaveLength(1);expect(fetcher).toHaveBeenCalledTimes(1);
  });

  it("preserves JSON content even when the caller mutates the payload",async()=>{
    const fetcher=vi.fn().mockResolvedValueOnce(response(200,{accepted:0,rejected:1}))
      .mockResolvedValueOnce(response(200,{admitted_event_ids:[]}))
      .mockResolvedValueOnce(response(200,{accepted:1,rejected:0}));
    vi.stubGlobal("fetch",fetcher);const c=makeClient();
    const payload={nested:{value:"original"}};c.track("a",{},payload);
    payload.nested.value="changed";await expect(c.flush()).rejects.toThrow();
    payload.nested.value="changed again";await c.flush();
    expect(bodyOf(fetcher.mock.calls[0])).toEqual(bodyOf(fetcher.mock.calls[2]));
    expect(bodyOf(fetcher.mock.calls[2])[0].payload.nested.value).toBe("original");
  });

  it("passes the receipt-aware option through the CDN wrapper",async()=>{
    const fetcher=vi.fn().mockResolvedValueOnce(response(200,{ID:"cdn-session"}))
      .mockResolvedValueOnce(response(200,{accepted:0,rejected:1}))
      .mockResolvedValueOnce(response(200,{admitted_event_ids:[]}));
    vi.stubGlobal("fetch",fetcher);
    vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
    try {
      const c=Eye.init({tenant:"t",apiKey:"key",endpoint:"http://api",autoTrack:false,batchSize:0,flushIntervalMs:0,receiptAwareFlush:true});
      await vi.waitFor(()=>expect(c.getSessionId()).toBe("cdn-session"));
      Eye.track("a");await expect(Eye.flush()).rejects.toThrow();
      expect(fetcher.mock.calls[2][0]).toBe("http://api/ingest/receipts");
      expect((c as any).buffer).toHaveLength(1);
    } finally { Eye.destroy(); }
  });

  it("preserves the default legacy request behavior",async()=>{
    const fetcher=vi.fn().mockResolvedValue(response(200,{accepted:0,rejected:1}));
    vi.stubGlobal("fetch",fetcher);const c=makeClient({receiptAwareFlush:false});c.track("a");
    await c.flush();expect(fetcher).toHaveBeenCalledTimes(1);expect((c as any).buffer).toHaveLength(0);
  });
});
