import { confirmedReceiptIDs, checkCancellation, ReceiptRetryDeferredError, RetryableReceiptError } from "./receipt";
export { ReceiptRetryDeferredError } from "./receipt";
import { boundQueue, utf8Size } from "./queue-limits";
import { normalizeRetryPolicy, retryWait, type ReceiptRetryPolicy } from "./retry-policy";
export type { ReceiptRetryPolicy } from "./retry-policy";

export type Storage = { getItem(key: string): Promise<string | null>; setItem(key: string, value: string): Promise<void> };
export type RNEvent = {
  event_id: string;
  session_id: string;
  event_name: string;
  client_ts: number;
  payload: Record<string, unknown>;
  dims: Record<string, unknown>;
};

export type ReactNativeOptions = {
  endpoint: string;
  apiKey: string;
  tenantId: string;
  storage: Storage;
  storageKey?: string;
  maxQueueSize?: number;
  fetch?: typeof globalThis.fetch;
  receiptAwareFlush?: boolean;
  /** Omit client runtime metadata for new sessions when false. Default true. */
  collectDeviceInfo?: boolean;
  maxQueueBytes?: number;
  maxEventAgeMs?: number;
  receiptRetry?: ReceiptRetryPolicy;
};

export type Diagnostics = {
  tenantId: string;
  sessionId: string | null;
  queuedEvents: number;
  droppedEvents: number;
  lastFlushAt: number | null;
  lastError: string | null;
};

type QueueOwner = { endpoint: string; tenantId: string };
type QueueState = { receiptNotBefore?: number; owner?: QueueOwner; sessionId: string | null; events: RNEvent[]; droppedEvents: number; lastFlushAt: number | null; lastError: string | null };

const emptyState = (): QueueState => ({ sessionId: null, events: [], droppedEvents: 0, lastFlushAt: null, lastError: null });

const eventId = () => typeof globalThis.crypto?.randomUUID === "function" ? globalThis.crypto.randomUUID() : Date.now().toString(36) + "-" + Math.random().toString(36).slice(2);

export class EyeReactNativeClient {
  private readonly opts: Required<Pick<ReactNativeOptions, "endpoint" | "apiKey" | "tenantId" | "storage" | "storageKey" | "maxQueueSize">> & { fetch: typeof globalThis.fetch; receiptAwareFlush: boolean; collectDeviceInfo: boolean; maxQueueBytes?: number; maxEventAgeMs?: number };
  private state: QueueState = emptyState();
  private loaded = false;
  private lock: Promise<void> = Promise.resolve();
  private retryNotBefore = 0;
  private readonly retryPolicy?: Required<ReceiptRetryPolicy>;

  constructor(options: ReactNativeOptions) {
    if (!Number.isSafeInteger(options.maxQueueSize ?? 10000) || (options.maxQueueSize ?? 10000) < 1) throw new Error("maxQueueSize must be a positive integer");
    if (options.maxQueueBytes !== undefined && (!Number.isSafeInteger(options.maxQueueBytes) || options.maxQueueBytes < 2)) throw new Error("maxQueueBytes must be an integer of at least 2");
    if (options.maxEventAgeMs !== undefined && (!Number.isSafeInteger(options.maxEventAgeMs) || options.maxEventAgeMs < 1)) throw new Error("maxEventAgeMs must be a positive integer");
    this.retryPolicy = normalizeRetryPolicy(options.receiptRetry);
    this.opts = { collectDeviceInfo: options.collectDeviceInfo ?? true, maxQueueBytes: options.maxQueueBytes, maxEventAgeMs: options.maxEventAgeMs, receiptAwareFlush: options.receiptAwareFlush ?? false, endpoint: options.endpoint.replace(/\/$/, ""), apiKey: options.apiKey, tenantId: options.tenantId, storage: options.storage, storageKey: options.storageKey ?? "eye_react_native_queue", maxQueueSize: options.maxQueueSize ?? 10000, fetch: options.fetch ?? globalThis.fetch };
  }

  private async withLock<T>(work: () => Promise<T>): Promise<T> {
    const previous = this.lock;
    let release!: () => void;
    this.lock = new Promise<void>((resolve) => { release = resolve; });
    await previous;
    try { return await work(); } finally { release(); }
  }

  private get owner(): QueueOwner {
    return { endpoint: this.opts.endpoint, tenantId: this.opts.tenantId };
  }

