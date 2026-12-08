package main

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMigrationCopiesFullPortableSchema(t *testing.T) {
	open := func(name string) *gorm.DB {
		t.Helper()
		db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), name+".db")), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Close() })
		if err := repository.New(db).Migrate(); err != nil {
			t.Fatal(err)
		}
		if err := db.AutoMigrate(&service.MetricSample{}, &model.AnalyticsView{}); err != nil {
			t.Fatal(err)
		}
		return db
	}
	source, destination := open("source"), open("destination")
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	fixtures := []any{
		&model.Tenant{ID: "tenant", Name: "fixture", CreatedAt: stamp},
		&model.PinnedFunnel{TenantID: "tenant", Name: "funnel", Steps: []string{"view", "purchase"}},
		&model.AnalyticsView{ID: "report", TenantID: "tenant", Name: "saved report", Query: "{}"},
		&model.IntelligenceInference{TenantID: "tenant", Kind: "session", EntityID: "fixture", Version: "v1", ScoredAt: stamp},
		&model.GlobalIntelligenceRelease{ID: 1, Bundle: "fixture"},
		&model.LiveCacheRevision{ID: 1, Revision: "fixture"},
	}
	for _, fixture := range fixtures {
		if err := source.Create(fixture).Error; err != nil {
			t.Fatalf("seed %T: %v", fixture, err)
		}
	}
	// The production copy path must consume the same inventory as startup.
	want := append(repository.SchemaModels(), &service.MetricSample{}, &model.AnalyticsView{})
	got := migrationModels()
	if len(got) != len(want) {
		t.Fatalf("migration inventory has %d models, want %d", len(got), len(want))
	}
	expected := make(map[reflect.Type]bool)
	for _, m := range want {
		expected[reflect.TypeOf(m)] = true
	}
	for _, m := range got {
		typ := reflect.TypeOf(m)
		if !expected[typ] {
			t.Fatalf("unexpected or repeated migration model %T", m)
		}
		delete(expected, typ)
	}
	if len(expected) != 0 {
		t.Fatalf("missing migration models: %v", expected)
	}
	if err := copyMigrationTables(source, destination); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		actual := reflect.New(reflect.TypeOf(fixture).Elem()).Interface()
		if err := destination.First(actual).Error; err != nil {
			t.Fatalf("read migrated %T: %v", fixture, err)
		}
		if !reflect.DeepEqual(fixture, actual) {
			t.Errorf("migrated %T differs from source", fixture)
		}
	}
}
