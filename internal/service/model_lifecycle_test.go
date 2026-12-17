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

func lifecycleFixture(t *testing.T) (*UserIntelligenceService, time.Time) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	sqlDB, err := db.DB()
	if err != nil { t.Fatal(err) }
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.IntelligenceModel{}, &model.IntelligenceEvaluation{}, &model.UserIntelligence{}); err != nil { t.Fatal(err) }
	now := time.Unix(2000, 0).UTC()
	for _, m := range []model.IntelligenceModel{
		{ID:"old",TenantID:"t1",Label:"buyer",Version:1,Status:"promoted",Algorithm:"gaussian_naive_bayes",Parameters:`{"positive":{"events":{"mean":1,"variance":1}},"negative":{"events":{"mean":1,"variance":1}},"positive_prior":0.2}`,CreatedAt:now},
		{ID:"new",TenantID:"t1",Label:"buyer",Version:2,Status:"candidate",Algorithm:"gaussian_naive_bayes",Parameters:`{"positive":{"events":{"mean":1,"variance":1}},"negative":{"events":{"mean":1,"variance":1}},"positive_prior":0.9}`,CreatedAt:now},
	} { if err:=db.Create(&m).Error;err!=nil {t.Fatal(err)} }
	if err:=db.Create(&model.IntelligenceEvaluation{ID:"evaluation",TenantID:"t1",Label:"buyer",ModelVersion:2,Status:"healthy",CreatedAt:now,Details:`{"supervised_method":"current_candidate_labeled_rows","supervised_samples":10,"eligible_label_rows":10}`}).Error;err!=nil {t.Fatal(err)}
	for _, row:=range []model.UserIntelligence{
		{ID:"a",TenantID:"t1",Fingerprint:"a",Features:`{"events":1}`,Tags:`[]`,Scores:`{"buyer":0.2,"other":0.4}`},
		{ID:"b",TenantID:"t1",Fingerprint:"b",Features:`{"events":1}`,Tags:`[]`,Scores:`{"buyer":0.2,"other":0.4}`},
		{ID:"c",TenantID:"t2",Fingerprint:"c",Features:`{"events":1}`,Tags:`[]`,Scores:`{"buyer":0.6,"other":0.4}`},
	} {if err:=db.Create(&row).Error;err!=nil {t.Fatal(err)}}
	return &UserIntelligenceService{DB:db},now
}

func assertLifecycleState(t *testing.T, svc *UserIntelligenceService, oldStatus,newStatus string, buyer float64) {
	t.Helper()
	for id,want:=range map[string]string{"old":oldStatus,"new":newStatus} {
		var m model.IntelligenceModel
		if err:=svc.DB.First(&m,"id = ?",id).Error;err!=nil || m.Status!=want {t.Fatalf("model=%+v want=%s err=%v",m,want,err)}
	}
	for id,want:=range map[string]float64{"a":buyer,"b":buyer,"c":0.6} {
		var row model.UserIntelligence
		if err:=svc.DB.First(&row,"id = ?",id).Error;err!=nil {t.Fatal(err)}
		var scores map[string]float64
		if err:=json.Unmarshal([]byte(row.Scores),&scores);err!=nil || math.Abs(scores["buyer"]-want)>1e-12 || scores["other"]!=0.4 {t.Fatalf("profile=%s scores=%s want=%v err=%v",id,row.Scores,want,err)}
	}
}

func failLifecycleScoring(t *testing.T, svc *UserIntelligenceService) {
	t.Helper()
	if err:=svc.DB.Exec("CREATE TRIGGER fail_lifecycle_score BEFORE UPDATE OF scores ON user_intelligences WHEN NEW.id = 'b' BEGIN SELECT RAISE(ABORT, 'fixture scoring failure'); END").Error;err!=nil {t.Fatal(err)}
}

func TestModelPromotionIsAtomicWhenScoringFails(t *testing.T) {
	svc,now:=lifecycleFixture(t)
	failLifecycleScoring(t,svc)
	if _,err:=svc.PromoteLatest("t1","buyer",now.Add(time.Second));err==nil {t.Fatal("failed scoring allowed promotion")}
	assertLifecycleState(t,svc,"promoted","candidate",0.2)
}

func TestModelRollbackReappliesPreviousScopedScoresAndIsAtomic(t *testing.T) {
	svc,now:=lifecycleFixture(t)
	if _,err:=svc.PromoteLatest("t1","buyer",now.Add(time.Second));err!=nil {t.Fatal(err)}
	assertLifecycleState(t,svc,"rolled_back","promoted",0.9)
	failLifecycleScoring(t,svc)
	if _,err:=svc.Rollback("t1","buyer");err==nil {t.Fatal("failed scoring allowed rollback")}
	assertLifecycleState(t,svc,"rolled_back","promoted",0.9)
	if err:=svc.DB.Exec("DROP TRIGGER fail_lifecycle_score").Error;err!=nil {t.Fatal(err)}
	restored,err:=svc.Rollback("t1","buyer")
	if err!=nil || restored.ID!="old" || restored.Status!="promoted" {t.Fatalf("rollback=%+v err=%v",restored,err)}
	assertLifecycleState(t,svc,"promoted","rolled_back",0.2)
}

func TestModelRollbackRejectsParentOutsideTenantOrLabel(t *testing.T) {
	for _, other:=range []struct{tenant,label string}{{"t2","buyer"},{"t1","bot"}} {
		t.Run(other.tenant+other.label,func(t *testing.T){
			svc,now:=lifecycleFixture(t)
			if err:=svc.DB.Create(&model.IntelligenceModel{ID:"unrelated",TenantID:other.tenant,Label:other.label,Version:1,Status:"rolled_back",CreatedAt:now}).Error;err!=nil {t.Fatal(err)}
			if err:=svc.DB.Model(&model.IntelligenceModel{}).Where("id = ?","old").Update("parent_id","unrelated").Error;err!=nil {t.Fatal(err)}
			if _,err:=svc.Rollback("t1","buyer");err==nil {t.Fatal("unrelated parent accepted")}
			assertLifecycleState(t,svc,"promoted","candidate",0.2)
			var m model.IntelligenceModel
			if err:=svc.DB.First(&m,"id = ?","unrelated").Error;err!=nil || m.Status!="rolled_back" {t.Fatalf("unrelated model=%+v err=%v",m,err)}
		})
	}
}

func TestPromotionPreservesActiveModelWhenStatusUpdateFails(t *testing.T) {
	svc,now:=lifecycleFixture(t)
	if err:=svc.DB.Exec("CREATE TRIGGER fail_lifecycle_model BEFORE UPDATE OF status ON intelligence_models WHEN NEW.id = 'new' BEGIN SELECT RAISE(ABORT, 'fixture status failure'); END").Error;err!=nil {t.Fatal(err)}
	if _,err:=svc.PromoteLatest("t1","buyer",now.Add(time.Second));err==nil {t.Fatal("failed status update allowed promotion")}
	assertLifecycleState(t,svc,"promoted","candidate",0.2)
}
