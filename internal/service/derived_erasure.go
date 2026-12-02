package service

import (
	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

// Coordinate with ScoreGlobalModel's transaction lock. Acquire after the
// existing ingest-erasure lock and before deleting any source or inference
// rows. SQLite's write transaction excludes stale concurrent commits.
func lockScoringErasure(tx *gorm.DB, tenantID string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "eye:global-scoring:"+tenantID).Error
}

// The portable schema has globally unique session IDs. Definitions are
// tenant-owned and can also attribute orphaned membership/assignment rows.
// Keep the definitions themselves: analytics erasure is not account deletion.
func eraseTenantDerivedRows(tx *gorm.DB, tenantID string, result map[string]int64) error {
	sessions := tx.Model(&model.Session{}).Select("id").Where("tenant_id = ?", tenantID)
	cohorts := tx.Model(&model.Cohort{}).Select("id").Where("tenant_id = ?", tenantID)
	experiments := tx.Model(&model.Experiment{}).Select("id").Where("tenant_id = ?", tenantID)
	for _, item := range []struct {
		name string
		model any
		query string
		args []any
	}{
		{"cohort_memberships", &model.CohortMembership{}, "session_id IN (?) OR cohort_id IN (?)", []any{sessions, cohorts}},
		{"experiment_assignments", &model.ExperimentAssignment{}, "session_id IN (?) OR experiment_id IN (?)", []any{sessions, experiments}},
		{"intelligence_inferences", &model.IntelligenceInference{}, "tenant_id = ?", []any{tenantID}},
	} {
		deleted := tx.Where(item.query, item.args...).Delete(item.model)
		if deleted.Error != nil {
			return deleted.Error
		}
		result[item.name] = deleted.RowsAffected
	}
	return nil
}

// Remove attributable event/session inference snapshots before deleting the
// source identities. An aggregate user inference may include the erased
// session; invalidate that snapshot so a later scoring run can recompute it
// from remaining sessions. This is not a full user-profile/label erasure.
func eraseSessionInference(tx *gorm.DB, session model.Session) error {
	events := tx.Model(&model.Event{}).Select("event_id").
		Where("tenant_id = ? AND session_id = ?", session.TenantID, session.ID)
	receipts := tx.Model(&model.IngestReceipt{}).Select("event_id").
		Where("tenant_id = ? AND session_id = ?", session.TenantID, session.ID)
	if err := tx.Where("tenant_id = ? AND kind = ? AND (entity_id IN (?) OR entity_id IN (?))",
		session.TenantID, "event", events, receipts).Delete(&model.IntelligenceInference{}).Error; err != nil {
		return err
	}
	if err := tx.Where("tenant_id = ? AND kind = ? AND entity_id = ?",
		session.TenantID, "session", session.ID).Delete(&model.IntelligenceInference{}).Error; err != nil {
		return err
	}
	identity := session.UserID
	if identity == "" && (session.IP != "" || session.UserAgent != "") {
		identity = UserFingerprint(session.IP, session.UserAgent)
	}
	if identity != "" {
		return tx.Where("tenant_id = ? AND kind = ? AND entity_id = ?",
			session.TenantID, "user", identity).Delete(&model.IntelligenceInference{}).Error
	}
	return nil
}

// Global intelligence is installed by the separate PostgreSQL startup
// migration (not by the portable schema). Erasure must also work during
// portable-schema maintenance before those optional objects are installed.
// Delete the dirty IDs *after* source deletion triggers have executed,
// and invalidate the scoring checkpoint so surviving data is recomputed.
func eraseScoringMarkers(tx *gorm.DB, tenantID, sessionID string) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	var present bool
	if err := tx.Raw("SELECT to_regclass('public.eye_dirty_sessions') IS NOT NULL").Scan(&present).Error; err != nil {
		return err
	}
	if present {
		if sessionID == "" {
			if err := tx.Exec("DELETE FROM public.eye_dirty_sessions WHERE tenant_id = ?", tenantID).Error; err != nil {
				return err
			}
		} else if err := tx.Exec("DELETE FROM public.eye_dirty_sessions WHERE tenant_id = ? AND session_id = ?", tenantID, sessionID).Error; err != nil {
			return err
		}
	}
	if err := tx.Raw("SELECT to_regclass('public.eye_scoring_checkpoints') IS NOT NULL").Scan(&present).Error; err != nil {
		return err
	}
	if present {
		return tx.Exec("DELETE FROM public.eye_scoring_checkpoints WHERE tenant_id = ?", tenantID).Error
	}
	return nil
}
