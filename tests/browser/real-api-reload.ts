import { DurableEyeClient } from "../../web-sdk/src/index";

type WireEvent = {event_id:string;session_id:string;event_name:string;[key:string]:unknown};
function check(value: unknown, message: string): asserts value {
  if (!value) throw new Error(message);
}
async function run(): Promise<WireEvent[] | undefined> {
  const phase = new URL(location.href).searchParams.get("phase") ?? "first";
  const config = await (await fetch("/config")).json() as {tenantId:string;apiKey:string};
  const options = { ...config, endpoint: location.origin + "/api", queueKey:"reload-contract" };
  const actual = window.fetch.bind(window);
  let admissions = 0, lookups = 0, offline = phase === "second", offlineAttempts = 0;
  let original: WireEvent[] = phase === "second" ? JSON.parse(sessionStorage.getItem("original")!) : [];
  window.fetch = async (input, init) => {
    const route = new URL(String(input),location.origin).pathname;
    if (offline && (route === "/api/ingest" || route === "/api/ingest/receipts")) {
      offlineAttempts++;
      throw new TypeError("injected offline transport");
    }
    if (route === "/api/ingest/receipts") { lookups++; return actual(input,init); }
    if (route !== "/api/ingest") return actual(input,init);
    admissions++;
    const body = JSON.parse(String(init?.body)) as {events:WireEvent[]};
    if (phase === "first") {
      check(body.events.length===3,"initial batch length");
      original=JSON.parse(JSON.stringify(body.events));
      sessionStorage.setItem("original",JSON.stringify(original));
      // Send a real partially invalid batch to the actual API server.
      const damaged = body.events[1] as Partial<WireEvent>;
      delete damaged.event_name;
      return actual(input,{...init,body:JSON.stringify(body)});
    }
    check(JSON.stringify(body.events)===JSON.stringify([original[1]]),"unconfirmed event changed during reload");
    const response=await actual(input,init);
    check(response.status===200,"real admission failed after reconnect");
    const counts=await response.json();
    check(counts.accepted===1&&counts.rejected===0,"unexpected admission counts");
    // Discard the real successful response and require receipt reconciliation.
    throw new TypeError("injected post-commit disconnect");
  };
  const client = new DurableEyeClient(options);
  let stop: (()=>void) | undefined;
  try {
    if (phase === "first") {
      await client.ensureSession();
      for (const name of ["browser-first","browser-rejected","browser-third"]) {
        await client.track(name,{}, {marker:name});
      }
      let failed=false;
      try { await client.flush(); } catch { failed=true; }
      check(failed && admissions===1 && lookups===1,"real partial admission not reconciled");
      check((await client.diagnostics()).queuedEvents===1,"partial queue not persisted");
      // A new document must reopen the committed IndexedDB queue; no client
      // object or JS heap from this document is reused.
      location.replace("/?phase=second");
      return;
    }
    check(phase==="second" && original.length===3,"missing previous document fixture");
    check(await client.ensureSession()===original[0].session_id,"session not restored");
    check((await client.diagnostics()).queuedEvents===1,"queue not restored");
    let errors=0;
    stop=client.startAutoReplay(60000,()=>{
      errors++;
      if(errors===1) setTimeout(()=>{
        offline=false;
        window.dispatchEvent(new Event("online"));
      },0);
    });
    const deadline=Date.now()+15000;
    while((await client.diagnostics()).queuedEvents!==0){
      check(Date.now()<deadline,"online replay did not drain before deadline");
      await new Promise(resolve=>setTimeout(resolve,25));
    }
    check(errors===1&&offlineAttempts===2,"offline startup did not retain queue");
    check(admissions===1&&lookups===1,"reconnect duplicated admission or skipped reconciliation");
    stop();stop=undefined;
    await client.clearQueue();
    check((await client.diagnostics()).sessionId===null,"local clear did not remove session");
    return original;
  } finally { stop?.(); window.fetch=actual; }
}

run().then(
  original => { if(original) return fetch("/result",{method:"POST",body:JSON.stringify({ok:true,original})}); },
  error => fetch("/result",{method:"POST",body:JSON.stringify({ok:false,error:String(error?.stack??error)})}),
);
