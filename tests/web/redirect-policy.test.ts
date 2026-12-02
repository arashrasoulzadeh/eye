import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

afterEach(()=>{vi.unstubAllGlobals();});

describe("credentialed redirect policy",()=>{
  it.each([301,302,303,307,308,0])("retains events on redirect/opaque response %i",async status=>{
    for(const receiptAwareFlush of [false,true]){
      let route="/sessions";
      const requestedPaths: string[] = [];
      const redirect=()=>status===0?Response.error():new Response(null,{status,headers:{Location:"https://foreign.invalid/"}});
      const fetcher=vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{
        expect(init?.redirect).toBe("manual");
        const path=new URL(String(input)).pathname;
        requestedPaths.push(path);
        expect(new Headers(init?.headers).get("x-api-key")).toBe("fixture");
        if(path===route)return redirect();
        if(path==="/sessions")return Response.json({ID:"s"});
        return Response.json({accepted:0,rejected:1});
      });
      vi.stubGlobal("fetch",fetcher);
      const storage=new Map<string,string>();
      vi.stubGlobal("localStorage",{getItem:(k:string)=>storage.get(k)??null,setItem:(k:string,v:string)=>storage.set(k,v),removeItem:(k:string)=>storage.delete(k)});
      const c=new EyeClient({tenantId:"t",endpoint:"https://eye.test",apiKey:"fixture",batchSize:0,flushIntervalMs:0,receiptAwareFlush});
      await expect(c.ensureSession("https://eye.test","fixture")).rejects.toThrow();
      expect(storage.size).toBe(0);
      expect(requestedPaths).toEqual(["/sessions"]);
      route="/ingest";
      expect(await c.ensureSession("https://eye.test","fixture")).toBe("s");
      c.track("event");
      const original=JSON.stringify((c as any).buffer);
      await expect(c.flush()).rejects.toThrow();
      expect(JSON.stringify((c as any).buffer)).toBe(original);
      expect(requestedPaths).toEqual(["/sessions","/sessions","/ingest"]);
      if(receiptAwareFlush){
        route="/ingest/receipts";
        await expect(c.flush()).rejects.toThrow();
        expect(JSON.stringify((c as any).buffer)).toBe(original);
        expect(requestedPaths).toEqual(["/sessions","/sessions","/ingest","/ingest","/ingest/receipts"]);
      }
    }
  });
  it.each(["http","network","serialization"])("retains legacy events on %s failure",async mode=>{
    const send=vi.fn().mockResolvedValueOnce(Response.json({ID:"s"}));
    if(mode==="network")send.mockRejectedValueOnce(new TypeError("offline"));
    else send.mockResolvedValueOnce(new Response("",{status:503}));
    vi.stubGlobal("fetch",send);
    vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
    const c=new EyeClient({tenantId:"t",endpoint:"https://eye.test",apiKey:"k",batchSize:0,flushIntervalMs:0});
    await c.ensureSession("https://eye.test","k");
    c.track("a");
    const event=(c as any).buffer[0];
    if(mode==="serialization")event.payload.circular=event.payload;
    await expect(c.flush()).rejects.toThrow();
    expect((c as any).buffer).toEqual([event]);
    if(mode==="serialization")delete event.payload.circular;
    send.mockReset().mockResolvedValue(Response.json({accepted:1,rejected:0}));
    await c.flush();
    expect(JSON.parse(send.mock.calls[0][1].body).events[0].event_id).toBe(event.eventId);
    expect((c as any).buffer).toHaveLength(0);
  });
});
