package test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTenantCredentialResponsesDoNotExposeStoredHashes(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil{t.Fatal(err)}
	pool,err:=db.DB()
	if err!=nil{t.Fatal(err)}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	repo:=repository.New(db)
	if err:=repo.Migrate();err!=nil{t.Fatal(err)}
	svc:=&service.AdminService{Repo:repo,Salt:"test-salt"}
	h:=&handler.TenantsHandler{Svc:svc}
	call:=func(method,path,body string)*httptest.ResponseRecorder{
		t.Helper()
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(method,path,strings.NewReader(body)))
		if w.Header().Get("Cache-Control")!="no-store"{t.Fatal("tenant response is cacheable")}
		return w
	}
	for _,body:=range []string{"",`{"Name":"fixture","APIKey":`,`{"Name":"fixture","APIKey":" "}`,`{"Name":" ","APIKey":"fixture"}`,`{"Name":"fixture","APIKey":"fixture"} {}`,strings.Repeat(" ",65537)}{
		w:=call(http.MethodPost,"/tenants",body)
		if w.Code!=400&&w.Code!=413{t.Fatalf("invalid create status=%d",w.Code)}
	}
	var count int64
	if err:=db.Model(&model.Tenant{}).Count(&count).Error;err!=nil||count!=0{t.Fatal("invalid request created tenant")}
	created:=call(http.MethodPost,"/tenants",`{"Name":"fixture","APIKey":"original-fixture"}`)
	var tenant model.Tenant
	if created.Code!=200||json.Unmarshal(created.Body.Bytes(),&tenant)!=nil||tenant.ID==""{t.Fatalf("creation failed: %d",created.Code)}
	var stored model.Tenant
	if err:=db.First(&stored,"id = ?",tenant.ID).Error;err!=nil{t.Fatal(err)}
	if stored.APIKey==""||stored.APIKey=="original-fixture"{t.Fatal("stored credential is not hashed")}
	check:=func(w *httptest.ResponseRecorder){
		t.Helper()
		if w.Code!=200||strings.Contains(w.Body.String(),stored.APIKey)||strings.Contains(w.Body.String(),"original-fixture")||strings.Contains(w.Body.String(),"\"APIKey\""){t.Fatal("tenant response exposes credential fields")}
	}
	check(created)
	check(call(http.MethodGet,"/tenants",""))
	check(call(http.MethodGet,"/tenants?page=true",""))
	rotated:=call(http.MethodPost,"/tenants/"+tenant.ID+"/rotate-key","")
	var key map[string]string
	if rotated.Code!=200||json.Unmarshal(rotated.Body.Bytes(),&key)!=nil||key["api_key"]==""||!svc.VerifyAPIKey(tenant.ID,key["api_key"])||svc.VerifyAPIKey(tenant.ID,"original-fixture"){t.Fatal("rotation response or key invalidation failed")}
	if err:=db.First(&stored,"id = ?",tenant.ID).Error;err!=nil{t.Fatal(err)}
	check(call(http.MethodGet,"/tenants?page=true",""))
}
