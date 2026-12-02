package ir.meetarash.eye

import org.json.JSONObject
import java.io.File
import java.io.BufferedInputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicReference
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith

class RedirectPolicyTest {
    // Use only Android-compatible java.net classes on the JVM test classpath.
    private class Loopback(private val respond: (String) -> Pair<Int, String>, private val location: () -> String = { "" }) : java.io.Closeable {
        private val listener = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        val port = listener.localPort
        private val failure = AtomicReference<Throwable?>(null)
        private val worker = thread(isDaemon = true) {
            try {
                while (!listener.isClosed) {
                    listener.accept().use { socket ->
                        socket.soTimeout = 5000
                        val input = BufferedInputStream(socket.getInputStream())
                        fun line(): String {
                            val buffer = java.io.ByteArrayOutputStream()
                            while (true) {
                                val b = input.read()
                                if (b == -1 || b == 10) break
                                if (buffer.size() >= 8192) error("fixture header too long")
                                if (b != 13) buffer.write(b)
                            }
                            return buffer.toString("US-ASCII")
                        }
                        val request = line()
                        if (request.isEmpty()) return@use
                        val path = request.split(" ")[1]
                        var length = 0
                        while (true) {
                            val header = line()
                            if (header.isEmpty()) break
                            if (header.startsWith("Content-Length:", ignoreCase = true)) length = header.substringAfter(':').trim().toInt()
                        }
                        repeat(length) { check(input.read() >= 0) }
                        val (code, body) = respond(path)
                        val bytes = body.toByteArray(Charsets.UTF_8)
                        val redirect = if (code in 300..399) "Location: ${location()}\r\n" else ""
                        val head = "HTTP/1.1 $code Fixture\r\nContent-Type: application/json\r\nContent-Length: ${bytes.size}\r\nConnection: close\r\n$redirect\r\n"
                        socket.getOutputStream().apply { write(head.toByteArray(Charsets.US_ASCII)); write(bytes); flush() }
                    }
                }
            } catch (e: Throwable) {
                if (!listener.isClosed) failure.set(e)
            }
        }
        override fun close() {
            listener.close()
            worker.join(6000)
            check(!worker.isAlive) { "fixture did not stop" }
            failure.get()?.let { throw AssertionError("fixture failed", it) }
        }
    }

    @Test fun noCredentialedRedirects() {
        val received = AtomicInteger(0)
        val status = AtomicInteger(302)
        val route = AtomicReference("/sessions")
        val directory = Files.createTempDirectory("eye-redirects").toFile()
        try {
            Loopback({ received.incrementAndGet(); 200 to "{\"ID\":\"foreign\",\"accepted\":1,\"rejected\":0}" }).use { destination ->
                Loopback({ path ->
                    if (path == route.get()) status.get() to ""
                    else 200 to if(path=="/sessions") "{\"ID\":\"s\"}" else "{\"accepted\":0,\"rejected\":1}"
                }, { "http://127.0.0.1:${destination.port}/destination" }).use { origin ->
                    val endpoint = "http://127.0.0.1:${origin.port}"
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
                            route.set("/ingest")
                            assertEquals(code,postEyeJson(endpoint,key,"/ingest",JSONObject(),"POST").status)
                        }
                    }
                    assertEquals(0,received.get())
                }
            }
        } finally { directory.deleteRecursively() }
    }
}
