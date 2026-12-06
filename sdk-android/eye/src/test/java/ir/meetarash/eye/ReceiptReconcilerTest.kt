package ir.meetarash.eye

import org.json.JSONArray
import org.json.JSONObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class ReceiptReconcilerTest {
    private fun event(id: String, session: String = "s") = JSONObject()
        .put("event_id", id).put("session_id", session).put("event_name", "purchase")
        .put("payload", JSONObject().put("nested", JSONArray().put("original")))
    private fun response(status: Int, json: String = "") = EyeHttpResponse(status, json)

    @Test fun partialReceiptConfirmsOnlyOriginalIDsAndSendsJSONObjects() {
        val batch = listOf(event("a"), event("b"), event("c"))
        val sent = mutableListOf<String>()
        val confirmed = ReceiptReconciler.confirmed(batch) { route, body ->
            sent.add(route)
            val events = body.getJSONArray("events")
            if (route == "/ingest") {
                assertEquals("a", events.getJSONObject(0).getString("event_id"))
                assertEquals("original", events.getJSONObject(0).getJSONObject("payload").getJSONArray("nested").getString(0))
                response(200, """{"accepted":1,"rejected":2}""")
            } else {
                assertEquals(listOf("a","b","c"), (0 until events.length()).map { events.getJSONObject(it).getString("event_id") })
                assertTrue(!events.getJSONObject(0).has("payload"))
                response(200, """{"admitted_event_ids":["b"]}""")
            }
        }
        assertEquals(setOf("b"), confirmed)
        assertEquals(listOf("/ingest","/ingest/receipts"), sent)
        assertEquals(listOf("a","c"), batch.filterNot { confirmed.contains(it.getString("event_id")) }.map { it.getString("event_id") })
    }

    @Test fun invalidMembershipFailsClosed() {
        for (body in listOf("{}", """{"admitted_event_ids":null}""", """{"admitted_event_ids":["foreign"]}""", """{"admitted_event_ids":["a","a"]}""")) {
            assertFailsWith<IllegalStateException> {
                ReceiptReconciler.confirmed(listOf(event("a"))) { route, _ ->
                    if (route == "/ingest") response(503) else response(200, body)
                }
            }
        }
    }

    @Test fun permanentErrorsSkipLookup() {
        val calls = mutableListOf<String>()
        assertFailsWith<IllegalStateException> {
            ReceiptReconciler.confirmed(listOf(event("a"))) { route, _ ->
                calls.add(route)
                response(401)
            }
        }
        assertEquals(listOf("/ingest"), calls)
    }

    @Test fun transportAmbiguityCanBeConfirmedAndChunksRespectSession() {
        val confirmed = ReceiptReconciler.confirmed(listOf(event("a"))) { route, _ ->
            if (route == "/ingest") throw java.io.IOException("disconnect")
            response(200, """{"admitted_event_ids":["a"]}""")
        }
        assertEquals(setOf("a"), confirmed)
        val events = (0..100).map { event(it.toString()) } + listOf(event("b","other"))
        assertEquals(listOf(100,1,1), ReceiptReconciler.chunks(events).map { it.size })
    }

    @Test fun retryAfterDefersLaterAdmissionsButAllowsCurrentLookup() {
        var now = 1000L
        val cooldown = ReceiptCooldown { now }
        val calls = mutableListOf<String>()
        val batch = listOf(event("a"))
        val confirmed = ReceiptReconciler.confirmed(batch) { route, _ ->
            calls.add(route)
            val reply = if (route == "/ingest") EyeHttpResponse(429,"","60")
                else response(200, """{"admitted_event_ids":["a"]}""")
            cooldown.observe(reply)
            reply
        }
        assertEquals(setOf("a"),confirmed)
        assertEquals(listOf("/ingest","/ingest/receipts"),calls)
        assertEquals(61000L,cooldown.notBeforeMs)
        val failure = assertFailsWith<ReceiptRetryDeferredException> { cooldown.checkAdmission() }
        assertEquals(61000L,failure.notBeforeMs)
        cooldown.observe(EyeHttpResponse(503,"","1"))
        assertEquals(61000L,cooldown.notBeforeMs)
        cooldown.observe(EyeHttpResponse(401,"","999999"))
        assertEquals(61000L,cooldown.notBeforeMs)
        now = 61000L
        cooldown.checkAdmission()
        cooldown.observe(EyeHttpResponse(503,"","999999999999999999999999"))
        assertEquals(now+86400000L,cooldown.notBeforeMs)
    }
}
