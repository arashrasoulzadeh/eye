import { DurableEyeClient } from "../../web-sdk/src/index";

function assert(condition: unknown, message: string): asserts condition {
  if (!condition) throw new Error(message);
}
async function rejects(work: Promise<unknown>, message: string) {
  try { await work; } catch { return; }
  throw new Error(message);
}

async function run() {
  const endpoint = location.origin + "/api";
  const opts = { endpoint, apiKey:"test-key", tenantId:"tenant", queueKey:crypto.randomUUID(),
    maxQueueBytes:1000, maxEventAgeMs:60000, maxBufferSize:10 };
  let admissions: any[][] = [];
  let lookup = false;
  const originalFetch = window.fetch;
  window.fetch = async (input, init) => {
    assert(init?.redirect === "manual", "credentialed request must not follow redirects");
    const url = String(input);
    if (url.endsWith("/sessions")) return Response.json({ID:"session"});
    const events = JSON.parse(String(init?.body)).events;
    if (url.endsWith("/ingest/receipts")) {
      lookup = true;
      return Response.json({admitted_event_ids:[admissions[0][1].event_id]});
    }
    admissions.push(events);
    return Response.json(admissions.length === 1 ? {accepted:1,rejected:2} : {accepted:events.length,rejected:0});
  };
  try {
    // Invalid session responses must never become durable session state.
    const invalidClient = new DurableEyeClient({...opts,queueKey:crypto.randomUUID()});
    const normalFetch = window.fetch;
    try {
      for (const body of [null, {}, {ID:123}, {ID:""}, {ID:"   "}]) {
        window.fetch = async () => Response.json(body);
        await rejects(invalidClient.ensureSession(),"invalid session must reject");
        assert((await invalidClient.diagnostics()).sessionId === null,"invalid session must not persist");
      }
    } finally { window.fetch = normalFetch; }
    assert(await invalidClient.ensureSession() === "session","valid retry after malformed session");
    await invalidClient.clearQueue();

    const privateClient = new DurableEyeClient({...opts,queueKey:crypto.randomUUID(),collectDeviceInfo:false});
    let privateRequest: unknown;
    try {
      window.fetch = async (_input, init) => {
        privateRequest = JSON.parse(String(init?.body));
        return Response.json({ID:"private-session"});
      };
      assert(await privateClient.ensureSession() === "private-session","private session creation");
      assert(JSON.stringify(privateRequest) === JSON.stringify({tenant_id:opts.tenantId,device:{}}),"device metadata opt-out");
    } finally {
      window.fetch = normalFetch;
      await privateClient.clearQueue();
    }

    const client = new DurableEyeClient(opts);
    await client.ensureSession();
    const payload = {nested:{value:"original"}};
    const promise = client.track("one",{},payload);
    payload.nested.value = "changed";
    await promise;
    await client.track("two");
    await client.track("three");
    await rejects(client.flush(),"partial admission must retain unconfirmed IDs");
    assert(lookup,"partial admission must query receipts");
    assert((await client.diagnostics()).queuedEvents === 2,"only confirmed ID removed");
    // Discard the instance and reopen the same actual IndexedDB record.
    const reopened = new DurableEyeClient(opts);
    assert(await reopened.ensureSession() === "session","session persists");
    await reopened.flush();
    assert(JSON.stringify(admissions[1]) === JSON.stringify([admissions[0][0],admissions[0][2]]),"unchanged replay");
    assert(admissions[0][0].payload.nested.value === "original","snapshot before await");
    assert((await reopened.diagnostics()).queuedEvents === 0,"confirmed queue drained");

    await reopened.track("small");
    await reopened.track("huge",{}, {value:"界".repeat(1000)});
    assert((await reopened.diagnostics()).queuedEvents === 1,"oversized event does not evict prior data");
    assert((await reopened.diagnostics()).droppedEvents === 1,"oversized drop counted");

    const foreign = new DurableEyeClient({...opts,tenantId:"other"});
    assert((await foreign.diagnostics()).queuedEvents === 0,"other tenant must not see queue");
    assert(await foreign.ensureSession() === "session","other scope session independent");
    await foreign.track("foreign");
    await reopened.clearQueue();
    assert((await reopened.diagnostics()).queuedEvents === 0,"local clear");
    assert((await foreign.diagnostics()).queuedEvents === 1,"clear is scope-local");
    await foreign.clearQueue();

    // Two instances contend on the same origin-wide Web Lock.
    const a = new DurableEyeClient(opts), b = new DurableEyeClient(opts);
    await a.ensureSession();
    await Promise.all([a.track("a"),b.track("b")]);
    assert((await a.diagnostics()).queuedEvents === 2,"cross-instance enqueue serialization");
    await Promise.all([a.flush(),b.flush()]);
    assert((await b.diagnostics()).queuedEvents === 0,"concurrent flushes drain once");
    assert(admissions.at(-1)?.length === 2,"only one two-event batch admitted");

    const expiry = new DurableEyeClient({...opts,queueKey:crypto.randomUUID(),maxEventAgeMs:1});
    await expiry.ensureSession();
    await expiry.track("expire");
    await new Promise(resolve=>setTimeout(resolve,25));
    assert((await expiry.diagnostics()).queuedEvents === 0,"expiry");
    await expiry.clearQueue();
    await a.clearQueue();
  } finally { window.fetch = originalFetch; }
}

run().then(
  ()=>fetch("/result",{method:"POST",body:JSON.stringify({ok:true})}),
  error=>fetch("/result",{method:"POST",body:JSON.stringify({ok:false,error:String(error?.stack ?? error)})}),
);
