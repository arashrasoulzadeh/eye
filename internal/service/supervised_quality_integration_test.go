package service

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSupervisedEvaluationScoresCandidateNotCachedPredictions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	sqlDB, err := db.DB()
	if err != nil { t.Fatal(err) }
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func(){ _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.UserIntelligence{}, &model.UserIntelligenceLabel{}, &model.IntelligenceModel{}, &model.IntelligenceEvaluation{}); err != nil { t.Fatal(err) }
	now := time.Unix(2000,0).UTC()
	parameters := `{"positive":{"events":{"mean":1,"variance":1}},"negative":{"events":{"mean":1,"variance":1}},"positive_prior":0.9}`
	for _, tenant := range []string{"a","empty"} {
		m := model.IntelligenceModel{ID:tenant+":buyer:1",TenantID:tenant,Label:"buyer",Version:1,Algorithm:"gaussian_naive_bayes",Parameters:parameters,Metrics:`{"accuracy":0.123,"precision":0.123}`,Status:"candidate",CreatedAt:now}
		if err:=db.Create(&m).Error;err!=nil {t.Fatal(err)}
	}
	for i:=0;i<10;i++ {
		id:=fmt.Sprintf("a-%d",i)
		snapshot:=model.UserIntelligence{ID:id,TenantID:"a",Fingerprint:id,Features:`{"events":1}`,Scores:`{"buyer":0.01}`}
		if err:=db.Create(&snapshot).Error;err!=nil {t.Fatal(err)}
		label:="buyer"
		if i==9 {label="other"}
		if err:=db.Create(&model.UserIntelligenceLabel{ID:id,TenantID:"a",Fingerprint:id,Label:label,Decision:"accepted",CreatedAt:now}).Error;err!=nil {t.Fatal(err)}
	}
	for _, snapshot:=range []model.UserIntelligence{
		{ID:"invalid",TenantID:"a",Fingerprint:"invalid",Features:`{"events":null}`},
		{ID:"other-tenant",TenantID:"b",Fingerprint:"missing",Features:`{"events":1}`},
		{ID:"denied",TenantID:"a",Fingerprint:"denied",Features:`{"events":1}`},
	} {if err:=db.Create(&snapshot).Error;err!=nil {t.Fatal(err)}}
	for _, label:=range []model.UserIntelligenceLabel{
		{ID:"invalid",TenantID:"a",Fingerprint:"invalid",Label:"other",Decision:"accepted"},
		{ID:"missing",TenantID:"a",Fingerprint:"missing",Label:"other",Decision:"accepted"},
		{ID:"denied",TenantID:"a",Fingerprint:"denied",Label:"other",Decision:"denied"},
		{ID:"empty",TenantID:"empty",Fingerprint:"missing",Label:"buyer",Decision:"accepted"},
	} {if err:=db.Create(&label).Error;err!=nil {t.Fatal(err)}}
	svc:=&UserIntelligenceService{DB:db}
	evaluation,err:=svc.EvaluateLatest("a","buyer",now.Add(time.Second))
	if err!=nil {t.Fatal(err)}
	if math.Abs(evaluation.BrierScore-.09)>1e-12||math.Abs(evaluation.CalibrationError)>1e-12||math.Abs(evaluation.Accuracy-.9)>1e-12||math.Abs(evaluation.Precision-.9)>1e-12||evaluation.Recall!=1 {
		t.Fatalf("unexpected quality: %+v",evaluation)
	}
	var details struct {
		Method string `json:"supervised_method"`
		Samples int `json:"supervised_samples"`
		Eligible int `json:"eligible_label_rows"`
	}
	if err:=json.Unmarshal([]byte(evaluation.Details),&details);err!=nil {t.Fatal(err)}
	if details.Method!="current_candidate_labeled_rows"||details.Samples!=10||details.Eligible!=12 {t.Fatalf("details=%+v",details)}
	if _,err:=svc.EvaluateLatest("empty","buyer",now.Add(time.Second));err==nil {t.Fatal("empty evaluation accepted")}
	var count int64
	if err:=db.Model(&model.IntelligenceEvaluation{}).Where("tenant_id = ?","empty").Count(&count).Error;err!=nil||count!=0 {t.Fatalf("empty evaluations=%d err=%v",count,err)}
}
