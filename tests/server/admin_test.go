package test

import (
	"testing"
	"errors"
	"time"
	"github.com/arashrasoulzadeh/eye/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func TestAdminCreateTenant(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	r.Migrate()
	as := &service.AdminService{Repo: r, Salt: "test-salt"}
	tn, err := as.CreateTenant("acme", "key123")
	if err != nil || tn.Name != "acme" { t.Fatalf("create failed: %v", err) }
	if tn.ID == "" { t.Fatalf("expected generated tenant id") }
	if tn.APIKey == "key123" { t.Fatalf("api key must not be stored in plaintext") }
	list, _ := as.ListTenants()
	if len(list) != 1 { t.Fatalf("expected 1 tenant got %d", len(list)) }
}

func TestAdminRotateKey(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	r.Migrate()
	as := &service.AdminService{Repo: r, Salt: "test-salt"}
	tn, _ := as.CreateTenant("acme", "key123")
	oldHash := tn.APIKey

	newKey, err := as.RotateKey(tn.ID)
	if err != nil { t.Fatalf("rotate failed: %v", err) }
	if newKey == "" || newKey == "key123" { t.Fatalf("expected a fresh plaintext key, got %q", newKey) }

	list, _ := as.ListTenants()
	if list[0].APIKey == oldHash { t.Fatalf("expected stored key hash to change after rotation") }
	if list[0].APIKey == newKey { t.Fatalf("rotated key must be stored hashed, not plaintext") }

	if !as.VerifyAPIKey(tn.ID, newKey) { t.Fatalf("new key should verify") }
	if as.VerifyAPIKey(tn.ID, "key123") { t.Fatalf("old key must no longer verify") }
}

