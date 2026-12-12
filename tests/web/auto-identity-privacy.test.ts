import { afterEach, expect, it, vi } from "vitest";
import Eye, { resolveAutoTrack } from "../../web-sdk/src/cdn";

afterEach(() => {
  Eye.destroy();
  vi.unstubAllGlobals();
});

it("retains automatic identity by default and disables it in the all-disabled profile", () => {
  expect(resolveAutoTrack(undefined).identity).toBe(true);
  expect(resolveAutoTrack(true).identity).toBe(true);
  expect(resolveAutoTrack(false).identity).toBe(false);
  expect(resolveAutoTrack({identity:false}).identity).toBe(false);
});

it.each([true,false])("controls automatic identity independently of manual tracking (%s)", async include => {
  const handlers = new Map<string,(event:any)=>void>();
  const listeners = {
    addEventListener:(name:string,handler:(event:any)=>void)=>handlers.set(name,handler),
    removeEventListener:(name:string)=>handlers.delete(name),
  };
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("window",{...listeners,location:{href:"https://page.test/",pathname:"/",hostname:"page.test"}});
  vi.stubGlobal("document",{...listeners,body:{},referrer:""});
  const send = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"}))
    .mockResolvedValueOnce(Response.json({accepted:3,rejected:0}));
  vi.stubGlobal("fetch",send);
  const client=Eye.init({tenant:"t",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,batchSize:0,
    autoTrack:{...resolveAutoTrack(false),pageView:true,clicks:true,identity:include}});
  Eye.identify("private-user-fixture",{plan:"private-trait-fixture"});
  await client.ensureSession("https://eye.test","k");
  await vi.waitFor(()=>expect(handlers.get("click")).toBeTypeOf("function"));
  handlers.get("click")!({target:{tagName:"BUTTON",id:"button",className:"btn",getAttribute:()=>null}});
  Eye.track("manual",{action:"manual-action"});
  await client.flush();
  const body=JSON.parse(String(send.mock.calls[1][1].body));
  expect(body.events.map((event:any)=>event.event_name)).toEqual(["page_view","click","manual"]);
  for(const event of body.events.slice(0,2)) {
    if(include) expect(event.dims).toMatchObject({userId:"private-user-fixture",plan:"private-trait-fixture"});
    else {
      expect(event.dims).not.toHaveProperty("userId");
      expect(event.dims).not.toHaveProperty("plan");
    }
  }
  expect(body.events[2].dims).toMatchObject({userId:"private-user-fixture",plan:"private-trait-fixture",action:"manual-action"});
});
