import { createServer } from "node:http";
import { spawn } from "node:child_process";
import { mkdtemp, readFile, writeFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import assert from "node:assert/strict";

const bundle=await readFile(process.argv[2]);
const fixture=process.argv[3];
const endpoint=new URL(process.env.EYE_SDK_E2E_URL);
const config={tenantId:process.env.EYE_SDK_E2E_TENANT,apiKey:process.env.EYE_SDK_E2E_KEY};
assert(endpoint.protocol==="http:"&&endpoint.hostname==="127.0.0.1"&&config.tenantId&&config.apiKey&&fixture);
const profile=await mkdtemp(join(tmpdir(),"eye-real-chrome-"));
let finish,fail;
const result=new Promise((resolve,reject)=>{finish=resolve;fail=reject;});
async function readBody(req) {
  const chunks=[];let total=0;
  for await (const chunk of req) {
    total+=chunk.length;
    if(total>1024*1024)throw Error("fixture request too large");
    chunks.push(chunk);
  }
  return Buffer.concat(chunks);
}
const server=createServer(async(req,res)=>{
  try {
    const route=new URL(req.url,"http://127.0.0.1").pathname;
    res.setHeader("cache-control","no-store");
    if(route==="/"){
      res.writeHead(200,{"content-type":"text/html"});
      res.end('<!doctype html><meta charset="utf-8"><title>Eye real API reload</title><body><script src="/test.js"></script>');
    }else if(route==="/test.js"){
      res.writeHead(200,{"content-type":"application/javascript"});res.end(bundle);
    }else if(route==="/config"){
      res.writeHead(200,{"content-type":"application/json"});res.end(JSON.stringify(config));
    }else if(req.method==="POST"&&["/api/sessions","/api/ingest","/api/ingest/receipts"].includes(route)){
      // Only disposable tenant traffic; no admin credentials or arbitrary proxy routes.
      assert.equal(req.headers["x-api-key"],config.apiKey);
      const response=await fetch(endpoint.origin+route.slice(4),{method:"POST",
        headers:{"content-type":"application/json","x-api-key":config.apiKey},
        body:await readBody(req),signal:AbortSignal.timeout(10000),redirect:"error"});
      const headers={"content-type":"application/json"};
      const hint=response.headers.get("retry-after");if(hint)headers["retry-after"]=hint;
      res.writeHead(response.status,headers);res.end(Buffer.from(await response.arrayBuffer()));
    }else if(route==="/result"&&req.method==="POST"){
      const report=JSON.parse((await readBody(req)).toString());
      if(report.ok!==true)throw Error(report.error||"browser assertion failed");
      assert.equal(report.original.length,3);
      await writeFile(fixture,JSON.stringify(report.original));
      res.writeHead(204);res.end();finish();
    }else{res.writeHead(404);res.end();}
  }catch(error){res.writeHead(500);res.end("fixture failure");fail(error);}
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
const chrome=spawn(process.env.CHROME_BIN||"google-chrome",["--headless","--no-sandbox","--disable-dev-shm-usage","--no-first-run","--user-data-dir="+profile,"http://127.0.0.1:"+server.address().port+"/"],{stdio:["ignore","ignore","inherit"]});
chrome.on("error",fail);
chrome.on("exit",code=>fail(Error("Chrome exited before completion: "+code)));
const timer=setTimeout(()=>fail(Error("browser reload timeout")),60000);
try{await result;console.log("real API document reload and reconnect passed");}
finally{
  clearTimeout(timer);
  chrome.kill("SIGKILL");
  server.closeAllConnections();
  await new Promise(resolve=>server.close(resolve));
  await rm(profile,{recursive:true,force:true,maxRetries:5,retryDelay:100});
}