func TestAdminDeleteTenant(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	r.Migrate()
	as := &service.AdminService{Repo: r, Salt: "test-salt"}
	tn, _ := as.CreateTenant("acme", "key123")

	if err := as.DeleteTenant(tn.ID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	list, _ := as.ListTenants()
	if len(list) != 0 {
		t.Fatalf("expected 0 tenants after delete, got %d", len(list))
	}
	if err := as.DeleteTenant("nonexistent"); err == nil {
		t.Fatalf("expected error deleting nonexistent tenant")
	}
}

func TestAdminRegisterSchema(t *testing.T) {
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	r := repository.New(db)
	r.Migrate()
	as := &service.AdminService{Repo: r, Salt: "test-salt"}
	tn, _ := as.CreateTenant("acme", "key123")

	sch, err := as.RegisterSchema(tn.ID, "click_event", `{"type":"object"}`)
	if err != nil { t.Fatalf("register failed: %v", err) }
	if sch.Version != 1 { t.Fatalf("expected first version to be 1, got %d", sch.Version) }

	sch2, err := as.RegisterSchema(tn.ID, "click_event", `{"type":"object","v":2}`)
	if err != nil { t.Fatalf("register v2 failed: %v", err) }
	if sch2.Version != 2 { t.Fatalf("expected second version to be 2, got %d", sch2.Version) }

	list, err := as.ListSchemas(tn.ID)
	if err != nil || len(list) != 2 { t.Fatalf("expected 2 registered schema versions, got %d (%v)", len(list), err) }
}

func TestSchemaRegistrationValidatesDefinitionAndAllocatesAboveHistoricalVersions(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
	if err!=nil{t.Fatal(err)}
	pool,err:=db.DB()
	if err!=nil{t.Fatal(err)}
	defer pool.Close()
	r:=repository.New(db)
	if err:=r.Migrate();err!=nil{t.Fatal(err)}
	as:=&service.AdminService{Repo:r,Salt:"test-salt"}
	tenant,err:=as.CreateTenant("schema-tenant","synthetic-key")
	if err!=nil{t.Fatal(err)}
	for _,tc:=range []struct{tenant,name,definition string}{
		{"missing","click",`{"type":"object"}`},
		{tenant.ID,"  ",`{"type":"object"}`},
		{tenant.ID,"click","invalid"},
		{tenant.ID,"click","null"},
		{tenant.ID,"click",`{"required":"wrong"}`},
	}{
		if _,err:=as.RegisterSchema(tc.tenant,tc.name,tc.definition);err==nil{t.Fatal("invalid registration accepted")}
	}
	var count int64
	if err:=db.Model(&model.Schema{}).Count(&count).Error;err!=nil||count!=0{t.Fatalf("invalid rows=%d err=%v",count,err)}
	if err:=db.Create(&model.Schema{ID:"historical",TenantID:tenant.ID,Name:"click",Version:4,Definition:`{"type":"object"}`}).Error;err!=nil{t.Fatal(err)}
	next,err:=as.RegisterSchema(tenant.ID,"click",`{"type":"object","future_keyword":true}`)
	if err!=nil||next.Version!=5{t.Fatalf("next version=%v error=%v",next,err)}
	other,err:=as.CreateTenant("other-schema-tenant","other-synthetic-key")
	if err!=nil{t.Fatal(err)}
	independent,err:=as.RegisterSchema(other.ID,"click",`{"type":"object"}`)
	if err!=nil||independent.Version!=1{t.Fatalf("foreign registration=%v error=%v",independent,err)}
}


func TestRotateKeyDoesNotOverwriteTenantStateOrRecreateDeletedTenant(t *testing.T) {
	for _,deleted:=range []bool{false,true} {
		t.Run(map[bool]string{false:"quota-change",true:"deleted"}[deleted],func(t *testing.T){
			db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
			if err!=nil{t.Fatal(err)}
			pool,err:=db.DB()
			if err!=nil{t.Fatal(err)}
			defer pool.Close()
			pool.SetMaxOpenConns(1)
			r:=repository.New(db)
			if err:=r.Migrate();err!=nil{t.Fatal(err)}
			as:=&service.AdminService{Repo:r,Salt:"test-salt",APIKeyTTL:time.Hour}
			tenant,err:=as.CreateTenant("fixture","original-fixture")
			if err!=nil{t.Fatal(err)}
			if err:=as.RevokeKey(tenant.ID);err!=nil{t.Fatal(err)}
			// Inject a deterministic change immediately before the rotation
			// UPDATE, after any earlier read of the tenant.
			if err:=db.Callback().Update().Before("gorm:update").Register("fixture:concurrent_change",func(tx *gorm.DB){
				if tx.Statement.Table!="tenants"{return}
				var err error
				if deleted{err=tx.Exec("DELETE FROM tenants WHERE id = ?",tenant.ID).Error}else{
					err=tx.Exec("UPDATE tenants SET tier = ?, monthly_event_limit = ?, monthly_storage_limit = ? WHERE id = ?","pro",123,456,tenant.ID).Error
				}
				if err!=nil{tx.AddError(err)}
			});err!=nil{t.Fatal(err)}
			key,err:=as.RotateKey(tenant.ID)
			var stored model.Tenant
			if deleted{
				if !errors.Is(err,gorm.ErrRecordNotFound)||key!=""{t.Fatal("rotation unexpectedly succeeded after deletion")}
				if err:=db.First(&stored,"id = ?",tenant.ID).Error;!errors.Is(err,gorm.ErrRecordNotFound){t.Fatal("rotation resurrected deleted tenant")}
				return
			}
			if err!=nil||key==""{t.Fatalf("rotation failed: %v",err)}
			if err:=db.First(&stored,"id = ?",tenant.ID).Error;err!=nil{t.Fatal(err)}
			if stored.Tier!="pro"||stored.MonthlyEventLimit!=123||stored.MonthlyStorageLimit!=456{t.Fatal("rotation overwrote tenant policy")}
			if stored.APIKeyRevokedAt!=nil||stored.APIKeyExpiresAt==nil||!stored.APIKeyExpiresAt.After(time.Now())||!as.VerifyAPIKey(tenant.ID,key)||as.VerifyAPIKey(tenant.ID,"original-fixture"){t.Fatal("credential state incorrect")}
		})
	}
}

func TestTenantPaginationStableForEqualNamesAndCreationTimes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	repo := repository.New(db)
	repo.Migrate()
	admin := &service.AdminService{Repo: repo, Salt: "fixture"}
	// Insert equal sort keys in reverse ID order to require a unique tie breaker.
	for _, id := range []string{"tenant-d", "tenant-c", "tenant-b", "tenant-a"} {
		row := model.Tenant{ID: id, Name: "Same name", APIKey: id, CreatedAt: time.Unix(100, 0).UTC()}
		if err := db.Create(&row).Error; err != nil { t.Fatal(err) }
	}
	for _, sort := range []string{"name", "created"} {
		for _, direction := range []string{"asc", "desc"} {
			for offset := 0; offset < 4; offset += 2 {
				rows, err := admin.ListTenantsQuery("", sort, direction, 2, offset)
				if err != nil { t.Fatal(err) }
				want := []string{"tenant-a", "tenant-b", "tenant-c", "tenant-d"}[offset:offset+2]
				if len(rows) != len(want) || rows[0].ID != want[0] || rows[1].ID != want[1] {
					t.Fatalf("sort=%s direction=%s offset=%d: unexpected page %+v", sort, direction, offset, rows)
				}
			}
		}
	}
}
