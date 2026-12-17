import { expect, test, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

test("player resolution is shared and the key travels only in the authorization header",async()=>{
 const fetcher=vi.fn().mockResolvedValueOnce(Response.json({ID:"s"})).mockResolvedValueOnce(Response.json({player_key:"secret",player_id:"p"}))
  .mockResolvedValueOnce(Response.json({top:[],me:{rank:24,score:75}}));
 vi.stubGlobal("fetch",fetcher);
 const eye=new EyeClient({tenantId:"t",apiKey:"tenant",endpoint:"https://eye.test",persistSession:false});
 try {
  await Promise.all([eye.ensurePlayer(),eye.ensurePlayer()]);
  const view=await eye.leaderboard("weekly");
  expect(view.me?.rank).toBe(24);
  expect(fetcher).toHaveBeenCalledTimes(3);
  const [url,options]=fetcher.mock.calls[2];
  expect(url).toBe("https://eye.test/leaderboards/weekly/standings?limit=10&tenant_id=t");
  expect(options.headers.Authorization).toBe("Bearer secret");
  expect(options.redirect).toBe("error");
 } finally {eye.destroy();vi.unstubAllGlobals()}
});
