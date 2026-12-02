package ir.meetarash.eye

import com.sun.net.httpserver.HttpServer
import org.json.JSONObject
import java.io.File
import java.net.InetSocketAddress
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class RedirectPolicyTest {
    @Test fun noCredentialedRedirects() {
        val destination = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val origin = HttpServer.create(InetSocketAddress("127.0.0.1", 0), 0)
        val received = AtomicInteger(0)
        val status = AtomicInteger(302)
        val route = AtomicReference("/sessions")
        fun respond(exchange: com.sun.net.httpserver.HttpExchange, code: Int, body: String) {
            exchange.requestBody.use { it.readBytes() }
            val bytes = body.toByteArray(Charsets.UTF_8)
            exchange.sendResponseHeaders(code, if(bytes.isEmpty()) -1 else bytes.size.toLong())
            exchange.responseBody.use { if(bytes.isNotEmpty()) it.write(bytes) }
        }
        destination.createContext("/") { exchange ->
            received.incrementAndGet()
            respond(exchange,200,"{\"ID\":\"foreign\",\"accepted\":1,\"rejected\":0}")
        }
        origin.createContext("/") { exchange ->
            val path = exchange.requestURI.path
            if (path == route.get()) {
                exchange.responseHeaders.set("Location","http://127.0.0.1:${destination.address.port}/destination")
                respond(exchange,status.get(),"")
            } else respond(exchange,200,if(path=="/sessions") "{\"ID\":\"s\"}" else "{\"accepted\":0,\"rejected\":1}")
        }
        val directory = Files.createTempDirectory("eye-redirects").toFile()
        destination.start(); origin.start()
        try {
            val endpoint = "http://127.0.0.1:${origin.address.port}"
            val key = "fixture-key"
            for (code in listOf(301,302,303,307,308)) {
                status.set(code)
                route.set("/sessions")
                val options = DurableEyeOptions(endpoint,key,"tenant")
                DurableEyeClient(options, File(directory,"$code.json"), { path,body ->
                    postEyeJson(endpoint,key,path,body,"POST",path!="/sessions")
                }).use { client ->
                    assertFailsWith<IllegalStateException> { client.ensureSession() }
                    route.set("/ingest")
                    assertEquals("s",client.ensureSession())
                    client.track("event")
                    assertFailsWith<IllegalStateException> { client.flush() }
                    assertEquals(1,client.diagnostics().queuedEvents)
                    route.set("/ingest/receipts")
                    assertFailsWith<IllegalStateException> { client.flush() }
                    assertEquals(1,client.diagnostics().queuedEvents)
                    // Shared legacy transport also returns the original redirect.
                    route.set("/ingest")
                    assertEquals(code,postEyeJson(endpoint,key,"/ingest",JSONObject(),"POST").status)
                }
            }
            assertEquals(0,received.get())
        } finally {
            origin.stop(0); destination.stop(0); directory.deleteRecursively()
        }
    }
}
