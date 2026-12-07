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
