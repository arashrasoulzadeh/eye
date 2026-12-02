package ir.meetarash.eye

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assume.assumeTrue
import java.io.File
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class RealApiRestartTest {
    @Test fun restartContract() {
        val phase = System.getenv("EYE_ANDROID_E2E_PHASE")
        assumeTrue("dedicated real API fixture required", phase != null)
        require(phase == "first" || phase == "second")
        fun env(name: String): String = requireNotNull(System.getenv(name))
        val endpoint = env("EYE_SDK_E2E_URL")
        require(endpoint == "http://127.0.0.1:18081")
        val key = env("EYE_SDK_E2E_KEY")
        val options = DurableEyeOptions(endpoint,key,env("EYE_SDK_E2E_TENANT"))
        val work = File(env("EYE_SDK_E2E_WORK"))
        val fixture = File(work,"android-original.json")
        var admissions = 0
        var lookups = 0
        var sessions = 0
        val transport: (String,JSONObject)->EyeHttpResponse = { route,body ->
            when(route) {
                "/sessions" -> {
                    sessions++
                    postEyeJson(endpoint,key,route,body,"POST")
                }
                "/ingest/receipts" -> {
                    lookups++
                    postEyeJson(endpoint,key,route,body,"POST",true)
                }
                "/ingest" -> {
                    admissions++
                    val batch = body.getJSONArray("events")
                    if(phase == "first") {
                        assertEquals(3,batch.length())
                        fixture.writeText(batch.toString())
                        val damaged = JSONObject(body.toString())
                        damaged.getJSONArray("events").getJSONObject(1).remove("event_name")
                        postEyeJson(endpoint,key,route,damaged,"POST",true)
                    } else {
                        val original = JSONArray(fixture.readText())
                        assertTrue(batch.similar(JSONArray().put(original.getJSONObject(1))),"replayed event changed")
                        val result = postEyeJson(endpoint,key,route,body,"POST",true)
                        assertEquals(200,result.status)
                        val counts = JSONObject(requireNotNull(result.body))
                        assertEquals(1,counts.getInt("accepted"))
                        assertEquals(0,counts.getInt("rejected"))
                        throw IOException("injected post-commit disconnect")
                    }
                }
                else -> error("unexpected route")
            }
        }
        DurableEyeClient(options,File(work,"android-queue.json"),transport).use { client ->
            if(phase == "first") {
                client.ensureSession()
                for(name in listOf("android-first","android-rejected","android-third")) {
                    client.track(name,JSONObject().put("marker",name))
                }
                val failure = assertFailsWith<IllegalStateException>{client.flush()}
                assertTrue(failure.message.orEmpty().contains("not confirmed"))
                assertEquals(1,client.diagnostics().queuedEvents)
                assertEquals(1,sessions)
            } else {
                val original = JSONArray(fixture.readText())
                assertEquals(original.getJSONObject(0).getString("session_id"),client.ensureSession())
                assertEquals(0,sessions)
                assertEquals(1,client.flush())
                assertEquals(0,client.diagnostics().queuedEvents)
            }
        }
        assertEquals(1,admissions)
        assertEquals(1,lookups)
    }
}
