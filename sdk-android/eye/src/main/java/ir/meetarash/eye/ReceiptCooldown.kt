package ir.meetarash.eye

import java.text.ParsePosition
import java.text.SimpleDateFormat
import java.util.Locale
import java.util.TimeZone

class ReceiptRetryDeferredException(val notBeforeMs: Long) :
    IllegalStateException("receipt admission deferred until epoch ms $notBeforeMs")

internal fun retryAfterDeadline(header: String?, now: Long): Long {
    val value = header?.trim().orEmpty()
    if (value.isEmpty()) return 0
    if (value.all { it in '0'..'9' }) {
        val seconds = minOf(value.toLongOrNull() ?: 86400L, 86400L)
        return now + seconds * 1000
    }
    val parser = SimpleDateFormat("EEE, dd MMM yyyy HH:mm:ss 'GMT'", Locale.US).apply {
        timeZone = TimeZone.getTimeZone("GMT")
        isLenient = false
    }
    val pos = ParsePosition(0)
    val date = parser.parse(value, pos) ?: return 0
    return if (pos.index == value.length && date.time > now) date.time else 0
}

/** Admission only; the current membership lookup remains permitted. */
internal class ReceiptCooldown(private val now: () -> Long = System::currentTimeMillis) {
    @Volatile var notBeforeMs: Long = 0
        private set

    @Synchronized fun observe(response: EyeHttpResponse) {
        if (response.status in ReceiptReconciler.transient) {
            notBeforeMs = maxOf(notBeforeMs, retryAfterDeadline(response.retryAfter, now()))
        }
    }

    fun deferred(): Boolean = now() < notBeforeMs
    fun checkAdmission() {
        val deadline = notBeforeMs
        if (now() < deadline) throw ReceiptRetryDeferredException(deadline)
    }
}
