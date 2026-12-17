import { flushReceiptChunk } from "./receipt-flush";

/** A valid server advisory temporarily defers admission; events remain buffered. */
export class ReceiptRetryDeferredError extends Error {
  constructor(public readonly notBefore: number) {
    super(`[eye] receipt admission deferred until ${new Date(notBefore).toISOString()}`);
    this.name = "ReceiptRetryDeferredError";
  }
}

export type Event = {
  eventId: string;
  eventName: string;
  clientTs: number;
  payload: Record<string, any>;
  dims?: Record<string, string>;
  sessionId: string;
};

export type EyeClientOptions = {
  tenantId: string;
  /** Base URL of the collector API, used by track()-triggered flushes. */
  endpoint?: string;
  apiKey?: string;
  /** Opt in to durable receipt lookup and selective retries on later flushes. */
  receiptAwareFlush?: boolean;
  /** Admission attempts per receipt-aware chunk; default 1, clamped to 1–5. */
  receiptMaxAttempts?: number;
  storageKey?: string;
  /** Set false to keep session identifiers in memory only, without accessing localStorage. Default true. */
  persistSession?: boolean;
  /** Set false to omit client-side device metadata; server request metadata is unaffected. Default true. */
  collectDeviceInfo?: boolean;
  /** Bounded ring buffer cap; oldest events are dropped once exceeded. */
  maxBufferSize?: number;
  /** Auto-flush once the buffer reaches this many events. 0 disables it. */
  batchSize?: number;
  /** Auto-flush on this interval (ms) regardless of buffer size. 0 disables it. */
  flushIntervalMs?: number;
  /**
   * When true: logs verbose console info for track/flush/session lifecycle,
   * and validates each tracked event's shape locally (missing event name,
   * non-JSON-serializable payload) instead of silently sending it.
   */
  debug?: boolean;
};

const DEFAULTS = {
  storageKey: "eye_session_id",
  maxBufferSize: 1000,
  batchSize: 20,
  flushIntervalMs: 5000,
};

// Legacy storage is best-effort: browsers can deny access or exhaust quota.
function readSession(key: string): string | null {
  try {
    const value = localStorage.getItem(key);
    return typeof value === "string" && value.trim() ? value : null;
  } catch { return null; }
}

function persistSession(key: string, value: string | null): void {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch { /* session remains usable in memory */ }
}

/**
 * Gathers whatever client-side device/environment info the server genuinely
 * can't derive from the request itself (User-Agent and IP are captured
 * server-side instead — see SessionsHandler). Every field is read behind a
 * typeof guard since this also runs under Vitest/Node, where `navigator`/
 * `screen`/`Intl` may be absent or incomplete; a field that can't be read is
 * simply omitted rather than throwing.
 */
function collectDeviceInfo(): Record<string, any> {
  const info: Record<string, any> = {};
  try {
    if (typeof navigator !== "undefined") {
      if (navigator.platform) info.platform = navigator.platform;
      if (navigator.language) info.language = navigator.language;
      if ((navigator as any).languages) info.languages = (navigator as any).languages;
      if ((navigator as any).userAgentData?.platform) info.platform = (navigator as any).userAgentData.platform;
    }
    if (typeof screen !== "undefined") {
      if (screen.width) info.screenWidth = screen.width;
      if (screen.height) info.screenHeight = screen.height;
    }
    if (typeof window !== "undefined") {
      if (window.innerWidth) info.viewportWidth = window.innerWidth;
      if (window.innerHeight) info.viewportHeight = window.innerHeight;
      if ((window as any).devicePixelRatio) info.devicePixelRatio = (window as any).devicePixelRatio;
    }
    if (typeof Intl !== "undefined") {
      const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
      if (tz) info.timezone = tz;
    }
  } catch {
    // best-effort only; a partial or empty object is fine
  }
  return info;
}

