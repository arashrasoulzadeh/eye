package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

// Evaluate the selected candidate, not scores previously persisted by another
// model. Keep the existing one-vs-rest label-row semantics. These rows may
// overlap training data, so the result is descriptive, not a held-out test.
func (s *UserIntelligenceService) evaluateSupervisedQuality(trained model.IntelligenceModel) (supervisedQuality, int, error) {
	var params trainedModelParameters
	if trained.Algorithm != "gaussian_naive_bayes" ||
		json.Unmarshal([]byte(trained.Parameters), &params) != nil ||
		!(params.PositivePrior > 0 && params.PositivePrior < 1) ||
		len(params.Positive) == 0 || len(params.Negative) == 0 {
		return supervisedQuality{}, 0, fmt.Errorf("invalid supervised candidate parameters")
	}
	for _, stats := range []map[string]trainedFeatureStats{params.Positive, params.Negative} {
		for _, stat := range stats {
			if math.IsNaN(stat.Mean) || math.IsInf(stat.Mean, 0) ||
				!(stat.Variance > 0) || math.IsInf(stat.Variance, 0) {
				return supervisedQuality{}, 0, fmt.Errorf("invalid supervised candidate feature statistics")
			}
		}
	}
	var q supervisedQualityAccumulator
	eligible := 0
	var labels []model.UserIntelligenceLabel
	err := s.DB.Where("tenant_id = ? AND (decision IS NULL OR decision <> ?)", trained.TenantID, "denied").
		FindInBatches(&labels, intelligenceRefreshBatchSize, func(_ *gorm.DB, _ int) error {
			for _, row := range labels {
				eligible++
				var snapshot model.UserIntelligence
				err := s.DB.Select("id", "features").Where("tenant_id = ? AND fingerprint = ?", trained.TenantID, row.Fingerprint).First(&snapshot).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				var stored map[string]*float64
				if json.Unmarshal([]byte(snapshot.Features), &stored) != nil || len(stored) == 0 {
					continue
				}
				features := make(map[string]float64, len(stored))
				valid := true
				for key, value := range stored {
					if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
						valid = false
						break
					}
					features[key] = *value
				}
				if !valid {
					continue
				}
				if !q.add(modelProbability(features, params), row.Label == trained.Label) {
					return fmt.Errorf("candidate returned an invalid probability")
				}
			}
			return nil
		}).Error
	if err != nil {
		return supervisedQuality{}, eligible, err
	}
	result, ok := q.result()
	if !ok {
		return supervisedQuality{}, eligible, fmt.Errorf("supervised evaluation requires usable labeled examples")
	}
	return result, eligible, nil
}
