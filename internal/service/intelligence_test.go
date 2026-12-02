package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestUserIntelligenceRefreshTagsBuyerAndBot(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Session{}, &model.Event{}, &model.UserIntelligence{}, &model.IntelligenceModel{}, &model.IntelligenceTrainingRun{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db.Create(&model.Session{ID: "s1", TenantID: "t1", IP: "1.2.3.4", UserAgent: "GPTBot/1.0", StartedAt: now, LastSeen: now})
	db.Create(&model.Event{EventID: "e1", SessionID: "s1", TenantID: "t1", EventName: "purchase", ClientTS: now.UnixMilli()})
	if _, err := (&UserIntelligenceService{DB: db}).Refresh("t1", now); err != nil {
		t.Fatal(err)
	}
	rows, err := (&UserIntelligenceService{DB: db}).List("t1", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	seen := map[string]bool{}
	for _, tag := range rows[0].Tags {
		seen[tag] = true
	}
	if !seen["buyer"] || !seen["bot"] || !seen["ai_crawler"] {
		t.Fatalf("tags=%v", rows[0].Tags)
	}
}

func TestAssessDataQualityUsesStoredCountsAndDuplicateIdentityStats(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Session{}, &model.Event{}, &model.UserIntelligence{}, &model.IntelligenceDataQuality{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rows := []model.UserIntelligence{
		{ID: "1", TenantID: "t1", Fingerprint: "same", IP: "1.2.3.4", UserAgent: "browser", Features: `{"events":1}`},
		{ID: "2", TenantID: "t1", Fingerprint: "same", IP: "1.2.3.4", UserAgent: "browser", Features: `{"events":2}`},
		{ID: "3", TenantID: "t1", Fingerprint: "missing", Features: "{}"},
		{ID: "4", TenantID: "other", Fingerprint: "other", Features: `{"events":1}`},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Session{ID: "s1", TenantID: "t1"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Event{EventID: "e1", TenantID: "t1", SessionID: "s1", IsAggregated: false}).Error; err != nil {
		t.Fatal(err)
	}
	quality, err := (&UserIntelligenceService{DB: db}).AssessDataQuality("t1", now)
	if err != nil {
		t.Fatal(err)
	}
	if quality.Profiles != 3 || quality.Events != 1 || quality.Sessions != 1 || quality.MissingIdentity != 1 || quality.MissingFeatures != 1 || quality.DuplicateUsers != 1 {
		t.Fatalf("unexpected quality: %#v", quality)
	}
}

func TestRunPipelineCompletesGlobalTenantAndQualityStages(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Session{}, &model.Event{}, &model.EventBucket{}, &model.UserIntelligence{}, &model.UserIntelligenceLabel{}, &model.IntelligenceModel{}, &model.IntelligenceTrainingRun{}, &model.IntelligenceEvaluation{}, &model.IntelligenceAlert{}, &model.IntelligenceDataQuality{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.Session{ID: "pipeline-session", TenantID: "t1", IP: "127.0.0.1", UserAgent: "browser", StartedAt: now, LastSeen: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Event{EventID: "pipeline-event", TenantID: "t1", SessionID: "pipeline-session", EventName: "page_view", ClientTS: now.UnixMilli()}).Error; err != nil {
		t.Fatal(err)
	}
	progress := []string{}
	result, err := (&UserIntelligenceService{DB: db}).runPipeline("t1", now, func(_ int, stage string) { progress = append(progress, stage) })
	if err != nil {
		t.Fatal(err)
	}
	if result.Refreshed != 1 || result.QualityStatus == "" || len(result.Steps) < 9 {
		t.Fatalf("unexpected pipeline result: %#v", result)
	}
	if len(progress) != 10 || progress[0] != "refresh" || progress[len(progress)-1] != "apply_layers" {
		t.Fatalf("unexpected progress: %#v", progress)
	}
	var global, tenant model.IntelligenceModel
	if err := db.Where("tenant_id = ? AND label = ?", "", "behavior").First(&global).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("tenant_id = ? AND label = ?", "t1", "behavior").First(&tenant).Error; err != nil {
		t.Fatal(err)
	}
	if global.Status != "promoted" || tenant.Status != "promoted" {
		t.Fatalf("models not promoted: global=%s tenant=%s", global.Status, tenant.Status)
	}
}

func TestStartPipelinePersistsAsyncCompletion(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Session{}, &model.Event{}, &model.EventBucket{}, &model.UserIntelligence{}, &model.UserIntelligenceLabel{}, &model.IntelligenceModel{}, &model.IntelligenceTrainingRun{}, &model.IntelligenceEvaluation{}, &model.IntelligenceAlert{}, &model.IntelligenceDataQuality{}, &model.IntelligencePipelineRun{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := db.Create(&model.Session{ID: "async-session", TenantID: "t1", IP: "127.0.0.1", UserAgent: "browser", StartedAt: now, LastSeen: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Event{EventID: "async-event", TenantID: "t1", SessionID: "async-session", EventName: "page_view", ClientTS: now.UnixMilli()}).Error; err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	run, err := svc.StartPipeline("t1", now)
	if err != nil || run.Status != "queued" {
		t.Fatalf("run=%#v err=%v", run, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var current model.IntelligencePipelineRun
		if err := db.First(&current, "id = ?", run.ID).Error; err == nil {
			if current.Status == "completed" {
				if current.Progress != 100 || current.Stage != "completed" {
					t.Fatalf("incomplete run=%#v", current)
				}
				return
			}
			if current.Status == "failed" {
				t.Fatalf("pipeline failed: %s", current.Error)
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("pipeline did not complete asynchronously")
}

func TestStartPipelineDeduplicatesConcurrentStarts(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.IntelligencePipelineRun{}); err != nil {
		t.Fatal(err)
	}
	active := model.IntelligencePipelineRun{ID: "existing", TenantID: "dedupe", Status: "running"}
	if err := db.Create(&active).Error; err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			run, err := svc.StartPipeline("dedupe", time.Now())
			if err == nil || run.ID != active.ID {
				results <- fmt.Errorf("start returned %s, %v", run.ID, err)
				return
			}
			results <- nil
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	var count int64
	if err := db.Model(&model.IntelligencePipelineRun{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("runs=%d err=%v", count, err)
	}
}

func TestRecoverStalePipelinesMarksAbandonedRunsFailed(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IntelligencePipelineRun{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	started := now.Add(-2 * time.Hour)
	if err := db.Create(&model.IntelligencePipelineRun{ID: "stale", TenantID: "t1", Status: "running", Stage: "tenant_train", Progress: 50, StartedAt: started, CreatedAt: started}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.IntelligencePipelineRun{ID: "fresh", TenantID: "t1", Status: "running", Stage: "refresh", Progress: 5, StartedAt: now.Add(-5 * time.Minute), CreatedAt: now.Add(-5 * time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}

	count, err := (&UserIntelligenceService{DB: db}).RecoverStalePipelines(now, time.Hour)
	if err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	var run model.IntelligencePipelineRun
	if err := db.First(&run, "id = ?", "stale").Error; err != nil {
		t.Fatal(err)
	}
	if run.Status != "failed" || run.Stage != "recovered" || run.Error == "" || run.FinishedAt == nil {
		t.Fatalf("stale run was not recovered: %#v", run)
	}
	run = model.IntelligencePipelineRun{}
	if err := db.First(&run, "id = ?", "fresh").Error; err != nil {
		t.Fatal(err)
	}
	if run.Status != "running" {
		t.Fatalf("fresh run was changed: %#v", run)
	}
}

func TestTrainingReadinessRequiresBalancedLabels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.UserIntelligenceLabel{}); err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	for i := 0; i < 5; i++ {
		if err := svc.AddLabel("t1", UserFingerprint("ip", string(rune('a'+i))), "buyer", "test"); err != nil {
			t.Fatal(err)
		}
	}
	ready, err := svc.TrainingReadiness("t1", "buyer")
	if err != nil {
		t.Fatal(err)
	}
	if ready["ready"] != false || ready["positive"] != int64(5) {
		t.Fatalf("unexpected readiness: %#v", ready)
	}
}

func TestUnsupervisedTrainingUsesGlobalBaseAndTenantLayer(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Event{}, &model.UserIntelligence{}, &model.IntelligenceModel{}, &model.IntelligenceTrainingRun{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db.Create(&model.UserIntelligence{ID: "t1:u1", TenantID: "t1", Fingerprint: "u1", Tags: `["new_user"]`})
	db.Create(&model.UserIntelligence{ID: "t2:u2", TenantID: "t2", Fingerprint: "u2", Tags: `["buyer"]`})
	db.Create(&model.Event{EventID: "e1", TenantID: "t1", SessionID: "s1", EventName: "page_view", IsAggregated: false})
	db.Create(&model.Event{EventID: "e2", TenantID: "t2", SessionID: "s2", EventName: "purchase", IsAggregated: false})
	svc := &UserIntelligenceService{DB: db}
	base, err := svc.TrainUnsupervisedGlobal(now)
	if err != nil || base.TenantID != "" || base.Version != 1 {
		t.Fatalf("global model=%#v err=%v", base, err)
	}
	if !strings.Contains(base.Metrics, `"events":2`) {
		t.Fatalf("global model did not include events: %s", base.Metrics)
	}
	local, err := svc.TrainUnsupervised("t1", now.Add(time.Second))
	if err != nil || local.TenantID != "t1" {
		t.Fatalf("tenant model=%#v err=%v", local, err)
	}
	if !strings.Contains(local.Metrics, `"base_model_version":1`) {
		t.Fatalf("tenant model did not inherit global base: %s", local.Metrics)
	}
	if err := db.Model(&model.IntelligenceModel{}).Where("tenant_id IN ? AND label = ?", []string{"", "t1"}, "behavior").Update("status", "promoted").Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.ApplyBehaviorLayers("t1"); err != nil {
		t.Fatal(err)
	}
	var snapshot model.UserIntelligence
	if err := db.First(&snapshot, "id = ?", "t1:u1").Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snapshot.Scores, "global_behavior") || !strings.Contains(snapshot.Scores, "tenant_behavior") {
		t.Fatalf("layer scores missing: %s", snapshot.Scores)
	}
}

func TestLabelSuggestionsAreExplainableAndDenialsDisappear(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.UserIntelligence{}, &model.UserIntelligenceLabel{}); err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	db.Create(&model.UserIntelligence{ID: "t1:u1", TenantID: "t1", Fingerprint: "u1", IP: "1.2.3.4", UserAgent: "browser", Tags: `["buyer"]`, Scores: `{"buyer":0.95}`})
	suggestions, err := svc.LabelSuggestions("t1", 10)
	if err != nil || len(suggestions) != 1 || suggestions[0].Label != "buyer" || len(suggestions[0].Reasons) == 0 {
		t.Fatalf("suggestions=%#v err=%v", suggestions, err)
	}
	if err := svc.ReviewSuggestion("t1", "u1", "buyer", "denied"); err != nil {
		t.Fatal(err)
	}
	suggestions, err = svc.LabelSuggestions("t1", 10)
	if err != nil || len(suggestions) != 0 {
		t.Fatalf("denied suggestion remained: %#v err=%v", suggestions, err)
	}
}

func TestReviewSuggestionAcceptsAndPersistsDecision(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.UserIntelligence{}, &model.UserIntelligenceLabel{}); err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	db.Create(&model.UserIntelligence{ID: "t1:u1", TenantID: "t1", Fingerprint: "u1", Tags: `["buyer"]`, Scores: `{"buyer":0.95}`})

	if err := svc.ReviewSuggestion("t1", "u1", "buyer", "accepted"); err != nil {
		t.Fatal(err)
	}
	var label model.UserIntelligenceLabel
	if err := db.First(&label, "tenant_id = ? AND fingerprint = ? AND label = ?", "t1", "u1", "buyer").Error; err != nil {
		t.Fatal(err)
	}
	if label.Decision != "accepted" || label.Source != "suggestion" {
		t.Fatalf("label=%#v", label)
	}
	suggestions, err := svc.LabelSuggestions("t1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(suggestions) != 0 {
		t.Fatalf("accepted suggestion remained: %#v", suggestions)
	}
}

func TestQualityAlertsAreDeduplicatedAndScoped(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IntelligenceAlert{}); err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	now := time.Now()
	if err := svc.RecordQualityAlert(model.IntelligenceEvaluation{TenantID: "t1", Label: "behavior", DriftScore: 0.8, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordQualityAlert(model.IntelligenceEvaluation{TenantID: "t1", Label: "behavior", DriftScore: 0.9, CreatedAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	alerts, err := svc.IntelligenceAlerts("t1", "open", 10)
	if err != nil || len(alerts) != 1 {
		t.Fatalf("alerts=%#v err=%v", alerts, err)
	}
	if err := svc.ResolveIntelligenceAlert("t1", alerts[0].ID, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	open, err := svc.IntelligenceAlerts("t1", "open", 10)
	if err != nil || len(open) != 0 {
		t.Fatalf("open=%#v err=%v", open, err)
	}
}

func TestModelsAreReturnedNewestFirstAndTenantScoped(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IntelligenceModel{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db.Create(&model.IntelligenceModel{ID: "t1:behavior:1", TenantID: "t1", Label: "behavior", Version: 1, CreatedAt: now.Add(-time.Hour)})
	db.Create(&model.IntelligenceModel{ID: "t1:behavior:2", TenantID: "t1", Label: "behavior", Version: 2, CreatedAt: now})
	db.Create(&model.IntelligenceModel{ID: "t2:behavior:1", TenantID: "t2", Label: "behavior", Version: 1, CreatedAt: now})
	models, err := (&UserIntelligenceService{DB: db}).Models("t1", "behavior", 10)
	if err != nil || len(models) != 2 || models[0].Version != 2 {
		t.Fatalf("models=%#v err=%v", models, err)
	}
}

func TestEvaluationsAreReturnedNewestFirstAndTenantScoped(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IntelligenceEvaluation{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db.Create(&model.IntelligenceEvaluation{ID: "t1:1", TenantID: "t1", Label: "behavior", ModelVersion: 1, CreatedAt: now.Add(-time.Hour)})
	db.Create(&model.IntelligenceEvaluation{ID: "t1:2", TenantID: "t1", Label: "behavior", ModelVersion: 2, CreatedAt: now})
	db.Create(&model.IntelligenceEvaluation{ID: "t2:1", TenantID: "t2", Label: "behavior", ModelVersion: 1, CreatedAt: now})
	evaluations, err := (&UserIntelligenceService{DB: db}).Evaluations("t1", "behavior", 10)
	if err != nil || len(evaluations) != 2 || evaluations[0].ModelVersion != 2 {
		t.Fatalf("evaluations=%#v err=%v", evaluations, err)
	}
}

func TestModelLayersIncludeGlobalAndTenantOnly(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.IntelligenceModel{}); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.IntelligenceModel{ID: "global:behavior:1", TenantID: "", Label: "behavior", Version: 1})
	db.Create(&model.IntelligenceModel{ID: "t1:behavior:1", TenantID: "t1", Label: "behavior", Version: 1})
	db.Create(&model.IntelligenceModel{ID: "t2:behavior:1", TenantID: "t2", Label: "behavior", Version: 1})
	layers, err := (&UserIntelligenceService{DB: db}).ModelLayers("t1", "behavior", 10)
	if err != nil || len(layers) != 2 {
		t.Fatalf("layers=%#v err=%v", layers, err)
	}
	for _, layer := range layers {
		if layer.TenantID != "" && layer.TenantID != "t1" {
			t.Fatalf("unexpected layer=%#v", layer)
		}
	}
}

func TestIntelligenceRefreshBatchesProfileAndBehaviorWrites(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Session{}, &model.Event{}, &model.UserIntelligence{}, &model.IntelligenceModel{}); err != nil {
		t.Fatal(err)
	}
	sessions := []model.Session{
		{ID: "one", TenantID: "tenant", UserID: "user-one"},
		{ID: "two", TenantID: "tenant", UserID: "user-two"},
		{ID: "three", TenantID: "tenant", UserID: "user-three"},
	}
	if err := db.Create(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	svc := &UserIntelligenceService{DB: db}
	now := time.Now()
	if _, err := svc.Refresh("tenant", now); err != nil {
		t.Fatal(err)
	}
	global := model.IntelligenceModel{ID: "global", Label: "behavior", Status: "promoted", Version: 1}
	if err := db.Create(&global).Error; err != nil {
		t.Fatal(err)
	}
	writes := 0
	countProfileWrite := func(tx *gorm.DB) {
		if tx.Statement.Table == "user_intelligences" {
			writes++
		}
	}
	if err := db.Callback().Create().Before("gorm:create").Register("test:count_profile_inserts", countProfileWrite); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("test:count_profile_updates", countProfileWrite); err != nil {
		t.Fatal(err)
	}
	refreshedAt := now.Add(time.Hour)
	count, err := svc.Refresh("tenant", refreshedAt)
	if err != nil || count != len(sessions) {
		t.Fatalf("refreshed %d profiles: %v", count, err)
	}
	if writes != 2 {
		t.Fatalf("got %d profile writes; want one refresh and one behavior write", writes)
	}
	var rows []model.UserIntelligence
	if err := db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if !row.ComputedAt.Equal(refreshedAt) || !strings.Contains(row.Scores, "global_behavior") || row.Confidence != 0.1 {
			t.Fatalf("unexpected refreshed profile: %+v", row)
		}
	}
}

func TestIntelligenceRefreshDoesNotMergeAnonymousSessionsIntoOneUser(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{});if err!=nil{t.Fatal(err)}
	if err:=db.AutoMigrate(&model.Session{},&model.Event{},&model.UserIntelligence{},&model.IntelligenceModel{});err!=nil{t.Fatal(err)}
	for _,row:=range []model.Session{{ID:"a",TenantID:"t"},{ID:"b",TenantID:"t"},{ID:"known",TenantID:"t",UserID:"known-user"},{ID:"event-identity",TenantID:"t"}}{
		if err:=db.Create(&row).Error;err!=nil{t.Fatal(err)}
	}
	if err:=db.Create(&model.Event{EventID:"e",TenantID:"t",SessionID:"event-identity",UserID:"event-user"}).Error;err!=nil{t.Fatal(err)}
	count,err:=(&UserIntelligenceService{DB:db}).Refresh("t",time.Now())
	if err!=nil||count!=2{t.Fatalf("expected only explicit identities: %d %v",count,err)}
	var rows []model.UserIntelligence
	if err:=db.Where("tenant_id = ?","t").Find(&rows).Error;err!=nil{t.Fatal(err)}
	if len(rows)!=2{t.Fatalf("profiles=%d",len(rows))}
	for _,row:=range rows{if row.UserID==""{t.Fatal("synthetic anonymous profile created")}}
}
