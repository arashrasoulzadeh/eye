package handler

import (
	"net/http"
	"context"
	"encoding/json"
	"time"
	"net/http/httptest"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestTenantDataHandlerRequiresConfirmationAndDeletesScopedData(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repository.New(db).Migrate(); err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Tenant{ID: "t1", Name: "one"})
	db.Create(&model.Tenant{ID: "t2", Name: "two"})
	db.Create(&model.Event{EventID: "e1", TenantID: "t1"})
	db.Create(&model.Event{EventID: "e2", TenantID: "t2"})
	h := &TenantDataHandler{DB: db}
	noConfirm := httptest.NewRecorder()
	h.ServeHTTP(noConfirm, httptest.NewRequest(http.MethodDelete, "/tenants/data/t1", nil))
	if noConfirm.Code != http.StatusBadRequest {
		t.Fatalf("status=%d", noConfirm.Code)
	}
	req := httptest.NewRequest(http.MethodDelete, "/tenants/data/t1?confirm=true", nil)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d", res.Code)
	}
	var left []model.Event
	db.Find(&left)
	if len(left) != 1 || left[0].TenantID != "t2" {
		t.Fatalf("unexpected remaining events: %+v", left)
	}
}

func TestTenantDataErasureRemovesQueueAndCountsAtomically(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := repository.New(db).Migrate(); err != nil { t.Fatal(err) }
	q := &service.IngestQueue{DB:db}
	events := make([]*model.Event, 0, 2)
	for _, tenant := range []string{"a","b"} {
		if err := db.Create(&model.Tenant{ID:tenant,Name:tenant}).Error; err != nil { t.Fatal(err) }
		if err := db.Create(&model.Session{ID:tenant+"-s",TenantID:tenant}).Error; err != nil { t.Fatal(err) }
		raw := &model.Event{EventID:tenant+"-raw",TenantID:tenant,SessionID:tenant+"-s",EventName:"click",Dims:"{}",IngestTS:time.Now()}
		if got, err := q.EnqueueForSessions([]*model.Event{raw},true); err != nil || len(got)!=1 { t.Fatalf("enqueue raw: %d %v",len(got),err) }
		if err := q.Drain(context.Background()); err != nil { t.Fatal(err) }
		pending := &model.Event{EventID:tenant+"-pending",TenantID:tenant,SessionID:tenant+"-s",EventName:"click",IngestTS:time.Now()}
		events = append(events,pending)
		if got, err := q.EnqueueForSessions([]*model.Event{pending},true); err != nil || len(got)!=1 { t.Fatalf("enqueue pending: %d %v",len(got),err) }
		legacy := model.Event{EventID:tenant+"-legacy",TenantID:tenant,SessionID:tenant+"-s"}
		payload, err := json.Marshal(legacy)
		if err != nil { t.Fatal(err) }
		if err := db.Create(&model.PendingStreamEvent{EventID:legacy.EventID,Payload:string(payload)}).Error; err != nil { t.Fatal(err) }
		if err := db.Create(&model.IngestReceipt{EventID:legacy.EventID,AcceptedAt:time.Now()}).Error; err != nil { t.Fatal(err) }
	}
	// The second raw event may still be pending because the old worker
	// drains only ten percent. Ensure a derived count exists for the target.
	if err := db.Migrator().DropTable(&model.Question{}); err != nil { t.Fatal(err) }
	h := &TenantDataHandler{DB:db}
	request := func() int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(http.MethodDelete,"/tenants/data/a?confirm=true",nil))
		return w.Code
	}
	if got:=request();got!=500 { t.Fatalf("failure status %d",got) }
	var count int64
	if err := db.Model(&model.IngestReceipt{}).Where("event_id = ?", "a-pending").Count(&count).Error; err != nil || count!=1 { t.Fatalf("receipt rollback: %d %v",count,err) }
	if err := db.Model(&model.PendingStreamEvent{}).Where("event_id = ?", "a-legacy").Count(&count).Error; err != nil || count!=1 { t.Fatalf("pending rollback: %d %v",count,err) }
	if err := db.AutoMigrate(&model.Question{}); err != nil { t.Fatal(err) }
	if got:=request();got!=200 { t.Fatalf("erasure status %d",got) }
	for _, table := range []any{&model.Event{}, &model.EventBucket{}, &model.AggregateCount{}, &model.CompactedEventBucket{}, &model.Session{}, &model.IngestReceipt{}} {
		if err := db.Model(table).Where("tenant_id = ?", "a").Count(&count).Error; err != nil || count!=0 { t.Fatalf("remaining %T: %d %v",table,count,err) }
	}
	for _, table := range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
		if err := db.Model(table).Where("event_id LIKE ?", "a-%").Count(&count).Error; err != nil || count!=0 { t.Fatalf("remaining %T: %d %v",table,count,err) }
		if err := db.Model(table).Where("event_id = ?", "b-pending").Count(&count).Error; err != nil || count!=1 { t.Fatalf("other tenant %T: %d %v",table,count,err) }
	}
	if got,err:=q.EnqueueForSessions(events,true);err!=nil || len(got)!=0 { t.Fatalf("stale session or duplicate admitted: %d %v",len(got),err) }
}

