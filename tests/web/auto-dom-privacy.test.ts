import { afterEach, expect, it, vi } from "vitest";
import Eye, { resolveAutoTrack } from "../../web-sdk/src/cdn";
import { fieldChangeMetadata } from "../../web-sdk/src/field-change-privacy";

afterEach(() => {
  Eye.destroy();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("preserves default identifiers but disables them in the all-disabled profile", () => {
  expect(resolveAutoTrack(undefined).domIdentifiers).toBe(true);
  expect(resolveAutoTrack(true).domIdentifiers).toBe(true);
  expect(resolveAutoTrack(false).domIdentifiers).toBe(false);
  expect(resolveAutoTrack({domIdentifiers:false}).domIdentifiers).toBe(false);
});

it("does not read field identifier getters when identifiers are disabled", () => {
  const field = {
    tagName: "INPUT", type: "text", getAttribute: () => null,
    get id(): never { throw new Error("id must not be read"); },
    get name(): never { throw new Error("name must not be read"); },
    get value(): never { throw new Error("value must not be read"); },
  } as unknown as HTMLElement;
  expect(fieldChangeMetadata(field, false)).toEqual({type:"text"});
});

it.each([false,true])("automatic DOM identifiers follow the configured policy (%s)", async include => {
  const handlers = new Map<string,(event:any)=>void>();
  const listeners = {
    addEventListener:(name:string,handler:(event:any)=>void)=>handlers.set(name,handler),
    removeEventListener:(name:string)=>handlers.delete(name),
  };
  const button = {
    tagName:"BUTTON", id:"private-button", className:"private-class",
    getAttribute:(name:string)=>name==="data-eye-event"?"private-event":null,
  };
  const field = {
    tagName:"INPUT", type:"text", id:"private-field", name:"private-name",
    getAttribute:()=>null,
    get value():never { throw new Error("value must not be read"); },
  };
  const viewed = {id:"private-view-id",getAttribute:()=>"private-view"};
  let visibility!: (entries:any[])=>void;
  vi.stubGlobal("IntersectionObserver",class {
    constructor(callback:(entries:any[])=>void) { visibility=callback; }
    observe() {}
    disconnect() {}
  });
  vi.stubGlobal("localStorage",{getItem:()=>null,setItem:()=>{},removeItem:()=>{}});
  vi.stubGlobal("window",{...listeners,location:{href:"https://page.test/",pathname:"/",hostname:"page.test"}});
  vi.stubGlobal("document",{...listeners,body:{innerHTML:""},referrer:"",querySelectorAll:()=>[viewed]});
  const send = vi.fn().mockResolvedValueOnce(Response.json({ID:"s"}))
    .mockResolvedValueOnce(Response.json({accepted:9,rejected:0}));
  vi.stubGlobal("fetch",send);
  const client=Eye.init({tenant:"t",endpoint:"https://eye.test",apiKey:"k",flushIntervalMs:0,batchSize:0,
    autoTrack:{...resolveAutoTrack(false),clicks:true,rageClicks:true,deadClicks:true,formSubmit:true,
      fieldChanges:true,elementVisibility:true,domIdentifiers:include}});
  await client.ensureSession("https://eye.test","k");
  await vi.waitFor(()=>expect(handlers.get("click")).toBeTypeOf("function"));
  vi.useFakeTimers();
  for(let i=0;i<3;i++) handlers.get("click")!({target:button});
  handlers.get("click")!({target:{tagName:"DIV",id:"private-dead",closest:()=>null}});
  await vi.advanceTimersByTimeAsync(500);
  handlers.get("submit")!({target:{id:"private-form",name:"private-form-name"}});
  handlers.get("change")!({target:field});
  visibility([{isIntersecting:true,target:viewed}]);
  Eye.track("manual",{id:"manual-id"});
  vi.useRealTimers();
  await client.flush();
  const body=JSON.parse(String(send.mock.calls[1][1].body));
  const events=body.events;
  expect(events.map((event:any)=>event.event_name)).toEqual([
    "click","click","click","rage_click","dead_click","form_submit","field_change","element_viewed","manual",
  ]);
  const expected=[
    {id:"private-button",class:"private-class",event:"private-event"},
    {id:"private-button",class:"private-class",event:"private-event"},
    {id:"private-button",class:"private-class",event:"private-event"},
    {id:"private-button"}, {id:"private-dead"}, {formId:"private-form",formName:"private-form-name"},
    {id:"private-field",name:"private-name"}, {id:"private-view-id",view:"private-view"},
  ];
  for (let i=0;i<expected.length;i++) {
    const dims=events[i].dims;
    for(const [key,value] of Object.entries(expected[i])) {
      if(include) expect(dims[key]).toBe(value);
      else expect(dims).not.toHaveProperty(key);
    }
  }
  expect(events[0].dims.tag).toBe("button");
  expect(events[4].dims.tag).toBe("div");
  expect(events[6].dims.type).toBe("text");
  expect(events[8].dims.id).toBe("manual-id");
  if(!include) expect(JSON.stringify(body)).not.toContain("private-");
});
