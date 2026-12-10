import { afterEach, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";
afterEach(() => vi.unstubAllGlobals());
it("isolates default cached sessions by tenant and collector", async () => {
  const store = new Map<string,string>([["eye_session_id","unscoped"]]);
  vi.stubGlobal("localStorage", {getItem:(k:string)=>store.get(k)??null,setItem:(k:string,v:string)=>store.set(k,v),removeItem:(k:string)=>store.delete(k)});
  const send = vi.fn().mockResolvedValueOnce(Response.json({ID:"a"})).mockResolvedValueOnce(Response.json({ID:"b"})).mockResolvedValueOnce(Response.json({ID:"c"}));
  vi.stubGlobal("fetch",send);
  const client=(tenantId:string,endpoint:string)=>new EyeClient({tenantId,endpoint,flushIntervalMs:0});
  expect(await client("one","https://a.test").ensureSession("https://a.test","k")).toBe("a");
  expect(await client("two","https://a.test").ensureSession("https://a.test","k")).toBe("b");
  expect(await client("one","https://b.test").ensureSession("https://b.test","k")).toBe("c");
  expect(await client("one","https://a.test").ensureSession("https://a.test","rotated")).toBe("a");
  expect(send).toHaveBeenCalledTimes(3);
});

it("binds late-configured collectors before cache reuse or admission", async () => {
  const store = new Map<string,string>([["eye_session_id","unverified"],["custom","unverified-custom"]]);
  vi.stubGlobal("localStorage",{getItem:(k:string)=>store.get(k)??null,setItem:(k:string,v:string)=>store.set(k,v),removeItem:(k:string)=>store.delete(k)});
  const send=vi.fn().mockResolvedValueOnce(Response.json({ID:"one"}))
    .mockResolvedValueOnce(Response.json({accepted:1,rejected:0}))
    .mockResolvedValueOnce(Response.json({ID:"two"}))
    .mockResolvedValueOnce(Response.json({ID:"three"}));
  vi.stubGlobal("fetch",send);
  const client=(tenantId:string,storageKey?:string)=>new EyeClient({tenantId,storageKey,batchSize:0,flushIntervalMs:0});
  const c=client("t","custom");
  expect(c.getSessionId()).toBeNull();
  expect(await c.ensureSession("https://a.test","k")).toBe("one");
  c.track("first");
  await expect(c.ensureSession("https://b.test","k")).rejects.toThrow(/different collector/);
  await expect(c.flush("https://b.test","k")).rejects.toThrow(/different collector/);
  expect(send).toHaveBeenCalledTimes(1);
  await c.flush();
  expect(send.mock.calls[1][0]).toBe("https://a.test/ingest");
  expect(send.mock.calls[1][1].headers["x-api-key"]).toBe("k");
  expect(await client("t","custom").ensureSession("https://a.test","rotated")).toBe("one");
  expect(await client("t","custom").ensureSession("https://b.test","k")).toBe("two");
  expect(await client("other","custom").ensureSession("https://a.test","k")).toBe("three");
  expect(store.get("custom")).toBe("unverified-custom");
  expect(send).toHaveBeenCalledTimes(4);
});

it.each([true, false])("keeps opted-out sessions in memory with configured endpoint=%s", async (configured) => {
  const endpoint = "https://eye.test";
  const getItem = vi.fn(() => "previous-persistent-session");
  const setItem = vi.fn();
  const removeItem = vi.fn();
  vi.stubGlobal("localStorage", { getItem, setItem, removeItem });
  const send = vi.fn()
    .mockResolvedValueOnce(Response.json({ ID: "first" }))
    .mockResolvedValueOnce(Response.json({ ID: "second" }))
    .mockResolvedValueOnce(Response.json({ ID: "third" }))
    .mockResolvedValueOnce(Response.json({ accepted: 1 }));
  vi.stubGlobal("fetch", send);
  const makeClient = () => new EyeClient({
    tenantId: "t", endpoint: configured ? endpoint : undefined, apiKey: "k",
    persistSession: false, batchSize: 0, flushIntervalMs: 0,
  });
  const first = makeClient();
  expect(first.getSessionId()).toBeNull();
  expect(await first.ensureSession(endpoint, "k")).toBe("first");
  expect(await first.ensureSession(endpoint, "k")).toBe("first");
  expect(await first.ensureSession(endpoint, "k", { forceNew: true })).toBe("second");
  const next = makeClient();
  expect(next.getSessionId()).toBeNull();
  expect(await next.ensureSession(endpoint, "k")).toBe("third");
  next.track("event");
  await next.flush();
  expect(JSON.parse(send.mock.calls[3][1].body).events[0].session_id).toBe("third");
  expect(send).toHaveBeenCalledTimes(4);
  expect(getItem).not.toHaveBeenCalled();
  expect(setItem).not.toHaveBeenCalled();
  expect(removeItem).not.toHaveBeenCalled();
});
