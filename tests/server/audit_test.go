package test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"strings"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
)

func newAuditTestDB(t *testing.T) *gorm.DB {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.AuditLog{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAuditMiddlewareLogsMutatingAdminRequests(t *testing.T) {
	db := newAuditTestDB(t)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) })

	chain := handler.AdminAuth("secret", handler.Audit(db, inner))

	req := httptest.NewRequest(http.MethodPost, "/tenants", nil)
	req.Header.Set("x-admin-key", "secret")
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected inner handler's 201, got %d", rec.Code)
	}

	var entries []model.AuditLog
	db.Find(&entries)
	if len(entries) != 1 {
		t.Fatalf("expected 1 audit entry, got %d", len(entries))
	}
	if entries[0].Action != http.MethodPost || entries[0].Resource != "/tenants" {
		t.Fatalf("unexpected audit entry: %+v", entries[0])
	}
	if entries[0].StatusCode != http.StatusCreated {
		t.Fatalf("expected recorded status 201, got %d", entries[0].StatusCode)
	}
	if entries[0].ActorKey != "admin" {
		t.Fatalf("expected ActorKey 'admin' (single shared key, no per-user identity), got %q", entries[0].ActorKey)
	}
}

func TestAuditMiddlewareDoesNotLogGetRequests(t *testing.T) {
	db := newAuditTestDB(t)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	chain := handler.AdminAuth("secret", handler.Audit(db, inner))

	req := httptest.NewRequest(http.MethodGet, "/tenants", nil)
	req.Header.Set("x-admin-key", "secret")
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var count int64
	db.Model(&model.AuditLog{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected GET requests not to be audit-logged, got %d entries", count)
	}
}

func TestAuditMiddlewareDoesNotLogFailedAuth(t *testing.T) {
	db := newAuditTestDB(t)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusCreated) })
	chain := handler.AdminAuth("secret", handler.Audit(db, inner))

	req := httptest.NewRequest(http.MethodPost, "/tenants", nil)
	req.Header.Set("x-admin-key", "wrong-key")
	rec := httptest.NewRecorder()
	chain.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	var count int64
	db.Model(&model.AuditLog{}).Count(&count)
	if count != 0 {
		t.Fatalf("expected a failed-auth request not to be audit-logged, got %d entries", count)
	}
}

func TestAuditUsesAuthenticatedImmutableAccountIdentity(t *testing.T) {
	writer,reader:=adminLifecycleDB(t)
	if err:=writer.AutoMigrate(&model.AuditLog{});err!=nil {t.Fatal(err)}
	user:=model.AdminUser{ID:"actor-id",Email:"actor@example.test",Role:"owner",Status:"active"}
	if err:=writer.Create(&user).Error;err!=nil {t.Fatal(err)}
	token:=makeAdminSession(t,writer,"named-audit",user.ID,user.Email,time.Now().Add(time.Hour).Unix())
	anonymous:=makeAdminSession(t,writer,"anonymous-audit","","",time.Now().Add(time.Hour).Unix())
	inner:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.WriteHeader(201)
		w.WriteHeader(500) // net/http sends only the first final status
	})
	chain:=handler.AdminWorkspaceAuth(reader,"shared",handler.Audit(reader,inner))
	for _,tc:=range []struct{token,key,actor string}{
		{token,"shared","user:actor-id"},
		{anonymous,"shared","admin"},
		{"","shared","admin"},
	} {
		if err:=writer.Where("1 = 1").Delete(&model.AuditLog{}).Error;err!=nil {t.Fatal(err)}
		req:=httptest.NewRequest("POST","/tenants",nil)
		req.Header.Set("x-admin-key",tc.key)
		req.Header.Set("x-admin-email","forged@example.test")
		req.Header.Set("x-admin-user-id","forged-id")
		if tc.token!="" {req.Header.Set("x-admin-session",tc.token)}
		w:=httptest.NewRecorder()
		chain.ServeHTTP(w,req)
		if w.Code!=201 {t.Fatalf("status %d",w.Code)}
		var entries []model.AuditLog
		if err:=writer.Find(&entries).Error;err!=nil {t.Fatal(err)}
		if len(entries)!=1||entries[0].ActorKey!=tc.actor||entries[0].StatusCode!=201 {t.Fatalf("audit actor/status mismatch: %+v",entries)}
	}
	// The actor key must remain stable when the display email changes.
	if err:=writer.Model(&user).Update("email","changed@example.test").Error;err!=nil {t.Fatal(err)}
	req:=httptest.NewRequest("POST","/tenants",nil)
	req.Header.Set("x-admin-session",token)
	w:=httptest.NewRecorder()
	chain.ServeHTTP(w,req)
	if w.Code!=201 {t.Fatal("renamed identity authentication failed")}
	var count int64
	if err:=writer.Model(&model.AuditLog{}).Where("actor_key = ?","user:actor-id").Count(&count).Error;err!=nil||count!=1 {t.Fatalf("stable actor attribution count %d %v",count,err)}
}

func TestSessionAuditRecordsOnlyVerifiedActors(t *testing.T) {
	db:=newAuditTestDB(t)
	h:=handler.TenantOrAdminAuth("admin-secret",func(tenant,key string)bool{
		return tenant=="t1"&&key=="client-secret"
	},handler.Audit(db,http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.WriteHeader(http.StatusCreated)
	})))
	for _,tc:=range []struct{tenantKey,adminKey,actor string;status int}{
		{"wrong","","",401},
		{"client-secret","","tenant:t1",201},
		{"","admin-secret","admin",201},
	}{
		if err:=db.Where("1 = 1").Delete(&model.AuditLog{}).Error;err!=nil{t.Fatal(err)}
		r:=httptest.NewRequest("POST","/sessions",strings.NewReader(`{"tenant_id":"t1"}`))
		r.Header.Set("x-api-key",tc.tenantKey)
		r.Header.Set("x-admin-key",tc.adminKey)
		r.Header.Set("x-admin-user-id","forged")
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,r)
		if w.Code!=tc.status{t.Fatalf("status=%d want=%d",w.Code,tc.status)}
		var entries []model.AuditLog
		if err:=db.Find(&entries).Error;err!=nil{t.Fatal(err)}
		if tc.actor=="" {
			if len(entries)!=0{t.Fatal("failed authentication recorded an action")}
		}else if len(entries)!=1||entries[0].ActorKey!=tc.actor||entries[0].StatusCode!=201{
			t.Fatalf("unexpected audit attribution: %+v",entries)
		}
	}
}
