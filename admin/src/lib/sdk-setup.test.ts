import { describe, expect, it } from "vitest";
import { buildSDKProbe, classifySDKProbe } from "./sdk-setup";

const now = 1760000000000;
const probe = buildSDKProbe("tenant-a", "session-a", "setup_check", now)!;
const row = { EventID:"e1", TenantID:"tenant-a", SessionID:"session-a", EventName:"setup_check", ClientTS:now-100, IsAggregated:false };

describe("SDK setup diagnostic", () => {
  it("uses a bounded fresh read scoped to the exact tenant and session", () => {
    expect(probe).toEqual({tenant_id:"tenant-a",session_id:"session-a",event_name:"setup_check",from_ts:now-3600000,to_ts:now,limit:20,offset:0,sort:"desc",fresh:true});
  });
  it("rejects missing and invalid scope", () => {
    for (const [tenant, session, event] of [["","s","e"],["t"," ","e"],["t","s",""],["t","s","x".repeat(1025)]]) {
      expect(buildSDKProbe(tenant,session,event,now)).toBeNull();
    }
    expect(buildSDKProbe("t","s","e",NaN)).toBeNull();
  });
  it("confirms only an exact raw event within the probe window", () => {
    expect(classifySDKProbe(probe,[row])).toEqual({kind:"observed",eventId:"e1",clientTs:now-100});
    for (const altered of [{TenantID:"other"},{SessionID:"other"},{EventName:"other"},{IsAggregated:true},{ClientTS:now+1},{ClientTS:now-3600001},{EventID:""}]) {
      expect(classifySDKProbe(probe,[{...row,...altered}])).toEqual({kind:"not-observed"});
    }
    expect(classifySDKProbe(probe,[])).toEqual({kind:"not-observed"});
  });
});