  private async load(): Promise<void> {
    if (this.loaded) return;
    const raw = await this.opts.storage.getItem(this.opts.storageKey);
    const state: QueueState = raw === null ? { ...emptyState(), owner: this.owner } : JSON.parse(raw) as QueueState;
    if (!state || !Array.isArray(state.events)) throw new Error("invalid queue file");
    if (state.owner) {
      if (state.owner.endpoint !== this.opts.endpoint || state.owner.tenantId !== this.opts.tenantId) throw new Error("queue belongs to another endpoint or tenant");
    } else if (state.sessionId || state.events.length) {
      if (this.opts.receiptAwareFlush) throw new Error("legacy queue has no verified owner; drain with its original configuration or clear it before opting in");
    } else {
      state.owner = this.owner;
    }
    const hint = state.receiptNotBefore ?? 0;
    if (!Number.isSafeInteger(hint) || hint < 0 || hint > 8640000000000000) throw new Error("invalid receipt retry deadline");
    this.retryNotBefore = hint;
    this.state = state;
    this.loaded = true;
  }

  private async persist(next: QueueState): Promise<void> {
    await this.opts.storage.setItem(this.opts.storageKey, JSON.stringify(next));
    // Do not advance the in-memory state when the durable write failed.
    this.state = next;
  }

  private bounded(events: RNEvent[]): RNEvent[] {
    return boundQueue(events, this.opts.maxQueueSize, this.opts.maxQueueBytes, this.opts.maxEventAgeMs);
  }

  private async pruneConfiguredQueue(): Promise<void> {
    if (this.opts.maxQueueBytes === undefined && this.opts.maxEventAgeMs === undefined) return;
    const events = this.bounded(this.state.events);
    const dropped = this.state.events.length - events.length;
    if (dropped) await this.persist({ ...this.state, events, droppedEvents: this.state.droppedEvents + dropped });
  }

  async clearQueue(): Promise<void> {
    return this.withLock(async () => {
      await this.load();
      await this.persist({ ...emptyState(), owner: this.state.owner ?? this.owner });
      this.retryNotBefore = 0;
    });
  }

  async ensureSession(): Promise<string> {
    return this.withLock(async () => {
      await this.load();
      if (this.state.sessionId) return this.state.sessionId;
      const response = await this.opts.fetch(`${this.opts.endpoint}/sessions`, { method: "POST", redirect: "manual", headers: { "content-type": "application/json", "x-api-key": this.opts.apiKey }, body: JSON.stringify({ tenant_id: this.opts.tenantId, device: this.opts.collectDeviceInfo ? { runtime: "react-native" } : {} }) });
      if (!response.ok) throw new Error(`session creation failed: HTTP ${response.status}`);
      const body = await response.json() as { ID?: string; id?: string; session_id?: string };
      const id = body.session_id ?? body.ID ?? body.id;
      if (!id) throw new Error("session creation returned no id");
      await this.persist({ ...this.state, sessionId: id });
      return id;
    });
  }

  async track(eventName: string, payload: Record<string, unknown> = {}, dims: Record<string, unknown> = {}): Promise<void> {
    if (!eventName.trim()) throw new Error("event name is required");
    // Snapshot synchronously before waiting on a previous operation.
    payload = JSON.parse(JSON.stringify(payload));
    dims = JSON.parse(JSON.stringify(dims));
    await this.withLock(async () => {
      await this.load();
      if (!this.state.sessionId) throw new Error("call ensureSession first");
      const event: RNEvent = { event_id: eventId(), session_id: this.state.sessionId, event_name: eventName, client_ts: Date.now(), payload, dims };
      const fits = this.opts.maxQueueBytes === undefined || utf8Size(JSON.stringify(event)) + 2 <= this.opts.maxQueueBytes;
      const events = this.bounded(fits ? [...this.state.events, event] : this.state.events);
      const dropped = this.state.events.length + 1 - events.length;
      await this.persist({ ...this.state, events, droppedEvents: this.state.droppedEvents + dropped });
    });
  }

  async flush(signal?: AbortSignal): Promise<number> {
    if (this.opts.receiptAwareFlush) checkCancellation(signal);
    return this.withLock(async () => {
      await this.load();
      if (this.opts.receiptAwareFlush) checkCancellation(signal);
      await this.pruneConfiguredQueue();
      if (!this.state.events.length) return 0;
      try {
        if (this.opts.receiptAwareFlush) return await this.flushWithBudget(signal);
        const events = [...this.state.events];
        const response = await this.opts.fetch(this.opts.endpoint + "/ingest", { method: "POST", redirect: "manual", headers: { "content-type": "application/json", "x-api-key": this.opts.apiKey }, body: JSON.stringify({ events }) });
        if (!response.ok) throw new Error("ingest failed: HTTP " + response.status);
        await this.persist({ ...this.state, events: [], lastFlushAt: Date.now(), lastError: null });
        return events.length;
      } catch (error) {
        await this.persist({ ...this.state, ...(this.opts.receiptAwareFlush ? { receiptNotBefore: this.retryNotBefore } : {}), lastError: error instanceof Error ? error.message : String(error) });
        throw error;
      }
    });
  }

