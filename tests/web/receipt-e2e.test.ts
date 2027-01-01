import { createHash } from "node:crypto";
import { afterEach, expect, it, vi } from "vitest";
import { EyeClient } from "../../web-sdk/src/index";

const endpoint = process.env.EYE_SDK_E2E_URL;
afterEach(() => vi.unstubAllGlobals());

it.skipIf(!endpoint)("reconciles real partial admission and post-commit disconnect", async () => {
  const base = endpoint!;
  const key = process.env.EYE_SDK_E2E_KEY!;
  const tenant = process.env.EYE_SDK_E2E_TENANT!;
  const foreignKey = process.env.EYE_SDK_E2E_FOREIGN_KEY!;
  const foreignTenant = process.env.EYE_SDK_E2E_FOREIGN_TENANT!;
  const admin = process.env.EYE_SDK_E2E_ADMIN!;
  for (const setting of [key, tenant, foreignKey, foreignTenant, admin]) expect(setting).toBeTruthy();
  const actualFetch = globalThis.fetch.bind(globalThis);
  const sent: any[][] = [];
  let lookups = 0;
  vi.stubGlobal("fetch", async (input: RequestInfo | URL, init?: RequestInit) => {
    const route = new URL(String(input)).pathname;
    if (route === "/ingest/receipts") { lookups++; return actualFetch(input, init); }
    if (route !== "/ingest") return actualFetch(input, init);
    const body = JSON.parse(String(init?.body));
    sent.push(JSON.parse(JSON.stringify(body.events)));
    if (sent.length === 1) delete body.events[1].event_name;
    const response = await actualFetch(input, {...init, body: JSON.stringify(body)});
    if (sent.length === 2 && response.status === 200) {
      await response.arrayBuffer();
      throw new Error("injected post-commit disconnect");
    }
    return response;
  });

  const client = new EyeClient({tenantId:tenant,endpoint:base,apiKey:key,storageKey:"sdk-e2e-web",receiptAwareFlush:true,receiptMaxAttempts:1,batchSize:0,flushIntervalMs:0});
  try {
    const session = await client.ensureSession(base,key,{forceNew:true});
    expect(session).toBeTruthy();
    for (const name of ["web-first","web-rejected","web-third"]) client.track(name,{}, {marker:name});
    await expect(client.flush()).rejects.toThrow("not confirmed");
    await client.flush();
    expect(sent).toHaveLength(2);
    expect(sent[1]).toEqual([sent[0][1]]);
    expect(lookups).toBe(2);

    const post = (route:string,token:string,body:unknown) => actualFetch(base+route,{
      method:"POST",headers:{"content-type":"application/json","x-api-key":token},body:JSON.stringify(body),
    });
    const ids = sent[0].map(e=>({session_id:session,event_id:e.event_id}));
    const receipt = await post("/ingest/receipts",key,{events:ids});
    expect(receipt.status).toBe(200);
    expect(await receipt.json()).toEqual({admitted_event_ids:ids.map(e=>e.event_id)});
    expect((await post("/ingest/receipts",foreignKey,{events:ids})).status).toBe(401);
    for (const fixture of [{tenant,key},{tenant:foreignTenant,key:foreignKey}]) {
      const sessionResponse = await post("/sessions",fixture.key,{tenant_id:fixture.tenant});
      expect(sessionResponse.ok).toBe(true);
      const other = (await sessionResponse.json()).ID;
      expect(other).toBeTruthy();
      const isolation = await post("/ingest/receipts",fixture.key,{events:[{session_id:other,event_id:ids[0].event_id}]});
      expect(isolation.status).toBe(200);
      expect(await isolation.json()).toEqual({admitted_event_ids:[]});
    }

    const query = base+"/query?"+new URLSearchParams({tenant_id:tenant,session_id:session.startsWith("es1_")?createHash("sha256").update(session).digest("hex"):session,limit:"100"});
    const expected = new Set(ids.map(e=>e.event_id));
    let materialized = false;
    const deadline = Date.now()+30000;
    while (Date.now()<deadline) {
      const response = await actualFetch(query,{headers:{"x-admin-key":admin}});
      expect(response.status).toBe(200);
      const rows = await response.json() as {EventID:string}[] | null;
      const seen = (rows ?? []).map(row=>row.EventID).filter(id=>expected.has(id));
      expect(new Set(seen).size).toBe(seen.length);
      if (seen.length===expected.size) { materialized=true; break; }
      await new Promise(resolve=>setTimeout(resolve,100));
    }
    expect(materialized).toBe(true);
  } finally { client.destroy(); }
},60000);
