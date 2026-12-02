package test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
)

func TestPostgresTenantErasureCoordinatesQueue(t *testing.T) {
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	if ownerURL == "" || appURL == "" { t.Skip("integration database required") }
	owner, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL})
	if err != nil { t.Fatal(err) }
	ownerPool, err := owner.DB()
	if err != nil { t.Fatal(err) }
	defer ownerPool.Close()
	app, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:appURL})
	if err != nil { t.Fatal(err) }
	appPool, err := app.DB()
	if err != nil { t.Fatal(err) }
	defer appPool.Close()
	prefix := uuid.NewString()
	tenant := prefix+"-tenant"
	defer func(){
		for _, table := range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err := owner.Where("event_id LIKE ?",prefix+"%").Delete(table).Error; err != nil { t.Errorf("cleanup: %v",err) }
		}
		for _, table := range []any{&model.Event{},&model.EventBucket{},&model.AggregateCount{},&model.Session{}} {
			if err := owner.Where("tenant_id = ?",tenant).Delete(table).Error; err != nil { t.Errorf("cleanup: %v",err) }
		}
		if err := owner.Where("id = ?",tenant).Delete(&model.Tenant{}).Error; err != nil { t.Errorf("tenant cleanup: %v",err) }
	}()
	if err := owner.Create(&model.Tenant{ID:tenant,Name:tenant}).Error; err != nil { t.Fatal(err) }
	if err := owner.Create(&model.Session{ID:prefix+"-session",TenantID:tenant}).Error; err != nil { t.Fatal(err) }
	event := &model.Event{EventID:prefix+"-event",TenantID:tenant,SessionID:prefix+"-session",EventName:"click",IngestTS:time.Now(),Payload:"{}",Dims:"{}"}
	q := &service.IngestQueue{DB:app,SetTenantContext:storage.SetTenantContext}
	if got,err:=q.EnqueueForSessions([]*model.Event{event},true);err!=nil || len(got)!=1 { t.Fatalf("enqueue: %d %v",len(got),err) }
	// Hold the same shared transaction lock as a queue writer. Erasure
	// must not proceed while a writer is active, even on another connection.
	tx := app.Begin()
	if tx.Error != nil { t.Fatal(tx.Error) }
	defer tx.Rollback()
	if err := tx.Exec("SELECT pg_advisory_xact_lock_shared(?)",int64(0x4559454552415345)).Error; err != nil { t.Fatal(err) }
	ctx,cancel := context.WithTimeout(context.Background(),500*time.Millisecond)
	_,err = service.EraseTenantAnalytics(ctx,owner,tenant)
	cancel()
	if err == nil { t.Fatal("erasure ignored active queue transaction") }
	if err := tx.Commit().Error; err != nil { t.Fatal(err) }
	ctx,cancel = context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	result,err:=service.EraseTenantAnalytics(ctx,owner,tenant)
	if err!=nil || result["pending_stream_events"]!=1 || result["ingest_receipts"]!=1 { t.Fatalf("erasure: %v %v",result,err) }
	if got,err:=q.EnqueueForSessions([]*model.Event{event},true);err!=nil || len(got)!=0 { t.Fatalf("stale admission: %d %v",len(got),err) }
	if err := q.Drain(ctx); err != nil { t.Fatal(err) }
	var count int64
	if err := owner.Model(&model.Event{}).Where("tenant_id = ?",tenant).Count(&count).Error; err != nil || count!=0 { t.Fatalf("resurrected events: %d %v",count,err) }
}

