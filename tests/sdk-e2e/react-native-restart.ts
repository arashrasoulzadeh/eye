import assert from "node:assert/strict";
import { readFile,writeFile,rename,unlink } from "node:fs/promises";
import { randomUUID } from "node:crypto";
import { join } from "node:path";
import { EyeReactNativeClient } from "../../sdk-react-native/src/index";

async function run(){
  const [phase,dir]=process.argv.slice(2);
  const endpoint=process.env.EYE_SDK_E2E_URL,apiKey=process.env.EYE_SDK_E2E_KEY,tenantId=process.env.EYE_SDK_E2E_TENANT;
  assert(endpoint&&apiKey&&tenantId&&dir);
  const path=join(dir,"react-native-queue.json"),fixture=join(dir,"react-native-original.json");
  const storage={
    async getItem(_key:string){
      try{return await readFile(path,"utf8");}
      catch(error){if((error as NodeJS.ErrnoException).code==="ENOENT")return null;throw error;}
    },
    async setItem(_key:string,value:string){
      const temp=path+"."+randomUUID()+".tmp";
      try{await writeFile(temp,value,{mode:0o600,flag:"wx"});await rename(temp,path);}
      finally{await unlink(temp).catch(()=>{});}
    },
  };
  let admissions=0,lookups=0;
  const actual=globalThis.fetch;
  const client=new EyeReactNativeClient({endpoint,apiKey,tenantId,storage,receiptAwareFlush:true,
    maxQueueBytes:1024*1024,maxEventAgeMs:7*86400000,
    fetch:async(input,init)=>{
      const route=new URL(String(input)).pathname;
      if(route==="/ingest/receipts"){lookups++;return actual(input,init);}
      if(route!=="/ingest")return actual(input,init);
      admissions++;
      const body=JSON.parse(String(init?.body));
      if(phase==="first"){
        assert.equal(body.events.length,3);
        await writeFile(fixture,JSON.stringify(body.events),{mode:0o600});
        delete body.events[1].event_name;
        return actual(input,{...init,body:JSON.stringify(body)});
      }
      const original=JSON.parse(await readFile(fixture,"utf8"));
      assert.deepEqual(body.events,[original[1]]);
      const response=await actual(input,init);
      assert.equal(response.status,200);
      assert.deepEqual(await response.json(),{accepted:1,rejected:0});
      throw Error("injected post-commit disconnect");
    },
  });
  if(phase==="first"){
    await client.ensureSession();
    for(const name of ["rn-first","rn-rejected","rn-third"])await client.track(name,{marker:name});
    await assert.rejects(client.flush(),/not confirmed/);
    assert.equal((await client.diagnostics()).queuedEvents,1);
  }else if(phase==="second"){
    const original=JSON.parse(await readFile(fixture,"utf8"));
    assert.equal(await client.ensureSession(),original[0].session_id);
    assert.equal(await client.flush(),1);
    assert.equal((await client.diagnostics()).queuedEvents,0);
  }else throw Error("invalid phase");
  assert.equal(admissions,1);assert.equal(lookups,1);
}
run().catch(error=>{console.error(error);process.exitCode=1;});
