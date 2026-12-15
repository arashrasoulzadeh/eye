package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNaturalAnalyticsRejectsAmbiguousRequests(t *testing.T) {
	valid := `{"tenant_id":"t1","from_ts":0,"to_ts":50,"question":"How many events named \"view\"?"}`
	cases := map[string]string{
		"duplicate tenant":   strings.Replace(valid, `"tenant_id":"t1"`, `"tenant_id":"t2","tenant_id":"t1"`, 1),
		"duplicate bound":    strings.Replace(valid, `"from_ts":0`, `"from_ts":1,"from_ts":0`, 1),
		"duplicate question": strings.Replace(valid, `"question":`, `"question":"other","question":`, 1),
		"case alias":         strings.Replace(valid, `"tenant_id"`, `"TENANT_ID"`, 1),
		"escaped duplicate":  strings.Replace(valid, `"tenant_id":"t1"`, `"tenant_id":"t2","tenant\u005fid":"t1"`, 1),
		"null tenant":        strings.Replace(valid, `"t1"`, `null`, 1),
		"null question":      strings.Replace(valid, `"How many events named \"view\"?"`, `null`, 1),
		"missing question":   `{"tenant_id":"t1","from_ts":0,"to_ts":50}`,
		"invalid utf8":       strings.Replace(valid, "view", "\xff", 1),
		"unknown":            strings.Replace(valid, `"tenant_id":`, `"other":1,"tenant_id":`, 1),
		"trailing":           valid + ` {}`,
		"array":              `[]`,
		"null":               `null`,
		"missing bound":      `{"tenant_id":"t1","to_ts":50,"question":"q"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			// Deliberately omit the service: invalid requests must stop before querying.
			h := &NaturalAnalyticsHandler{}
			// Record an accidental service invocation even if the implementation panics.
			defer func() {
				if recover() != nil {
					t.Error("invalid request reached analytics service")
				}
			}()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/analytics/ask", strings.NewReader(body)))
			if w.Code != 400 {
				t.Errorf("status %d, want 400", w.Code)
			}
		})
	}
	t.Run("oversized malformed", func(t *testing.T) {
		w := httptest.NewRecorder()
		(&NaturalAnalyticsHandler{}).ServeHTTP(w, httptest.NewRequest("POST", "/analytics/ask", strings.NewReader("!"+strings.Repeat(" ", 4096))))
		if w.Code != 413 {
			t.Errorf("status %d, want 413", w.Code)
		}
	})
}

func TestDecodeNaturalAnalyticsRequestPreservesExactScope(t *testing.T) {
	for _, question := range []string{`How many events named \"view\"?`, `چند نشست دارای \"view\" بود؟`} {
		raw := []byte(` {"question":"` + question + `","to_ts":50,"from_ts":0,"tenant\u005fid":"tenant-a"} `)
		req, err := decodeNaturalAnalyticsRequest(raw)
		if err != nil || req.TenantID != "tenant-a" || req.FromTS != 0 || req.ToTS != 50 || req.Question != strings.ReplaceAll(question, `\"`, `"`) {
			t.Fatalf("unexpected result %+v: %v", req, err)
		}
	}
}
