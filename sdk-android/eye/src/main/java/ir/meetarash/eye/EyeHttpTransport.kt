package ir.meetarash.eye

import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.net.HttpURLConnection
import java.net.URL

internal fun postEyeJson(endpoint: String, apiKey: String, path: String, body: JSONObject, method: String, receipt: Boolean = false): EyeHttpResponse {
    val connection = (URL(endpoint.trimEnd('/') + path).openConnection() as HttpURLConnection)
    try {
        connection.instanceFollowRedirects = false
        connection.requestMethod = method
        connection.connectTimeout = 10000
        connection.readTimeout = 10000
        connection.setRequestProperty("content-type", "application/json")
        connection.setRequestProperty("x-api-key", apiKey)
        connection.doOutput = true
        connection.outputStream.use { it.write(body.toString().toByteArray(Charsets.UTF_8)) }
        val status = connection.responseCode
        val retryAfter = connection.getHeaderField("Retry-After")
        if (receipt && status != 200) return EyeHttpResponse(status, "", retryAfter)
        val stream = if (status in 200..299) connection.inputStream else connection.errorStream
        val text = stream?.use { input ->
            val out = ByteArrayOutputStream()
            val bytes = ByteArray(4096)
            while (true) {
                val count = input.read(bytes)
                if (count < 0) break
                if (out.size() + count > ReceiptReconciler.MAX_BYTES) return EyeHttpResponse(status, null, retryAfter)
                out.write(bytes, 0, count)
            }
            out.toString("UTF-8")
        }.orEmpty()
        return EyeHttpResponse(status, text, retryAfter)
    } finally { connection.disconnect() }
}
