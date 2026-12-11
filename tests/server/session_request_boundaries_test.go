package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestSessionRequestBoundaries(t *testing.T) {
	repo := newTierTestRepo(t)
	svc := &service.AdminService{Repo: repo}
	tenant, err := svc.CreateTenant("session-boundary-fixture", "fixture-key")
	if err != nil {
		t.Fatal(err)
	}
	h := &handler.SessionsHandler{DB: repo.DB}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Error("session response must not be cached")
		}
		return w
	}
	raw, err := json.Marshal(map[string]string{"tenant_id": tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, tc := range []struct {
		body string
		status int
	}{
		{body + " {}", 400}, {body + " trailing", 400},
		{body + strings.Repeat(" ", 64<<10), 413}, {"null", 400},
	} {
		if w := call(http.MethodPost, "/sessions", tc.body); w.Code != tc.status {
			t.Errorf("creation status=%d want=%d", w.Code, tc.status)
		}
	}
	var count int64
	if err := repo.DB.Model(&model.Session{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("invalid requests created %d sessions: %v", count, err)
	}
	w := call(http.MethodPost, "/sessions", body+" ")
	var session model.Session
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &session) != nil || session.ID == "" {
		t.Fatal("valid session creation failed")
	}
	var before model.Session
	if err := repo.DB.First(&before, "id = ?", session.ID).Error; err != nil { t.Fatal(err) }
	path := "/sessions?session_id="+session.ID
	for _, method := range []string{http.MethodPut, http.MethodPatch} {
		for _, tc := range []struct{body string; status int}{
			{`{"user_agent":"must-not-write"} {}`,400},
			{`{"user_agent":"must-not-write"} trailing`,400},
			{`{"user_agent":"must-not-write"}`+strings.Repeat(" ",64<<10),413},
			{"null",400},
		} {
			if w := call(method,path,tc.body); w.Code != tc.status {
				t.Errorf("update status=%d want=%d",w.Code,tc.status)
			}
		}
	}
	var stored model.Session
	if err := repo.DB.First(&stored,"id = ?",session.ID).Error; err != nil || stored.UserAgent != before.UserAgent || !stored.LastSeen.Equal(before.LastSeen) {
		t.Fatal("invalid updates changed the session")
	}
	if w := call(http.MethodPatch,path,`{"user_agent":"updated-fixture"} `); w.Code != 200 {
		t.Fatalf("valid update status=%d",w.Code)
	}
	if w := call(http.MethodGet,path,""); w.Code != 200 || !strings.Contains(w.Body.String(),"updated-fixture") {
		t.Fatal("updated session was not returned")
	}
	if w := call(http.MethodGet,"/sessions?tenant_id="+tenant.ID,""); w.Code != 200 {
		t.Fatal("valid list failed")
	}
	if err := repo.DB.Migrator().DropTable(&model.Session{}); err != nil {
		t.Fatal(err)
	}
	if w := call(http.MethodGet,"/sessions?tenant_id="+tenant.ID,""); w.Code != 500 || !strings.Contains(w.Body.String(),"session list unavailable") {
		t.Fatalf("database failure was not reported generically: %d",w.Code)
	}
}
