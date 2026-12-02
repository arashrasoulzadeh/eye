package ir.meetarash.eye

import android.content.Context
import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL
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
)

/** Small dependency-free Android client matching the web/Go SDK contract. */
class EyeClient(context: Context, private val options: EyeOptions) {
    private val executor = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private val prefs = context.applicationContext.getSharedPreferences("eye", Context.MODE_PRIVATE)
    private val lock = Any()
    private val buffer = ArrayDeque<JSONObject>()
    private var identity = JSONObject()
    private val sessionKey = if (options.receiptAwareFlush)
        "receipt:" + JSONObject().put("endpoint", options.endpoint.trimEnd('/')).put("tenant", options.tenantId).toString()
        else "${options.tenantId}:session"
    private var sessionId: String? = prefs.getString(sessionKey, null)
    private var flushActive = false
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
        synchronized(lock) { sessionId }?.let { onResult(Result.success(it)); return }
        executor.execute {
            runCatching {
                val response = request("/sessions", JSONObject().put("tenant_id", options.tenantId)
                    .put("device", JSONObject().put("platform", "android")), "POST")
                val id = response.optString("ID", response.optString("id"))
                require(id.isNotBlank()) { "session response did not contain ID" }
                synchronized(lock) { sessionId = id }
                prefs.edit().putString(sessionKey, id).apply()
                id
            }.onSuccess { main.post { onResult(Result.success(it)) } }
                .onFailure { main.post { onResult(Result.failure(it)) } }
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
            val snapshot = if (options.receiptAwareFlush) JSONObject(event.toString()) else event
            if (buffer.size >= options.maxBufferSize) buffer.removeFirst()
            buffer.addLast(snapshot)
            options.batchSize > 0 && buffer.size >= options.batchSize && !flushActive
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
                            val confirmed = ReceiptReconciler.confirmed(chunk) { route, body ->
                                post(route, body, "POST", receipt = true)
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

    private fun post(path: String, body: JSONObject, method: String, receipt: Boolean = false): EyeHttpResponse {
        val connection = (URL(options.endpoint.trimEnd('/') + path).openConnection() as HttpURLConnection)
        try {
            connection.requestMethod = method
            connection.connectTimeout = 10000
            connection.readTimeout = 10000
            connection.setRequestProperty("content-type", "application/json")
            connection.setRequestProperty("x-api-key", options.apiKey)
            connection.doOutput = true
            connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
            val status = connection.responseCode
            if (receipt && status != 200) return EyeHttpResponse(status, "")
            val stream = if (status in 200..299) connection.inputStream else connection.errorStream
            val text = stream?.use { input ->
                val out = ByteArrayOutputStream()
                val bytes = ByteArray(4096)
                while (true) {
                    val count = input.read(bytes)
                    if (count < 0) break
                    if (out.size() + count > ReceiptReconciler.MAX_BYTES) return EyeHttpResponse(status, null)
                    out.write(bytes, 0, count)
                }
                out.toString("UTF-8")
            }.orEmpty()
            return EyeHttpResponse(status, text)
        } finally {
            connection.disconnect()
        }
    }
}