export interface EyePlayer {
  player_id: string;
  player_key: string;
  anonymous: boolean;
  created: boolean;
}
export interface EyeStanding {
  player_id: string;
  score: number;
  rank: number;
  previous_rank?: number;
  rank_change: number;
}
export interface EyeStandings {
  top: EyeStanding[];
  me: {player_id: string; rank: number | null; score: number; in_top: boolean; previous_rank?: number; rank_change?: number; gap_to_previous?: number | null} | null;
  total_players: number;
  period: string;
  updated: string;
  leaderboard: {id: string; slug: string; name: string; period: string; ascending: boolean; ends_at: string};
}

export class EyeClient {
  private playerKey?: string;
  private resolving?: Promise<EyePlayer>;

  private async playerRequest<T>(path: string, method: string, body?: unknown, key?: string): Promise<T> {
    if (!this.endpoint || !this.apiKey) throw new Error("[eye] missing API endpoint or tenant key");
    const response = await fetch(this.endpoint.replace(/\/$/, "") + "/" + path +
      (path.includes("?") ? "&" : "?") + "tenant_id=" + encodeURIComponent(this.tenantId), {
      method, redirect: "error", cache: "no-store",
      headers: {"x-api-key": this.apiKey, "Content-Type":"application/json", ...(key ? {Authorization:"Bearer " + key} : {})},
      body: body === undefined ? undefined : JSON.stringify(body)
    });
    if (!response.ok) throw new Error("[eye] player request failed: " + response.status);
    return response.json() as Promise<T>;
  }

  ensurePlayer(options: {playerKey?: string; identityToken?: string} = {}): Promise<EyePlayer> {
    if (this.resolving) {
      if (options.identityToken || options.playerKey) return Promise.reject(new Error("[eye] player resolution in progress"));
      return this.resolving;
    }
    const task = this.resolvePlayer(options).finally(() => {this.resolving = undefined;});
    this.resolving = task;
    return task;
  }

  private async resolvePlayer(options: {playerKey?: string; identityToken?: string}): Promise<EyePlayer> {
    if (!this.endpoint || !this.apiKey) throw new Error("[eye] call ensureSession first");
    const generation = this.sessionGeneration;
    const session = await this.ensureSession(this.endpoint, this.apiKey);
    const storage = this.sessionStorageKey(this.endpoint) + ":player";
    const key = options.playerKey || this.playerKey || (this.usePersistentSession ? readSession(storage) : null);
    const result = await this.playerRequest<EyePlayer>(key && options.identityToken ? "players/link" : "players/resolve", "POST",
      {session_id:session,identity_token:options.identityToken},key || undefined);
    if (!result.player_key || generation !== this.sessionGeneration || session !== this.sessionId) throw new Error("[eye] invalid or superseded player");
    this.playerKey = result.player_key;
    if (this.usePersistentSession) persistSession(storage, result.player_key);
    return result;
  }

  identifyPlayer(identityToken: string) {
    return this.ensurePlayer({identityToken});
  }

  async logoutPlayer(): Promise<void> {
    if (!this.endpoint || this.resolving) throw new Error("[eye] cannot change player during resolution");
    const storage = this.sessionStorageKey(this.endpoint);
    const key = this.playerKey || (this.usePersistentSession ? readSession(storage + ":player") : null);
    if (key) await this.playerRequest("players/me", "DELETE", undefined, key);
    this.playerKey = undefined;
    this.sessionId = null;
    this.sessionGeneration++;
    if (this.usePersistentSession) {
      persistSession(storage, null);
      persistSession(storage + ":player", null);
    }
  }

  async leaderboard(id: string, options: {limit?: number; aroundMe?: boolean; period?: string} = {}): Promise<EyeStandings> {
    if (!id || id==="." || id==="..") throw new Error("[eye] invalid leaderboard");
    const key = this.playerKey || (await this.ensurePlayer()).player_key;
    const params = new URLSearchParams({limit:String(options.limit ?? 10)});
    if (options.period) params.set("period",options.period);
    return this.playerRequest<EyeStandings>("leaderboards/" + encodeURIComponent(id) + "/" +
      (options.aroundMe ? "around-me" : "standings") + "?" + params, "GET", undefined, key);
  }

