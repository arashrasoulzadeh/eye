import { afterEach, expect, it, vi } from "vitest";
import Eye, { resolveAutoTrack } from "../../web-sdk/src/cdn";

it("requires explicit opt-in for clipboard and search text", () => {
  for (const options of [undefined, true, {pageView:true}]) {
    const resolved = resolveAutoTrack(options);
    expect(resolved.copyText).toBe(false);
    expect(resolved.search).toBe(false);
    expect(resolved.pageView).toBe(true);
    expect(resolved.urlPath).toBe(true);
  }
  expect(resolveAutoTrack({copyText:true,search:true}).copyText).toBe(true);
  expect(resolveAutoTrack({copyText:true,search:true}).search).toBe(true);
  expect(Object.values(resolveAutoTrack(false)).every(value => !value)).toBe(true);
});

afterEach(() => { Eye.destroy(); vi.unstubAllGlobals(); });

it.each([false,true])("automatic text collection is explicit opt-in (%s)", async enabled => {
  const handlers = new Map<string,(event:any)=>void>();
  const listeners = {
    addEventListener:(name:string,handler:(event:any)=>void)=>handlers.set(name,handler),
    removeEventListener:(name:string)=>handlers.delete(name),
  };
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("window",{...listeners,location:{href:"https://page.test/report",pathname:"/report",hostname:"page.test"}});
  vi.stubGlobal("document",{...listeners,body:{},referrer:"",title:"private-title"});
  const send = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"})).mockResolvedValueOnce(Response.json({accepted:4,rejected:0}));
  vi.stubGlobal("fetch",send);
  // Starting from all-disabled options also disables URL paths. Explicitly
  // restore paths here: these cases exercise text privacy independently.
  const autoTrack = {...resolveAutoTrack(false),pageView:true,clicks:true,jsErrors:true,urlPath:true,
    ...(enabled?{pageTitle:true,clickText:true,errorMessage:true}:{})};
  const client = Eye.init({tenant:"t",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,batchSize:0,autoTrack});
  await client.ensureSession("https://eye.test","k");
  await Promise.resolve();
  handlers.get("click")!({target:{tagName:"BUTTON",id:"button",className:"btn",textContent:"private-click",getAttribute:()=>null}});
  handlers.get("error")!({message:"private-error",filename:"https://page.test/script.js?secret=x",lineno:2,colno:3});
  handlers.get("unhandledrejection")!({reason:"private-rejection"});
  await client.flush();
  const body=JSON.parse(String(send.mock.calls[1][1].body));
  expect(body.events.map((event:any)=>event.event_name)).toEqual(["page_view","click","js_error","js_error"]);
  const dims=body.events.map((event:any)=>event.dims);
  expect(dims[0].path).toBe("/report");
  expect(dims[1].tag).toBe("button");
  expect(dims[2].source).toBe("https://page.test/script.js");
  expect(dims[3].kind).toBe("unhandled_rejection");
  for (const [index,key,value] of [[0,"title","private-title"],[1,"text","private-click"],[2,"message","private-error"],[3,"message","private-rejection"]] as const) {
    if(enabled) expect(dims[index][key]).toBe(value);
    else expect(dims[index]).not.toHaveProperty(key);
  }
  if(!enabled) expect(JSON.stringify(body)).not.toContain("private-");
});
