package ir.meetarash.eye

import org.json.JSONArray
import org.json.JSONObject
import kotlin.test.Test
import kotlin.test.assertEquals

class EventSnapshotTest {
    @Test fun queuedEventDoesNotAliasCallerPayloadOrDimensions() {
        val payload = JSONObject().put("nested", JSONObject().put("value", "original"))
        val dims = JSONObject().put("nested", JSONArray().put("original"))
        val event = JSONObject().put("event_id", "a").put("session_id", "s")
            .put("event_name", "legacy").put("payload", payload).put("dims", dims)
        val snapshot = snapshotEvent(event)
        payload.getJSONObject("nested").put("value", "changed")
        dims.getJSONArray("nested").put(0, "changed")
        event.put("event_id", "changed")
        val wire = ReceiptReconciler.body(listOf(snapshot)).getJSONArray("events").getJSONObject(0)
        assertEquals("a", wire.getString("event_id"))
        assertEquals("original", wire.getJSONObject("payload").getJSONObject("nested").getString("value"))
        assertEquals("original", wire.getJSONObject("dims").getJSONArray("nested").getString(0))
    }
}