  private buffer: Event[] = [];
  private readonly maxBufferSize: number;
  private readonly batchSize: number;
  private readonly flushIntervalMs: number;
  private tenantId: string;
  private sessionId: string | null = null;
  private readonly storageNamespace: string;
  private readonly usePersistentSession: boolean;
  private endpoint?: string;
  private apiKey?: string;
  private timer?: ReturnType<typeof setInterval>;
  private debug: boolean;
  private readonly includeDeviceInfo: boolean;
  private readonly receiptAwareFlush: boolean;
  private readonly receiptMaxAttempts: number;
  private receiptNotBefore = 0;
  private sessionGeneration = 0;
  private activeSession?: { endpoint: string; apiKey: string; promise: Promise<string> };
  private activeFlush?: { endpoint: string; apiKey: string; signal?: AbortSignal; promise: Promise<void> };

  constructor(opts: EyeClientOptions) {
    this.tenantId = opts.tenantId;
    this.storageNamespace = opts.storageKey ?? DEFAULTS.storageKey;
    this.usePersistentSession = opts.persistSession ?? true;
    this.maxBufferSize = opts.maxBufferSize ?? DEFAULTS.maxBufferSize;
    this.batchSize = opts.batchSize ?? DEFAULTS.batchSize;
    this.flushIntervalMs = opts.flushIntervalMs ?? DEFAULTS.flushIntervalMs;
    this.endpoint = opts.endpoint;
    this.apiKey = opts.apiKey;
    this.debug = opts.debug ?? false;
    this.includeDeviceInfo = opts.collectDeviceInfo ?? true;
    this.receiptAwareFlush = opts.receiptAwareFlush ?? false;
    const attempts = opts.receiptMaxAttempts ?? 1;
    this.receiptMaxAttempts = Number.isFinite(attempts) ? Math.min(5, Math.max(1, Math.trunc(attempts))) : 1;
    this.sessionId = this.endpoint && this.usePersistentSession ? readSession(this.sessionStorageKey(this.endpoint)) : null;
    if (this.debug) console.info("[eye] client created", { sessionPresent: this.sessionId !== null });

    if (this.flushIntervalMs > 0 && typeof setInterval !== "undefined") {
      this.timer = setInterval(() => {
        this.flush().catch(() => {
          // best-effort background flush; errors surface on the next manual flush
        });
      }, this.flushIntervalMs);
    }
  }

  /** Stops the auto-flush timer and invalidates outstanding session creation. */
  destroy() {
    if (this.timer) clearInterval(this.timer);
    this.sessionGeneration++;
    this.activeSession = undefined;
  }

  /** The current session id, or null before ensureSession() has resolved. */
  getSessionId(): string | null {
    return this.sessionId;
  }

  /**
   * Creates (or reuses) a session. Pass `{ forceNew: true }` to discard any
   * cached session id — including the one persisted in localStorage — and
   * always create a fresh one (e.g. a "start a new session" test control).
   */
  async ensureSession(endpoint: string, apiKey: string, opts?: { forceNew?: boolean }) {
    if (this.activeSession) {
      if (opts?.forceNew || endpoint !== this.activeSession.endpoint || apiKey !== this.activeSession.apiKey) {
        throw new Error("[eye] session creation already active");
      }
      return this.activeSession.promise;
    }
    if (this.endpoint && endpoint !== this.endpoint) {
      throw new Error("[eye] session creation targets a different collector");
    }
    if (!this.endpoint) {
      this.endpoint = endpoint;
      this.sessionId = this.usePersistentSession ? readSession(this.sessionStorageKey(endpoint)) : null;
    }
    this.apiKey ??= apiKey;
    if (opts?.forceNew) {
      this.sessionId = null;
      if (this.usePersistentSession) persistSession(this.sessionStorageKey(endpoint), null);
    }
    if (this.sessionId) return this.sessionId;
    const promise = this.createSession(endpoint, apiKey, this.sessionGeneration);
    this.activeSession = {endpoint, apiKey, promise};
    try {
      return await promise;
    } finally {
      // A superseded request must not clear a newer explicit request.
      if (this.activeSession?.promise === promise) this.activeSession = undefined;
    }
  }

