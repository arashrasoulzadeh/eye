package storage

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ValidateMaterializedQuotaUsage fails startup if provisioning is absent or
// the parent tracking triggers are disabled. It cannot certify out-of-band
// chunk maintenance or the historical accuracy of a manually edited summary.
func ValidateMaterializedQuotaUsage(db *gorm.DB) error {
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
	defer cancel()
	db=db.WithContext(ctx)
	if db.Dialector.Name()!="postgres" { return fmt.Errorf("materialized quota requires PostgreSQL") }
	var valid bool
	err:=db.Raw(`
SELECT COALESCE(has_table_privilege(current_user,to_regclass('public.eye_monthly_event_usage'),'SELECT'),false)
AND COALESCE((SELECT relrowsecurity FROM pg_class WHERE oid=to_regclass('public.eye_monthly_event_usage')),false)
AND EXISTS (
  SELECT 1 FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid
  WHERE t.tgrelid=to_regclass('public.events') AND t.tgname='eye_monthly_event_usage_track'
    AND t.tgenabled IN ('O','A') AND t.tgtype=29 AND p.oid=to_regprocedure('public.eye_track_monthly_event_usage()') AND p.prosecdef
)
AND EXISTS (
  SELECT 1 FROM pg_trigger t
  WHERE t.tgrelid=to_regclass('public.events') AND t.tgname='eye_monthly_event_usage_no_truncate'
    AND t.tgenabled IN ('O','A') AND t.tgtype=34 AND t.tgfoid=to_regprocedure('public.eye_reject_event_truncate()')
)`).Scan(&valid).Error
	if err!=nil { return fmt.Errorf("materialized quota schema verification failed: %w",err) }
	if !valid { return fmt.Errorf("materialized quota schema missing or disabled; run deploy/postgres/monthly-usage.sql") }
	return nil
}
