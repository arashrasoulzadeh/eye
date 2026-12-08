package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

const JourneyMaxPrefix = 7
const journeyMaxRows = 20000
const journeyMaxWindowMS = int64(31 * 24 * time.Hour / time.Millisecond)

var ErrJourneyInput = errors.New("invalid journey scope or path")
var ErrJourneyLimit = errors.New("journey event limit exceeded")

// Journey counts exact prefixes of observed session events within the requested
// window. A session ending here means no later observed event in that window,
// not necessarily that the user left the application.
func (a *AnalyticsService) Journey(ctx context.Context, tenant string, from, to int64, prefix []string) (JourneyResult, error) {
	if strings.TrimSpace(tenant) == "" || len(tenant) > 256 || from < 0 || to < from || to-from > journeyMaxWindowMS || len(prefix) > JourneyMaxPrefix {
		return JourneyResult{}, ErrJourneyInput
	}
	for _, name := range prefix {
		if name == "" || len(name) > 1024 {
			return JourneyResult{}, ErrJourneyInput
		}
	}
	var rows []journeyEvent
	err := a.scopedAnalyticsRead(ctx, tenant, func(db *gorm.DB) error {
		return db.Model(&model.Event{}).
			Select("session_id, event_name").
			Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND is_aggregated = ? AND session_id <> ? AND event_name <> ?", tenant, from, to, false, "", "").
			Order("session_id ASC, client_ts ASC, event_id ASC").
			Limit(journeyMaxRows+1).Scan(&rows).Error
	})
	if err != nil {
		return JourneyResult{}, err
	}
	if len(rows) > journeyMaxRows {
		return JourneyResult{}, ErrJourneyLimit
	}
	return summarizeJourney(rows, prefix, 20), nil
}
