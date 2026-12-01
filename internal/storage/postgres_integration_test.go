package storage

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPostgresProductionMigrations(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	db, err := OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: url})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := repository.New(db).Migrate(); err != nil {
			t.Fatalf("migration pass %d: %v", i+1, err)
		}
		if err := ApplyPostgresFeatures(db); err != nil {
			t.Fatalf("PostgreSQL features pass %d: %v", i+1, err)
		}
	}
}

func TestPostgresRLSRejectsCrossTenantRead(t *testing.T) {
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("DATABASE_URL and RLS_DATABASE_URL are required")
	}
	owner, err := OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: ownerURL})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.New(owner).Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := ApplyPostgresFeatures(owner); err != nil {
		t.Fatal(err)
	}
	if err := ApplyPostgresRLS(owner); err != nil {
		t.Fatal(err)
	}
	prefix := uuid.NewString()
	tenantA, tenantB := prefix+"-a", prefix+"-b"
	idA, idB := prefix+"-session-a", prefix+"-session-b"
	for _, fixture := range []model.Session{
		{ID: idA, TenantID: tenantA, StartedAt: time.Now(), LastSeen: time.Now()},
		{ID: idB, TenantID: tenantB, StartedAt: time.Now(), LastSeen: time.Now()},
	} {
		if err := owner.Create(&fixture).Error; err != nil {
			t.Fatalf("create fixture: %v", err)
		}
	}
	t.Cleanup(func() {
		if err := owner.Where("id IN ?", []string{idA, idB}).Delete(&model.Session{}).Error; err != nil {
			t.Errorf("cleanup fixtures: %v", err)
		}
	})
	app, err := OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := app.DB()
	if err != nil {
		t.Fatal(err)
	}
	// Force connection reuse to verify that transaction-local tenant state resets.
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	for _, tc := range []struct{ tenant, visible, hidden string }{
		{tenantA, idA, idB}, {tenantB, idB, idA},
	} {
		if err := app.Transaction(func(tx *gorm.DB) error {
			if err := SetTenantContext(tx, tc.tenant); err != nil {
				return err
			}
			var visible, hidden model.Session
			if err := tx.First(&visible, "id = ?", tc.visible).Error; err != nil {
				return err
			}
			if err := tx.First(&hidden, "id = ?", tc.hidden).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Errorf("expected cross-tenant record not found, got %v", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := app.Model(&model.Session{}).Where("id IN ?", []string{idA, idB}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("tenant context leaked outside transaction: %d rows", count)
	}
}

func TestPostgresRLSRestoresDriftedPolicy(t *testing.T) {
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	if ownerURL == "" || appURL == "" {
		t.Skip("DATABASE_URL and RLS_DATABASE_URL are required")
	}
	owner, err := OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: ownerURL})
	if err != nil { t.Fatal(err) }
	ownerPool, err := owner.DB()
	if err != nil { t.Fatal(err) }
	defer ownerPool.Close()
	app, err := OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: appURL})
	if err != nil { t.Fatal(err) }
	appPool, err := app.DB()
	if err != nil { t.Fatal(err) }
	defer appPool.Close()
	appPool.SetMaxOpenConns(1)
	prefix := uuid.NewString()
	tenantA, tenantB := prefix+"-a", prefix+"-b"
	idA, idB := prefix+"-session-a", prefix+"-session-b"
	defer func() {
		if err := owner.Exec("DROP POLICY IF EXISTS eye_test_extra_permissive ON sessions").Error; err != nil { t.Errorf("drop test policy: %v", err) }
		if err := ApplyPostgresRLS(owner); err != nil { t.Errorf("restore policies: %v", err) }
		if err := owner.Where("id IN ?", []string{idA, idB, prefix+"-bad"}).Delete(&model.Session{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
	}()
	if err := ApplyPostgresRLS(owner); err != nil { t.Fatal(err) }
	for _, fixture := range []model.Session{{ID:idA, TenantID:tenantA}, {ID:idB, TenantID:tenantB}} {
		if err := owner.Create(&fixture).Error; err != nil { t.Fatal(err) }
	}
	for _, sql := range []string{
		"ALTER TABLE sessions DISABLE ROW LEVEL SECURITY",
		"ALTER POLICY eye_tenant_isolation_sessions ON sessions USING (true) WITH CHECK (true)",
		"CREATE POLICY eye_test_extra_permissive ON sessions AS PERMISSIVE FOR ALL TO PUBLIC USING (true) WITH CHECK (true)",
	} {
		if err := owner.Exec(sql).Error; err != nil { t.Fatal(err) }
	}
	for i := 0; i < 2; i++ {
		if err := ApplyPostgresRLS(owner); err != nil { t.Fatalf("migration pass %d: %v", i, err) }
	}
	var enabled int
	if err := owner.Raw("SELECT count(*) FROM pg_class WHERE oid = 'sessions'::regclass AND relrowsecurity").Scan(&enabled).Error; err != nil || enabled != 1 { t.Fatalf("RLS not restored: %d %v", enabled, err) }
	if err := app.Transaction(func(tx *gorm.DB) error {
		if err := SetTenantContext(tx, tenantA); err != nil { return err }
		var count int64
		if err := tx.Model(&model.Session{}).Where("id IN ?", []string{idA,idB}).Count(&count).Error; err != nil { return err }
		if count != 1 { t.Fatalf("unexpected visible rows: %d", count) }
		result := tx.Model(&model.Session{}).Where("id = ?", idB).Update("event_count", 99)
		if result.Error != nil { return result.Error }
		if result.RowsAffected != 0 { t.Fatal("cross-tenant update succeeded") }
		return nil
	}); err != nil { t.Fatal(err) }
	err = app.Transaction(func(tx *gorm.DB) error {
		if err := SetTenantContext(tx, tenantA); err != nil { return err }
		return tx.Create(&model.Session{ID:prefix+"-bad", TenantID:tenantB}).Error
	})
	if err == nil { t.Fatal("cross-tenant insert succeeded") }
	var count int64
	if err := app.Model(&model.Session{}).Where("id IN ?", []string{idA,idB}).Count(&count).Error; err != nil || count != 0 { t.Fatalf("unscoped connection sees %d rows: %v", count, err) }
}
