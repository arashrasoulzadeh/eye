package test

import (
	"context"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"errors"
	"reflect"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/handler"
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

func TestAdvancedCohortHTTPScopes(t *testing.T) {
	db:=newCohortTestDB(t)
	h:=handler.AdminWorkspaceAuth(db,"fixture-admin",&handler.CohortsHandler{Svc:&service.CohortService{DB:db}})
	request:=func(method,path,key,body string)*httptest.ResponseRecorder{
		req:=httptest.NewRequest(method,path,bytes.NewBufferString(body))
		req.Header.Set("x-admin-key",key)
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,req)
		return w
	}
	body:=`{"tenant_id":"t1","name":"advanced","rule":{"version":1,"from_ts":0,"to_ts":50,"mode":"any","conditions":[{"event":"view","min_count":1},{"event":"buy","min_count":1}]}}`
	if w:=request(http.MethodPost,"/cohorts","",""+body);w.Code!=401{t.Fatal("unauthenticated creation")}
	w:=request(http.MethodPost,"/cohorts","fixture-admin",body)
	var c model.Cohort
	if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&c)!=nil||c.RuleJSON==""{t.Fatalf("create status %d",w.Code)}
	for _,tc:=range []struct{method,path string}{
		{"GET","/members"},{"POST","/materialize"},{"DELETE",""},
	}{
		for _,suffix:=range []string{"","?tenant_id=t2","?tenant_id=t1&tenant_id=t2"}{
			w=request(tc.method,"/cohorts/"+c.ID+tc.path+suffix,"fixture-admin","")
			if w.Code!=404&&w.Code!=400{t.Fatalf("invalid scope %s %d",tc.method,w.Code)}
		}
	}
	if w:=request("POST","/cohorts/"+c.ID+"/materialize?tenant_id=t1","fixture-admin","");w.Code!=200{t.Fatal(w.Code)}
	if w:=request("GET","/cohorts/"+c.ID+"/members?tenant_id=t1","fixture-admin","");w.Code!=200{t.Fatal(w.Code)}
	if w:=request("DELETE","/cohorts/"+c.ID+"?tenant_id=t1","fixture-admin","");w.Code!=204{t.Fatal(w.Code)}
}

func TestAdvancedCohortUpgradePreservesLegacyRows(t *testing.T) {
	db:=newCohortTestDB(t)
	if err:=db.Migrator().DropColumn(&model.Cohort{},"rule_json");err!=nil{t.Fatal(err)}
	if err:=db.Exec("INSERT INTO cohorts (id,tenant_id,name,event_name,min_count,created_at,updated_at) VALUES (?,?,?,?,?,?,?)","legacy","t1","Legacy","view",1,1,1).Error;err!=nil{t.Fatal(err)}
	if err:=db.AutoMigrate(&model.Cohort{});err!=nil{t.Fatal(err)}
	svc:=&service.CohortService{DB:db}
	list,err:=svc.List("t1")
	if err!=nil||len(list)!=1||list[0].RuleJSON!=""||list[0].EventName!="view"{t.Fatalf("legacy migration: %+v %v",list,err)}
	if err:=db.Create(&model.Event{EventID:"v",TenantID:"t1",SessionID:"s",EventName:"view"}).Error;err!=nil{t.Fatal(err)}
	if n,err:=svc.Materialize("legacy");err!=nil||n!=1{t.Fatalf("legacy refresh: %d %v",n,err)}
}
