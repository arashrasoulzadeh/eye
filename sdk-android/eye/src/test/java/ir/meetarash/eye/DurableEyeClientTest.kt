package ir.meetarash.eye

import org.json.JSONObject
import org.json.JSONArray
import java.io.File
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue
import kotlin.test.assertFalse

class DurableEyeClientTest {
    private fun tempDir() = java.nio.file.Files.createTempDirectory("eye-queue-test").toFile()
    private fun options() = DurableEyeOptions("https://example.invalid", "secret-key", "tenant", maxQueueBytes = 1000)
    private fun json(body: JSONObject, status: Int = 200) = EyeHttpResponse(status, body.toString())
    private fun events(body: JSONObject): List<JSONObject> {
        val array = body.getJSONArray("events")
        return (0 until array.length()).map { array.getJSONObject(it) }
    }

    @Test fun sessionMetadataPrivacyOptions() {
        val dir = tempDir()
        try {
            for (enabled in listOf(false,true)) {
                val memory = sessionRequestBody("tenant","platform","android",enabled)
                assertEquals("tenant",memory.getString("tenant_id"))
                assertEquals(if (enabled) "android" else "",memory.getJSONObject("device").optString("platform"))
                var calls = 0
                val post: (String,JSONObject)->EyeHttpResponse = { route,body ->
                    calls++
                    assertEquals("/sessions",route)
                    assertEquals("tenant",body.getString("tenant_id"))
                    val device = body.getJSONObject("device")
                    assertEquals(if (enabled) 1 else 0,device.length())
                    assertEquals(if (enabled) "android-durable" else "",device.optString("runtime"))
                    json(JSONObject().put("ID","s"))
                }
                DurableEyeClient(options().copy(collectDeviceInfo=enabled),File(dir,"privacy-$enabled.json"),post).use { client ->
                    assertEquals("s",client.ensureSession())
                    assertEquals("s",client.ensureSession())
                    assertEquals(1,calls)
                }
            }
        } finally { dir.deleteRecursively() }
    }

    @Test fun automaticReplayDeliversPersistedEvents() {
        val dir = tempDir()
        try {
            val file = File(dir,"queue.json")
            val delivered = java.util.concurrent.CountDownLatch(1)
            val post: (String, JSONObject) -> EyeHttpResponse = { route, body ->
                if (route == "/sessions") json(JSONObject().put("ID","s"))
                else {
                    delivered.countDown()
                    json(JSONObject().put("accepted",events(body).size).put("rejected",0))
                }
            }
            DurableEyeClient(options(),file,post).use { client ->
                client.ensureSession()
                client.track("startup")
            }
            DurableEyeClient(options(),file,post).use { client ->
                client.startAutoReplay(1000).use {
                    assertTrue(delivered.await(5,java.util.concurrent.TimeUnit.SECONDS))
                    assertEquals(0,client.diagnostics().queuedEvents)
                }
            }
        } finally { dir.deleteRecursively() }
    }

    @Test fun scheduledAndManualFlushShareOneAdmission() {
        val dir = tempDir()
        val entered = java.util.concurrent.CountDownLatch(1)
        val release = java.util.concurrent.CountDownLatch(1)
        val executor = java.util.concurrent.Executors.newSingleThreadExecutor()
        val names = mutableListOf<String>()
        try {
            val post: (String, JSONObject) -> EyeHttpResponse = { route, body ->
                if (route == "/sessions") json(JSONObject().put("ID","s"))
                else {
                    val batch = events(body)
                    names.addAll(batch.map { it.getString("event_name") })
                    if (names.size == 1) {
                        entered.countDown()
                        check(release.await(5, java.util.concurrent.TimeUnit.SECONDS))
                    }
                    json(JSONObject().put("accepted",batch.size).put("rejected",0))
                }
            }
            DurableEyeClient(options(),File(dir,"queue.json"),post).use { client ->
                client.ensureSession()
                client.track("first")
                client.startAutoReplay(3600000).use {
                    try {
                        assertTrue(entered.await(5,java.util.concurrent.TimeUnit.SECONDS))
                        val manualStarted=java.util.concurrent.CountDownLatch(1)
                        val manual=executor.submit<Int> {
                            manualStarted.countDown()
                            client.flush()
                        }
                        assertTrue(manualStarted.await(5,java.util.concurrent.TimeUnit.SECONDS))
                        release.countDown()
                        assertEquals(0,manual.get(5,java.util.concurrent.TimeUnit.SECONDS))
                    } finally { release.countDown() }
                }
                client.track("second")
                assertEquals(1,client.flush())
                assertEquals(0,client.diagnostics().queuedEvents)
                assertEquals(listOf("first","second"),names)
            }
        } finally {
            release.countDown()
            executor.shutdownNow()
            dir.deleteRecursively()
        }
    }

