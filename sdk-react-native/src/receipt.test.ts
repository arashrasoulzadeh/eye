import { describe, expect, it, vi } from "vitest";
import { EyeReactNativeClient, type RNEvent, type Storage } from "./index";

class MemoryStorage implements Storage {
  values = new Map<string,string>();
  async getItem(key:string) { return this.values.get(key) ?? null; }
  async setItem(key:string,value:string) { this.values.set(key,value); }
}
async function setup(fetch: typeof globalThis.fetch) {
  const options = { endpoint:"https://eye.test", apiKey:"key", tenantId:"tenant", storage:new MemoryStorage(), storageKey:"queue", receiptAwareFlush:true, fetch };
  return { client:new EyeReactNativeClient(options), options };
}
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const events = (init?: RequestInit): RNEvent[] => JSON.parse(String(init?.body)).events;

describe("React Native receipt-aware durable replay", () => {
  it("deletes only confirmed IDs and preserves original wire content on restart", async () => {
    const sent: RNEvent[][] = [];
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ ID: "s" });
      if (url.endsWith("/ingest/receipts")) {
        expect(events(init)).toEqual(sent[0].map(e => ({ session_id: e.session_id, event_id: e.event_id })));
        return json({ admitted_event_ids: [sent[0][1].event_id] });
      }
      sent.push(events(init));
      return sent.length === 1 ? json({ accepted: 1, rejected: 2 }) : json({ accepted: sent[sent.length-1].length, rejected: 0 });
    });
    const { client, options } = await setup(fetch);
    await client.ensureSession();
    const payload = { nested: { value: "original" } };
    const pending = client.track("a", payload);
    payload.nested.value = "mutated";
    await pending;
    await client.track("b");
    await client.track("c");
    await expect(client.flush()).rejects.toThrow("not confirmed");
    expect((await client.diagnostics()).queuedEvents).toBe(2);
    const reopened = new EyeReactNativeClient(options);
    expect(await reopened.ensureSession()).toBe("s");
    expect(await reopened.flush()).toBe(2);
    expect(sent[1]).toEqual([sent[0][0], sent[0][2]]);
    expect(sent[0][0].payload).toEqual({ nested: { value: "original" } });
    expect((await reopened.diagnostics()).queuedEvents).toBe(0);
  });

  it.each([{},{admitted_event_ids:null},{admitted_event_ids:["foreign"]}])("retains the batch for invalid lookup %j", async result => {
    const fetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) return json(result);
      throw new Error("disconnect");
    });
    const { client } = await setup(fetch);
    await client.ensureSession();
    await client.track("a");
    await expect(client.flush()).rejects.toThrow();
    expect((await client.diagnostics()).queuedEvents).toBe(1);
  });

  it("does not query receipts after permanent HTTP rejection", async () => {
    const fetch = vi.fn(async (input: RequestInfo | URL) => String(input).endsWith("/sessions") ? json({ID:"s"}) : json({},401));
    const { client } = await setup(fetch);
    await client.ensureSession();
    await client.track("a");
    await expect(client.flush()).rejects.toThrow("HTTP 401");
    expect(fetch).toHaveBeenCalledTimes(2);
    expect((await client.diagnostics()).queuedEvents).toBe(1);
  });

  it("confirms an ambiguous chunk and limits admission to 100 events", async () => {
    const sent: RNEvent[][] = [];
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) return json({admitted_event_ids:sent[0].map(e=>e.event_id)});
      sent.push(events(init));
      if (sent.length === 1) throw new Error("disconnect");
      return json({accepted:sent[sent.length-1].length,rejected:0});
    });
    const { client } = await setup(fetch);
    await client.ensureSession();
    for (let i=0;i<101;i++) await client.track("click");
    expect(await client.flush()).toBe(101);
    expect(sent.map(batch=>batch.length)).toEqual([100,1]);
  });

  it("rejects foreign queue ownership and clears only local queue data", async () => {
    const { client, options } = await setup(vi.fn(async()=>json({ID:"s"})));
    await client.ensureSession();
    await client.track("a");
    await expect(new EyeReactNativeClient({...options,tenantId:"other"}).diagnostics()).rejects.toThrow("another endpoint or tenant");
    await client.clearQueue();
    expect(await client.diagnostics()).toMatchObject({sessionId:null,queuedEvents:0});
    await expect(new EyeReactNativeClient({...options,tenantId:"other"}).diagnostics()).rejects.toThrow("another endpoint or tenant");
  });

  it("requires explicit handling of unbound legacy queues before receipt opt-in", async () => {
    const { options } = await setup(vi.fn(async()=>json({ID:"s"})));
    const legacy = new EyeReactNativeClient({...options,receiptAwareFlush:false});
    await legacy.ensureSession();
    await legacy.track("a");
    const state = JSON.parse((await options.storage.getItem(options.storageKey))!);
    delete state.owner;
    await options.storage.setItem(options.storageKey,JSON.stringify(state));
    await expect(new EyeReactNativeClient(options).diagnostics()).rejects.toThrow("no verified owner");
    const original = new EyeReactNativeClient({...options,receiptAwareFlush:false});
    await original.clearQueue();
    expect((await new EyeReactNativeClient(options).diagnostics()).queuedEvents).toBe(0);
  });
  it("serializes concurrent tracking and flushing without losing new arrivals", async () => {
    let release!: () => void;
    let started!: () => void;
    const pending = new Promise<void>(resolve => { release = resolve; });
    const admission = new Promise<void>(resolve => { started = resolve; });
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).endsWith("/sessions")) return json({ID:"s"});
      if (events(init)[0].event_name === "a") { started(); await pending; }
      return json({accepted:events(init).length,rejected:0});
    });
    const {client} = await setup(fetch);
    await client.ensureSession();
    await client.track("a");
    const stop = client.startAutoReplay(3600000);
    try {
      await admission;
      const track = client.track("b");
      const second = client.flush();
      release();
      await track;
      expect(await second).toBe(1);
      expect((await client.diagnostics()).queuedEvents).toBe(0);
      expect(fetch.mock.calls.filter(([url]) => String(url).endsWith("/ingest"))
        .map(([, init]) => events(init).map(e => e.event_name))).toEqual([["a"], ["b"]]);
    } finally { release(); stop(); }
  });
});

