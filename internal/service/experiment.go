package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

type ExperimentService struct{ DB *gorm.DB }

type SignificanceResult struct {
	ControlRate   float64 `json:"control_rate"`
	VariantRate   float64 `json:"variant_rate"`
	AbsoluteLift  float64 `json:"absolute_lift"`
	ZScore        float64 `json:"z_score"`
	PValue        float64 `json:"p_value"`
	Significant95 bool    `json:"significant_95"`
}

// Significance compares two conversion proportions with a pooled two-sided
// two-proportion z-test. Counts are supplied by the caller so the same
// calculation can be used with experiment metrics or exported aggregates.
func Significance(controlSuccesses, controlSamples, variantSuccesses, variantSamples int64) (SignificanceResult, error) {
	if controlSamples <= 0 || variantSamples <= 0 || controlSuccesses < 0 || variantSuccesses < 0 || controlSuccesses > controlSamples || variantSuccesses > variantSamples {
		return SignificanceResult{}, errors.New("invalid experiment counts")
	}
	controlRate := float64(controlSuccesses) / float64(controlSamples)
	variantRate := float64(variantSuccesses) / float64(variantSamples)
	pooled := float64(controlSuccesses+variantSuccesses) / float64(controlSamples+variantSamples)
	se := math.Sqrt(pooled * (1 - pooled) * (1/float64(controlSamples) + 1/float64(variantSamples)))
	z := 0.0
	if se > 0 {
		z = (variantRate - controlRate) / se
	}
	p := 1 - math.Erf(math.Abs(z)/math.Sqrt2)
	return SignificanceResult{ControlRate: controlRate, VariantRate: variantRate, AbsoluteLift: variantRate - controlRate, ZScore: z, PValue: p, Significant95: p < 0.05}, nil
}