    @Test fun replayKeepsOnlyUnconfirmedOriginalEventsAfterReopen() {
        val dir = tempDir()
        try {
            val file = File(dir,"queue.json")
            val sent = mutableListOf<List<String>>()
            var admittedId = ""
            var sessions = 0
            val post: (String, JSONObject) -> EyeHttpResponse = { route, body ->
                when(route) {
                    "/sessions" -> { sessions++; json(JSONObject().put("ID","s")) }
                    "/ingest/receipts" -> json(JSONObject().put("admitted_event_ids",JSONArray().put(admittedId)))
                    else -> {
                        val batch = events(body)
                        sent.add(batch.map { it.toString() })
                        if(sent.size==1) {
                            admittedId=batch[1].getString("event_id")
                            json(JSONObject().put("accepted",1).put("rejected",2))
                        } else json(JSONObject().put("accepted",batch.size).put("rejected",0))
                    }
                }
            }
            DurableEyeClient(options(),file,post).use { client ->
                assertEquals("s",client.ensureSession())
                val payload = JSONObject().put("nested",JSONObject().put("value","original"))
                client.track("a",payload)
                payload.getJSONObject("nested").put("value","mutated")
                client.track("b")
                client.track("c")
                assertFailsWith<IllegalStateException>{client.flush()}
                assertEquals(2,client.diagnostics().queuedEvents)
                assertFalse(file.readText().contains("secret-key"))
            }
            DurableEyeClient(options(),file,post).use { client ->
                assertEquals("s",client.ensureSession())
                assertEquals(1,sessions)
                assertEquals(2,client.flush())
                assertEquals(listOf(sent[0][0],sent[0][2]),sent[1])
                assertTrue(sent[0][0].contains("original"))
                assertFalse(sent[0][0].contains("mutated"))
                assertEquals(0,client.diagnostics().queuedEvents)
            }
        } finally { dir.deleteRecursively() }
    }

    @Test fun quotaExpiryClearAndOwnership() {
        val dir=tempDir()
        try {
            val file=File(dir,"queue.json")
            var now=1000L
            val post: (String,JSONObject)->EyeHttpResponse = { _,_->json(JSONObject().put("ID","s")) }
            val opts=options().copy(maxEventAgeMs=100)
            DurableEyeClient(opts,file,post,{now}).use { client ->
                assertFailsWith<IllegalStateException>{DurableEyeClient(opts,file,post,{now})}
                client.ensureSession()
                client.track("small")
                client.track("huge",JSONObject().put("text","界".repeat(1000)))
                assertEquals(1,client.diagnostics().queuedEvents)
                assertEquals(1L,client.diagnostics().droppedEvents)
            }
            assertFailsWith<IllegalStateException>{DurableEyeClient(opts.copy(tenantId="other"),file,post,{now})}
            now+=100
            DurableEyeClient(opts,file,post,{now}).use { client ->
                assertEquals(0,client.flush())
                assertEquals(2L,client.diagnostics().droppedEvents)
                client.clearQueue()
                assertEquals(null,client.diagnostics().sessionId)
                assertEquals(0L,client.diagnostics().droppedEvents)
            }
            assertFailsWith<IllegalStateException>{DurableEyeClient(opts.copy(endpoint="https://other.invalid"),file,post,{now})}
        } finally {dir.deleteRecursively()}
    }

    @Test fun failedStorageWriteDoesNotAdvanceInMemoryQueue() {
        val dir=tempDir()
        try {
            val file=File(dir,"queue.json")
            val post: (String,JSONObject)->EyeHttpResponse = {_,_->json(JSONObject().put("ID","s"))}
            DurableEyeClient(options(),file,post).use {client->
                client.ensureSession()
                client.track("first")
                // Replacing the destination with a directory makes atomic replacement fail.
                assertTrue(file.delete())
                assertTrue(file.mkdir())
                assertFailsWith<java.io.IOException>{client.track("second")}
                assertEquals(1,client.diagnostics().queuedEvents)
            }
        } finally {dir.deleteRecursively()}
    }

    @Test fun retryAfterSurvivesReopeningQueue() {
        val dir=tempDir()
        try {
            val file=File(dir,"queue.json")
            var admissions=0
            val post: (String,JSONObject)->EyeHttpResponse={route,_->
                when(route){
                    "/sessions"->json(JSONObject().put("ID","s"))
                    "/ingest/receipts"->json(JSONObject().put("admitted_event_ids",JSONArray()))
                    else->{admissions++;EyeHttpResponse(429,"","60")}
                }
            }
            DurableEyeClient(options(),file,post,{1000L}).use{client->
                client.ensureSession();client.track("a")
                assertFailsWith<IllegalStateException>{client.flush()}
                assertEquals(61000L,client.diagnostics().notBeforeMs)
            }
            DurableEyeClient(options(),file,post,{2000L}).use{client->
                assertFailsWith<DurableRetryDeferredException>{client.flush()}
                assertEquals(1,admissions)
            }
        } finally {dir.deleteRecursively()}
    }
}
