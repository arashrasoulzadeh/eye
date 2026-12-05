package ir.meetarash.eye

import android.content.Context
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.Closeable
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.URI
import java.security.MessageDigest
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import java.util.UUID

data class DurableEyeOptions(
    val endpoint: String,
    val apiKey: String,
    val tenantId: String,
    val queueKey: String = "default",
    val maxBufferSize: Int = 1000,
    val maxQueueBytes: Int = 1024 * 1024,
    val maxEventAgeMs: Long = 7L * 24 * 60 * 60 * 1000,
)

data class DurableEyeDiagnostics(
    val sessionId: String?,
    val queuedEvents: Int,
    val droppedEvents: Long,
    val notBeforeMs: Long,
)

class DurableRetryDeferredException(val notBeforeMs: Long) :
    IllegalStateException("receipt admission deferred until epoch ms $notBeforeMs")

/**
 * Explicit opt-in, blocking SDK. Call methods on a background executor,
 * not on the Android UI thread. One process owns a private queue path.
 */
class DurableEyeClient internal constructor(
    private val options: DurableEyeOptions,
    file: File,
    private val post: (String, JSONObject) -> EyeHttpResponse,
    private val now: () -> Long = System::currentTimeMillis,
) : Closeable {
    constructor(context: Context, options: DurableEyeOptions) : this(
        options,
        File(context.applicationContext.noBackupFilesDir, "eye-queue-" + keyHash(options.queueKey) + ".json"),
        { route, body -> postEyeJson(options.endpoint, options.apiKey, route, body, "POST", receipt = route != "/sessions") },
    )

    private data class State(
        val sessionId: String? = null,
        val events: List<JSONObject> = emptyList(),
        val dropped: Long = 0,
        val notBefore: Long = 0,
    )
    private val endpoint = options.endpoint.trimEnd('/')
    private val path = file.canonicalFile
    private var state = State()
    private var closed = false

    init {
        val uri = URI(endpoint)
        require(uri.scheme in listOf("http","https") && !uri.host.isNullOrBlank() &&
            uri.rawUserInfo == null && uri.rawQuery == null && uri.rawFragment == null) { "invalid durable endpoint" }
        require(options.apiKey.isNotBlank() && options.tenantId.isNotBlank() && options.queueKey.isNotBlank())
        require(options.maxBufferSize in 1..10000 && options.maxQueueBytes in 2..MAX_BYTES &&
            options.maxEventAgeMs in 1..(90L * 24 * 60 * 60 * 1000)) { "invalid queue bounds" }
        require(path.parentFile?.isDirectory == true) { "queue directory must exist" }
        synchronized(paths) { check(paths.add(path.path)) { "queue already open in this process" } }
        try {
            if (path.exists()) state = read()
            else save(state)
        } catch (error: Throwable) {
            synchronized(paths) { paths.remove(path.path) }
            throw error
        }
    }

    private fun read(): State {
        check(path.isFile) { "queue must be a regular file" }
        val raw = path.inputStream().use { input ->
            val out = ByteArrayOutputStream()
            val buffer = ByteArray(4096)
            while (true) {
                val n = input.read(buffer)
                if (n < 0) break
                check(out.size() + n <= MAX_BYTES + 65536) { "queue file too large" }
                out.write(buffer,0,n)
            }
            JSONObject(out.toString("UTF-8"))
        }
        check(raw.getInt("version") == 1 && raw.getString("endpoint") == endpoint &&
            raw.getString("tenant_id") == options.tenantId && raw.getString("queue_key") == options.queueKey) {
            "queue belongs to another endpoint, tenant or queue key"
        }
        val arr = raw.getJSONArray("events")
        val session = if (raw.isNull("session_id")) null else raw.getString("session_id")
        val dropped = raw.getLong("dropped")
        val notBefore = raw.getLong("not_before")
        check(dropped >= 0 && notBefore >= 0) { "invalid queue state" }
        return State(session, (0 until arr.length()).map { arr.getJSONObject(it) }, dropped, notBefore)
    }

    // Same-directory private temporary file, fsync data, then replace.
    // No directory fsync or multi-process locking guarantee is made.
    private fun save(next: State) {
        val raw = JSONObject().put("version",1).put("endpoint",endpoint)
            .put("tenant_id",options.tenantId).put("queue_key",options.queueKey)
            .put("session_id",next.sessionId ?: JSONObject.NULL)
            .put("events",JSONArray().also { arr -> next.events.forEach { arr.put(it) } })
            .put("dropped",next.dropped).put("not_before",next.notBefore)
            .toString().toByteArray(Charsets.UTF_8)
        check(raw.size <= MAX_BYTES + 65536) { "queue file too large" }
        val temp = File.createTempFile(".eye-queue-", ".tmp",path.parentFile)
        try {
            FileOutputStream(temp).use { output -> output.write(raw); output.fd.sync() }
            if (!temp.renameTo(path)) throw IOException("cannot replace durable queue")
            state = next
        } finally { temp.delete() }
    }

    private fun checkOpen() = check(!closed) { "durable client closed" }
    private fun bytes(event: JSONObject) = event.toString().toByteArray(Charsets.UTF_8).size

    private fun bound(events: List<JSONObject>): List<JSONObject> {
        val timestamp = now()
        val fresh = events.filter { timestamp - it.getLong("client_ts") < options.maxEventAgeMs }
            .takeLast(options.maxBufferSize)
        var used = 2
        var start = fresh.size
        while (start > 0) {
            val size = bytes(fresh[start - 1]) + if (start == fresh.size) 0 else 1
            if (used + size > options.maxQueueBytes) break
            used += size
            start--
        }
        return fresh.subList(start, fresh.size)
    }

    private fun prune() {
        val kept = bound(state.events)
        if (kept.size != state.events.size) save(state.copy(events=kept,dropped=state.dropped+state.events.size-kept.size))
    }

    @Synchronized fun ensureSession(forceNew: Boolean = false): String {
        checkOpen()
        prune()
        if (!forceNew) state.sessionId?.let { return it }
        val response = post("/sessions", JSONObject().put("tenant_id",options.tenantId)
            .put("device",JSONObject().put("runtime","android-durable")))
        check(response.status in 200..299) { "session creation failed: HTTP ${response.status}" }
        val body = JSONObject(response.body ?: error("invalid session response"))
        val id = body.opt("session_id") ?: body.opt("ID") ?: body.opt("id")
        check(id is String && id.isNotBlank()) { "session creation returned no id" }
        save(state.copy(sessionId=id))
        return id
    }

    @Synchronized fun track(name: String, payload: JSONObject = JSONObject(), dims: JSONObject = JSONObject()) {
        checkOpen()
        require(name.isNotBlank()) { "event name required" }
        val sid = state.sessionId ?: error("call ensureSession first")
        val event = JSONObject().put("event_id",UUID.randomUUID().toString()).put("session_id",sid)
            .put("event_name",name).put("client_ts",now())
            .put("payload",JSONObject(payload.toString())).put("dims",JSONObject(dims.toString()))
        val fits = bytes(event) + 2 <= options.maxQueueBytes
        val kept = bound(if (fits) state.events + event else state.events)
        save(state.copy(events=kept,dropped=state.dropped+state.events.size+1-kept.size))
    }

    @Synchronized fun flush(): Int {
        checkOpen()
        prune()
        var total = 0
        while (state.events.isNotEmpty()) {
            if (now() < state.notBefore) throw DurableRetryDeferredException(state.notBefore)
            val chunk = ReceiptReconciler.chunks(state.events).first()
            var notBefore = state.notBefore
            val confirmed = try {
                ReceiptReconciler.confirmed(chunk) { route, body ->
                    post(route,body).also { response ->
                        if (response.status in TRANSIENT) {
                            notBefore = maxOf(notBefore, retryAfterDeadline(response.retryAfter,now()))
                        }
                    }
                }
            } catch (error: Exception) {
                if (notBefore != state.notBefore) save(state.copy(notBefore=notBefore))
                throw error
            }
            val pending = chunk.filterNot { it.getString("event_id") in confirmed }
            save(state.copy(events=pending+state.events.drop(chunk.size),notBefore=notBefore))
            total += confirmed.size
            check(pending.isEmpty()) { "${pending.size} event(s) not confirmed; retained for retry" }
            prune()
        }
        return total
    }

    @Synchronized fun diagnostics(): DurableEyeDiagnostics {
        checkOpen()
        prune()
        return DurableEyeDiagnostics(state.sessionId,state.events.size,state.dropped,state.notBefore)
    }

    @Synchronized fun clearQueue() {
        checkOpen()
        save(State())
    }

    private var replayExecutor: java.util.concurrent.ScheduledExecutorService? = null

    /** Immediate and periodic delivery on a private worker. Closing the
     * returned handle stops future attempts; an active request may finish. */
    @Synchronized fun startAutoReplay(intervalMs: Long = 5000, onError: (Exception) -> Unit = {}): Closeable {
        checkOpen()
        require(intervalMs in 1000L..3600000L) { "invalid replay interval" }
        check(replayExecutor == null) { "automatic replay already running" }
        val executor = java.util.concurrent.Executors.newSingleThreadScheduledExecutor { task ->
            Thread(task, "eye-durable-replay").apply { isDaemon = true }
        }
        replayExecutor = executor
        executor.scheduleWithFixedDelay({
            try {
                synchronized(this) {
                    if (replayExecutor === executor && !closed) flush()
                }
            } catch (error: Exception) {
                try { onError(error) } catch (_: Exception) { /* observer must not stop replay */ }
            }
        }, 0, intervalMs, java.util.concurrent.TimeUnit.MILLISECONDS)
        return Closeable {
            synchronized(this) {
                if (replayExecutor === executor) replayExecutor = null
                executor.shutdown()
            }
        }
    }

    @Synchronized override fun close() {
        if (!closed) {
            closed = true
            replayExecutor?.shutdown()
            replayExecutor = null
            synchronized(paths) { paths.remove(path.path) }
        }
    }

    companion object {
        private const val MAX_BYTES = 16 * 1024 * 1024
        private val paths = mutableSetOf<String>()
        private val TRANSIENT = setOf(408,429,500,502,503,504)

        private fun keyHash(key: String) = MessageDigest.getInstance("SHA-256")
            .digest(key.toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it.toInt() and 0xff) }

        private fun retryAfterDeadline(header: String?, now: Long): Long {
            val value = header?.trim().orEmpty()
            if (value.isEmpty()) return 0
            if (value.all { it in '0'..'9' }) {
                val seconds = minOf(value.toLongOrNull() ?: 86400L,86400L)
                return now + seconds * 1000
            }
            val parser = SimpleDateFormat("EEE, dd MMM yyyy HH:mm:ss 'GMT'", Locale.US).apply {
                timeZone = TimeZone.getTimeZone("GMT")
                isLenient = false
            }
            val pos = java.text.ParsePosition(0)
            val date: Date = parser.parse(value,pos) ?: return 0
            return if (pos.index == value.length && date.time > now) date.time else 0
        }
    }
}