  private sessionStorageKey(endpoint: string): string {
    // Keep existing scoped defaults readable. Custom namespaces are scoped too,
    // and cannot collide with the default namespace's two-field encoding.
    return this.storageNamespace === DEFAULTS.storageKey
      ? DEFAULTS.storageKey + ":v2:" + JSON.stringify([this.tenantId, endpoint])
      : DEFAULTS.storageKey + ":v3:" + JSON.stringify([this.storageNamespace, this.tenantId, endpoint]);
  }

  private async createSession(endpoint: string, apiKey: string, generation: number): Promise<string> {
    const res = await fetch(endpoint + "/sessions", {
      method: "POST",
      redirect: "manual",
      headers: { "content-type": "application/json", "x-api-key": apiKey },
      body: JSON.stringify({ tenant_id: this.tenantId, device: this.includeDeviceInfo ? collectDeviceInfo() : {} }),
    });
    if (!res.ok) throw new Error("[eye] session creation failed: HTTP " + res.status);
    const data = await res.json();
    // The real backend's SessionsHandler returns the raw model.Session
    // (capitalized `ID`, no json tags, since the admin UI also depends on
    // that exact shape). Accept both so this also keeps working against
    // any future/mocked `{ session_id }` response shape.
    const sessionId = data?.session_id ?? data?.ID ?? data?.id;
    if (typeof sessionId !== "string" || !sessionId.trim()) {
      throw new Error("[eye] session creation returned no id");
    }
    // Teardown may occur while fetch or response decoding is pending.
    if (generation !== this.sessionGeneration) {
      throw new Error("[eye] session creation superseded");
    }
    this.sessionId = sessionId;
    if (this.usePersistentSession) persistSession(this.sessionStorageKey(endpoint), sessionId);
    if (this.debug) console.info("[eye] session established");
    return this.sessionId!;
  }

  /**
   * Validates an event's shape before it's queued. Returns a list of
   * problems (empty means valid) rather than throwing, so callers in debug
   * mode can decide whether a warning or a hard failure is appropriate.
   */
  private validateEvent(name: string, payload?: Record<string, any>): string[] {
    const problems: string[] = [];
    if (!name || typeof name !== "string") problems.push("event name is missing or not a string");
    if (payload !== undefined) {
      try {
        JSON.stringify(payload);
      } catch {
        problems.push("payload is not JSON-serializable");
      }
    }
    return problems;
  }

  track(name: string, props?: Record<string, any>, payload?: Record<string, any>) {
    if (!this.sessionId) throw new Error("call ensureSession first");
    if (this.debug) {
      const problems = this.validateEvent(name, payload);
      if (problems.length) {
        console.warn("[eye] invalid event", { problems });
        throw new Error("[eye] invalid event: " + problems.join("; "));
      }
      console.info("[eye] track");
    }
    const ev: Event = {
      eventId: crypto.randomUUID(),
      eventName: name,
      clientTs: Date.now(),
      // Snapshot JSON content before enqueue or eviction in both modes.
      // Failed admission can be retried with the original event body and ID.
      payload: JSON.parse(JSON.stringify(payload ?? {})),
      dims: props ? Object.fromEntries(Object.entries(props).map(([k, v]) => [k, String(v)])) : {},
      sessionId: this.sessionId,
    };
    if (this.buffer.length >= this.maxBufferSize) this.buffer.shift();
    this.buffer.push(ev);

    if (this.batchSize > 0 && this.buffer.length >= this.batchSize &&
      (!this.receiptAwareFlush || Date.now() >= this.receiptNotBefore)) {
      this.flush().catch(() => {
        // best-effort background flush; buffered events remain for the next attempt
      });
    }
  }

