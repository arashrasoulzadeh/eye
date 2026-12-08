package service

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// scopedAnalyticsRead uses the same shared read budget as event queries.
// On PostgreSQL the scope must be established on the same transaction
// that performs the read; never retry an unscoped query after failure.
func (a *AnalyticsService) scopedAnalyticsRead(ctx context.Context, tenant string, read func(*gorm.DB) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case analyticsReadGate <- struct{}{}:
		defer func() { <-analyticsReadGate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	db := a.DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	if a.SetTenantContext == nil {
		return read(db)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := a.SetTenantContext(tx, tenant); err != nil {
			return err
		}
		return read(tx)
	})
}