describe("optional queue bounds and retry policy", () => {
  const policy = {maxRetries:2,baseDelayMs:1,maxDelayMs:2,maxElapsedMs:1000};
  it("preserves fitting queued events when a new event exceeds the byte quota", async () => {
    const {options} = await setup(async()=>json({ID:"s"}));
    const c = new EyeReactNativeClient({...options,maxQueueBytes:600});
    await c.ensureSession(); await c.track("small");
    await c.track("large",{value:"界".repeat(1000)});
    expect(await c.diagnostics()).toMatchObject({queuedEvents:1,droppedEvents:1});
    const reopened = new EyeReactNativeClient({...options,maxQueueBytes:600});
    expect(await reopened.diagnostics()).toMatchObject({queuedEvents:1,droppedEvents:1});
    const state = JSON.parse((await options.storage.getItem("queue"))!);
    expect(state.events[0].event_name).toBe("small");
  });
  it("evicts expired persisted events before admission", async () => {
    const fetch = vi.fn(async()=>json({ID:"s"}));
    const {options} = await setup(fetch);
    const clock = vi.spyOn(Date,"now").mockReturnValue(1000);
    try {
      const c = new EyeReactNativeClient({...options,maxEventAgeMs:100});
      await c.ensureSession(); await c.track("old");
      clock.mockReturnValue(1100);
      const reopened = new EyeReactNativeClient({...options,maxEventAgeMs:100});
      expect(await reopened.flush()).toBe(0);
      expect(await reopened.diagnostics()).toMatchObject({queuedEvents:0,droppedEvents:1});
      expect(fetch).toHaveBeenCalledTimes(1);
    } finally { clock.mockRestore(); }
  });
  it("persists partial confirmation and retries only unresolved events", async () => {
    const sent: RNEvent[][] = [];
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) return json({admitted_event_ids:[sent[0][1].event_id]});
      sent.push(events(init));
      return sent.length === 1 ? json({accepted:1,rejected:2}) : json({accepted:events(init).length,rejected:0});
    });
    const {options} = await setup(fetch);
    const c = new EyeReactNativeClient({...options,receiptRetry:policy});
    await c.ensureSession();
    for (const name of ["a","b","c"]) await c.track(name);
    expect(await c.flush()).toBe(3);
    expect(sent[1]).toEqual([sent[0][0],sent[0][2]]);
    expect((await c.diagnostics()).queuedEvents).toBe(0);
  });
  it("bounds transient admission and lookup attempts", async () => {
    let admissions = 0, lookups = 0;
    const fetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) lookups++; else admissions++;
      return json({},503);
    });
    const {options} = await setup(fetch);
    const c = new EyeReactNativeClient({...options,receiptRetry:policy});
    await c.ensureSession(); await c.track("a");
    await expect(c.flush()).rejects.toThrow("HTTP 503");
    expect([admissions,lookups]).toEqual([3,3]);
    expect((await c.diagnostics()).queuedEvents).toBe(1);
  });
  it("defers a long Retry-After across subsequent flushes", async () => {
    let admissions = 0;
    const fetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) return json({admitted_event_ids:[]});
      admissions++;
      return new Response("busy",{status:429,headers:{"Retry-After":"60"}});
    });
    const {options} = await setup(fetch);
    const c = new EyeReactNativeClient({...options,receiptRetry:policy});
    await c.ensureSession(); await c.track("a");
    await expect(c.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError"});
    await expect(c.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError"});
    expect(admissions).toBe(1);
    expect((await c.diagnostics()).queuedEvents).toBe(1);
  });
  it("cancels retry sleep without another request", async () => {
    let admissions = 0;
    const controller = new AbortController();
    const random = vi.spyOn(Math,"random").mockReturnValue(0.99);
    try {
      const fetch = vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith("/sessions")) return json({ID:"s"});
        if (url.endsWith("/ingest/receipts")) {
          setTimeout(()=>controller.abort(),5);
          return json({admitted_event_ids:[]});
        }
        admissions++;
        return json({},503);
      });
      const {options} = await setup(fetch);
      const c = new EyeReactNativeClient({...options,receiptRetry:{...policy,baseDelayMs:500,maxDelayMs:500}});
      await c.ensureSession(); await c.track("a");
      await expect(c.flush(controller.signal)).rejects.toThrow("cancelled");
      expect(admissions).toBe(1);
      expect((await c.diagnostics()).queuedEvents).toBe(1);
    } finally { random.mockRestore(); }
  });
  it("requests cancellation of stalled transport at the total flush deadline", async () => {
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      if (String(input).endsWith("/sessions")) return json({ID:"s"});
      return new Promise((_,reject)=>{
        if (init?.signal?.aborted) reject(new Error("aborted"));
        else init?.signal?.addEventListener("abort",()=>reject(new Error("aborted")),{once:true});
      });
    });
    const {options} = await setup(fetch);
    const c = new EyeReactNativeClient({...options,receiptRetry:{...policy,maxElapsedMs:30}});
    await c.ensureSession(); await c.track("a");
    await expect(c.flush()).rejects.toThrow("retry budget exceeded");
    expect((await c.diagnostics()).queuedEvents).toBe(1);
  });
  it("validates optional bounds and retry settings", async () => {
    const {options} = await setup(async()=>json({ID:"s"}));
    for (const receiptRetry of [{maxRetries:-1},{baseDelayMs:0},{maxDelayMs:1,baseDelayMs:2},{maxElapsedMs:Infinity}]) {
      expect(()=>new EyeReactNativeClient({...options,receiptRetry})).toThrow();
    }
    expect(()=>new EyeReactNativeClient({...options,maxQueueBytes:1})).toThrow();
    expect(()=>new EyeReactNativeClient({...options,maxEventAgeMs:0})).toThrow();
  });
});

