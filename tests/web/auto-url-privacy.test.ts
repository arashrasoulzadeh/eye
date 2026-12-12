import { afterEach, expect, it, vi } from "vitest";
import Eye, { resolveAutoTrack } from "../../web-sdk/src/cdn";
import { automaticURL } from "../../web-sdk/src/auto-url-privacy";

afterEach(() => { Eye.destroy(); vi.unstubAllGlobals(); });

it("strips query, fragment and credentials without disclosing non-HTTP URLs", () => {
  expect(automaticURL("https://user:password@example.test/report?token=secret#private"))
    .toBe("https://example.test/report");
  expect(automaticURL("/asset.pdf?token=secret", "https://example.test/page"))
    .toBe("https://example.test/asset.pdf");
  for (const raw of ["", "mailto:private@example.test", "data:text/plain,secret", "blob:https://example.test/id", "javascript:alert(1)", "https://["]) {
    expect(automaticURL(raw)).toBeUndefined();
  }
});

it("automatically collected page views omit URL query and fragment values", async () => {
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("window",{location:{href:"https://page.test/report?token=secret#private",pathname:"/report"}});
  vi.stubGlobal("document",{referrer:"https://ref.test/landing?email=secret#private",title:"page"});
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"})).mockResolvedValueOnce(Response.json({accepted:1,rejected:0}));
  vi.stubGlobal("fetch",fetch);
  const client = Eye.init({tenant:"t",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,batchSize:0,
    autoTrack:{pageView:true,clicks:false,pageExit:false,formSubmit:false,scrollDepth:false,rageClicks:false,
      outboundLinks:false,jsErrors:false,copyText:false,video:false,fileDownloads:false,fieldChanges:false,
      tabFocus:false,print:false,deadClicks:false,search:false,elementVisibility:false,idle:false,connectivity:false}});
  await client.ensureSession("https://eye.test","k");
  await Promise.resolve();
  await client.flush();
  const body = JSON.parse(String(fetch.mock.calls[1][1].body));
  expect(body.events).toHaveLength(1);
  expect(body.events[0].dims).toMatchObject({url:"https://page.test/report",path:"/report",referrer:"https://ref.test/landing"});
  expect(JSON.stringify(body)).not.toContain("secret");
  expect(JSON.stringify(body)).not.toContain("#private");
});

it("supports origin-only automatic URLs without changing default path behavior", () => {
  const raw = "https://user:password@example.test/private/account?token=secret#fragment";
  expect(automaticURL(raw, undefined, false)).toBe("https://example.test");
  expect(automaticURL("/private/file.pdf", "https://example.test/page", false)).toBe("https://example.test");
  expect(automaticURL(raw)).toBe("https://example.test/private/account");
  expect(automaticURL("mailto:private@example.test", undefined, false)).toBeUndefined();
});

it("omits automatic URL paths while retaining page and link event categories", async () => {
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  const listeners: Record<string, (event: any) => void> = {};
  vi.stubGlobal("window",{location:{href:"https://page.test/private-account?token=secret",pathname:"/private-account",hostname:"page.test"}});
  vi.stubGlobal("document",{referrer:"https://ref.test/private-referrer",title:"page",body:{},
    addEventListener:(name:string,fn:(event:any)=>void)=>{listeners[name]=fn;},removeEventListener:()=>{}});
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"})).mockResolvedValueOnce(Response.json({accepted:4,rejected:0}));
  vi.stubGlobal("fetch",fetch);
  const client = Eye.init({tenant:"t",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,batchSize:0,
    autoTrack:{...resolveAutoTrack(false),pageView:true,clicks:true,outboundLinks:true,fileDownloads:true,urlPath:false}});
  await client.ensureSession("https://eye.test","k");
  await vi.waitFor(()=>expect(listeners.click).toBeTypeOf("function"));
  listeners.click({target:{tagName:"A",href:"https://other.test/private-file.pdf?token=secret",id:"",className:"",getAttribute:()=>null}});
  await client.flush();
  const body = JSON.parse(String(fetch.mock.calls[1][1].body));
  expect(body.events).toHaveLength(4);
  expect(body.events.map((e:any)=>e.event_name)).toEqual(["page_view","click","outbound_click","file_download"]);
  expect(body.events[0].dims).toMatchObject({url:"https://page.test",referrer:"https://ref.test"});
  expect(body.events[0].dims).not.toHaveProperty("path");
  for (const e of body.events.slice(1)) expect(e.dims.href).toBe("https://other.test");
  expect(JSON.stringify(body)).not.toContain("private-");
});