func TestTenantDataErasureRemovesMembershipAndInferenceRows(t *testing.T) {
	db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{});if err!=nil{t.Fatal(err)}
	if err:=repository.New(db).Migrate();err!=nil{t.Fatal(err)}
	for _,tenant:=range []string{"a","b"}{
		for _,row:=range []any{
			&model.Tenant{ID:tenant,Name:tenant},
			&model.Session{ID:tenant+"-session",TenantID:tenant},
			&model.Cohort{ID:tenant+"-cohort",TenantID:tenant},
			&model.CohortMembership{CohortID:tenant+"-cohort",SessionID:tenant+"-session"},
			&model.Experiment{ID:tenant+"-experiment",TenantID:tenant},
			&model.ExperimentAssignment{ExperimentID:tenant+"-experiment",SessionID:tenant+"-session"},
			&model.IntelligenceInference{TenantID:tenant,Kind:"user",EntityID:"shared-identity"},
			// Orphaned membership and assignment rows attributable to definitions.
			&model.CohortMembership{CohortID:tenant+"-cohort",SessionID:tenant+"-orphan"},
			&model.ExperimentAssignment{ExperimentID:tenant+"-experiment",SessionID:tenant+"-orphan"},
		}{
			if err:=db.Create(row).Error;err!=nil{t.Fatal(err)}
		}
	}
	result,err:=service.EraseTenantAnalytics(context.Background(),db,"a")
	if err!=nil{t.Fatal(err)}
	for _,key:=range []string{"cohort_memberships","experiment_assignments","intelligence_inferences"}{
		want:=int64(2);if key=="intelligence_inferences"{want=1}
		if result[key]!=want{t.Fatalf("%s deleted %d want %d",key,result[key],want)}
	}
	var count int64
	for _,table:=range []any{&model.CohortMembership{},&model.ExperimentAssignment{}}{
		if err:=db.Model(table).Where("session_id LIKE ?","a-%").Count(&count).Error;err!=nil||count!=0{t.Fatalf("remaining %T %d %v",table,count,err)}
		if err:=db.Model(table).Where("session_id LIKE ?","b-%").Count(&count).Error;err!=nil||count!=2{t.Fatalf("foreign %T %d %v",table,count,err)}
	}
	if err:=db.Model(&model.IntelligenceInference{}).Where("tenant_id = ?","a").Count(&count).Error;err!=nil||count!=0{t.Fatalf("remaining inference %d %v",count,err)}
	if err:=db.Model(&model.IntelligenceInference{}).Where("tenant_id = ?","b").Count(&count).Error;err!=nil||count!=1{t.Fatalf("foreign inference %d %v",count,err)}
	// Keep definitions and tenant configuration: this is analytics erasure.
	for _,table:=range []any{&model.Cohort{},&model.Experiment{}}{
		if err:=db.Model(table).Where("tenant_id = ?","a").Count(&count).Error;err!=nil||count!=1{t.Fatalf("definition removed %T %d %v",table,count,err)}
	}
}
