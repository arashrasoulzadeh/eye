package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/google/uuid"
)

func TestPostgresExternalMigrationRuntime(t *testing.T) {
	ownerURL, scopedURL, runtimeURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL"), os.Getenv("RUNTIME_DATABASE_URL")
	if ownerURL=="" || scopedURL=="" || runtimeURL=="" { t.Skip("disposable PostgreSQL role fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL,DBMigrationMode:"only",EnablePostgresRLS:true}
	owner,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=owner.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	if err:=prepareDatabase(ctx,owner,cfg);err!=nil { t.Fatal(err) }
	cfg.DBMigrationMode="external"
	if err:=prepareDatabase(ctx,owner,cfg);err==nil { t.Fatal("owner accepted as external runtime") }
	for _,dsn:=range []string{scopedURL,runtimeURL} {
		cfg.DatabaseURL=dsn
		db,err:=storage.OpenDatabase(cfg)
		if err!=nil { t.Fatal(err) }
		pool,err:=db.DB()
		if err!=nil { t.Fatal(err) }
		defer pool.Close()
		err=prepareDatabase(ctx,db,cfg)
		if dsn==scopedURL {
			if err==nil { t.Fatal("RLS-scoped role silently accepted for global server") }
			continue
		}
		if err!=nil { t.Fatal(err) }
		id:=uuid.NewString()
		defer func() {
			owner.Where("id = ?", id).Delete(&model.Session{})
			owner.Where("tenant_id = ?", id).Delete(&model.IntelligenceInference{})
			owner.Where("tenant_id = ?", id).Delete(&model.IntelligenceInferenceRun{})
			owner.Exec("DELETE FROM eye_scoring_checkpoints WHERE tenant_id = ?", id)
			owner.Exec("DELETE FROM eye_dirty_sessions WHERE tenant_id = ?", id)
			owner.Where("id = ?", id).Delete(&model.Tenant{})
		}()
		if err := db.Create(&model.Tenant{ID: id, Name: "runtime scoring test"}).Error; err != nil { t.Fatal(err) }
		now := time.Now().UTC()
		if err:=db.Create(&model.Session{ID:id,TenantID:id,UserID:id,StartedAt:now.Add(-time.Hour),LastSeen:now.Add(-time.Hour)}).Error;err!=nil { t.Fatal(err) }
		var dirty int64
		if err := db.Table("eye_dirty_sessions").Where("tenant_id = ? AND session_id = ?", id, id).Count(&dirty).Error; err != nil || dirty != 1 {
			t.Fatalf("migration must capture runtime session changes: count=%d err=%v", dirty, err)
		}
		svc := &service.UserIntelligenceService{DB: db}
		if err := svc.ScoreGlobalModel(ctx, service.GlobalIntelligenceBundle{Schema: 1, Version: "runtime-role-test"}, now); err != nil {
			t.Fatalf("scoring under non-owner runtime: %v", err)
		}
		var checkpoint int64
		if err := db.Table("eye_scoring_checkpoints").Where("tenant_id = ?", id).Count(&checkpoint).Error; err != nil || checkpoint != 1 {
			t.Fatalf("runtime scoring checkpoint: count=%d err=%v", checkpoint, err)
		}
		if err := db.Table("eye_dirty_sessions").Where("tenant_id = ?", id).Count(&dirty).Error; err != nil || dirty != 0 {
			t.Fatalf("successful scoring must consume dirty session: count=%d err=%v", dirty, err)
		}
		var session model.Session
		if err:=db.First(&session,"id = ?",id).Error;err!=nil { t.Fatal(err) }
		if err:=db.Model(&session).Update("event_count",3).Error;err!=nil { t.Fatal(err) }
		if err:=db.Delete(&session).Error;err!=nil { t.Fatal(err) }
		tx:=db.Begin()
		if tx.Error!=nil { t.Fatal(tx.Error) }
		defer tx.Rollback()
		if err:=tx.Exec("CREATE TABLE public.eye_runtime_forbidden_ddl (id integer)").Error;err==nil { t.Fatal("runtime can create tables") }
		tx.Rollback()
		tx=db.Begin()
		if tx.Error!=nil { t.Fatal(tx.Error) }
		defer tx.Rollback()
		if err:=tx.Exec("ALTER TABLE sessions ADD COLUMN eye_runtime_forbidden_ddl integer").Error;err==nil { t.Fatal("runtime can alter existing tables") }
		tx.Rollback()
	}
}
