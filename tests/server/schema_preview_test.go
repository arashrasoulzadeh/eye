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
