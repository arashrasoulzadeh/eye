package ir.meetarash.eye

import java.util.concurrent.Executors
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import kotlin.test.assertFailsWith

class SessionCreationTest {
    @Test fun queuedRequestsReuseFirstSuccessfulSession() {
        val executor = Executors.newSingleThreadExecutor()
        val entered = CountDownLatch(1)
        val release = CountDownLatch(1)
        var cached: String? = null
        var requests = 0
        fun create(): String = resolveMemorySession(
            cached = { cached }, create = {
                requests++
                entered.countDown()
                check(release.await(3, TimeUnit.SECONDS))
                "session"
            }, persist = { cached = it })
        try {
            val first = executor.submit<String> { create() }
            assertTrue(entered.await(3, TimeUnit.SECONDS))
            val second = executor.submit<String> { create() }
            release.countDown()
            assertEquals("session", first.get(3, TimeUnit.SECONDS))
            assertEquals("session", second.get(3, TimeUnit.SECONDS))
            assertEquals(1, requests)
        } finally { release.countDown(); executor.shutdownNow() }
    }

    @Test fun failedCreationDoesNotCacheAndNextCallCanRetry() {
        var cached: String? = null
        assertFailsWith<IllegalStateException> {
            resolveMemorySession({ cached }, { error("failed") }, { cached = it })
        }
        assertEquals(null, cached)
        assertEquals("next", resolveMemorySession({ cached }, { "next" }, { cached = it }))
        assertEquals("next", cached)
    }
}
