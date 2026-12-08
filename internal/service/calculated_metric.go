package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type MetricOperand struct {
	Event string `json:"event"`
	Kind string `json:"kind"`
}
type CalculatedMetricResult struct {
	Left int64 `json:"left"`
	Right int64 `json:"right"`
	Value *float64 `json:"value"`
}
var ErrCalculatedMetricInput = errors.New("invalid calculated metric")

func (a *AnalyticsService) CalculatedMetric(ctx context.Context, tenant string, from, to int64, left, right MetricOperand, op string) (CalculatedMetricResult,error) {
	valid := func(o MetricOperand) bool {
		return strings.TrimSpace(o.Event)!="" && len(o.Event)<=1024 && (o.Kind=="events" || o.Kind=="sessions")
	}
	if strings.TrimSpace(tenant)=="" || len(tenant)>256 || from<0 || to<from || to-from>31*86400000 || !valid(left) || !valid(right) ||
		(op!="sum" && op!="difference" && op!="ratio" && op!="percent") {
		return CalculatedMetricResult{},ErrCalculatedMetricInput
	}
	ctx,cancel:=context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	select { case analyticsReadGate<-struct{}{}: defer func(){<-analyticsReadGate}(); case <-ctx.Done(): return CalculatedMetricResult{},ctx.Err() }
	expression:=func(o MetricOperand) string {
		if o.Kind=="sessions" {return "COUNT(DISTINCT CASE WHEN event_name = ? THEN NULLIF(session_id, '') END)"}
		return "COUNT(CASE WHEN event_name = ? THEN 1 END)"
	}
	var counts struct{ LeftCount int64; RightCount int64 }
	err:=a.DB.Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).WithContext(ctx).Model(&model.Event{}).
		Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND is_aggregated = ? AND event_name IN ?",tenant,from,to,false,[]string{left.Event,right.Event}).
		Select(expression(left)+" AS left_count, "+expression(right)+" AS right_count",left.Event,right.Event).
		Scan(&counts).Error
	if err!=nil {return CalculatedMetricResult{},err}
	return CalculatedMetricResult{Left:counts.LeftCount,Right:counts.RightCount,Value:calculateMetric(op,counts.LeftCount,counts.RightCount)},nil
}
