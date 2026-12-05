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

func eventUserID(event map[string]any) string {
	for _,source:=range []map[string]any{event,eventDimensions(event)} {
		for _,key:=range []string{"user_id","userId"} {
			if value,ok:=source[key].(string);ok {
				value=strings.TrimSpace(value)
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
