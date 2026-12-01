package storage

import (
	"fmt"

	"gorm.io/gorm"
)

// ValidatePostgresRuntimeRole is a startup guard for external migration mode.
// It rejects DDL-capable credentials, but does not claim tenant isolation
// for the shared administrative/maintenance connection.
func ValidatePostgresRuntimeRole(db *gorm.DB, requireRLS bool) error {
	return validatePostgresRole(db, requireRLS, false)
}

// ValidatePostgresIngestRole requires a genuinely non-bypass queue writer.
func ValidatePostgresIngestRole(db *gorm.DB) error {
	return validatePostgresRole(db, true, true)
}

func validatePostgresRole(db *gorm.DB, requireRLS, scoped bool) error {
	var role struct {
		Elevated bool
		OwnsObjects bool
		CanCreate bool
		BypassRLS bool
		CanBypassRLS bool
	}
	err := db.Raw(`
SELECT
  (current_user <> session_user OR EXISTS (
    SELECT 1 FROM pg_roles r
    WHERE pg_has_role(r.oid, 'MEMBER')
      AND (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication
        OR r.rolname IN ('pg_read_server_files', 'pg_write_server_files', 'pg_execute_server_program'))
  )) AS elevated,
  (EXISTS (SELECT 1 FROM pg_database d WHERE d.datname = current_database() AND pg_has_role(d.datdba, 'MEMBER'))
   OR EXISTS (SELECT 1 FROM pg_namespace n WHERE n.nspname = current_schema() AND pg_has_role(n.nspowner, 'MEMBER'))
   OR EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
       WHERE n.nspname = current_schema() AND pg_has_role(c.relowner, 'MEMBER'))) AS owns_objects,
  (has_database_privilege(current_database(), 'CREATE')
   OR has_schema_privilege(current_schema(), 'CREATE')) AS can_create,
  (EXISTS (SELECT 1 FROM pg_roles r WHERE r.rolbypassrls AND pg_has_role(r.oid, 'MEMBER'))) AS can_bypass_rls,
  (SELECT rolbypassrls FROM pg_roles WHERE rolname = current_user) AS bypass_rls
`).Scan(&role).Error
	if err != nil { return fmt.Errorf("runtime role verification failed: %w", err) }
	if role.Elevated || role.OwnsObjects || role.CanCreate {
		return fmt.Errorf("external migration mode requires non-owner runtime credentials without administrative or schema creation privileges")
	}
	var enabled int64
	if err := db.Raw(`SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = current_schema() AND c.relrowsecurity`).Scan(&enabled).Error; err != nil { return err }
	if scoped && role.CanBypassRLS {
		return fmt.Errorf("ingestion role must not have BYPASSRLS or membership in a bypass role")
	}
	if !scoped && (requireRLS || enabled > 0) && !role.BypassRLS {
		return fmt.Errorf("shared runtime requires explicit BYPASSRLS for cross-tenant administrative jobs; use separate tenant-scoped roles for scoped access")
	}
	if requireRLS {
		for _, table := range append(append([]string(nil), postgresRLSTables...), "tenants", "experiment_assignments") {
			var active bool
			if err := db.Raw(`SELECT COALESCE((SELECT relrowsecurity FROM pg_class WHERE oid = to_regclass(?)), false)`, table).Scan(&active).Error; err != nil { return err }
			if !active { return fmt.Errorf("required RLS is not enabled on %s; run migration-only mode", table) }
		}
	}
	return nil
}
