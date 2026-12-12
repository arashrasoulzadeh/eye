package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLegacyAuthRejectsRepeatedCredentialHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		base map[string]string
		repeated string
		values []string
	}{
		{"admin", "/admin", "", map[string]string{"x-admin-key":"admin"}, "x-admin-key", []string{"admin","wrong"}},
		{"role", "/admin", "", map[string]string{"x-admin-key":"admin"}, "x-admin-email", []string{"owner@example.test","viewer@example.test"}},
		{"role", "/admin", "", map[string]string{"x-admin-key":"admin"}, "x-admin-key", []string{"admin","admin"}},
		{"session", "/sessions", `{"tenant_id":"t"}`, map[string]string{"x-api-key":"client"}, "x-api-key", []string{"client","wrong"}},
		{"session", "/sessions", `{"tenant_id":"t"}`, map[string]string{"x-admin-key":"admin"}, "x-admin-key", []string{"admin","admin"}},
		{"session", "/sessions", `{"tenant_id":"t"}`, map[string]string{"x-admin-key":"admin"}, "x-api-key", []string{"client","wrong"}},
		{"session", "/sessions", `{"tenant_id":"t"}`, map[string]string{"x-admin-key":"admin"}, "x-admin-session", []string{"","other"}},
		{"ingest", "/ingest", `{"events":[{"session_id":"s"}]}`, map[string]string{"x-api-key":"client"}, "x-api-key", []string{"client","client"}},
		{"ingest", "/ingest", `{"events":[{"session_id":"s"}]}`, map[string]string{"x-admin-key":"admin"}, "x-admin-key", []string{"admin","wrong"}},
		{"ingest", "/ingest", `{"events":[{"session_id":"s"}]}`, map[string]string{"x-admin-key":"admin"}, "x-api-key", []string{"client","wrong"}},
		{"receipt", "/ingest/receipts", `{"events":[{"session_id":"s"}]}`, map[string]string{"x-api-key":"client"}, "x-api-key", []string{"client","wrong"}},
	} {
		t.Run(tc.name+"/"+tc.repeated+"/"+strings.Join(tc.values,"-"),func(t *testing.T) {
			authCalls, handled := 0,0
			next:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){ handled++; w.WriteHeader(204) })
			verify:=func(tenant,key string)bool{ authCalls++; return tenant=="t"&&key=="client" }
			bootstrap:=func(_ context.Context,sessions []string,key string)(string,bool){
				authCalls++; return "t",len(sessions)==1&&sessions[0]=="s"&&key=="client"
			}
			var h http.Handler
			switch tc.name {
			case "admin": h=AdminAuth("admin",next)
			case "role": h=AdminRoleAuth("admin",func(email string)(string,bool){authCalls++;return "owner",email=="owner@example.test"},[]string{"owner"},next)
			case "session": h=TenantOrAdminAuth("admin",verify,next)
			case "ingest": h=TenantIngestAuthWithBatch("admin",bootstrap,next)
			case "receipt": h=TenantIngestAuthWithBatch("",bootstrap,next)
			}
			req:=httptest.NewRequest(http.MethodPost,tc.path,strings.NewReader(tc.body))
			for k,v:=range tc.base { req.Header.Set(k,v) }
			req.Header.Del(tc.repeated)
			for _,v:=range tc.values { req.Header.Add(tc.repeated,v) }
			w:=httptest.NewRecorder()
			h.ServeHTTP(w,req)
			if w.Code!=401||authCalls!=0||handled!=0 { t.Fatalf("duplicate reached auth/handler: status=%d auth=%d handled=%d",w.Code,authCalls,handled) }

			// Single credentials keep the previous route's successful behavior.
			req=httptest.NewRequest(http.MethodPost,tc.path,strings.NewReader(tc.body))
			for k,v:=range tc.base { req.Header.Set(k,v) }
			w=httptest.NewRecorder()
			h.ServeHTTP(w,req)
			if w.Code!=204||handled!=1 { t.Fatalf("single credential status=%d handled=%d",w.Code,handled) }
		})
	}
}
