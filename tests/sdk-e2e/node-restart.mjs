import assert from "node:assert/strict";
import { EyeNodeClient } from "../../sdk-node/dist/index.js";
import { join } from "node:path";
import { readFile, writeFile } from "node:fs/promises";
const [phase,dir] = process.argv.slice(2);
const endpoint=process.env.EYE_SDK_E2E_URL, apiKey=process.env.EYE_SDK_E2E_KEY, tenantId=process.env.EYE_SDK_E2E_TENANT;
assert(endpoint&&apiKey&&tenantId&&dir);
const queueFile=join(dir,"node-queue.json"), fixture=join(dir,"node-original.json");
const actualFetch=globalThis.fetch;
let lookups=0, admissions=0;
const client=new EyeNodeClient({endpoint,apiKey,tenantId,queueFile,receiptAwareFlush:true,fetch:async(input,init)=>{
  const route=new URL(String(input)).pathname;
  if(route==="/ingest/receipts"){lookups++;return actualFetch(input,init);}
  if(route!=="/ingest")return actualFetch(input,init);
  admissions++;
  const body=JSON.parse(String(init.body));
  if(phase==="first"){
    assert.equal(body.events.length,3);
    await writeFile(fixture,JSON.stringify(body.events));
    delete body.events[1].event_name;
    return actualFetch(input,{...init,body:JSON.stringify(body)});
  }
  const original=JSON.parse(await readFile(fixture,"utf8"));
  assert.deepEqual(body.events,[original[1]]);
  const response=await actualFetch(input,init);
  assert.equal(response.status,200);
  await response.arrayBuffer();
  throw new Error("injected post-commit disconnect");
}});
if(phase==="first"){
  await client.ensureSession();
  for(const name of ["node-first","node-rejected","node-third"]) await client.track(name,{marker:name});
  await assert.rejects(client.flush(),/not confirmed/);
  assert.equal((await client.diagnostics()).queuedEvents,1);
}else if(phase==="second"){
  const original=JSON.parse(await readFile(fixture,"utf8"));
  assert.equal(await client.ensureSession(),original[0].session_id);
  assert.equal(await client.flush(),1);
  assert.equal((await client.diagnostics()).queuedEvents,0);
}else throw new Error("invalid phase");
assert.equal(admissions,1);assert.equal(lookups,1);