describe("durable Retry-After coordination", () => {
  it("persists admission hints before lookup and restores cooldown after malformed lookup", async () => {
    let admissions = 0;
    const clock = vi.spyOn(Date,"now").mockReturnValue(1000);
    try {
      const fetch = vi.fn(async (input:RequestInfo|URL) => {
        const url=String(input);
        if(url.endsWith("/sessions"))return json({ID:"s"});
        if(url.endsWith("/ingest/receipts")){
          expect(JSON.parse((await options.storage.getItem("queue"))!).receiptNotBefore).toBe(61000);
          return json({});
        }
        admissions++;
        return new Response("busy",{status:429,headers:{"Retry-After":"60"}});
      });
      const {client,options}=await setup(fetch);
      await client.ensureSession();await client.track("a");
      await expect(client.flush()).rejects.toThrow("invalid receipt lookup response");
      clock.mockReturnValue(2000);
      const reopened=new EyeReactNativeClient(options);
      await expect(reopened.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError",notBefore:61000});
      expect((await reopened.diagnostics()).queuedEvents).toBe(1);
      expect(admissions).toBe(1);
      await reopened.clearQueue();
      expect(JSON.parse((await options.storage.getItem("queue"))!).receiptNotBefore ?? 0).toBe(0);
      await reopened.ensureSession();await reopened.track("b");
      await expect(reopened.flush()).rejects.toThrow();
      expect(admissions).toBe(2);
    } finally {clock.mockRestore();}
  });
  it("retains the queue and skips lookup if persisting a new deadline fails", async () => {
    let lookups=0,admissions=0,fail=false;
    const fetch=vi.fn(async (input:RequestInfo|URL)=>{
      const url=String(input);
      if(url.endsWith("/sessions"))return json({ID:"s"});
      if(url.endsWith("/ingest/receipts")){lookups++;return json({});}
      admissions++;
      fail=true;
      return new Response("busy",{status:429,headers:{"Retry-After":"60"}});
    });
    const {options}=await setup(fetch);
    const original=options.storage.setItem.bind(options.storage);
    options.storage.setItem=async(key,value)=>{
      if(fail)throw new Error("storage write failed");
      return original(key,value);
    };
    const c=new EyeReactNativeClient(options);
    await c.ensureSession();await c.track("a");
    await expect(c.flush()).rejects.toThrow("storage write failed");
    expect(lookups).toBe(0);
    fail=false;
    await expect(c.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError"});
    expect(admissions).toBe(1);
    expect((await c.diagnostics()).queuedEvents).toBe(1);
  });
});

describe("credentialed redirect policy", () => {
  it.each([301,302,303,307,308])("rejects redirect %i without losing queued events", async status => {
    let route="/sessions";
    const fetch = vi.fn(async (input:RequestInfo|URL, init?:RequestInit) => {
      expect(init?.redirect).toBe("manual");
      const path = new URL(String(input)).pathname;
      if(path===route)return new Response("",{status,headers:{Location:"https://foreign.invalid/collect"}});
      if(path==="/sessions")return json({ID:"s"});
      return json({accepted:0,rejected:1});
    });
    const {options}=await setup(fetch);
    for(const receiptAwareFlush of [false,true]){
      const client=new EyeReactNativeClient({...options,receiptAwareFlush});
      await client.clearQueue();
      route="/sessions";
      await expect(client.ensureSession()).rejects.toThrow();
      route="/ingest";
      await client.ensureSession();
      await client.track("a");
      await expect(client.flush()).rejects.toThrow();
      expect((await client.diagnostics()).queuedEvents).toBe(1);
      if(receiptAwareFlush){
        route="/ingest/receipts";
        await expect(client.flush()).rejects.toThrow();
        expect((await client.diagnostics()).queuedEvents).toBe(1);
      }
    }
  });
});


it("bounds excessive Retry-After delta seconds across restart", async () => {
  const clock=vi.spyOn(Date,"now").mockReturnValue(1000);
  try {
    let admission=0;
    const {client,options}=await setup(async input=>{
      const route=String(input);
      if(route.endsWith("/sessions"))return json({ID:"s"});
      if(route.endsWith("/ingest/receipts"))return json({admitted_event_ids:[]});
      admission++;
      return new Response("busy",{status:429,headers:{"Retry-After":"9999999999999999999999999999"}});
    });
    await client.ensureSession();
    await client.track("a");
    await expect(client.flush()).rejects.toThrow();
    const reopened=new EyeReactNativeClient(options);
    await expect(reopened.flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError",notBefore:86401000});
    expect(admission).toBe(1);
  } finally {clock.mockRestore();}
});

it("snapshots legacy payloads before waiting for failed admission", async () => {
  let entered!: () => void, release!: () => void;
  const started = new Promise<void>(resolve => { entered = resolve; });
  const blocked = new Promise<void>(resolve => { release = resolve; });
  const sent: RNEvent[][] = [];
  const {options} = await setup(async (input, init) => {
    if (String(input).endsWith("/sessions")) return json({ID:"s"});
    sent.push(events(init));
    if (sent.length === 1) { entered(); await blocked; return json({},503); }
    return json({});
  });
  const client = new EyeReactNativeClient({...options, receiptAwareFlush:false});
  await client.ensureSession();
  await client.track("first");
  const failed = expect(client.flush()).rejects.toThrow("HTTP 503");
  try {
    await started;
    const payload = {nested:{value:"original"}};
    const dims = {nested:["original"]};
    const tracked = client.track("second",payload,dims);
    payload.nested.value = "changed";
    dims.nested[0] = "changed";
    const retry = client.flush();
    release();
    await failed;
    await tracked;
    expect(await retry).toBe(2);
    expect(sent.map(batch=>batch.map(event=>event.event_name))).toEqual([["first"],["first","second"]]);
    expect(sent[1][0]).toEqual(sent[0][0]);
    expect(sent[1][1].payload).toEqual({nested:{value:"original"}});
    expect(sent[1][1].dims).toEqual({nested:["original"]});
    expect((await client.diagnostics()).queuedEvents).toBe(0);
  } finally { release(); await failed; }
});

it.each([false,true])("configures session metadata in receipt mode %s", async receiptAwareFlush => {
  for (const collectDeviceInfo of [undefined,false,true]) {
    const fetch = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      expect(JSON.parse(String(init?.body))).toEqual({tenant_id:"tenant",device:collectDeviceInfo===false?{}:{runtime:"react-native"}});
      return json({ID:"s"});
    });
    const {options} = await setup(fetch);
    const client = new EyeReactNativeClient({...options,receiptAwareFlush,collectDeviceInfo});
    expect(await client.ensureSession()).toBe("s");
    expect(await client.ensureSession()).toBe("s");
    expect(fetch).toHaveBeenCalledTimes(1);
  }
});
