package test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/gorm"
)

func TestPersistentAdvancedCohort(t *testing.T) {
	db := newCohortTestDB(t)
	rule := service.AdvancedCohortRule{Version:1, FromTS:0, ToTS:50, Mode:"all",
		Conditions: []service.CohortCondition{{Event:"view",MinCount:2},{Event:"buy",MinCount:1}}}
	for _,e:=range []model.Event{
		{EventID:"v1",TenantID:"t1",SessionID:"a",EventName:"view",ClientTS:10},
		{EventID:"v2",TenantID:"t1",SessionID:"a",EventName:"view",ClientTS:11},
		{EventID:"b1",TenantID:"t1",SessionID:"a",EventName:"buy",ClientTS:12},
		{EventID:"v3",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:10},
		{EventID:"b2",TenantID:"t1",SessionID:"b",EventName:"buy",ClientTS:12},
		{EventID:"v4",TenantID:"t2",SessionID:"b",EventName:"view",ClientTS:11},
		{EventID:"v5",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:51},
		{EventID:"v6",TenantID:"t1",SessionID:"b",EventName:"view",ClientTS:11,IsAggregated:true},
	} { if err:=db.Create(&e).Error;err!=nil {t.Fatal(err)} }
	scopeErr:=errors.New("scope failure")
	fail:=false
	calls:=0
	svc:=&service.CohortService{DB:db,SetTenantContext:func(tx *gorm.DB,tenant string)error{
		calls++
		if tenant!="t1"{t.Fatal("incorrect tenant context")}
		if fail{return scopeErr};return nil
	}}
	c,err:=svc.CreateAdvanced("t1","advanced",rule)
	if err!=nil{t.Fatal(err)}
	list,err:=svc.List("t1")
	if err!=nil||len(list)!=1||list[0].RuleJSON==""{t.Fatal("advanced rule not persisted")}
	if n,err:=svc.MaterializeForTenant(context.Background(),c.ID,"t2");!errors.Is(err,gorm.ErrRecordNotFound)||n!=0{t.Fatal("cross-tenant materialization")}
	if n,err:=svc.MaterializeForTenant(context.Background(),c.ID,"");!errors.Is(err,gorm.ErrRecordNotFound)||n!=0{t.Fatal("unscoped advanced materialization")}
	if n,err:=svc.MaterializeForTenant(context.Background(),c.ID,"t1");err!=nil||n!=1{t.Fatalf("materialize %d %v",n,err)}
	if ids,err:=svc.ListMembers(c.ID);err!=nil||!reflect.DeepEqual(ids,[]string{"a"}){t.Fatalf("members %v %v",ids,err)}
	fail=true
	if _,err:=svc.Materialize(c.ID);!errors.Is(err,scopeErr){t.Fatal("scope failure did not propagate")}
	if ids,_:=svc.ListMembers(c.ID);!reflect.DeepEqual(ids,[]string{"a"}){t.Fatal("failed refresh changed membership")}
	fail=false
	if err:=db.Where("event_id = ?","b1").Delete(&model.Event{}).Error;err!=nil{t.Fatal(err)}
	if n,err:=svc.Materialize(c.ID);err!=nil||n!=0{t.Fatalf("refresh %d %v",n,err)}
	if calls!=3{t.Fatalf("scope calls %d",calls)}
	rule.Version=2
	if _,err:=svc.CreateAdvanced("t1","invalid",rule);!errors.Is(err,service.ErrCohortPreviewInput){t.Fatal("unsupported version accepted")}
}
