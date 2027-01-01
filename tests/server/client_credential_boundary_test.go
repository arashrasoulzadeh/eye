package test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/sessionauth"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestClientSessionCapabilityBoundary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/session.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Session{}); err != nil {
		t.Fatal(err)
	}
	verify := func(tenant, key string) bool { return tenant == "tenant" && key == "publishable" }
	create := handler.TenantOrAdminAuth("admin", verify, &handler.SessionsHandler{DB: db})
	req := httptest.NewRequest("POST", "/sessions", strings.NewReader(`{"tenant_id":"tenant"}`))
	req.Header.Set("x-api-key", "publishable")
	w := httptest.NewRecorder()
	create.ServeHTTP(w, req)
	var issued struct{ ID, SessionID string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &issued) != nil || issued.ID == "" {
		t.Fatalf("session creation: %d", w.Code)
	}
	canonical, ok := sessionauth.Canonical(issued.ID)
	if !ok || canonical == issued.ID || issued.SessionID != canonical {
		t.Fatal("client response must carry an opaque capability")
	}
	var stored model.Session
	if err := db.First(&stored, "id=?", canonical).Error; err != nil || stored.ID == issued.ID {
		t.Fatal("capability must not be stored as the session ID")
	}
	lookup := func(id string) (string, bool) {
		var s model.Session
		err := db.First(&s, "id=?", id).Error
		return s.TenantID, err == nil
	}
	called := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []struct {
				SessionID string          `json:"session_id"`
				Payload   json.RawMessage `json:"payload"`
			} `json:"events"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Events) != 1 || body.Events[0].SessionID != canonical || string(body.Events[0].Payload) != `{"large":9007199254740993}` {
			t.Error("rewritten request lost identity or exact numeric payload")
		}
		called++
		w.WriteHeader(204)
	})
	for _, route := range []string{"/ingest", "/ingest/stream", "/ingest/receipts"} {
		admin := "admin"
		if route == "/ingest/receipts" {
			admin = ""
		}
		protected := handler.ClientSessionIngestAuth(admin, handler.TenantIngestAuth(admin, verify, lookup, inner))
		for _, tc := range []struct {
			id, key string
			want    int
		}{{issued.ID, "publishable", 204}, {canonical, "publishable", 401}, {issued.ID + "x", "publishable", 401}, {"es1_" + strings.Repeat("0", 64), "publishable", 401}, {issued.ID, "wrong", 401}} {
			req := httptest.NewRequest("POST", route, strings.NewReader(`{"events":[{"session_id":"`+tc.id+`","payload":{"large":9007199254740993}}]}`))
			req.Header.Set("x-api-key", tc.key)
			w := httptest.NewRecorder()
			protected.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Errorf("%s: status=%d want=%d", route, w.Code, tc.want)
			}
		}
	}
	if called != 3 {
		t.Fatalf("invalid credential reached handler: %d", called)
	}
}

func TestClientSessionCreationRateLimit(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/session.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&model.Session{}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := handler.TenantOrAdminAuth("admin", func(tenant, key string) bool { return tenant == "tenant" && key == "publishable" }, &handler.SessionsHandler{DB: db, AllowClient: func(tenant string) (bool, error) { calls++; return false, nil }})
	for _, tc := range []struct {
		header, key string
		want        int
	}{{"x-api-key", "wrong", 401}, {"x-api-key", "publishable", 429}, {"x-admin-key", "admin", 200}} {
		req := httptest.NewRequest("POST", "/sessions", strings.NewReader(`{"tenant_id":"tenant"}`))
		req.Header.Set(tc.header, tc.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("status=%d want=%d", w.Code, tc.want)
		}
		if w.Code == 429 && w.Header().Get("Retry-After") == "" {
			t.Error("missing retry advice")
		}
	}
	if calls != 1 {
		t.Fatalf("invalid or admin credential used client budget: %d", calls)
	}
}

func TestSessionCapabilityMigration(t *testing.T) {
	cap, id, err := sessionauth.Issue()
	if err != nil {
		t.Fatal(err)
	}
	legacy := strings.Repeat("a", 32)
	for _, allow := range []bool{false, true} {
		if got, ok := sessionauth.ClientID(cap, allow); !ok || got != id {
			t.Fatal("valid capability rejected")
		}
		if _, ok := sessionauth.ClientID(id, allow); ok {
			t.Fatal("stored identifier is usable as credential")
		}
		if got, ok := sessionauth.ClientID(legacy, allow); ok != allow || ok && got != legacy {
			t.Fatal("incorrect legacy migration behavior")
		}
	}
}

func TestReceiptClientRateLimit(t *testing.T) {
	cap, id, err := sessionauth.Issue()
	if err != nil {
		t.Fatal(err)
	}
	verify := func(tenant, key string) bool { return tenant == "tenant" && key == "publishable" }
	lookup := func(s string) (string, bool) { return "tenant", s == id }
	for _, tc := range []struct {
		name, key string
		budgetErr error
		want      int
	}{{"unauthenticated", "wrong", nil, 401}, {"throttled", "publishable", nil, 429}, {"unavailable", "publishable", errors.New("offline"), 503}} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			receipts := &handler.IngestReceiptLookupHandler{AllowClient: func(tenant string) (bool, error) { calls++; return false, tc.budgetErr }}
			h := handler.ClientSessionIngestAuth("", handler.TenantIngestAuth("", verify, lookup, receipts))
			req := httptest.NewRequest("POST", "/ingest/receipts", strings.NewReader(`{"events":[{"session_id":"`+cap+`","event_id":"event"}]}`))
			req.Header.Set("x-api-key", tc.key)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d", w.Code, tc.want)
			}
			if tc.want == 429 && w.Header().Get("Retry-After") == "" {
				t.Fatal("missing retry advice")
			}
			if tc.want == 401 && calls != 0 {
				t.Fatal("unauthenticated request reached tenant budget")
			}
		})
	}
}
