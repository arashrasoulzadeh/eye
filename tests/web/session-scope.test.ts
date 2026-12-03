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
