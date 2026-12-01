package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"gorm.io/gorm"
)

// openIngestDatabase opens an optional dedicated non-bypass queue connection.
// Authentication and administrative reads still use the shared runtime pool.
func openIngestDatabase(ctx context.Context, runtime *gorm.DB, cfg *config.Config) (*gorm.DB, func(), error) {
	if strings.TrimSpace(cfg.IngestDatabaseURL) == "" {
		return runtime, func(){}, nil
	}
	if !cfg.IsPostgres() || !cfg.EnablePostgresRLS || cfg.DBMigrationMode != "external" {
		return nil, nil, fmt.Errorf("separate ingestion database requires PostgreSQL, RLS and external migrations")
	}
	scopedConfig := *cfg
	scopedConfig.DatabaseURL = cfg.IngestDatabaseURL
	db, err := storage.OpenDatabase(&scopedConfig)
	if err != nil { return nil, nil, fmt.Errorf("cannot open scoped ingestion database") }
	pool, err := db.DB()
	if err != nil { return nil, nil, err }
	closePool := func(){ _ = pool.Close() }
	pool.SetMaxOpenConns(8)
	pool.SetMaxIdleConns(4)
	if err := storage.ValidatePostgresIngestRole(db.WithContext(ctx)); err != nil {
		closePool()
		return nil, nil, err
	}
	if err := verifySharedDatabase(ctx, runtime, db); err != nil {
		closePool()
		return nil, nil, err
	}
	// The queue and receipt ledger intentionally have global visibility;
	// protected event/session/counter tables enforce transaction tenant scope.
	for _, grant := range []struct{ table, privilege string }{
		{"pending_stream_events","SELECT,INSERT,UPDATE,DELETE"},
		{"ingest_receipts","SELECT,INSERT"},
		{"events","SELECT,INSERT"},
		{"sessions","SELECT"},
		{"schemas","SELECT"},
		{"experiments","SELECT"},
		{"experiment_assignments","SELECT"},
		{"aggregate_counts","SELECT,INSERT,UPDATE"},
		{"event_buckets","SELECT,INSERT,UPDATE"},
	} {
		for _, privilege := range strings.Split(grant.privilege,",") {
			var allowed bool
			if err := db.WithContext(ctx).Raw("SELECT COALESCE(has_table_privilege(current_user, to_regclass(?), ?), false)", grant.table, privilege).Scan(&allowed).Error; err != nil {
				closePool(); return nil,nil,err
			}
			if !allowed { closePool(); return nil,nil,fmt.Errorf("ingestion role missing %s on %s",privilege,grant.table) }
		}
	}
	for _, column := range []string{"event_count","last_seen"} {
		var allowed bool
		if err := db.WithContext(ctx).Raw("SELECT has_column_privilege(current_user, 'sessions', ?, 'UPDATE')",column).Scan(&allowed).Error;err!=nil { closePool();return nil,nil,err }
		if !allowed { closePool();return nil,nil,fmt.Errorf("ingestion role cannot update sessions.%s",column) }
	}
	for _, column := range []string{"id","tier","monthly_event_limit","monthly_storage_limit"} {
		var allowed bool
		if err:=db.WithContext(ctx).Raw("SELECT has_column_privilege(current_user, 'tenants', ?, 'SELECT')",column).Scan(&allowed).Error;err!=nil { closePool();return nil,nil,err }
		if !allowed { closePool();return nil,nil,fmt.Errorf("ingestion role cannot read tenants.%s",column) }
	}
	for _, signature := range []string{"public.eye_verify_tenant_key(text,text)", "public.eye_authenticate_ingest(jsonb,text)"} {
		var allowed bool
		if err:=db.WithContext(ctx).Raw("SELECT COALESCE(has_function_privilege(current_user, to_regprocedure(?), 'EXECUTE'), false)",signature).Scan(&allowed).Error;err!=nil { closePool();return nil,nil,err }
		if !allowed { closePool();return nil,nil,fmt.Errorf("ingestion role missing authentication bootstrap function %s; re-run ingest-role.sql",signature) }
	}
	return db,closePool,nil
}

// Advisory locks are database-local. A random lock held on the runtime
// connection must be unavailable to the ingestion connection. This detects
// accidentally pointing the two DSNs at different databases, without writes.
func verifySharedDatabase(ctx context.Context, runtime, scoped *gorm.DB) error {
	var raw [8]byte
	if _,err:=rand.Read(raw[:]);err!=nil { return err }
	key:=int64(binary.BigEndian.Uint64(raw[:]))
	return runtime.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err:=tx.Exec("SELECT pg_advisory_xact_lock(?)",key).Error;err!=nil { return err }
		return scoped.WithContext(ctx).Transaction(func(other *gorm.DB) error {
			var acquired bool
			if err:=other.Raw("SELECT pg_try_advisory_xact_lock(?)",key).Scan(&acquired).Error;err!=nil { return err }
			if acquired { return fmt.Errorf("runtime and ingestion connections do not share the same PostgreSQL database") }
			return nil
		})
	})
}
