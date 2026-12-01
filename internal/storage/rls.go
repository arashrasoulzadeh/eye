package storage

import "gorm.io/gorm"

// ApplyPostgresRLS restores the managed tenant policy and enables RLS on
// every invocation, even if a policy with the expected name already exists.
// Table owners and BYPASSRLS roles still bypass these policies.
var postgresRLSTables = []string{"sessions", "events", "schemas", "aggregations", "cohorts", "experiments", "alert_rules", "feature_flags", "questions", "aggregate_counts", "event_buckets"}

func ApplyPostgresRLS(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, table := range postgresRLSTables {
			policy := "eye_tenant_isolation_" + table
			// A restrictive policy prevents another permissive policy
			// from accidentally widening the managed tenant boundary.
			guard := policy + "_guard"
			statement := `DO $$ BEGIN
EXECUTE 'ALTER TABLE ` + table + ` ENABLE ROW LEVEL SECURITY';
EXECUTE 'DROP POLICY IF EXISTS ` + policy + ` ON ` + table + `';
EXECUTE 'CREATE POLICY ` + policy + ` ON ` + table + ` AS PERMISSIVE FOR ALL TO PUBLIC USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))';
EXECUTE 'DROP POLICY IF EXISTS ` + guard + ` ON ` + table + `';
EXECUTE 'CREATE POLICY ` + guard + ` ON ` + table + ` AS RESTRICTIVE FOR ALL TO PUBLIC USING (tenant_id = current_setting(''app.tenant_id'', true)) WITH CHECK (tenant_id = current_setting(''app.tenant_id'', true))';
END $$;`
			if err := tx.Exec(statement).Error; err != nil {
				return err
			}
		}
		// Tenant metadata is keyed by id, not tenant_id. Assignment rows
		// have no tenant column: both referenced records must be visible.
		for _, policy := range []struct{table, predicate string}{
			{"tenants", "id = current_setting('app.tenant_id', true)"},
			{"experiment_assignments", "EXISTS (SELECT 1 FROM sessions s WHERE s.id = experiment_assignments.session_id AND s.tenant_id = current_setting('app.tenant_id', true)) AND EXISTS (SELECT 1 FROM experiments e WHERE e.id = experiment_assignments.experiment_id AND e.tenant_id = current_setting('app.tenant_id', true))"},
		} {
			name := "eye_tenant_isolation_" + policy.table
			for _, statement := range []string{
				"ALTER TABLE "+policy.table+" ENABLE ROW LEVEL SECURITY",
				"DROP POLICY IF EXISTS "+name+" ON "+policy.table,
				"CREATE POLICY "+name+" ON "+policy.table+" AS PERMISSIVE FOR ALL TO PUBLIC USING ("+policy.predicate+") WITH CHECK ("+policy.predicate+")",
				"DROP POLICY IF EXISTS "+name+"_guard ON "+policy.table,
				"CREATE POLICY "+name+"_guard ON "+policy.table+" AS RESTRICTIVE FOR ALL TO PUBLIC USING ("+policy.predicate+") WITH CHECK ("+policy.predicate+")",
			} {
				if err:=tx.Exec(statement).Error;err!=nil { return err }
			}
		}
		return nil
	})
}
