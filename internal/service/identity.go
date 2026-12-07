package service

import "strings"

func identityPIISuppressed(fields []string) bool {
	for _,field:=range fields {
		switch strings.ToLower(strings.TrimSpace(field)) {
		case "user_id","userid":
			return true
		}
	}
	return false
}

// UserIDWithPIIPolicy keeps canonical identity storage consistent with JSON redaction.
func UserIDWithPIIPolicy(value string, fields []string) string {
	if identityPIISuppressed(fields) { return "" }
	value = strings.TrimSpace(value)
	if value == "[REDACTED]" { return "" }
	return value
}

func eventUserID(event map[string]any) string {
	for _,source:=range []map[string]any{event,eventDimensions(event)} {
		for _,key:=range []string{"user_id","userId"} {
			if value,ok:=source[key].(string);ok {
				value=UserIDWithPIIPolicy(value,nil)
				// Stored redaction placeholders are never actual identities,
				// including when an older event is replayed under a new policy.
				if value!=""&&value!="[REDACTED]" {return value}
			}
		}
	}
	return ""
}

func eventDimensions(event map[string]any) map[string]any {
	dims,_:=event["dims"].(map[string]any)
	return dims
}
