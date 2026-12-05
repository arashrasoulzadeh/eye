import type { Event } from "./index";
import { ReceiptRetryDeferredError } from "./index";
import { flushReceiptChunk } from "./receipt-flush";
import { readQueue, writeQueue, deleteQueue, withQueueLock } from "./indexeddb-queue";

export type DurableEyeClientOptions = {
  endpoint: string;
  apiKey: string;
  tenantId: string;
  /** Separate queues within one endpoint/tenant. */
  queueKey?: string;
  maxBufferSize?: number;
  maxQueueBytes?: number;
  maxEventAgeMs?: number;
  receiptMaxAttempts?: number;
  /** Set false to omit client runtime metadata; server request metadata is unaffected. Default true. */
  collectDeviceInfo?: boolean;
};
type State = { version: 1; sessionId: string | null; events: Event[]; droppedEvents: number; notBefore: number };
const empty = (): State => ({version:1,sessionId:null,events:[],droppedEvents:0,notBefore:0});
const bytes = (value: unknown) => new TextEncoder().encode(JSON.stringify(value)).length;

function integer(value:number,name:string,min:number,max:number): number {
  if (!Number.isSafeInteger(value) || value<min || value>max) throw new Error("[eye] invalid "+name);
  return value;
}

/**
 * Explicit async opt-in client. No legacy localStorage session reuse or CDN
 * auto-tracking. Await track() to know the IndexedDB transaction committed.
 */
export class DurableEyeClient {
  private readonly endpoint: string;
  private readonly apiKey: string;
  private readonly tenantId: string;
  private readonly key: string;
  private readonly maxCount: number;
  private readonly maxBytes: number;
  private readonly maxAge: number;
  private readonly attempts: number;
  private readonly includeDeviceInfo: boolean;

  constructor(options: DurableEyeClientOptions) {
    const url = new URL(options.endpoint, typeof location === "undefined" ? undefined : location.href);
    if (!["http:","https:"].includes(url.protocol) || url.username || url.password || url.search || url.hash)
      throw new Error("[eye] durable endpoint must be an HTTP(S) base URL without credentials, query or fragment");
    this.endpoint = url.href.replace(/\/+$/,"");
    if (!options.tenantId?.trim() || !options.apiKey?.trim() || (options.queueKey !== undefined && !options.queueKey.trim()))
      throw new Error("[eye] tenantId, apiKey and queueKey must be nonempty");
    this.tenantId = options.tenantId;
    this.includeDeviceInfo = options.collectDeviceInfo ?? true;
    this.apiKey = options.apiKey;
    // Do not store API keys. Rotation must not change the durable queue key.
    this.key = JSON.stringify([this.endpoint,this.tenantId,options.queueKey ?? "default"]);
    this.maxCount = integer(options.maxBufferSize ?? 1000,"maxBufferSize",1,10000);
    this.maxBytes = integer(options.maxQueueBytes ?? 1024*1024,"maxQueueBytes",2,16*1024*1024);
    this.maxAge = integer(options.maxEventAgeMs ?? 7*86400000,"maxEventAgeMs",1,90*86400000);
    this.attempts = integer(options.receiptMaxAttempts ?? 1,"receiptMaxAttempts",1,5);
  }

  private async load(): Promise<State> {
    const state = await readQueue<State>(this.key);
    if (state === undefined) return empty();
    if (state.version !== 1 || !Array.isArray(state.events) ||
        (state.sessionId !== null && typeof state.sessionId !== "string") ||
        !Number.isSafeInteger(state.droppedEvents) || state.droppedEvents<0 ||
        !Number.isFinite(state.notBefore) || state.notBefore<0)
      throw new Error("[eye] invalid durable queue state");
    return state;
  }

  private save(state: State) { return writeQueue(this.key,state); }

  private bound(events:Event[],now=Date.now()): Event[] {
    const fresh = events.filter(event=>Number.isFinite(event.clientTs)&&now-event.clientTs<this.maxAge);
    const kept = fresh.slice(-this.maxCount);
    let used=2,start=kept.length;
    while(start>0) {
      const size=bytes(kept[start-1])+(start===kept.length?0:1);
      if(used+size>this.maxBytes) break;
      used+=size;start--;
    }
    return kept.slice(start);
  }

  private async prune(state:State): Promise<State> {
    const events=this.bound(state.events);
    const dropped=state.events.length-events.length;
    if(!dropped)return state;
    const next={...state,events,droppedEvents:state.droppedEvents+dropped};
    await this.save(next);
    return next;
  }

