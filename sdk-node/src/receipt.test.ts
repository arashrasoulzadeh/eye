import { mkdtemp, rm, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { EyeNodeClient, type Event } from "./index.js";

const directories: string[] = [];
afterEach(async () => { await Promise.all(directories.splice(0).map(path => rm(path, { recursive: true, force: true }))); });
async function setup(fetch: typeof globalThis.fetch) {
  const directory = await mkdtemp(join(tmpdir(), "eye-receipt-"));
  directories.push(directory);
  const options = { endpoint: "https://eye.test", apiKey: "key", tenantId: "tenant", queueFile: join(directory, "queue.json"), receiptAwareFlush: true, fetch };
  return { client: new EyeNodeClient(options), options };
}
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const events = (init?: RequestInit): Event[] => JSON.parse(String(init?.body)).events;

describe("Node receipt-aware durable replay", () => {
  it("deletes only confirmed IDs and preserves original wire content on restart", async () => {
    const sent: Event[][] = [];
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ ID: "s" });
      if (url.endsWith("/ingest/receipts")) {
        expect(events(init)).toEqual(sent[0].map(e => ({ session_id: e.session_id, event_id: e.event_id })));
        return json({ admitted_event_ids: [sent[0][1].event_id] });
      }
      sent.push(events(init));
      return sent.length === 1 ? json({ accepted: 1, rejected: 2 }) : json({ accepted: sent.at(-1)!.length, rejected: 0 });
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
    const reopened = new EyeNodeClient(options);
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
    const sent: Event[][] = [];
    const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/sessions")) return json({ID:"s"});
      if (url.endsWith("/ingest/receipts")) return json({admitted_event_ids:sent[0].map(e=>e.event_id)});
      sent.push(events(init));
      if (sent.length === 1) throw new Error("disconnect");
      return json({accepted:sent.at(-1)!.length,rejected:0});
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
    await expect(new EyeNodeClient({...options,tenantId:"other"}).diagnostics()).rejects.toThrow("another endpoint or tenant");
    await client.clearQueue();
    expect(await client.diagnostics()).toMatchObject({sessionId:null,queuedEvents:0});
    await expect(new EyeNodeClient({...options,tenantId:"other"}).diagnostics()).rejects.toThrow("another endpoint or tenant");
  });

  it("requires explicit handling of unbound legacy queues before receipt opt-in", async () => {
    const { options } = await setup(vi.fn(async()=>json({ID:"s"})));
    const legacy = new EyeNodeClient({...options,receiptAwareFlush:false});
    await legacy.ensureSession();
    await legacy.track("a");
    const state = JSON.parse(await readFile(options.queueFile,"utf8"));
    delete state.owner;
    await writeFile(options.queueFile,JSON.stringify(state));
    await expect(new EyeNodeClient(options).diagnostics()).rejects.toThrow("no verified owner");
    const original = new EyeNodeClient({...options,receiptAwareFlush:false});
    await original.clearQueue();
    expect((await new EyeNodeClient(options).diagnostics()).queuedEvents).toBe(0);
  });
});

