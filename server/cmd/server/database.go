package main

import (
	"context"
	"fmt"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/rankings"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"gorm.io/gorm"
)

// prepareDatabase is the only server startup path that can perform DDL.
// External mode checks the runtime role and schema without running migration.
func prepareDatabase(ctx context.Context, db *gorm.DB, cfg *config.Config) error {
	db = db.WithContext(ctx)
	switch cfg.DBMigrationMode {
	case "external":
		if !cfg.IsPostgres() { return fmt.Errorf("external migration mode requires PostgreSQL") }
		if err := storage.ValidatePostgresRuntimeRole(db, cfg.EnablePostgresRLS); err != nil { return err }
		models := append(repository.SchemaModels(), &service.MetricSample{}, &model.AnalyticsView{})
		// During a rolling upgrade the previous release has no ranking tables.
		// Once any of them exists, require the entire schema and all grants.
		present := 0
		for _, m := range rankings.Models() {
			stmt := &gorm.Statement{DB: db}
			if err := stmt.Parse(m); err != nil { return err }
			var exists bool
			if err := db.Raw("SELECT to_regclass(?) IS NOT NULL", stmt.Schema.Table).Scan(&exists).Error; err != nil { return err }
			if exists { present++ }
		}
		if present > 0 { models = append(models, rankings.Models()...) }
		for _, m := range models {
			stmt := &gorm.Statement{DB: db}
			if err := stmt.Parse(m); err != nil { return err }
			// Check the actual model columns rather than only table existence.
			// LIMIT 0 avoids scanning rows during startup.
			if err := db.Model(m).Select(stmt.Schema.DBNames).Limit(0).Find(m).Error; err != nil {
				return fmt.Errorf("external schema check failed for %s: %w", stmt.Schema.Table, err)
			}
			var allowed bool
			if err := db.Raw("SELECT has_table_privilege(current_user, to_regclass(?), 'SELECT') AND has_table_privilege(current_user, to_regclass(?), 'INSERT') AND has_table_privilege(current_user, to_regclass(?), 'UPDATE') AND has_table_privilege(current_user, to_regclass(?), 'DELETE')", stmt.Schema.Table, stmt.Schema.Table, stmt.Schema.Table, stmt.Schema.Table).Scan(&allowed).Error; err != nil { return err }
			if !allowed { return fmt.Errorf("runtime DML permissions missing for %s", stmt.Schema.Table) }
		}
		// Permanent scoring objects must already exist and be accessible to the
		// shared runtime. Temporary work tables remain transaction-local.
		for _, table := range []string{"public.eye_dirty_sessions", "public.eye_scoring_checkpoints"} {
			for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				var allowed bool
				if err := db.Raw("SELECT COALESCE(has_table_privilege(current_user, to_regclass(?), ?), false)", table, privilege).Scan(&allowed).Error; err != nil { return err }
				if !allowed { return fmt.Errorf("global scoring schema or %s privilege missing for %s; run migration-only mode and provision runtime grants", privilege, table) }
			}
		}
		return nil
	case "", "startup", "only":
		if err := repository.New(db).Migrate(); err != nil { return err }
		if err := db.AutoMigrate(append(rankings.Models(), &service.MetricSample{}, &model.AnalyticsView{})...); err != nil { return err }
		if cfg.IsPostgres() {
			if err := storage.ApplyPostgresFeatures(db); err != nil { return err }
			if err := service.MigrateGlobalIntelligence(db); err != nil { return fmt.Errorf("migrate global intelligence: %w", err) }
			if cfg.EnablePostgresRLS { return storage.ApplyPostgresRLS(db) }
		}
		return nil
	default:
		return fmt.Errorf("invalid database migration mode")
	}
}
