package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"strconv"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestStrictSchemaPreviewMatchesAdmissionPayloadPolicy(t *testing.T) {
	repo:=newTierTestRepo(t)
	svc:=&service.AdminService{Repo:repo}
	tenant,err:=svc.CreateTenant("schema-fixture","fixture-key")
	if err!=nil{t.Fatal(err)}
	schema,err:=svc.RegisterSchema(tenant.ID,"click",`{"type":"object","properties":{"value":{"type":"integer"},"email":{"type":"string"}},"required":["value","email"]}`)
	if err!=nil{t.Fatal(err)}
	h:=&handler.SchemasHandler{Svc:svc,DetectPII:true}
	for _,tc:=range []struct{query,body string;status int;valid bool}{
		{"?mode=reject_versioned",`{"payload":{"value":9007199254740993,"email":123}}`,200,true},
		{"?mode=reject_versioned",`{"payload":{"value":1.5,"email":"fixture"}}`,200,false},
		{"",`{"payload":{"value":1.5,"email":"fixture"}}`,200,true},
		{"?mode=reject_versioned",`{"payload":null}`,400,false},
		{"?mode=unknown",`{"payload":{}}`,400,false},
		{"?mode=reject_versioned",`{"payload":{}} {}`,400,false},
		{"?mode=reject_versioned",strings.Repeat(" ",(4<<20)+1),413,false},
	}{
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(http.MethodPost,"/schemas/"+schema.ID+"/validate"+tc.query,strings.NewReader(tc.body)))
		if w.Code!=tc.status{t.Fatalf("status=%d want=%d",w.Code,tc.status)}
		if w.Code==200{
			var result struct{Valid bool}
			if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil||result.Valid!=tc.valid{t.Fatalf("unexpected validation: %s",w.Body.String())}
		}
	}
	unsupported,err:=svc.RegisterSchema(tenant.ID,"other",`{"additionalProperties":false}`)
	if err!=nil{t.Fatal(err)}
	w:=httptest.NewRecorder()
	h.ServeHTTP(w,httptest.NewRequest(http.MethodPost,"/schemas/"+unsupported.ID+"/validate?mode=reject_versioned",strings.NewReader(`{"payload":{}}`)))
	if w.Code!=400{t.Fatalf("unsupported schema status=%d",w.Code)}
	var count int64
	if err:=repo.DB.Model(&model.Event{}).Count(&count).Error;err!=nil||count!=0{t.Fatal("preview persisted events")}
}

func TestSchemaRequestBoundaries(t *testing.T) {
	repo := newTierTestRepo(t)
	svc := &service.AdminService{Repo: repo}
	tenant, err := svc.CreateTenant("schema-boundaries", "fixture-key")
	if err != nil { t.Fatal(err) }
	h := &handler.SchemasHandler{Svc: svc}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Error("schema handler response must not be cached")
		}
		return w
	}
	bodyBytes, err := json.Marshal(map[string]string{
		"tenant_id": tenant.ID, "name": "click", "definition": `{"type":"object"}`,
	})
	if err != nil { t.Fatal(err) }
	body := string(bodyBytes)
	for _, tc := range []struct{body string; status int}{
		{body+" {}", 400}, {body+" trailing", 400},
		{body+strings.Repeat(" ", 4<<20), 413},
		{"null", 400},
	} {
		if w := call(http.MethodPost, "/schemas", tc.body); w.Code != tc.status {
			t.Errorf("registration length=%d status=%d want=%d", len(tc.body), w.Code, tc.status)
		}
	}
	var count int64
	if err := repo.DB.Model(&model.Schema{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("invalid requests created %d schemas: %v", count, err)
	}
	for i := 0; i < 3; i++ {
		if w := call(http.MethodPost, "/schemas", body+" "); w.Code != 200 {
			t.Fatalf("valid registration status=%d", w.Code)
		}
	}
	scope := "/schemas?tenant_id="+tenant.ID
	maxInt := strconv.Itoa(int(^uint(0)>>1))
	for _, tc := range []struct{query string; expected int}{
		{"&page=true&offset=1&limit="+maxInt, 2},
		{"&page=true&offset="+maxInt+"&limit="+maxInt, 0},
		{"&page=true&offset=1&limit=1", 1},
	} {
		w := call(http.MethodGet, scope+tc.query, "")
		var page struct { Items []model.Schema; Total int }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil ||
			page.Total != 3 || len(page.Items) != tc.expected {
			t.Fatalf("invalid page for %s: %d", tc.query, w.Code)
		}
	}
	for _, query := range []string{"&tenant_id=other", "&filter=%zz", "&page=true&page=false"} {
		if w := call(http.MethodGet, scope+query, ""); w.Code != 400 {
			t.Errorf("ambiguous list query status=%d", w.Code)
		}
	}
	rows, err := svc.ListSchemas(tenant.ID)
	if err != nil || len(rows) == 0 { t.Fatal("missing schema fixture") }
	for _, query := range []string{"?mode=reject_versioned&mode=", "?mode=%zz"} {
		if w := call(http.MethodPost, "/schemas/"+rows[0].ID+"/validate"+query, `{"payload":{}}`); w.Code != 400 {
			t.Errorf("ambiguous preview status=%d", w.Code)
		}
	}
}

func TestSchemaCompatibilityPreviewDoesNotPersist(t *testing.T) {
    repo := newTierTestRepo(t)
    svc := &service.AdminService{Repo: repo}
    tenant, err := svc.CreateTenant("compatibility-fixture", "fixture-key")
    if err != nil { t.Fatal(err) }
    schema, err := svc.RegisterSchema(tenant.ID, "click", `{"properties":{"x":{"type":"integer"}}}`)
    if err != nil { t.Fatal(err) }
    h := &handler.SchemasHandler{Svc: svc}
    path := "/schemas/" + schema.ID + "/compatibility"
    for _, tc := range []struct { path, body string; status int; compatible bool; reason string }{
        {path, `{"properties":{"x":{"type":"number"}}}`, 200, true, ""},
        {path, `{"required":["x"]}`, 200, false, "required_added"},
        {path, `{"type":"array"}`, 400, false, ""},
        {path, `{"type":"object","type":"object"}`, 400, false, ""},
        {path, `{} {}`, 400, false, ""},
        {path, strings.Repeat(" ", 65537), 413, false, ""},
        {path+"?mode=unknown", `{}`, 400, false, ""},
        {"/schemas/missing/compatibility", `{}`, 404, false, ""},
    } {
        w := httptest.NewRecorder()
        h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
        if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" {
            t.Fatalf("status=%d want=%d cache=%q", w.Code, tc.status, w.Header().Get("Cache-Control"))
        }
        if tc.status == 200 {
            var result struct { Compatible bool; Reason string }
            if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Compatible != tc.compatible || result.Reason != tc.reason {
                t.Fatalf("unexpected result: %s", w.Body.String())
            }
        }
    }
    rows, err := svc.ListSchemas(tenant.ID)
    if err != nil || len(rows) != 1 || rows[0].ID != schema.ID || rows[0].Definition != schema.Definition {
        t.Fatal("preview modified registry")
    }
    var count int64
    if err := repo.DB.Model(&model.Event{}).Count(&count).Error; err != nil || count != 0 { t.Fatal("preview wrote events") }
}