describe("optional durable queue bounds", () => {
  it("counts UTF-8 bytes and drops an oversized new event without evicting others", async () => {
    const {options} = await setup(async()=>json({ID:"s"}));
    const c = new EyeNodeClient({...options,maxQueueBytes:600});
    await c.ensureSession(); await c.track("small");
    await c.track("oversized",{text:"界".repeat(1000)});
    expect(await c.diagnostics()).toMatchObject({queuedEvents:1,droppedEvents:1});
    const persisted = JSON.parse(await readFile(options.queueFile,"utf8"));
    expect(persisted.events.map((e:Event)=>e.event_name)).toEqual(["small"]);
    expect(await new EyeNodeClient({...options,maxQueueBytes:600}).diagnostics()).toMatchObject({queuedEvents:1,droppedEvents:1});
  });
  it("evicts expired persisted events without admission", async () => {
    const fetch = vi.fn(async()=>json({ID:"s"}));
    const {options} = await setup(fetch);
    const clock = vi.spyOn(Date,"now").mockReturnValue(1000);
    try {
      const c = new EyeNodeClient({...options,maxEventAgeMs:100});
      await c.ensureSession(); await c.track("old");
      clock.mockReturnValue(1100);
      const reopened = new EyeNodeClient({...options,maxEventAgeMs:100});
      expect(await reopened.flush()).toBe(0);
      expect(await reopened.diagnostics()).toMatchObject({queuedEvents:0,droppedEvents:1});
      expect(fetch).toHaveBeenCalledTimes(1);
    } finally {clock.mockRestore();}
  });
  it("persists admission Retry-After even when receipt lookup is malformed", async () => {
    let admissions = 0;
    const fetch = vi.fn(async(input:RequestInfo|URL)=>{
      const url = String(input);
      if(url.endsWith("/sessions"))return json({ID:"s"});
      if(url.endsWith("/ingest/receipts"))return json({});
      admissions++;
      return new Response("busy",{status:429,headers:{"Retry-After":"60"}});
    });
    const {client,options} = await setup(fetch);
    const clock = vi.spyOn(Date,"now").mockReturnValue(1000);
    try {
      await client.ensureSession(); await client.track("a");
      await expect(client.flush()).rejects.toThrow("invalid receipt");
      clock.mockReturnValue(2000);
      await expect(new EyeNodeClient(options).flush()).rejects.toMatchObject({name:"ReceiptRetryDeferredError",notBefore:61000});
      expect(admissions).toBe(1);
    } finally {clock.mockRestore();}
  });
  it("rejects invalid limits", async () => {
    const {options}=await setup(async()=>json({ID:"s"}));
    for(const maxQueueBytes of [1,NaN,1.5])expect(()=>new EyeNodeClient({...options,maxQueueBytes})).toThrow();
    for(const maxEventAgeMs of [0,Infinity,1.5])expect(()=>new EyeNodeClient({...options,maxEventAgeMs})).toThrow();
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
      const client=new EyeNodeClient({...options,receiptAwareFlush});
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


describe("scheduled and manual replay coordination", () => {
  it("allows only one scheduler and serializes new arrivals with manual flush", async () => {
    let entered!: () => void, release!: () => void;
    const started = new Promise<void>(resolve => { entered=resolve; });
    const blocked = new Promise<void>(resolve => { release=resolve; });
    const sent: Event[][] = [];
    const {client} = await setup(async (input, init) => {
      if (String(input).endsWith("/sessions")) return json({ID:"s"});
      sent.push(events(init));
      if(sent.length===1){entered();await blocked;}
      return json({accepted:sent.at(-1)!.length,rejected:0});
    });
    await client.ensureSession();
    await client.track("first");
    const stop=client.startAutoReplay(1000);
    try {
      await started;
      expect(()=>client.startAutoReplay(1000)).toThrow("already running");
      const payload={nested:{value:"original"}};
      const next=client.track("second",payload);
      payload.nested.value="mutated";
      const manual=client.flush();
      release();
      await next;
      expect(await manual).toBe(1);
      expect(sent.map(batch=>batch.map(event=>event.event_name))).toEqual([["first"],["second"]]);
      expect(sent[1][0].payload).toEqual({nested:{value:"original"}});
      expect((await client.diagnostics()).queuedEvents).toBe(0);
    } finally {release();stop();}
    const restart=client.startAutoReplay(1000);
    stop(); // stale teardown must not clear a newer loop
    expect(()=>client.startAutoReplay(1000)).toThrow("already running");
    restart();
    await client.diagnostics(); // wait for any active replay before fixture removal
  });
});

it("snapshots legacy payloads before waiting for failed admission", async () => {
  let entered!: () => void, release!: () => void;
  const started = new Promise<void>(resolve => { entered = resolve; });
  const blocked = new Promise<void>(resolve => { release = resolve; });
  const sent: Event[][] = [];
  const {options} = await setup(async (input, init) => {
    if (String(input).endsWith("/sessions")) return json({ID:"s"});
    sent.push(events(init));
    if (sent.length === 1) { entered(); await blocked; return json({},503); }
    return json({});
  });
  const client = new EyeNodeClient({...options, receiptAwareFlush:false});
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
      expect(JSON.parse(String(init?.body))).toEqual({tenant_id:"tenant",device:collectDeviceInfo===false?{}:{runtime:"node"}});
      return json({ID:"s"});
    });
    const {options} = await setup(fetch);
    const client = new EyeNodeClient({...options,receiptAwareFlush,collectDeviceInfo});
    expect(await client.ensureSession()).toBe("s");
    expect(await client.ensureSession()).toBe("s");
    expect(fetch).toHaveBeenCalledTimes(1);
  }
});

it.each(["/ingest","/ingest/receipts"])("retains events when a transport returns after the chunk deadline at %s", async lateRoute => {
  let enter!: () => void, release!: (response:Response) => void;
  const entered = new Promise<void>(resolve => {enter=resolve;});
  const blocked = new Promise<Response>(resolve => {release=resolve;});
  let identity = "";
  const fetch = vi.fn(async (input:RequestInfo|URL,init?:RequestInit) => {
    const url = String(input);
    if (url.endsWith("/sessions")) return json({ID:"s"});
    const route = url.endsWith("/ingest/receipts") ? "/ingest/receipts" : "/ingest";
    if (route === "/ingest") identity = events(init)[0].event_id;
    if (route === lateRoute) {enter(); return blocked;}
    return json({accepted:0,rejected:1});
  });
  const {client} = await setup(fetch);
  await client.ensureSession();
  await client.track("a");
  vi.useFakeTimers();
  try {
    const failed = expect(client.flush()).rejects.toThrow("receipt chunk deadline exceeded");
    await entered;
    await vi.advanceTimersByTimeAsync(10001);
    release(lateRoute === "/ingest" ? json({accepted:1,rejected:0}) : json({admitted_event_ids:[identity]}));
    await failed;
    expect((await client.diagnostics()).queuedEvents).toBe(1);
  } finally {
    release(json({}));
    vi.useRealTimers();
  }
});
