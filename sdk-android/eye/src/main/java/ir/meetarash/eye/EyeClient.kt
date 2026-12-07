package ir.meetarash.eye

import android.content.Context
import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import java.util.UUID
import java.util.concurrent.Executors

data class EyeOptions(
    val endpoint: String,
    val apiKey: String,
    val tenantId: String,
    val batchSize: Int = 20,
    val maxBufferSize: Int = 1000,
    val flushIntervalMs: Long = 5000L,
    val receiptAwareFlush: Boolean = false,
    val collectDeviceInfo: Boolean = true,
)

/** Small dependency-free Android client matching the web/Go SDK contract. */
class EyeClient(context: Context, private val options: EyeOptions) {
    private val executor = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private val prefs = context.applicationContext.getSharedPreferences("eye", Context.MODE_PRIVATE)
    private val lock = Any()
    private val buffer = ArrayDeque<JSONObject>()
    private var identity = JSONObject()
    private val sessionKey = memorySessionKey(options)
    private var sessionId: String? = prefs.getString(sessionKey, null)
    private var flushActive = false
    private val receiptCooldown = ReceiptCooldown()
    private var closed = false
    private var timer: Runnable? = null

    init {
        require(options.endpoint.isNotBlank() && options.apiKey.isNotBlank() && options.tenantId.isNotBlank())
        require(options.maxBufferSize > 0) { "maxBufferSize must be positive" }
        if (options.flushIntervalMs > 0) {
            val task = object : Runnable { override fun run() { if (synchronized(lock) { closed }) return; flush(); main.postDelayed(this, options.flushIntervalMs) } }
            timer = task
            main.postDelayed(task, options.flushIntervalMs)
        }
    }

    fun ensureSession(onResult: (Result<String>) -> Unit) {
        val cached = synchronized(lock) {
            if (closed) {
                main.post { onResult(Result.failure(IllegalStateException("client is closed"))) }
                return
            }
            sessionId
        }
        if (cached != null) { onResult(Result.success(cached)); return }
        try {
            executor.execute {
                val result = runCatching {
                    resolveMemorySession(
                        cached = { synchronized(lock) { check(!closed) { "client is closed" }; sessionId } },
                        create = {
                            val response = request("/sessions", sessionRequestBody(options.tenantId, "platform", "android", options.collectDeviceInfo), "POST")
                            response.optString("ID", response.optString("id"))
                        },
                        persist = { id ->
                            synchronized(lock) {
                                check(!closed) { "client is closed" }
                                prefs.edit().putString(sessionKey, id).apply()
                                sessionId = id
                            }
                        }
                    )
                }
                main.post { onResult(result) }
            }
        } catch (error: Exception) {
            main.post { onResult(Result.failure(error)) }
        }
    }

    fun track(name: String, payload: JSONObject? = null, dims: JSONObject? = null): Result<Unit> = runCatching {
        require(name.isNotBlank()) { "event name is required" }
        val shouldFlush = synchronized(lock) {
            check(!closed) { "client is closed" }
            val sid = sessionId ?: error("call ensureSession first")
            val eventDims = JSONObject()
            val keys = identity.keys()
            while (keys.hasNext()) { val key = keys.next(); eventDims.put(key, identity.get(key)) }
            dims?.let { source ->
                val sourceKeys = source.keys()
                while (sourceKeys.hasNext()) { val key = sourceKeys.next(); eventDims.put(key, source.get(key)) }
            }
            val event = JSONObject().put("event_id", UUID.randomUUID().toString())
                .put("session_id", sid).put("event_name", name)
                .put("client_ts", System.currentTimeMillis())
                .put("payload", payload ?: JSONObject()).put("dims", eventDims)
            val snapshot = snapshotEvent(event)
            if (buffer.size >= options.maxBufferSize) buffer.removeFirst()
            buffer.addLast(snapshot)
            options.batchSize > 0 && buffer.size >= options.batchSize && !flushActive &&
                (!options.receiptAwareFlush || !receiptCooldown.deferred())
        }
        if (shouldFlush) flush()
        Unit
    }

    fun identify(userId: String, traits: JSONObject = JSONObject()) {
        synchronized(lock) {
            identity = JSONObject()
            identity.put("user_id", userId)
            val keys = traits.keys()
            while (keys.hasNext()) { val key = keys.next(); identity.put(key, traits.get(key)) }
        }
    }

    fun flush() = flush { }

    /** Completion reports confirmed event count on success, or an error with unresolved events retained. */
    fun flush(onResult: (Result<Int>) -> Unit) {
        val events = synchronized(lock) {
            if (closed) {
                main.post { onResult(Result.failure(IllegalStateException("client is closed"))) }
                return
            }
            if (flushActive) {
                main.post { onResult(Result.failure(IllegalStateException("flush already in progress"))) }
                return
            }
            if (buffer.isEmpty()) {
                main.post { onResult(Result.success(0)) }
                return
            }
            if (options.receiptAwareFlush && receiptCooldown.deferred()) {
                val error = ReceiptRetryDeferredException(receiptCooldown.notBeforeMs)
                main.post { onResult(Result.failure(error)) }
                return
            }
            flushActive = true
            buffer.toList().also { buffer.clear() }
        }
        fun finish(pending: List<JSONObject>, result: Result<Int>) {
            synchronized(lock) {
                val combined = (pending + buffer.toList()).takeLast(options.maxBufferSize)
                buffer.clear()
                buffer.addAll(combined)
                flushActive = false
            }
            main.post { onResult(result) }
        }
        try {
            executor.execute {
                var pending = events
                val result = runCatching {
                    if (options.receiptAwareFlush) {
                        for (chunk in ReceiptReconciler.chunks(events)) {
                            receiptCooldown.checkAdmission()
                            val confirmed = ReceiptReconciler.confirmed(chunk) { route, body ->
                                post(route, body, "POST", receipt = true).also(receiptCooldown::observe)
                            }
                            val unresolved = chunk.filterNot { it.getString("event_id") in confirmed }
                            pending = unresolved + pending.drop(chunk.size)
                            check(unresolved.isEmpty()) { "${unresolved.size} event(s) not confirmed; retained for retry" }
                        }
                    } else {
                        request("/ingest", ReceiptReconciler.body(events), "POST")
                        pending = emptyList()
                    }
                    events.size
                }
                finish(pending, result)
            }
        } catch (error: Exception) {
            finish(events, Result.failure(error))
        }
    }

    fun close() {
        synchronized(lock) { closed = true }
        timer?.let(main::removeCallbacks)
        executor.shutdown()
    }

    private fun request(path: String, body: JSONObject, method: String): JSONObject {
        val response = post(path, body, method)
        check(response.status in 200..299) { "Eye request failed: HTTP ${response.status}" }
        val text = response.body ?: error("Eye response too large")
        return if (text.isBlank()) JSONObject() else JSONObject(text)
    }

    private fun post(path: String, body: JSONObject, method: String, receipt: Boolean = false): EyeHttpResponse =
        postEyeJson(options.endpoint, options.apiKey, path, body, method, receipt)
}
