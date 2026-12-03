import { afterEach, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";
afterEach(() => vi.unstubAllGlobals());
it("rejects a different collector before session reuse or event transmission", async () => {
  vi.stubGlobal("localStorage", {getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  const send = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"})).mockResolvedValueOnce(Response.json({accepted:1}));
  vi.stubGlobal("fetch",send);
  const c = new EyeClient({tenantId:"t",endpoint:"https://a.test",apiKey:"k",batchSize:0,flushIntervalMs:0});
  await expect(c.ensureSession("https://b.test","k")).rejects.toThrow(/different collector/);
  expect(send).not.toHaveBeenCalled();
  await c.ensureSession("https://a.test","k");
  c.track("event");
  await expect(c.flush("https://b.test","k")).rejects.toThrow(/different collector/);
  expect(send).toHaveBeenCalledTimes(1);
  await c.flush();
  expect(send.mock.calls[1][0]).toBe("https://a.test/ingest");
  expect(JSON.parse(send.mock.calls[1][1].body).events[0].session_id).toBe("s");
});
