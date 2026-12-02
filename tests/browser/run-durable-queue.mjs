import { createServer } from "node:http";
import { spawn } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";

const bundle = await readFile(process.argv[2]);
const profile = await mkdtemp(join(tmpdir(),"eye-chrome-"));
let finish, fail;
const result = new Promise((resolve,reject)=>{finish=resolve;fail=reject;});
const server = createServer((req,res)=>{
  if (req.url === "/") {
    res.writeHead(200,{"content-type":"text/html"});
    res.end('<!doctype html><meta charset="utf-8"><title>Eye IndexedDB test</title><body><script src="/test.js"></script>');
  } else if (req.url === "/test.js") {
    res.writeHead(200,{"content-type":"application/javascript"}); res.end(bundle);
  } else if (req.url === "/result" && req.method === "POST") {
    let body="";
    req.on("data",chunk=>{body+=chunk;if(body.length>65536)req.destroy();});
    req.on("end",()=>{
      res.writeHead(204);res.end();
      try { const report=JSON.parse(body); if(report.ok===true)finish(); else fail(new Error(report.error||"browser test failed")); }
      catch(error){fail(error);}
    });
  } else {res.writeHead(404);res.end();}
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
const url="http://127.0.0.1:"+server.address().port+"/";
const chrome=spawn(process.env.CHROME_BIN || "google-chrome",["--headless","--no-sandbox","--disable-dev-shm-usage","--no-first-run","--user-data-dir="+profile,url],{stdio:["ignore","ignore","inherit"]});
chrome.on("error",fail);
chrome.on("exit",code=>fail(new Error("Chrome exited before test completion: "+code)));
const timer=setTimeout(()=>fail(new Error("browser test timed out")),60000);
try { await result; console.log("IndexedDB browser assertions passed"); }
finally {
  clearTimeout(timer);
  chrome.kill("SIGKILL");
  server.closeAllConnections();
  await new Promise(resolve=>server.close(resolve));
  await rm(profile,{recursive:true,force:true,maxRetries:5,retryDelay:100});
}
