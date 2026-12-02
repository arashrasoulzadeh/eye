import { confirmedReceiptIDs } from "./receipt";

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
type QueueState = { owner?: QueueOwner; sessionId: string | null; events: RNEvent[]; droppedEvents: number; lastFlushAt: number | null; lastError: string | null };

const emptyState = (): QueueState => ({ sessionId: null, events: [], droppedEvents: 0, lastFlushAt: null, lastError: null });

const eventId = () => typeof globalThis.crypto?.randomUUID === "function" ? globalThis.crypto.randomUUID() : Date.now().toString(36) + "-" + Math.random().toString(36).slice(2);

export class EyeReactNativeClient {
  private readonly opts: Required<Pick<ReactNativeOptions, "endpoint" | "apiKey" | "tenantId" | "storage" | "storageKey" | "maxQueueSize">> & { fetch: typeof globalThis.fetch; receiptAwareFlush: boolean };
  private state: QueueState = emptyState();
  private loaded = false;
  private lock: Promise<void> = Promise.resolve();

  constructor(options: ReactNativeOptions) {
    if (!Number.isSafeInteger(options.maxQueueSize ?? 10000) || (options.maxQueueSize ?? 10000) < 1) throw new Error("maxQueueSize must be a positive integer");
    this.opts = { receiptAwareFlush: options.receiptAwareFlush ?? false, endpoint: options.endpoint.replace(/\/$/, ""), apiKey: options.apiKey, tenantId: options.tenantId, storage: options.storage, storageKey: options.storageKey ?? "eye_react_native_queue", maxQueueSize: options.maxQueueSize ?? 10000, fetch: options.fetch ?? globalThis.fetch };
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
    this.state = state;
    this.loaded = true;
  }

  private async persist(next: QueueState): Promise<void> {
    await this.opts.storage.setItem(this.opts.storageKey, JSON.stringify(next));
    // Do not advance the in-memory state when the durable write failed.
    this.state = next;
  }

  async clearQueue(): Promise<void> {
    return this.withLock(async () => {
      await this.load();
      await this.persist({ ...emptyState(), owner: this.state.owner ?? this.owner });
    });
  }

  async ensureSession(): Promise<string> {
    return this.withLock(async () => {
      await this.load();
      if (this.state.sessionId) return this.state.sessionId;
      const response = await this.opts.fetch(`${this.opts.endpoint}/sessions`, { method: "POST", headers: { "content-type": "application/json", "x-api-key": this.opts.apiKey }, body: JSON.stringify({ tenant_id: this.opts.tenantId, device: { runtime: "react-native" } }) });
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
    if (this.opts.receiptAwareFlush) {
      payload = JSON.parse(JSON.stringify(payload));
      dims = JSON.parse(JSON.stringify(dims));
    }
    await this.withLock(async () => {
      await this.load();
      if (!this.state.sessionId) throw new Error("call ensureSession first");
      const event: RNEvent = { event_id: eventId(), session_id: this.state.sessionId, event_name: eventName, client_ts: Date.now(), payload, dims };
      const events = [...this.state.events, event];
      const dropped = Math.max(0, events.length - this.opts.maxQueueSize);
      await this.persist({ ...this.state, events: events.slice(dropped), droppedEvents: this.state.droppedEvents + dropped });
    });
  }

  async flush(): Promise<number> {
    return this.withLock(async () => {
      await this.load();
      if (!this.state.events.length) return 0;
      try {
        if (this.opts.receiptAwareFlush) return await this.flushReceipts();
        const events = [...this.state.events];
        const response = await this.opts.fetch(this.opts.endpoint + "/ingest", { method: "POST", headers: { "content-type": "application/json", "x-api-key": this.opts.apiKey }, body: JSON.stringify({ events }) });
        if (!response.ok) throw new Error("ingest failed: HTTP " + response.status);
        await this.persist({ ...this.state, events: [], lastFlushAt: Date.now(), lastError: null });
        return events.length;
      } catch (error) {
        await this.persist({ ...this.state, lastError: error instanceof Error ? error.message : String(error) });
        throw error;
      }
    });
  }

  private async flushReceipts(): Promise<number> {
    let total = 0;
    while (this.state.events.length) {
      const session = this.state.events[0].session_id;
      let end = 1;
      while (end < this.state.events.length && end < 100 && this.state.events[end].session_id === session) end++;
      const chunk = this.state.events.slice(0, end);
      const confirmed = await confirmedReceiptIDs(this.opts.endpoint, this.opts.apiKey, this.opts.fetch, chunk);
      const pending = chunk.filter(event => !confirmed.has(event.event_id));
      await this.persist({ ...this.state, events: [...pending, ...this.state.events.slice(end)] });
      total += confirmed.size;
      if (pending.length) throw new Error(pending.length + " event(s) not confirmed; retained for retry");
    }
    await this.persist({ ...this.state, lastFlushAt: Date.now(), lastError: null });
    return total;
  }

  async diagnostics(): Promise<Diagnostics> { return this.withLock(async () => { await this.load(); return { tenantId: this.opts.tenantId, sessionId: this.state.sessionId, queuedEvents: this.state.events.length, droppedEvents: this.state.droppedEvents, lastFlushAt: this.state.lastFlushAt, lastError: this.state.lastError }; }); }
}

export default EyeReactNativeClient;
