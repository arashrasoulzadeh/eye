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

func TestGlobalGenerationHandler(t *testing.T) {
	db := newEventsTestDB(t)
	if err := db.AutoMigrate(&model.GlobalIntelligenceRelease{}); err != nil { t.Fatal(err) }
	h := handler.AdminWorkspaceAuth(db, "fixture-admin", &handler.IntelligenceHandler{Svc: &service.UserIntelligenceService{DB: db}})
	const route = "/intelligence/users?action=generate"
	const valid = `{"events":["navigation"],"steps":3,"gap_bucket":1,"seed":42}`
	call := func(method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("x-admin-key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	if w := call("POST", route, "fixture-admin", valid); w.Code != 503 { t.Fatalf("missing model: %d", w.Code) }
	g := &service.GlobalGRU{
		Vocab: []string{"navigation", "other"}, EmbeddingSize: 1, HiddenSize: 1, Context: 128,
		Embedding: make([]float64, 10),
		Layers: []service.GlobalGRULayer{{WeightIH: make([]float64, 3), WeightHH: make([]float64, 3), BiasIH: make([]float64, 3), BiasHH: make([]float64, 3)}},
		OutputWeight: []float64{0, 0}, OutputBias: []float64{0, 2},
	}
	data, err := json.Marshal(service.GlobalIntelligenceBundle{Schema: 2, Version: "fixture-gru", GRU: g})
	if err != nil { t.Fatal(err) }
	if err := db.Create(&model.GlobalIntelligenceRelease{ID:1, Bundle:string(data)}).Error; err != nil { t.Fatal(err) }
	for _, tc := range []struct{ method, path, key, body string; status int }{
		{"POST", route, "", valid, 401},
		{"GET", route, "fixture-admin", "", 405},
		{"POST", route+"&action=generate", "fixture-admin", valid, 400},
		{"POST", route+"&tenant_id=t", "fixture-admin", valid, 400},
		{"POST", route, "fixture-admin", valid+" {}", 400},
		{"POST", route, "fixture-admin", "null", 400},
		{"POST", route, "fixture-admin", `{"events":["private"],"steps":3,"gap_bucket":1,"seed":1}`, 400},
		{"POST", route, "fixture-admin", valid+strings.Repeat(" ", 8192), 413},
		{"POST", route, "fixture-admin", valid, 200},
	} {
		w := call(tc.method, tc.path, tc.key, tc.body)
		if w.Code != tc.status { t.Fatalf("%s %s: got %d want %d: %s", tc.method, tc.path, w.Code, tc.status, w.Body.String()) }
		if w.Code == 200 {
			var got service.GlobalGenerationResult
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Version != "fixture-gru" || len(got.Events) != 3 || got.GapBucket != 1 || got.Seed != 42 { t.Fatalf("unexpected result %+v %v", got, err) }
			if w.Header().Get("Cache-Control") != "no-store" { t.Fatal("missing cache control") }
		}
	}
}
