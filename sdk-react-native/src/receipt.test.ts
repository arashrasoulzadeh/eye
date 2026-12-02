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
    const first = client.flush();
    await admission;
    const track = client.track("b");
    const second = client.flush();
    release();
    expect(await first).toBe(1);
    await track;
    expect(await second).toBe(1);
    expect((await client.diagnostics()).queuedEvents).toBe(0);
  });
});
