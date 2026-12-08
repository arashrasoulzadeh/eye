package test

import (
	"context"
	"errors"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/gorm"
)

func TestNewAnalyticsReadsApplyTenantContext(t *testing.T) {
	db := newQueryTestDB(t)
	for _, e := range []model.Event{
		{EventID: "one", TenantID: "a", SessionID: "s", EventName: "view", ClientTS: 10},
		{EventID: "two", TenantID: "b", SessionID: "s", EventName: "view", ClientTS: 10},
	} {
		if err := db.Create(&e).Error; err != nil { t.Fatal(err) }
	}
	calls := 0
	scopeErr := errors.New("scope unavailable")
	fail := false
	svc := &service.AnalyticsService{DB: db, SetTenantContext: func(tx *gorm.DB, tenant string) error {
		calls++
		if tenant != "a" { t.Fatalf("unexpected tenant %q", tenant) }
		if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
			t.Fatal("tenant context must be set inside a transaction")
		}
		if fail { return scopeErr }
		return nil
	}}
	ctx := context.Background()
	operand := service.MetricOperand{Event: "view", Kind: "events"}
	journey, err := svc.Journey(ctx, "a", 0, 20, nil)
	if err != nil || journey.Sessions != 1 || calls != 1 { t.Fatalf("journey: %+v, %v, scope calls=%d", journey, err, calls) }
	metric, err := svc.CalculatedMetric(ctx, "a", 0, 20, operand, operand, "sum")
	if err != nil || metric.Left != 1 || metric.Right != 1 || calls != 2 { t.Fatalf("metric: %+v, %v, scope calls=%d", metric, err, calls) }
	fail = true
	journey, err = svc.Journey(ctx, "a", 0, 20, nil)
	if !errors.Is(err, scopeErr) || journey.Sessions != 0 { t.Fatal("journey did not fail closed") }
	metric, err = svc.CalculatedMetric(ctx, "a", 0, 20, operand, operand, "sum")
	if !errors.Is(err, scopeErr) || metric.Value != nil || metric.Left != 0 { t.Fatal("metric did not fail closed") }
	if calls != 4 { t.Fatalf("scope calls=%d", calls) }
}
