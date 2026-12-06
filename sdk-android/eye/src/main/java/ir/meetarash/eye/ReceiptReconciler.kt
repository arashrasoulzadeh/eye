package ir.meetarash.eye

import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException

internal data class EyeHttpResponse(val status: Int, val body: String?, val retryAfter: String? = null)

// Freeze nested JSON at admission to either in-memory delivery mode.
internal fun snapshotEvent(event: JSONObject): JSONObject =
    JSONObject(checkNotNull(event.toString()) { "invalid event JSON" })

internal object ReceiptReconciler {
    const val MAX_BYTES = 64 * 1024
    internal val transient = setOf(408, 429, 500, 502, 503, 504)

    fun body(events: List<JSONObject>): JSONObject {
        val array = JSONArray()
        events.forEach { array.put(it) }
        return JSONObject().put("events", array)
    }

    fun chunks(events: List<JSONObject>): List<List<JSONObject>> {
        val result = mutableListOf<List<JSONObject>>()
        var start = 0
        while (start < events.size) {
            var end = start + 1
            val session = events[start].getString("session_id")
            while (end < events.size && end - start < 100 && events[end].getString("session_id") == session) end++
            result.add(events.subList(start, end))
            start = end
        }
        return result
    }

    private fun parsed(response: EyeHttpResponse): JSONObject? {
        val raw = response.body ?: return null
        if (raw.toByteArray(Charsets.UTF_8).size > MAX_BYTES) return null
        return runCatching { JSONObject(raw) }.getOrNull()
    }

    fun confirmed(events: List<JSONObject>, post: (String, JSONObject) -> EyeHttpResponse): Set<String> {
        val ids = mutableSetOf<String>()
        val identities = events.map {
            val id = it.opt("event_id")
            val session = it.opt("session_id")
            check(id is String && session is String && id.isNotEmpty() && session.isNotEmpty() &&
                id.toByteArray(Charsets.UTF_8).size <= 1024 && session.toByteArray(Charsets.UTF_8).size <= 1024 && ids.add(id)) {
                "invalid receipt lookup identities"
            }
            JSONObject().put("event_id", id).put("session_id", session)
        }
        val lookup = body(identities)
        check(lookup.toString().toByteArray(Charsets.UTF_8).size <= MAX_BYTES) { "receipt lookup request too large" }
        val admission = try { post("/ingest", body(events)) } catch (_: IOException) { null }
        if (admission != null) {
            if (admission.status == 200) {
                val counts = parsed(admission)
                val accepted = counts?.opt("accepted")
                val rejected = counts?.opt("rejected")
                if (accepted is Int && rejected is Int && accepted == events.size && rejected == 0) return ids
            } else {
                check(admission.status in transient) { "ingest failed: HTTP ${admission.status}" }
            }
        }
        val response = post("/ingest/receipts", lookup)
        check(response.status == 200) { "receipt lookup failed: HTTP ${response.status}" }
        val admitted = parsed(response)?.optJSONArray("admitted_event_ids") ?: error("invalid receipt lookup response")
        val confirmed = mutableSetOf<String>()
        for (i in 0 until admitted.length()) {
            val id = admitted.opt(i)
            check(id is String && id in ids && confirmed.add(id)) { "unexpected or duplicate receipt identity" }
        }
        return confirmed
    }
}
