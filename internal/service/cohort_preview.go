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

type CohortCondition struct {
	Event string
	MinCount int
}

var ErrCohortPreviewInput = errors.New("invalid cohort preview scope or conditions")

// PreviewCohort counts sessions satisfying all or any independent event-count
// conditions. It never writes a cohort or returns individual session IDs.
func (q *QueryService) PreviewCohort(ctx context.Context, tenant string, from, to int64, mode string, conditions []CohortCondition) (int64, error) {
	if strings.TrimSpace(tenant)=="" || len(tenant)>256 || from<0 || to<from || to-from>31*86400000 ||
		(mode!="all" && mode!="any") || len(conditions)<1 || len(conditions)>5 {
		return 0,ErrCohortPreviewInput
	}
	seen:=map[string]bool{}
	names:=make([]string,0,len(conditions))
	predicates:=make([]string,0,len(conditions))
	args:=make([]any,0,len(conditions)*2)
	for _,c:=range conditions {
		if strings.TrimSpace(c.Event)=="" || len(c.Event)>1024 || c.MinCount<1 || c.MinCount>100000 || seen[c.Event] {
			return 0,ErrCohortPreviewInput
		}
		seen[c.Event]=true
		names=append(names,c.Event)
		predicates=append(predicates,"SUM(CASE WHEN event_name = ? THEN 1 ELSE 0 END) >= ?")
		args=append(args,c.Event,c.MinCount)
	}
	ctx,cancel:=context.WithTimeout(ctx,5*time.Second)
	defer cancel()
	select {case analyticsReadGate<-struct{}{}:defer func(){<-analyticsReadGate}();case <-ctx.Done():return 0,ctx.Err()}
	db:=q.DB.WithContext(ctx).Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)})
	var count int64
	read:=func(tx *gorm.DB) error {
		if q.SetTenantContext!=nil {if err:=q.SetTenantContext(tx,tenant);err!=nil{return err}}
		join:=" AND "
		if mode=="any" {join=" OR "}
		sub:=tx.Model(&model.Event{}).Select("session_id").
			Where("tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND is_aggregated = ? AND session_id <> ? AND event_name IN ?",tenant,from,to,false,"",names).
			Group("session_id").Having(strings.Join(predicates,join),args...)
		return tx.Table("(?) AS matching_sessions",sub).Count(&count).Error
	}
	err:=db.Transaction(read)
	return count,err
}
