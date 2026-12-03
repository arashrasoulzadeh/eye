import { afterEach, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";
afterEach(() => vi.unstubAllGlobals());
it("omits client device metadata when explicitly disabled", async () => {
  vi.stubGlobal("localStorage", {getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("screen", {width:1920,height:1080});
  const send = vi.fn().mockResolvedValue(Response.json({ID:"s"}));
  vi.stubGlobal("fetch",send);
  const c = new EyeClient({tenantId:"t",collectDeviceInfo:false,flushIntervalMs:0});
  await c.ensureSession("https://eye.test","k");
  expect(JSON.parse(send.mock.calls[0][1].body)).toEqual({tenant_id:"t",device:{}});
});
