package ir.meetarash.eye

import org.json.JSONObject

internal fun sessionRequestBody(tenantId: String, field: String, value: String, collectDeviceInfo: Boolean): JSONObject =
    JSONObject().put("tenant_id", tenantId)
        .put("device", if (collectDeviceInfo) JSONObject().put(field,value) else JSONObject())
