package ir.meetarash.eye

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals

class SessionCacheTest {
    @Test fun memorySessionCacheSeparatesCollectorsAndTenantsInBothModes() {
        for (receipt in listOf(false,true)) {
            val a = EyeOptions("https://a.example", "key", "t1", receiptAwareFlush=receipt)
            val key = memorySessionKey(a)
            assertNotEquals(key, memorySessionKey(a.copy(endpoint="https://b.example")))
            assertNotEquals(key, memorySessionKey(a.copy(tenantId="t2")))
            assertNotEquals("t1:session", key)
            assertEquals(key, memorySessionKey(a.copy(apiKey="rotated")))
            assertEquals(key, memorySessionKey(a.copy(endpoint="https://a.example/")))
            assertNotEquals(key,memorySessionKey(a.copy(receiptAwareFlush=!receipt)))
        }
        // Existing scoped receipt-mode entries remain readable after upgrade.
        assertEquals("receipt:" + org.json.JSONObject().put("endpoint","https://a.example").put("tenant","t1").toString(),
            memorySessionKey(EyeOptions("https://a.example","key","t1",receiptAwareFlush=true)))
    }
}