func TestPostgresSessionErasureCoordinatesQueue(t *testing.T) {
	ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
	if ownerURL == "" || appURL == "" { t.Skip("integration database required") }
	owner, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL})
	if err != nil { t.Fatal(err) }
	ownerPool, err := owner.DB()
	if err != nil { t.Fatal(err) }
	defer ownerPool.Close()
	app, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:appURL})
	if err != nil { t.Fatal(err) }
	appPool, err := app.DB()
	if err != nil { t.Fatal(err) }
	defer appPool.Close()
	prefix := uuid.NewString()
	tenant, session := prefix+"-tenant", prefix+"-session"
	defer func(){
		for _, table := range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err := owner.Where("event_id LIKE ?",prefix+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		for _, table := range []any{&model.Event{},&model.Session{}} {
			if err := owner.Where("tenant_id = ?",tenant).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
	}()
	if err:=owner.Create(&model.Session{ID:session,TenantID:tenant}).Error;err!=nil { t.Fatal(err) }
	event:= &model.Event{EventID:prefix+"-event",TenantID:tenant,SessionID:session,EventName:"click",IngestTS:time.Now(),Payload:"{}",Dims:"{}"}
	q:= &service.IngestQueue{DB:app,SetTenantContext:storage.SetTenantContext}
	if got,err:=q.EnqueueForSessions([]*model.Event{event},true);err!=nil || len(got)!=1 { t.Fatalf("enqueue: %d %v",len(got),err) }
	tx:=app.Begin()
	if tx.Error!=nil { t.Fatal(tx.Error) }
	defer tx.Rollback()
	if err:=tx.Exec("SELECT pg_advisory_xact_lock_shared(?)",int64(0x4559454552415345)).Error;err!=nil { t.Fatal(err) }
	svc:= &service.ComplianceService{DB:owner}
	ctx,cancel:=context.WithTimeout(context.Background(),500*time.Millisecond)
	_,err=svc.EraseSessionContext(ctx,session)
	cancel()
	if err==nil { t.Fatal("session erase ignored active queue transaction") }
	if err:=tx.Commit().Error;err!=nil { t.Fatal(err) }
	ctx,cancel=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	if deleted,err:=svc.EraseSessionContext(ctx,session);err!=nil || deleted!=0 { t.Fatalf("erase: %d %v",deleted,err) }
	for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{},&model.Event{}} {
		var count int64
		if err:=owner.Model(table).Where("event_id = ?",event.EventID).Count(&count).Error;err!=nil || count!=0 { t.Fatalf("remaining %T: %d %v",table,count,err) }
	}
	if got,err:=q.EnqueueForSessions([]*model.Event{event},true);err!=nil || len(got)!=0 { t.Fatalf("stale admission: %d %v",len(got),err) }
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
}

func TestPostgresLiveRevisionInvalidatesRemoteHub(t *testing.T) {
	ownerURL,appURL:=os.Getenv("DATABASE_URL"),os.Getenv("RLS_DATABASE_URL")
	if ownerURL=="" || appURL=="" { t.Skip("integration database required") }
	owner,err:=storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL})
	if err!=nil { t.Fatal(err) }
	ownerPool,err:=owner.DB()
	if err!=nil { t.Fatal(err) }
	defer ownerPool.Close()
	app,err:=storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:appURL})
	if err!=nil { t.Fatal(err) }
	appPool,err:=app.DB()
	if err!=nil { t.Fatal(err) }
	defer appPool.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	id:=uuid.NewString()
	session:=&model.Session{ID:id,TenantID:id}
	if err:=owner.Create(session).Error;err!=nil { t.Fatal(err) }
	defer owner.Where("id = ?",id).Delete(&model.Session{})
	remote:=service.NewLiveSessionHub()
	if err:=remote.ReconcileLiveRevision(ctx,app);err!=nil { t.Fatal(err) }
	remote.Update(session)
	remote.AddEvent(id,&model.Event{EventID:id,SessionID:id,TenantID:id})
	ch,unsub:=remote.SubscribeEvents(id)
	defer unsub()
	remote.AddEvent(id,&model.Event{EventID:id,SessionID:id,TenantID:id})
	if _,err:=(&service.ComplianceService{DB:owner}).EraseSessionContext(ctx,id);err!=nil { t.Fatal(err) }
	if err:=remote.ReconcileLiveRevision(ctx,app);err!=nil { t.Fatal(err) }
	if remote.Snapshot(id)!=nil || len(remote.EventSnapshot(id,50))!=0 { t.Fatal("remote hub retained erased data") }
	if _,ok:=<-ch;ok { t.Fatal("remote subscriber not closed") }
}

