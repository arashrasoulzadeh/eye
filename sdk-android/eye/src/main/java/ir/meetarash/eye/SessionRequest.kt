package ir.meetarash.eye

import org.json.JSONObject

internal fun sessionRequestBody(tenantId: String, field: String, value: String, collectDeviceInfo: Boolean): JSONObject =
    JSONObject().put("tenant_id", tenantId)
        .put("device", if (collectDeviceInfo) JSONObject().put(field,value) else JSONObject())

// Preserve already-scoped receipt keys; legacy unscoped IDs cannot establish ownership.
internal fun memorySessionKey(options: EyeOptions): String {
    val scope = JSONObject().put("endpoint", options.endpoint.trimEnd('/')).put("tenant", options.tenantId).toString()
    return (if (options.receiptAwareFlush) "receipt:" else "legacy:v2:") + scope
}

// Called on the client's serial executor. Recheck after queued work starts,
// since a preceding session request may already have populated the cache.
internal fun resolveMemorySession(cached: () -> String?, create: () -> String, persist: (String) -> Unit): String {
    cached()?.let { return it }
    val id = create()
    require(id.isNotBlank()) { "session response did not contain ID" }
    persist(id)
    return id
}