// AutoStopIfWinner disables an experiment only when the variant is a
// statistically significant improvement over control. A non-significant or
// losing variant leaves the experiment unchanged.
func (e *ExperimentService) AutoStopIfWinner(experimentID string, result SignificanceResult) (bool, error) {
	if !result.Significant95 || result.VariantRate <= result.ControlRate {
		return false, nil
	}
	res := e.DB.Model(&model.Experiment{}).Where("id = ? AND enabled = ?", experimentID, true).Update("enabled", false)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func randomExperimentID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (e *ExperimentService) Create(name, tenantID, variants string, traffic int) (*model.Experiment, error) {
	exp := &model.Experiment{ID: randomExperimentID(), Name: name, TenantID: tenantID, Variants: variants, Traffic: traffic, Enabled: true, CreatedAt: time.Now().Unix()}
	if err := e.DB.Create(exp).Error; err != nil {
		return nil, err
	}
	return exp, nil
}

func (e *ExperimentService) List(tenantID string) ([]model.Experiment, error) {
	var list []model.Experiment
	q := e.DB.Order("created_at desc")
	if tenantID != "" {
		q = q.Where("tenant_id = ?", tenantID)
	}
	return list, q.Find(&list).Error
}

func (e *ExperimentService) ListPage(tenantID, filter, direction string, limit, offset int) ([]model.Experiment, int64, error) {
	var list []model.Experiment
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	countQuery := e.DB.Model(&model.Experiment{}).Where("tenant_id = ?", tenantID)
	query := e.DB.Where("tenant_id = ?", tenantID)
	if strings.TrimSpace(filter) != "" {
		like := "%" + strings.TrimSpace(filter) + "%"
		countQuery = countQuery.Where("name LIKE ? OR variants LIKE ?", like, like)
		query = query.Where("name LIKE ? OR variants LIKE ?", like, like)
	}
	var total int64
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	order := "created_at desc"
	if strings.EqualFold(direction, "asc") {
		order = "created_at asc"
	}
	if err := query.Order(order).Limit(limit).Offset(offset).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (e *ExperimentService) Update(id, name, variants string, traffic int, enabled bool) (*model.Experiment, error) {
	var exp model.Experiment
	if err := e.DB.First(&exp, "id = ?", id).Error; err != nil {
		return nil, err
	}
	exp.Name, exp.Variants, exp.Traffic, exp.Enabled = name, variants, traffic, enabled
	if err := e.DB.Save(&exp).Error; err != nil {
		return nil, err
	}
	return &exp, nil
}

func (e *ExperimentService) Delete(id string) error {
	return e.DB.Transaction(func(tx *gorm.DB) error {
		// Exclude assignment writers while the definition and its rows are removed.
		if err := lockIngestErasure(tx, true); err != nil { return err }
		if err := tx.Where("experiment_id = ?", id).Delete(&model.ExperimentAssignment{}).Error; err != nil { return err }
		return tx.Delete(&model.Experiment{}, "id = ?", id).Error
	})
}

// bucket deterministically maps a key to [0, 100) using a stable hash, so the
// same (experimentID, sessionID) pair always lands in the same bucket.
func bucket(key string) int {
	sum := sha256.Sum256([]byte(key))
	n := binary.BigEndian.Uint64(sum[:8])
	return int(n % 100)
}

// AssignVariant deterministically and persistently assigns sessionID a variant
// of the given experiment based on its traffic split, so repeated calls for
// the same session always return the same variant (sticky assignment). The
// experiment's Traffic field is the percentage of sessions included in the
// experiment at all; included sessions are then split evenly across its
// variants. A session outside the traffic split gets "" (not in experiment).
func (e *ExperimentService) AssignVariant(experimentID, sessionID string) (string, error) {
	var variant string
	err := e.DB.Transaction(func(tx *gorm.DB) error {
		// A stale session ID must not create an assignment after erasure.
		// Read ownership and insert under the same lock as queue admission.
		if err := lockIngestErasure(tx, false); err != nil { return err }
		var exp model.Experiment
		if err := tx.First(&exp, "id = ?", experimentID).Error; err != nil { return err }
		var session model.Session
		if err := tx.Select("id").First(&session, "id = ? AND tenant_id = ?", sessionID, exp.TenantID).Error; err != nil {
			return err
		}
		var existing model.ExperimentAssignment
		err := tx.First(&existing, "experiment_id = ? AND session_id = ?", experimentID, sessionID).Error
		if err == nil {
			variant = existing.Variant
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) { return err }

		if bucket(experimentID+":"+sessionID+":include") < exp.Traffic {
			var names []string
			if err := json.Unmarshal([]byte(exp.Variants), &names); err != nil || len(names) == 0 {
				return errors.New("experiment has no valid variants")
			}
			variant = names[bucket(experimentID+":"+sessionID+":variant") % len(names)]
		}
		assignment := &model.ExperimentAssignment{
			ExperimentID: experimentID, SessionID: sessionID,
			Variant: variant, AssignedAt: time.Now().Unix(),
		}
		// ON CONFLICT avoids leaving a PostgreSQL transaction aborted on a
		// concurrent insert; the subsequent read returns the persisted winner.
		result := tx.Clauses(clause.OnConflict{DoNothing:true}).Create(assignment)
		if result.Error != nil { return result.Error }
		if result.RowsAffected == 0 {
			if err := tx.First(&existing, "experiment_id = ? AND session_id = ?", experimentID, sessionID).Error; err != nil { return err }
			variant = existing.Variant
		}
		return nil
	})
	if err != nil { return "", err }
	return variant, nil
}

// ActiveAssignmentForSession returns the most recently assigned experiment
// variant for a session, if any sticky assignment with a non-empty variant
// (i.e. the session was included in that experiment's traffic split) exists.
// Used by IngestService to auto-tag events without the client having to pass
// experiment/variant explicitly.
func (e *ExperimentService) ActiveAssignmentForSession(sessionID string) (experimentID, variant string, ok bool) {
	var a model.ExperimentAssignment
	err := e.DB.Where("session_id = ? AND variant <> ''", sessionID).
		Order("assigned_at DESC").First(&a).Error
	if err != nil {
		return "", "", false
	}
	return a.ExperimentID, a.Variant, true
}