  async flush(endpointOverride?: string, apiKeyOverride?: string, signal?: AbortSignal) {
    const endpoint = endpointOverride ?? this.endpoint;
    const apiKey = apiKeyOverride ?? this.apiKey;
    if (this.activeFlush) {
      if (endpoint !== this.activeFlush.endpoint || (apiKey ?? "") !== this.activeFlush.apiKey) {
        throw new Error("[eye] flush already active with different endpoint or key");
      }
      if (signal && signal !== this.activeFlush.signal) throw new Error("[eye] flush already active with different cancellation signal");
      return this.activeFlush.promise;
    }
    if (this.endpoint && endpoint !== this.endpoint) {
      throw new Error("[eye] flush targets a different collector");
    }
    if (!endpoint || !this.buffer.length) {
      if (this.debug) console.info("[eye] flush skipped", { endpointConfigured: !!endpoint, bufferLength: this.buffer.length });
      return;
    }
    if (this.receiptAwareFlush && Date.now() < this.receiptNotBefore) {
      throw new ReceiptRetryDeferredError(this.receiptNotBefore);
    }
    const events = this.buffer.splice(0);
    const promise = this.receiptAwareFlush
      ? this.flushWithReceipts(events, endpoint, apiKey ?? "", signal)
      : this.flushLegacy(events, endpoint, apiKey ?? "", signal);
    this.activeFlush = {endpoint, apiKey: apiKey ?? "", signal, promise};
    try {
      await promise;
    } finally {
      this.activeFlush = undefined;
    }
  }

  private async flushLegacy(events: Event[], endpoint: string, apiKey: string, signal?: AbortSignal): Promise<void> {
    // The wire format the real /ingest endpoint expects is snake_case
    // (session_id, event_id, event_name, client_ts, payload, dims) — a
    // real, previously-unexercised mismatch with this class's internal
    // camelCase Event shape, caught by actually running the CDN build
    // against the live backend rather than against mocked fetch() tests.
    const body = {
      events: events.map((e) => ({
        session_id: e.sessionId,
        event_id: e.eventId,
        event_name: e.eventName,
        client_ts: e.clientTs,
        payload: e.payload,
        dims: e.dims,
      })),
    };
    if (this.debug) console.info("[eye] flushing", events.length, "events");
    try {
      const response = await fetch(endpoint + "/ingest", {
        method: "POST",
        redirect: "manual",
        headers: { "content-type": "application/json", "x-api-key": apiKey },
        body: JSON.stringify(body),
        signal,
      });
      if (!response.ok) throw new Error("[eye] flush failed: HTTP " + response.status);
    } catch (error) {
      this.requeue(events);
      throw error;
    }
    if (this.debug) console.info("[eye] flush complete");
  }

  private async flushWithReceipts(events: Event[], endpoint: string, apiKey: string, signal?: AbortSignal): Promise<void> {
    let offset = 0;
    while (offset < events.length) {
      if (Date.now() < this.receiptNotBefore) {
        this.requeue(events.slice(offset));
        throw new ReceiptRetryDeferredError(this.receiptNotBefore);
      }
      let end = offset + 1;
      while (end < events.length && end - offset < 100 && events[end].sessionId === events[offset].sessionId) end++;
      const chunk = events.slice(offset, end);
      let result: Awaited<ReturnType<typeof flushReceiptChunk>>;
      try {
        result = await flushReceiptChunk(endpoint, apiKey, chunk, this.receiptMaxAttempts, signal, notBefore => {
          this.receiptNotBefore = Math.max(this.receiptNotBefore, notBefore);
        });
      } catch (error) {
        this.requeue(events.slice(offset));
        throw error;
      }
      if (result.pending.length || result.error) {
        this.requeue([...result.pending, ...events.slice(end)]);
        throw result.error ?? new Error(`[eye] ${result.pending.length} event(s) not confirmed; retained for retry subject to buffer capacity`);
      }
      offset = end;
    }
    if (this.debug) console.info("[eye] flush complete");
  }

  private requeue(events: Event[]) {
    const combined = [...events, ...this.buffer];
    this.buffer = combined.slice(Math.max(0, combined.length - this.maxBufferSize));
  }
}

export { DurableEyeClient } from "./durable-client";
export type { DurableEyeClientOptions } from "./durable-client";