  private async flushWithBudget(signal?: AbortSignal): Promise<number> {
    if (!this.retryPolicy) return this.flushReceipts(signal);
    const controller = new AbortController();
    const abort = () => controller.abort();
    signal?.addEventListener("abort", abort, { once: true });
    if (signal?.aborted) abort();
    const deadline = Date.now() + this.retryPolicy.maxElapsedMs;
    const timer = setTimeout(abort, this.retryPolicy.maxElapsedMs);
    try {
      return await this.flushReceipts(controller.signal, deadline);
    } catch (error) {
      if (controller.signal.aborted && !signal?.aborted) throw new Error("receipt flush retry budget exceeded");
      throw error;
    } finally {
      clearTimeout(timer);
      signal?.removeEventListener("abort", abort);
    }
  }

  private async flushReceipts(signal?: AbortSignal, deadline = Infinity): Promise<number> {
    let total = 0, retries = 0;
    const waitToRetry = async (error: RetryableReceiptError) => {
      checkCancellation(signal);
      const policy = this.retryPolicy;
      if (!policy || retries >= policy.maxRetries) throw error;
      const now = Date.now();
      if (this.retryNotBefore >= deadline) throw new ReceiptRetryDeferredError(this.retryNotBefore);
      const ceiling = Math.min(policy.maxDelayMs, policy.baseDelayMs * 2 ** retries);
      const delay = Math.max(1, Math.floor(Math.random() * ceiling), this.retryNotBefore - now);
      if (now + delay >= deadline) throw error;
      retries++;
      await retryWait(delay, signal);
    };
    while (this.state.events.length) {
      checkCancellation(signal);
      if (Date.now() < this.retryNotBefore) throw new ReceiptRetryDeferredError(this.retryNotBefore);
      const session = this.state.events[0].session_id;
      let end = 1;
      while (end < this.state.events.length && end < 100 && this.state.events[end].session_id === session) end++;
      const chunk = this.state.events.slice(0, end);
      let confirmed: Set<string>;
      try {
        confirmed = await confirmedReceiptIDs(this.opts.endpoint, this.opts.apiKey, this.opts.fetch, chunk, async deadline => {
          this.retryNotBefore = Math.max(this.retryNotBefore, deadline);
          if (this.retryNotBefore !== (this.state.receiptNotBefore ?? 0)) {
            await this.persist({ ...this.state, receiptNotBefore: this.retryNotBefore });
          }
        }, signal);
      } catch (error) {
        if (!(error instanceof RetryableReceiptError)) throw error;
        await waitToRetry(error);
        continue;
      }
      checkCancellation(signal);
      const pending = chunk.filter(event => !confirmed.has(event.event_id));
      await this.persist({ ...this.state, events: [...pending, ...this.state.events.slice(end)] });
      total += confirmed.size;
      if (pending.length) await waitToRetry(new RetryableReceiptError(pending.length + " event(s) not confirmed; retained for retry"));
      await this.pruneConfiguredQueue();
    }
    await this.persist({ ...this.state, lastFlushAt: Date.now(), lastError: null });
    return total;
  }

  private replayStop?: () => void;

  /** Opt-in startup and periodic replay while the app's JS runtime is active.
   * Call the returned teardown on unmount or when leaving the foreground. */
  startAutoReplay(intervalMs = 5000, onError?: (error: unknown) => void): () => void {
    if (!Number.isSafeInteger(intervalMs) || intervalMs < 1000 || intervalMs > 3600000)
      throw new Error("replay interval must be between 1000 and 3600000 ms");
    if (this.replayStop) throw new Error("automatic replay already running");
    const controller = new AbortController();
    let active = false;
    const replay = () => {
      if (active || controller.signal.aborted) return;
      active = true;
      this.flush(controller.signal).catch(error => {
        if (!controller.signal.aborted) {
          try { onError?.(error); } catch { /* observer must not interrupt delivery */ }
        }
      }).finally(() => { active = false; });
    };
    const timer = setInterval(replay, intervalMs);
    const stop = () => {
      controller.abort();
      clearInterval(timer);
      if (this.replayStop === stop) this.replayStop = undefined;
    };
    this.replayStop = stop;
    replay();
    return stop;
  }

  async diagnostics(): Promise<Diagnostics> { return this.withLock(async () => { await this.load(); await this.pruneConfiguredQueue(); return { tenantId: this.opts.tenantId, sessionId: this.state.sessionId, queuedEvents: this.state.events.length, droppedEvents: this.state.droppedEvents, lastFlushAt: this.state.lastFlushAt, lastError: this.state.lastError }; }); }
}

export default EyeReactNativeClient;
