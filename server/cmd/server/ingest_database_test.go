package main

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
