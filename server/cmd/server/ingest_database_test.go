package main

import (
	"context"
	"fmt"
	"sync"
	"sort"
	"strings"
	"os"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/config"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/repository"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"github.com/arashrasoulzadeh/eye/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPostgresScopedIngestPool(t *testing.T) {
	runtimeURL, ingestURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if runtimeURL == "" || ingestURL == "" { t.Skip("disposable PostgreSQL role fixture required") }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg := &config.Config{DBDriver:"postgres", DBMigrationMode:"external", EnablePostgresRLS:true, DatabaseURL:runtimeURL, IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	bad:=*cfg
	bad.IngestDatabaseURL=runtimeURL
	if _,closeBad,err:=openIngestDatabase(ctx,runtime,&bad);err==nil { closeBad();t.Fatal("bypass role accepted") }
	prefix:=uuid.NewString()
	a,b:=prefix+"-a",prefix+"-b"
	defer func(){
		for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err:=runtime.Where("event_id LIKE ?",prefix+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		for _,table:=range []any{&model.Event{},&model.EventBucket{},&model.AggregateCount{},&model.Session{}} {
			if err:=runtime.Where("tenant_id IN ?",[]string{a,b}).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err := runtime.Exec("DELETE FROM eye_dirty_sessions WHERE tenant_id IN ?", []string{a,b}).Error; err != nil { t.Errorf("cleanup dirty sessions: %v", err) }
	}()
	for _,tenant:=range []string{a,b} {
		if err:=runtime.Create(&model.Session{ID:tenant,TenantID:tenant}).Error;err!=nil { t.Fatal(err) }
	}
	// Clear the initial session captures so the next rows must come from
	// the scoped drain, without giving that role direct queue privileges.
	if err := runtime.Exec("DELETE FROM eye_dirty_sessions WHERE tenant_id IN ?", []string{a,b}).Error; err != nil { t.Fatal(err) }
	q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,MinPerDrain:50}
	events:=[]*model.Event{
		{EventID:prefix+"-1",TenantID:a,SessionID:a,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
		{EventID:prefix+"-2",TenantID:b,SessionID:b,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
		{EventID:prefix+"-3",TenantID:a,SessionID:b,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
	}
	if got,err:=q.EnqueueForSessions(events,true);err!=nil||len(got)!=2 { t.Fatalf("admission: %d %v",len(got),err) }
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
	var captured int64
	if err := runtime.Table("eye_dirty_sessions").Where("tenant_id IN ?", []string{a,b}).Count(&captured).Error; err != nil || captured != 2 {
		t.Fatalf("scoped drain dirty session captures: count=%d err=%v", captured, err)
	}
	if err := scoped.Table("eye_dirty_sessions").Count(&captured).Error; err == nil { t.Fatal("ingestion role can directly read the global dirty queue") }
	if err:=scoped.Transaction(func(tx *gorm.DB)error{
		if err:=storage.SetTenantContext(tx,a);err!=nil { return err }
		for _,table:=range []any{&model.Event{},&model.Session{},&model.AggregateCount{},&model.EventBucket{}} {
			var count int64
			if err:=tx.Model(table).Where("tenant_id = ?",b).Count(&count).Error;err!=nil { return err }
			if count!=0 { t.Errorf("foreign rows visible in %T",table) }
			if err:=tx.Model(table).Where("tenant_id = ?",a).Count(&count).Error;err!=nil { return err }
			if count==0 { t.Errorf("own rows missing in %T",table) }
		}
		return nil
	});err!=nil { t.Fatal(err) }
	var count int64
	if err:=scoped.Model(&model.Event{}).Where("tenant_id IN ?",[]string{a,b}).Count(&count).Error;err!=nil||count!=0 { t.Fatalf("unscoped read: %d %v",count,err) }
	if err:=scoped.Model(&model.AdminUser{}).Count(&count).Error;err==nil { t.Fatal("worker can read admin users") }
	if err:=scoped.Model(&model.Session{}).Where("id = ?",a).Update("tenant_id",b).Error;err==nil { t.Fatal("worker can change session ownership") }
}

func TestPostgresScopedIngestPreflight(t *testing.T) {
	runtimeURL, ingestURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if runtimeURL=="" || ingestURL=="" { t.Skip("disposable PostgreSQL role fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DBMigrationMode:"external",EnablePostgresRLS:true,DatabaseURL:runtimeURL,IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	scopedPool,err:=scoped.DB()
	if err!=nil { t.Fatal(err) }
	// Detect accidental nested pool acquisition during admission.
	scopedPool.SetMaxOpenConns(1)
	prefix:=uuid.NewString()
	a,b:=prefix+"-a",prefix+"-b"
	defer func(){
		for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err:=runtime.Where("event_id LIKE ?",prefix+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err:=runtime.Where("session_id IN ?",[]string{a,b}).Delete(&model.ExperimentAssignment{}).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		for _,table:=range []any{&model.Event{},&model.EventBucket{},&model.AggregateCount{},&model.Session{},&model.Experiment{},&model.Schema{}} {
			if err:=runtime.Where("tenant_id IN ?",[]string{a,b}).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err:=runtime.Where("id IN ?",[]string{a,b}).Delete(&model.Tenant{}).Error;err!=nil { t.Errorf("cleanup: %v",err) }
	}()
	for _,tenant:=range []string{a,b} {
		if err:=runtime.Create(&model.Tenant{ID:tenant,Name:tenant,Tier:"free",APIKey:"private-hash"}).Error;err!=nil { t.Fatal(err) }
		if err:=runtime.Create(&model.Session{ID:tenant,TenantID:tenant}).Error;err!=nil { t.Fatal(err) }
		if err:=runtime.Create(&model.Experiment{ID:tenant,TenantID:tenant,Name:"test"}).Error;err!=nil { t.Fatal(err) }
	}
	if err:=runtime.Create(&model.ExperimentAssignment{ExperimentID:a,SessionID:a,Variant:"own",AssignedAt:1}).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Create(&model.ExperimentAssignment{ExperimentID:b,SessionID:a,Variant:"foreign",AssignedAt:2}).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Create(&model.Event{EventID:prefix+"-legacy",TenantID:b,SessionID:b,EventName:"click",IngestTS:time.Now()}).Error;err!=nil { t.Fatal(err) }
	if err:=scoped.Transaction(func(tx *gorm.DB)error{
		if err:=storage.SetTenantContext(tx,a);err!=nil { return err }
		var count int64
		if err:=tx.Model(&model.Tenant{}).Where("id = ?",b).Count(&count).Error;err!=nil { return err }
		if count!=0 { t.Fatal("foreign tenant metadata visible") }
		if err:=tx.Model(&model.ExperimentAssignment{}).Where("experiment_id = ?",b).Count(&count).Error;err!=nil { return err }
		if count!=0 { t.Fatal("foreign assignment visible") }
		return nil
	});err!=nil { t.Fatal(err) }
	var hashes []string
	if err:=scoped.Model(&model.Tenant{}).Pluck("api_key",&hashes).Error;err==nil { t.Fatal("ingestion role can read credential hashes") }
	q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,MinPerDrain:50}
	repo:=repository.New(runtime)
	quota:=&service.TenantQuotaLimiter{DB:runtime}
	limiter:=service.NewTenantRateLimiter()
	regular:=&service.IngestService{Repo:repo,Queue:q,ScopedPreflight:scoped,SetTenantContext:storage.SetTenantContext,QuotaLimiter:quota,TierLimiter:limiter,ExpSvc:&service.ExperimentService{DB:runtime},SchemaMode:"reject"}
	stream:=&service.StreamIngestPipeline{Repo:repo,Queue:q,ScopedPreflight:scoped,SetTenantContext:storage.SetTenantContext,QuotaLimiter:quota,TierLimiter:limiter,SchemaMode:"reject"}
	event:=func(id,sid string,ts float64)map[string]any{return map[string]any{"event_id":id,"session_id":sid,"event_name":"click","client_ts":ts,"payload":map[string]any{},"dims":map[string]any{}}}
	if accepted,rejected:=regular.IngestForTenant(a,[]map[string]any{event(prefix+"-regular",a,1),event(prefix+"-foreign",b,2),event(prefix+"-legacy",a,3)});accepted!=1||rejected!=2 { t.Fatalf("regular: %d/%d",accepted,rejected) }
	if accepted,rejected:=stream.IngestForTenant(a,[]map[string]any{event(prefix+"-stream",a,4)});accepted!=1||rejected!=0 { t.Fatalf("stream: %d/%d",accepted,rejected) }
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
	var stored model.Event
	if err:=runtime.First(&stored,"event_id = ?",prefix+"-regular").Error;err!=nil { t.Fatal(err) }
	if stored.ExperimentID!=a || stored.Variant!="own" { t.Fatalf("wrong experiment: %s %s",stored.ExperimentID,stored.Variant) }
}


func TestPostgresScopedIngestBootstrap(t *testing.T) {
	runtimeURL, ingestURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if runtimeURL=="" || ingestURL=="" { t.Skip("disposable PostgreSQL role fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DBMigrationMode:"external",EnablePostgresRLS:true,DatabaseURL:runtimeURL,IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	admin:=&service.AdminService{Repo:repository.New(runtime),Salt:"test-bootstrap-salt"}
	auth:=&service.IngestBootstrap{DB:scoped,Salt:admin.Salt}
	key:="test-bootstrap-key-"+uuid.NewString()
	a,err:=admin.CreateTenant("bootstrap-a",key)
	if err!=nil { t.Fatal(err) }
	defer runtime.Where("id = ?",a.ID).Delete(&model.Tenant{})
	b,err:=admin.CreateTenant("bootstrap-b",key)
	if err!=nil { t.Fatal(err) }
	defer runtime.Where("id = ?",b.ID).Delete(&model.Tenant{})
	s1,s2,s3:=uuid.NewString(),uuid.NewString(),uuid.NewString()
	defer runtime.Where("id IN ?",[]string{s1,s2,s3}).Delete(&model.Session{})
	for _,s:=range []model.Session{{ID:s1,TenantID:a.ID},{ID:s2,TenantID:a.ID},{ID:s3,TenantID:b.ID}} {
		if err:=runtime.Create(&s).Error;err!=nil { t.Fatal(err) }
	}
	if got,ok:=auth.Authenticate(ctx,[]string{s1,s2,s1},key);!ok||got!=a.ID { t.Fatalf("valid batch: %q %v",got,ok) }
	if !auth.VerifyTenantKey(a.ID,key) { t.Fatal("valid session creation key rejected") }
	for _,sessions:=range [][]string{{s1,s3},{s1,"missing"},{""},nil} {
		if got,ok:=auth.Authenticate(ctx,sessions,key);ok||got!="" { t.Fatal("invalid batch authenticated") }
	}
	if _,ok:=auth.Authenticate(ctx,[]string{s1},"wrong");ok { t.Fatal("wrong key accepted") }
	if auth.VerifyTenantKey(a.ID,"wrong") { t.Fatal("wrong session key accepted") }
	newKey,err:=admin.RotateKey(a.ID)
	if err!=nil { t.Fatal(err) }
	if _,ok:=auth.Authenticate(ctx,[]string{s1},key);ok { t.Fatal("old rotated key accepted") }
	if _,ok:=auth.Authenticate(ctx,[]string{s1},newKey);!ok { t.Fatal("new key rejected") }
	if err:=runtime.Model(&model.Tenant{}).Where("id = ?",a.ID).Update("api_key_expires_at",time.Now().Add(-time.Hour)).Error;err!=nil { t.Fatal(err) }
	if auth.VerifyTenantKey(a.ID,newKey) { t.Fatal("expired key accepted") }
	if _,ok:=auth.Authenticate(ctx,[]string{s1},newKey);ok { t.Fatal("expired batch accepted") }
	newKey,err=admin.RotateKey(a.ID)
	if err!=nil { t.Fatal(err) }
	if err:=admin.RevokeKey(a.ID);err!=nil { t.Fatal(err) }
	if auth.VerifyTenantKey(a.ID,newKey) { t.Fatal("revoked key accepted") }
	if _,ok:=auth.Authenticate(ctx,[]string{s1},newKey);ok { t.Fatal("revoked batch accepted") }
	var hashes []string
	if err:=scoped.Model(&model.Tenant{}).Pluck("api_key",&hashes).Error;err==nil { t.Fatal("credential hashes readable") }
	var count int64
	if err:=scoped.Model(&model.Session{}).Where("id IN ?",[]string{s1,s2,s3}).Count(&count).Error;err!=nil||count!=0 { t.Fatalf("unscoped session visibility: %d %v",count,err) }
	var allowed bool
	if err:=runtime.Raw("SELECT has_function_privilege(current_user, 'public.eye_authenticate_ingest(jsonb,text)', 'EXECUTE')").Scan(&allowed).Error;err!=nil||allowed { t.Fatalf("unexpected runtime function privilege: %v %v",allowed,err) }
}


func TestPostgresScopedIngestAtomicQuota(t *testing.T) {
	runtimeURL, ingestURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if runtimeURL=="" || ingestURL=="" { t.Skip("disposable PostgreSQL role fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DBMigrationMode:"external",EnablePostgresRLS:true,DatabaseURL:runtimeURL,IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	id:=uuid.NewString()
	defer func(){
		for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err:=runtime.Where("event_id LIKE ?",id+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		for _,table:=range []any{&model.Event{},&model.EventBucket{},&model.AggregateCount{},&model.Session{}} {
			if err:=runtime.Where("tenant_id = ?",id).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err:=runtime.Where("id = ?",id).Delete(&model.Tenant{}).Error;err!=nil { t.Errorf("cleanup tenant: %v",err) }
	}()
	if err:=runtime.Create(&model.Tenant{ID:id,MonthlyEventLimit:25,MonthlyStorageLimit:100}).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Create(&model.Session{ID:id,TenantID:id}).Error;err!=nil { t.Fatal(err) }
	now:=time.Now().UTC()
	event:=func(suffix string)*model.Event {
		return &model.Event{EventID:id+"-"+suffix,TenantID:id,SessionID:id,EventName:"click",Payload:"é",Dims:"{}",IngestTS:now}
	}
	if err:=runtime.Create(event("persisted")).Error;err!=nil { t.Fatal(err) }
	worker:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,MinPerDrain:50,EnforceQuotas:true}
	if got,err:=worker.EnqueueForSessions([]*model.Event{event("pending")},true);err!=nil||len(got)!=1 { t.Fatalf("initial pending: %d %v",len(got),err) }
	// Drain while independent request transactions compete for the same
	// remaining slots. A consistent snapshot cannot count a row twice or
	// miss it as it moves from the queue into the event table.
	workerCtx,stop:=context.WithCancel(ctx)
	drainDone:=make(chan error,1)
	go func(){
		for {
			if workerCtx.Err()!=nil { drainDone<-nil;return }
			if err:=worker.Drain(workerCtx);err!=nil {
				if workerCtx.Err()!=nil { drainDone<-nil } else { drainDone<-err }
				return
			}
			select { case <-workerCtx.Done(): drainDone<-nil;return; case <-time.After(5*time.Millisecond): }
		}
	}()
	var wg sync.WaitGroup
	type result struct{ count int; err error }
	results:=make(chan result,8)
	start:=make(chan struct{})
	for i:=0;i<8;i++ {
		wg.Add(1)
		go func(i int){
			defer wg.Done()
			<-start
			q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,EnforceQuotas:true}
			events:=make([]*model.Event,10)
			for j:=range events { events[j]=event(fmt.Sprintf("%d-%d",i,j)) }
			got,err:=q.EnqueueForSessions(events,true)
			results<-result{len(got),err}
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	stop()
	if err:=<-drainDone;err!=nil { t.Fatal(err) }
	total:=0
	for result:=range results {
		if result.err!=nil { t.Errorf("concurrent admission: %v",result.err) }
		total+=result.count
	}
	if total!=23 { t.Fatalf("concurrent accepted=%d want 23",total) }
	if got,err:=worker.EnqueueForSessions([]*model.Event{event("overflow")},true);err!=nil||len(got)!=0 { t.Fatalf("quota exceeded: %d %v",len(got),err) }
	if err:=worker.Drain(ctx);err!=nil { t.Fatal(err) }
	usage,err:=(&service.UsageService{DB:runtime}).Current(id,now)
	if err!=nil||usage.EventCount!=25||usage.StorageBytes!=100 { t.Fatalf("final usage: %+v %v",usage,err) }
	var receipts int64
	if err:=runtime.Model(&model.IngestReceipt{}).Where("tenant_id = ?",id).Count(&receipts).Error;err!=nil||receipts!=24 { t.Fatalf("accepted receipts: %d %v",receipts,err) }
	t.Logf("ATOMIC_QUOTA attempted=80 concurrent_accepted=%d final_events=%d final_bytes=%d",total,usage.EventCount,usage.StorageBytes)
}


func TestPostgresScopedIngestQuotaReadCost(t *testing.T) {
	runtimeURL, ingestURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL")
	if runtimeURL=="" || ingestURL=="" || os.Getenv("EYE_RUN_INGEST_LOAD")!="1" { t.Skip("disposable PostgreSQL benchmark fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DBMigrationMode:"external",EnablePostgresRLS:true,DatabaseURL:runtimeURL,IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	id:=uuid.NewString()
	defer func(){
		for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err:=runtime.Where("event_id LIKE ?",id+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		for _,table:=range []any{&model.Event{},&model.Session{}} {
			if err:=runtime.Where("tenant_id = ?",id).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err:=runtime.Where("id = ?",id).Delete(&model.Tenant{}).Error;err!=nil { t.Errorf("cleanup tenant: %v",err) }
	}()
	const rawCount=20000
	const pendingCount=5000
	const payloadBytes=514
	if err:=runtime.Create(&model.Tenant{ID:id,MonthlyEventLimit:rawCount+pendingCount,MonthlyStorageLimit:(rawCount+pendingCount)*payloadBytes}).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Create(&model.Session{ID:id,TenantID:id}).Error;err!=nil { t.Fatal(err) }
	now:=time.Now().UTC()
	event:=func(suffix string)*model.Event {
		return &model.Event{EventID:id+"-"+suffix,TenantID:id,SessionID:id,EventName:"click",Payload:strings.Repeat("x",512),Dims:"{}",IngestTS:now}
	}
	raw:=make([]*model.Event,rawCount)
	for i:=range raw { raw[i]=event(fmt.Sprintf("raw-%d",i)) }
	if err:=runtime.WithContext(ctx).CreateInBatches(raw,250).Error;err!=nil { t.Fatal(err) }
	pending:=make([]*model.Event,pendingCount)
	for i:=range pending { pending[i]=event(fmt.Sprintf("pending-%d",i)) }
	seed:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext}
	if got,err:=seed.EnqueueForSessions(pending,true);err!=nil||len(got)!=pendingCount { t.Fatalf("seed: %d %v",len(got),err) }
	q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,EnforceQuotas:true}
	measure:=func(label string){
		t.Helper()
		durations:=make([]float64,0,9)
		for i:=0;i<10;i++ {
			start:=time.Now()
			got,err:=q.EnqueueForSessions([]*model.Event{event("rejected")},true)
			elapsed:=float64(time.Since(start))/float64(time.Millisecond)
			if err!=nil||len(got)!=0 { t.Fatalf("%s quota: %d %v",label,len(got),err) }
			if i>0 { durations=append(durations,elapsed) }
		}
		sort.Float64s(durations)
		t.Logf("QUOTA_READ_COST mode=%s raw=%d pending=%d median_ms=%.3f samples=%d",label,rawCount,pendingCount,durations[len(durations)/2],len(durations))
	}
	measure("indexed_bytes")
	if os.Getenv("EYE_TEST_MATERIALIZED_QUOTA")=="1" {
		if err:=storage.ValidateMaterializedQuotaUsage(scoped);err!=nil { t.Fatal(err) }
		q.MaterializedQuotaUsage=true
		measure("materialized_bytes")
		q.MaterializedQuotaUsage=false
	}
	// The same physical rows, but without precomputed metadata, exercise
	// the compatibility path. No drain or concurrent writer in this test.
	if err:=runtime.Model(&model.PendingStreamEvent{}).Where("quota_tenant_id = ?",id).Updates(map[string]any{"quota_tenant_id":nil,"quota_month":nil,"quota_bytes":nil}).Error;err!=nil { t.Fatal(err) }
	measure("legacy_bytes")
	month:=time.Date(now.Year(),now.Month(),1,0,0,0,0,time.UTC).Unix()
	if err:=runtime.Model(&model.PendingStreamEvent{}).Where("event_id LIKE ?",id+"-pending-%").Updates(map[string]any{"quota_tenant_id":id,"quota_month":month,"quota_bytes":payloadBytes}).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Model(&model.Tenant{}).Where("id = ?",id).Updates(map[string]any{"monthly_event_limit":100,"monthly_storage_limit":0}).Error;err!=nil { t.Fatal(err) }
	measure("indexed_count_only_limit100")
	var receipts int64
	if err:=runtime.Model(&model.IngestReceipt{}).Where("tenant_id = ?",id).Count(&receipts).Error;err!=nil||receipts!=pendingCount { t.Fatalf("unexpected receipt count: %d %v",receipts,err) }
}


func TestPostgresMaterializedMonthlyUsage(t *testing.T) {
	runtimeURL, ingestURL, ownerURL := os.Getenv("RUNTIME_DATABASE_URL"), os.Getenv("INGEST_DATABASE_URL"), os.Getenv("DATABASE_URL")
	if runtimeURL=="" || ingestURL=="" || ownerURL=="" || os.Getenv("EYE_TEST_MATERIALIZED_QUOTA")!="1" { t.Skip("materialized quota fixture required") }
	ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second)
	defer cancel()
	cfg:=&config.Config{DBDriver:"postgres",DBMigrationMode:"external",EnablePostgresRLS:true,DatabaseURL:runtimeURL,IngestDatabaseURL:ingestURL}
	runtime,err:=storage.OpenDatabase(cfg)
	if err!=nil { t.Fatal(err) }
	pool,err:=runtime.DB()
	if err!=nil { t.Fatal(err) }
	defer pool.Close()
	scoped,closeScoped,err:=openIngestDatabase(ctx,runtime,cfg)
	if err!=nil { t.Fatal(err) }
	defer closeScoped()
	if err:=storage.ValidateMaterializedQuotaUsage(scoped);err!=nil { t.Fatal(err) }
	ownerCfg:=*cfg
	ownerCfg.DatabaseURL=ownerURL
	owner,err:=storage.OpenDatabase(&ownerCfg)
	if err!=nil { t.Fatal(err) }
	ownerPool,err:=owner.DB()
	if err!=nil { t.Fatal(err) }
	defer ownerPool.Close()
	// Even an owner must not truncate the tracked hypertable inadvertently.
	tx:=owner.Begin()
	if tx.Error!=nil { t.Fatal(tx.Error) }
	if err:=tx.Exec("TRUNCATE public.events").Error;err==nil {
		tx.Rollback()
		t.Fatal("tracked event TRUNCATE succeeded")
	}
	tx.Rollback()
	prefix:=uuid.NewString()
	a,b:=prefix+"-a",prefix+"-b"
	defer func(){
		for _,table:=range []any{&model.PendingStreamEvent{},&model.IngestReceipt{}} {
			if err:=runtime.Where("event_id LIKE ?",prefix+"%").Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		for _,table:=range []any{&model.Event{},&model.EventBucket{},&model.AggregateCount{},&model.Session{}} {
			if err:=runtime.Where("tenant_id IN ?",[]string{a,b}).Delete(table).Error;err!=nil { t.Errorf("cleanup: %v",err) }
		}
		if err:=runtime.Where("id IN ?",[]string{a,b}).Delete(&model.Tenant{}).Error;err!=nil { t.Errorf("cleanup: %v",err) }
	}()
	for _,id:=range []string{a,b} {
		if err:=runtime.Create(&model.Tenant{ID:id,MonthlyEventLimit:3,MonthlyStorageLimit:12}).Error;err!=nil { t.Fatal(err) }
		if err:=runtime.Create(&model.Session{ID:id,TenantID:id}).Error;err!=nil { t.Fatal(err) }
	}
	now:=time.Now().UTC()
	month:=time.Date(now.Year(),now.Month(),1,0,0,0,0,time.UTC)
	event:=func(suffix,tenant string)*model.Event {
		return &model.Event{EventID:prefix+"-"+suffix,TenantID:tenant,SessionID:tenant,EventName:"click",Payload:"é",Dims:"{}",IngestTS:now}
	}
	type usage struct{ EventCount,StorageBytes int64 }
	verify:=func(tenant string,when time.Time,wantCount,wantBytes int64){
		t.Helper()
		expected,err:=(&service.UsageService{DB:runtime}).Current(tenant,when)
		if err!=nil { t.Fatal(err) }
		var got usage
		if err:=scoped.Transaction(func(tx *gorm.DB)error{
			if err:=storage.SetTenantContext(tx,tenant);err!=nil { return err }
			period:=time.Date(when.Year(),when.Month(),1,0,0,0,0,time.UTC)
			return tx.Raw("SELECT event_count,storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ? AND month_start = ?",tenant,period.Unix()).Scan(&got).Error
		});err!=nil { t.Fatal(err) }
		if got.EventCount!=wantCount||got.StorageBytes!=wantBytes||expected.EventCount!=wantCount||expected.StorageBytes!=wantBytes { t.Fatalf("materialized=%+v raw=%+v want=%d/%d",got,expected,wantCount,wantBytes) }
	}
	raw:=event("raw",a)
	if err:=runtime.Create(raw).Error;err!=nil { t.Fatal(err) }
	if err:=runtime.Create(event("other",b)).Error;err!=nil { t.Fatal(err) }
	verify(a,now,1,4)
	verify(b,now,1,4)
	// Rollback must undo the trigger update too.
	rollback:=runtime.Begin()
	if rollback.Error!=nil { t.Fatal(rollback.Error) }
	if err:=rollback.Create(event("rollback",a)).Error;err!=nil { rollback.Rollback();t.Fatal(err) }
	rollback.Rollback()
	verify(a,now,1,4)
	if err:=runtime.Model(&model.Event{}).Where("event_id = ?",raw.EventID).Update("payload","éé").Error;err!=nil { t.Fatal(err) }
	verify(a,now,1,6)
	// Verify UPDATE accounting when the tenant changes without moving
	// the row between TimescaleDB chunks.
	if err:=runtime.Model(&model.Event{}).Where("event_id = ?",raw.EventID).Updates(map[string]any{"tenant_id":b,"session_id":b}).Error;err!=nil { t.Fatal(err) }
	verify(a,now,0,0)
	verify(b,now,2,10)
	// TimescaleDB does not support arbitrary UPDATEs of the partitioning
	// timestamp across chunk boundaries. Exercise a transactional historical
	// relocation via DELETE + INSERT instead; both monthly ledgers must
	// reconcile with the actual retained rows.
	prior:=month.Add(-time.Hour)
	raw.TenantID,raw.SessionID,raw.IngestTS,raw.Payload=b,b,prior,"éé"
	if err:=runtime.Transaction(func(tx *gorm.DB)error{
		if err:=tx.Where("event_id = ?",raw.EventID).Delete(&model.Event{}).Error;err!=nil { return err }
		return tx.Create(raw).Error
	});err!=nil { t.Fatal(err) }
	verify(b,now,1,4)
	verify(b,prior,1,6)
	if err:=runtime.Where("event_id = ?",raw.EventID).Delete(&model.Event{}).Error;err!=nil { t.Fatal(err) }
	verify(b,prior,0,0)
	q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,MinPerDrain:50,EnforceQuotas:true,MaterializedQuotaUsage:true}
	events:=[]*model.Event{event("one",a),event("two",a),event("three",a),event("over",a)}
	if got,err:=q.EnqueueForSessions(events,true);err!=nil||len(got)!=3 { t.Fatalf("materialized admission: %d %v",len(got),err) }
	verify(a,now,0,0)
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
	verify(a,now,3,12)
	if got,err:=q.EnqueueForSessions([]*model.Event{event("still-full",a)},true);err!=nil||len(got)!=0 { t.Fatalf("drain released capacity: %d %v",len(got),err) }
	// Ordinary retention/erasure-style deletes release current usage.
	if err:=runtime.Where("event_id = ?",events[0].EventID).Delete(&model.Event{}).Error;err!=nil { t.Fatal(err) }
	verify(a,now,2,8)
	if got,err:=q.EnqueueForSessions([]*model.Event{event("replacement",a)},true);err!=nil||len(got)!=1 { t.Fatalf("released capacity: %d %v",len(got),err) }
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
	verify(a,now,3,12)
	var count int64
	if err:=scoped.Transaction(func(tx *gorm.DB)error{
		if err:=storage.SetTenantContext(tx,a);err!=nil { return err }
		return tx.Table("public.eye_monthly_event_usage").Where("tenant_id = ?",b).Count(&count).Error
	});err!=nil||count!=0 { t.Fatalf("foreign summary visible: %d %v",count,err) }
	if err:=scoped.Exec("UPDATE public.eye_monthly_event_usage SET event_count = 0 WHERE tenant_id = ?",a).Error;err==nil { t.Fatal("ingestion role can alter usage ledger") }
	if err:=runtime.Exec("UPDATE public.eye_monthly_event_usage SET event_count = 0 WHERE tenant_id = ?",a).Error;err==nil { t.Fatal("shared runtime can alter usage ledger") }
}
