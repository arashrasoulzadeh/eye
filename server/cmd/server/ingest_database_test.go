package main

import (
	"context"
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
	}()
	for _,tenant:=range []string{a,b} {
		if err:=runtime.Create(&model.Session{ID:tenant,TenantID:tenant}).Error;err!=nil { t.Fatal(err) }
	}
	q:=&service.IngestQueue{DB:scoped,SetTenantContext:storage.SetTenantContext,MinPerDrain:50}
	events:=[]*model.Event{
		{EventID:prefix+"-1",TenantID:a,SessionID:a,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
		{EventID:prefix+"-2",TenantID:b,SessionID:b,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
		{EventID:prefix+"-3",TenantID:a,SessionID:b,EventName:"click",Payload:"{}",Dims:"{}",IngestTS:time.Now()},
	}
	if got,err:=q.EnqueueForSessions(events,true);err!=nil||len(got)!=2 { t.Fatalf("admission: %d %v",len(got),err) }
	if err:=q.Drain(ctx);err!=nil { t.Fatal(err) }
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
