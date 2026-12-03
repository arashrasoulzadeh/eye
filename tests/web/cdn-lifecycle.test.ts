import { afterEach, expect, it, vi } from "vitest";
import Eye from "../../web-sdk/src/cdn";
afterEach(() => { Eye.destroy(); vi.unstubAllGlobals(); });
it("does not install stale automatic tracking after reinitialization", async () => {
  let finish!: (response: Response) => void;
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("window",{location:{href:"https://page.test/",pathname:"/"}});
  vi.stubGlobal("document",{referrer:"",title:"page"});
  vi.stubGlobal("fetch",vi.fn().mockImplementationOnce(()=>new Promise<Response>(resolve=>{finish=resolve;})).mockResolvedValueOnce(Response.json({ID:"new"})));
  const old=Eye.init({tenant:"old",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,autoTrack:{pageView:true}});
  const current=Eye.init({tenant:"new",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,autoTrack:false});
  await current.ensureSession("https://eye.test","k");
  finish(Response.json({ID:"old"}));
  await old.ensureSession("https://eye.test","k");
  await Promise.resolve();
  expect((current as any).buffer).toHaveLength(0);
});