  async ensureSession(options?: {forceNew?: boolean}): Promise<string> {
    return withQueueLock(this.key,async()=>{
      const state=await this.prune(await this.load());
      if(state.sessionId&&!options?.forceNew)return state.sessionId;
      const response=await fetch(this.endpoint+"/sessions",{
        method:"POST",redirect:"manual",headers:{"content-type":"application/json","x-api-key":this.apiKey},
        body:JSON.stringify({tenant_id:this.tenantId,device:this.includeDeviceInfo?{runtime:"browser-durable"}:{}}),
      });
      if(!response.ok)throw new Error("[eye] session creation failed: HTTP "+response.status);
      const data=await response.json();
      const sessionId=data?.session_id??data?.ID??data?.id;
      if(typeof sessionId!=="string"||!sessionId.trim())throw new Error("[eye] session creation returned no id");
      // Old events retain their original session even after forceNew.
      await this.save({...state,sessionId});
      return sessionId;
    });
  }

  async track(name:string,props?:Record<string,unknown>,payload?:Record<string,unknown>):Promise<void>{
    if(typeof name!=="string"||!name.trim())throw new Error("[eye] event name required");
    // All caller data is snapshotted before waiting for a lock.
    const snapshot=JSON.parse(JSON.stringify(payload??{}));
    const dims=props?Object.fromEntries(Object.entries(props).map(([k,v])=>[k,String(v)])):{};
    const clientTs=Date.now(),eventId=crypto.randomUUID();
    await withQueueLock(this.key,async()=>{
      const state=await this.load();
      if(!state.sessionId)throw new Error("[eye] call ensureSession first");
      const event:Event={eventName:name,eventId,clientTs,payload:snapshot,dims,sessionId:state.sessionId};
      const fits=bytes(event)+2<=this.maxBytes;
      const events=this.bound(fits?[...state.events,event]:state.events);
      await this.save({...state,events,droppedEvents:state.droppedEvents+state.events.length+1-events.length});
    });
  }

  async flush(signal?:AbortSignal):Promise<number>{
    return withQueueLock(this.key,async()=>{
      let state=await this.prune(await this.load()),total=0;
      while(state.events.length){
        if(signal?.aborted)throw new Error("[eye] flush cancelled");
        if(Date.now()<state.notBefore)throw new ReceiptRetryDeferredError(state.notBefore);
        let end=1;
        while(end<state.events.length&&end<100&&state.events[end].sessionId===state.events[0].sessionId)end++;
        const chunk=state.events.slice(0,end);
        let notBefore=state.notBefore;
        const result=await flushReceiptChunk(this.endpoint,this.apiKey,chunk,this.attempts,signal,hint=>{
          notBefore=Math.max(notBefore,hint);
        });
        // Persist reconciliation before any subsequent admission. A crash or
        // failed IDB commit retains the original event IDs for safe replay.
        state={...state,notBefore,events:[...result.pending,...state.events.slice(end)]};
        await this.save(state);
        total+=chunk.length-result.pending.length;
        if(result.error||result.pending.length)throw result.error??new Error("[eye] events not confirmed; retained for retry");
        state=await this.prune(state);
      }
      return total;
    },signal);
  }

  async diagnostics():Promise<{sessionId:string|null;queuedEvents:number;droppedEvents:number;notBefore:number}>{
    return withQueueLock(this.key,async()=>{
      const state=await this.prune(await this.load());
      return {sessionId:state.sessionId,queuedEvents:state.events.length,droppedEvents:state.droppedEvents,notBefore:state.notBefore};
    });
  }

  async clearQueue():Promise<void>{
    await withQueueLock(this.key,()=>deleteQueue(this.key));
  }

  private replayStop?:()=>void;

  /**
   * Explicitly start startup/reconnect/periodic replay. Returns teardown,
   * which cancels this replay loop's active request and removes listeners.
   * Never creates a session or tracks events automatically.
   */
  startAutoReplay(intervalMs=5000,onError?:(error:unknown)=>void):()=>void{
    integer(intervalMs,"replay interval",1000,3600000);
    if(this.replayStop)throw new Error("[eye] automatic replay already running");
    const controller=new AbortController();
    let active=false;
    const replay=()=>{
      if(active||controller.signal.aborted)return;
      active=true;
      this.flush(controller.signal).catch(error=>{
        if(!controller.signal.aborted) {
          try { onError?.(error); } catch { /* observer must not break replay */ }
        }
      }).finally(()=>{active=false;});
    };
    globalThis.addEventListener("online",replay);
    const timer=setInterval(replay,intervalMs);
    const stop=()=>{
      controller.abort();
      clearInterval(timer);
      globalThis.removeEventListener("online",replay);
      if(this.replayStop===stop)this.replayStop=undefined;
    };
    this.replayStop=stop;
    replay();
    return stop;
  }
}