func TestPostgresDerivedErasureCoordinatesGlobalScoring(t *testing.T) {
	ownerURL := os.Getenv("DATABASE_URL")
	if ownerURL == "" { t.Skip("integration database required") }
	db, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	// The production startup migration normally installs these objects.
	if err := service.MigrateGlobalIntelligence(db); err != nil { t.Fatal(err) }
	tenant, session := uuid.NewString(), uuid.NewString()
	defer func(){
		db.Where("tenant_id = ?", tenant).Delete(&model.IntelligenceInference{})
		db.Where("tenant_id = ?", tenant).Delete(&model.Session{})
		db.Exec("DELETE FROM public.eye_dirty_sessions WHERE tenant_id = ?",tenant)
		db.Exec("DELETE FROM public.eye_scoring_checkpoints WHERE tenant_id = ?",tenant)
		db.Where("id = ?",tenant).Delete(&model.Tenant{})
	}()
	if err:=db.Create(&model.Tenant{ID:tenant,Name:tenant}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.Session{ID:session,TenantID:tenant}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.IntelligenceInference{TenantID:tenant,Kind:"session",EntityID:session}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Exec("INSERT INTO public.eye_scoring_checkpoints(tenant_id,signature,reconciled_at) VALUES (?,?,?)",tenant,"old",time.Now()).Error;err!=nil{t.Fatal(err)}
	tx:=db.Begin()
	if tx.Error!=nil{t.Fatal(tx.Error)}
	defer tx.Rollback()
	if err:=tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))","eye:global-scoring:"+tenant).Error;err!=nil{t.Fatal(err)}
	ctx,cancel:=context.WithTimeout(context.Background(),500*time.Millisecond)
	_,err=service.EraseTenantAnalytics(ctx,db,tenant)
	cancel()
	if err==nil{t.Fatal("erasure ignored active scoring transaction")}
	if err:=tx.Commit().Error;err!=nil{t.Fatal(err)}
	ctx,cancel=context.WithTimeout(context.Background(),10*time.Second)
	defer cancel()
	result,err:=service.EraseTenantAnalytics(ctx,db,tenant)
	if err!=nil||result["intelligence_inferences"]!=1{t.Fatalf("erase: %v %v",result,err)}
	for _,table:=range []string{"intelligence_inferences","eye_dirty_sessions","eye_scoring_checkpoints"}{
		var count int64
		if err:=db.Table(table).Where("tenant_id = ?",tenant).Count(&count).Error;err!=nil||count!=0{t.Fatalf("remaining %s: %d %v",table,count,err)}
	}
}

func TestPostgresExperimentAssignmentCoordinatesErasure(t *testing.T) {
	ownerURL := os.Getenv("DATABASE_URL")
	if ownerURL == "" { t.Skip("integration database required") }
	db, err := storage.OpenDatabase(&config.Config{DBDriver:"postgres",DatabaseURL:ownerURL})
	if err != nil { t.Fatal(err) }
	pool, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	tenant, session, experiment := uuid.NewString(), uuid.NewString(), uuid.NewString()
	defer func(){
		db.Where("experiment_id = ?",experiment).Delete(&model.ExperimentAssignment{})
		db.Where("id = ?",experiment).Delete(&model.Experiment{})
		db.Where("id = ?",session).Delete(&model.Session{})
	}()
	if err:=db.Create(&model.Session{ID:session,TenantID:tenant}).Error;err!=nil{t.Fatal(err)}
	if err:=db.Create(&model.Experiment{ID:experiment,TenantID:tenant,Variants:`["control"]`,Traffic:100,Enabled:true}).Error;err!=nil{t.Fatal(err)}
	tx:=db.Begin()
	if tx.Error!=nil{t.Fatal(tx.Error)}
	defer tx.Rollback()
	if err:=tx.Exec("SELECT pg_advisory_xact_lock(?)",int64(0x4559454552415345)).Error;err!=nil{t.Fatal(err)}
	ctx,cancel:=context.WithTimeout(context.Background(),500*time.Millisecond)
	_,err=(&service.ExperimentService{DB:db.WithContext(ctx)}).AssignVariant(experiment,session)
	cancel()
	if err==nil{t.Fatal("assignment ignored exclusive erasure lock")}
	if err:=tx.Commit().Error;err!=nil{t.Fatal(err)}
	svc:=&service.ExperimentService{DB:db}
	if variant,err:=svc.AssignVariant(experiment,session);err!=nil||variant!="control"{t.Fatalf("assign: %q %v",variant,err)}
	if _,err:=(&service.ComplianceService{DB:db}).EraseSession(session);err!=nil{t.Fatal(err)}
	if _,err:=svc.AssignVariant(experiment,session);err==nil{t.Fatal("erased session reassigned")}
	var count int64
	if err:=db.Model(&model.ExperimentAssignment{}).Where("experiment_id = ?",experiment).Count(&count).Error;err!=nil||count!=0{t.Fatalf("remaining assignments: %d %v",count,err)}
}
