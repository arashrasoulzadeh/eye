package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/clause"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

type CohortService struct {
	DB *gorm.DB
	SetTenantContext func(*gorm.DB, string) error
}

const advancedCohortMemberLimit = 20000
var ErrCohortMemberLimit = errors.New("advanced cohort exceeds membership limit")

func randomCohortID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *CohortService) Create(tenantID, name, eventName string, minCount int) (*model.Cohort, error) {
	now := time.Now().Unix()
	cohort := &model.Cohort{
		ID: randomCohortID(), TenantID: tenantID, Name: name,
		EventName: eventName, MinCount: minCount,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := c.DB.Create(cohort).Error; err != nil {
		return nil, err
	}
	return cohort, nil
}


// CreateAdvanced stores a fixed-window rule without computing membership.
func (c *CohortService) CreateAdvanced(tenantID, name string, rule AdvancedCohortRule) (*model.Cohort, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return nil, ErrCohortPreviewInput
	}
	if err := validateAdvancedCohortRule(tenantID, rule); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(rule)
	if err != nil { return nil, err }
	id := make([]byte,16)
	if _,err:=rand.Read(id);err!=nil{return nil,err}
	now := time.Now().Unix()
	cohort := &model.Cohort{ID:hex.EncodeToString(id),TenantID:tenantID,Name:name,RuleJSON:string(raw),
		EventName:"",MinCount:100001,CreatedAt:now,UpdatedAt:now}
	if err:=c.DB.Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).Create(cohort).Error;err!=nil{return nil,err}
	return cohort,nil
}

// External callers must provide the exact tenant for advanced cohorts.
// Legacy callers without a tenant keep their historical workspace access.
func findCohort(tx *gorm.DB,id,tenant string,internal bool,lock bool)(model.Cohort,error){
	var cohort model.Cohort
	query:=tx.Where("id = ?",id)
	if tenant!=""{query=query.Where("tenant_id = ?",tenant)}
	if lock && tx.Dialector.Name()=="postgres"{query=query.Clauses(clause.Locking{Strength:"UPDATE"})}
	if err:=query.First(&cohort).Error;err!=nil{return cohort,err}
	if !internal && tenant=="" && cohort.RuleJSON!=""{return model.Cohort{},gorm.ErrRecordNotFound}
	return cohort,nil
}

func (c *CohortService) List(tenantID string) ([]model.Cohort, error) {
	var list []model.Cohort
	if err := c.DB.Where("tenant_id = ?", tenantID).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (c *CohortService) Delete(id string) error {
	return c.delete(context.Background(),id,"",true)
}

func (c *CohortService) DeleteForTenant(ctx context.Context,id,tenant string) error {
	return c.delete(ctx,id,tenant,false)
}
func (c *CohortService) delete(ctx context.Context,id,tenant string,internal bool) error {
	return c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _,err:=findCohort(tx,id,tenant,internal,true);err!=nil{return err}
		if err:=tx.Where("cohort_id = ?",id).Delete(&model.CohortMembership{}).Error;err!=nil{return err}
		return tx.Delete(&model.Cohort{},"id = ?",id).Error
	})
}

func (c *CohortService) Materialize(cohortID string) (int,error) {
	return c.materialize(context.Background(),cohortID,"",true)
}
func (c *CohortService) MaterializeForTenant(ctx context.Context,cohortID,tenant string)(int,error){
	return c.materialize(ctx,cohortID,tenant,false)
}

// Recompute membership atomically under the existing erasure lock. A failed
// or oversized advanced query never replaces a previously stored snapshot.
func (c *CohortService) materialize(ctx context.Context,cohortID,tenant string,internal bool)(int,error){
	ctx,cancel:=context.WithTimeout(ctx,10*time.Second)
	defer cancel()
	select {case analyticsReadGate<-struct{}{}:defer func(){<-analyticsReadGate}();case <-ctx.Done():return 0,ctx.Err()}
	var count int
	err:=c.DB.WithContext(ctx).Session(&gorm.Session{Logger:logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if err:=lockIngestErasure(tx,false);err!=nil{return err}
		cohort,err:=findCohort(tx,cohortID,tenant,internal,true)
		if err!=nil{return err}
		var sessionIDs []string
		if cohort.RuleJSON!=""{
			var rule AdvancedCohortRule
			if err:=json.Unmarshal([]byte(cohort.RuleJSON),&rule);err!=nil{return ErrCohortPreviewInput}
			if err:=validateAdvancedCohortRule(cohort.TenantID,rule);err!=nil{return err}
			if c.SetTenantContext!=nil{if err:=c.SetTenantContext(tx,cohort.TenantID);err!=nil{return err}}
			if err:=matchingCohortSessions(tx,cohort.TenantID,rule).Order("session_id ASC").Limit(advancedCohortMemberLimit+1).Pluck("session_id",&sessionIDs).Error;err!=nil{return err}
			if len(sessionIDs)>advancedCohortMemberLimit{return ErrCohortMemberLimit}
		}else{
			if err:=tx.Model(&model.Event{}).Select("session_id").
				Where("tenant_id = ? AND event_name = ?",cohort.TenantID,cohort.EventName).
				Group("session_id").Having("COUNT(*) >= ?",cohort.MinCount).
				Pluck("session_id",&sessionIDs).Error;err!=nil{return err}
		}
		if err:=tx.Where("cohort_id = ?",cohortID).Delete(&model.CohortMembership{}).Error;err!=nil{return err}
		now:=time.Now().Unix()
		for i:=0;i<len(sessionIDs);i+=200{
			end:=min(i+200,len(sessionIDs))
			batch:=make([]model.CohortMembership,0,end-i)
			for _,sid:=range sessionIDs[i:end]{batch=append(batch,model.CohortMembership{CohortID:cohortID,SessionID:sid,ComputedAt:now})}
			if err:=tx.Create(&batch).Error;err!=nil{return err}
		}
		count=len(sessionIDs)
		return nil
	})
	if err!=nil{return 0,err};return count,nil
}

func (c *CohortService) ListMembers(cohortID string) ([]string,error) {
	return cohortMembers(c.DB,cohortID)
}
func (c *CohortService) ListMembersForTenant(ctx context.Context,cohortID,tenant string)([]string,error){
	var ids []string
	err:=c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
		if _,err:=findCohort(tx,cohortID,tenant,false,false);err!=nil{return err}
		var err error
		ids,err=cohortMembers(tx,cohortID)
		return err
	})
	if err!=nil{return nil,err};return ids,nil
}
func cohortMembers(db *gorm.DB,cohortID string)([]string,error){
	ids:=[]string{}
	err:=db.Model(&model.CohortMembership{}).Where("cohort_id = ?",cohortID).Order("session_id").Pluck("session_id",&ids).Error
	return ids,err
}
