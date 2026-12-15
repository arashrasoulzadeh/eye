package service

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBehaviorEvaluationUsesMatchingPopulationAndBlocksUnavailablePromotion(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	sqlDB, err := db.DB()
	if err != nil { t.Fatal(err) }
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func(){ _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.UserIntelligence{}, &model.IntelligenceModel{}, &model.IntelligenceEvaluation{}); err != nil { t.Fatal(err) }
	now := time.Unix(1000,0).UTC()
	for _, row := range []model.UserIntelligence{
		{ID:"a1",TenantID:"a",Fingerprint:"a1",Tags:`["buyer","buyer"]`},
		{ID:"a2",TenantID:"a",Fingerprint:"a2",Tags:`[]`},
		{ID:"b1",TenantID:"b",Fingerprint:"b1",Tags:`["returning"]`},
		{ID:"b2",TenantID:"b",Fingerprint:"b2",Tags:`["returning"]`},
	} {
		if err:=db.Create(&row).Error;err!=nil {t.Fatal(err)}
	}
	for _, m := range []model.IntelligenceModel{
		{ID:"a:behavior:1",TenantID:"a",Label:"behavior",Version:1,Status:"candidate",Metrics:`{"profiles":10,"segments":{"buyer":5}}`,CreatedAt:now},
		{ID:"b:behavior:1",TenantID:"b",Label:"behavior",Version:1,Status:"candidate",Metrics:`{"profiles":2,"segments":{"buyer":2}}`,CreatedAt:now},
		{ID:":behavior:1",TenantID:"",Label:"behavior",Version:1,Status:"candidate",Metrics:`{"profiles":8,"segments":{"buyer":2,"returning":4}}`,CreatedAt:now},
		{ID:"empty:behavior:1",TenantID:"empty",Label:"behavior",Version:1,Status:"candidate",Metrics:`{"profiles":2,"segments":{}}`,CreatedAt:now},
		{ID:"legacy:behavior:1",TenantID:"legacy",Label:"behavior",Version:1,Status:"candidate",Metrics:`{"segments":{"buyer":1}}`,CreatedAt:now},
	} {
		if err:=db.Create(&m).Error;err!=nil {t.Fatal(err)}
	}
	svc := &UserIntelligenceService{DB:db}
	for _, fixture := range []struct{tenant,status string; profiles int64; score float64; available bool}{
		{"a","healthy",2,0,true},
		{"b","drifted",2,1,true},
		{"","healthy",4,0,true},
		{"empty","insufficient_data",0,0,false},
		{"legacy","insufficient_data",0,0,false},
	} {
		evaluation,err:=svc.EvaluateLatest(fixture.tenant,"behavior",now.Add(time.Second))
		if err!=nil {t.Fatal(err)}
		if evaluation.Status!=fixture.status || math.Abs(evaluation.DriftScore-fixture.score)>1e-12 {
			t.Fatalf("scope=%q got %+v",fixture.tenant,evaluation)
		}
		var details struct {
			Available bool `json:"drift_available"`
			Profiles int64 `json:"current_profiles"`
			Method string `json:"drift_method"`
		}
		if err:=json.Unmarshal([]byte(evaluation.Details),&details);err!=nil {t.Fatal(err)}
		if details.Available!=fixture.available || details.Profiles!=fixture.profiles || details.Method!="segment_prevalence_l1_capped" {
			t.Fatalf("scope=%q evidence=%+v",fixture.tenant,details)
		}
		if !fixture.available {
			if _,err:=svc.PromoteLatest(fixture.tenant,"behavior",now.Add(2*time.Second));err==nil {t.Fatal("unavailable evaluation allowed promotion")}
			var candidate model.IntelligenceModel
			if err:=db.First(&candidate,"id = ?",fixture.tenant+":behavior:1").Error;err!=nil || candidate.Status!="candidate" {t.Fatalf("candidate=%+v err=%v",candidate,err)}
		}
	}
	// A historical healthy evaluation without the new evidence marker must be
	// re-evaluated rather than silently permitting promotion.
	if err:=db.Create(&model.IntelligenceEvaluation{ID:"legacy-evaluation",TenantID:"legacy",Label:"behavior",ModelVersion:1,Status:"healthy",CreatedAt:now.Add(3*time.Second),Details:`{}`}).Error;err!=nil {t.Fatal(err)}
	if _,err:=svc.PromoteLatest("legacy","behavior",now.Add(4*time.Second));err==nil {t.Fatal("historical evaluation allowed promotion")}
}
