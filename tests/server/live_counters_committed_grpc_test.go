package test

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCommittedGRPCCountersAcrossReplicas(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"counters.db")
	writer,err:=gorm.Open(sqlite.Open(path),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	reader,err:=gorm.Open(sqlite.Open(path),&gorm.Config{})
	if err!=nil { t.Fatal(err) }
	for _,db:=range []*gorm.DB{writer,reader}{
		pool,err:=db.DB()
		if err!=nil { t.Fatal(err) }
		t.Cleanup(func(){ _=pool.Close() })
	}
	if err:=writer.AutoMigrate(&model.Event{});err!=nil { t.Fatal(err) }
	insert:=func(id,tenant string){
		t.Helper()
		if err:=writer.Create(&model.Event{EventID:id,TenantID:tenant,SessionID:"s1",ClientTS:1,Payload:"{}",Dims:"{}"}).Error;err!=nil { t.Fatal(err) }
	}
	insert("first","tenant-a")
	insert("other","tenant-b")
	makeClient:=func(db *gorm.DB) eyev1.CollectorClient {
		t.Helper()
		hub:=service.NewLiveCounterHub()
		for i:=0;i<5;i++ { hub.Increment("tenant-a") }
		listener:=bufconn.Listen(1<<20)
		server:=grpc.NewServer()
		eyev1.RegisterCollectorServer(server,&service.QueryStreamServer{Svc:&service.QueryService{DB:db},Hub:hub,LiveCounterPollInterval:20*time.Millisecond})
		go func(){ _=server.Serve(listener) }()
		t.Cleanup(func(){ server.Stop(); _=listener.Close() })
		conn,err:=grpc.NewClient("passthrough:///bufnet",grpc.WithContextDialer(func(ctx context.Context,_ string)(net.Conn,error){return listener.DialContext(ctx)}),grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err!=nil { t.Fatal(err) }
		t.Cleanup(func(){ _=conn.Close() })
		return eyev1.NewCollectorClient(conn)
	}
	first,second:=makeClient(writer),makeClient(reader)
	ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
	defer cancel()
	req:=&eyev1.LiveCountersRequest{TenantId:"tenant-a"}
	open:=func(client eyev1.CollectorClient)(eyev1.Collector_LiveCountersClient,context.CancelFunc){
		t.Helper()
		c,stop:=context.WithCancel(metadata.AppendToOutgoingContext(ctx,service.LiveCounterModeKey,service.LiveCounterCommittedMode))
		stream,err:=client.LiveCounters(c,req)
		if err!=nil { stop();t.Fatal(err) }
		header,err:=stream.Header()
		if err!=nil || len(header.Get(service.LiveCounterAckKey))!=1 || header.Get(service.LiveCounterAckKey)[0]!=service.LiveCounterCommittedAck { stop();t.Fatalf("missing committed acknowledgement: %v %v",header,err) }
		return stream,stop
	}
	expectCount:=func(stream eyev1.Collector_LiveCountersClient,want int64){
		t.Helper()
		msg,err:=stream.Recv()
		if err!=nil || msg.GetCount()!=want { t.Fatalf("committed count: %v %v want=%d",msg,err,want) }
	}
	stream,stop:=open(first)
	defer stop()
	expectCount(stream,1)
	insert("second","tenant-a")
	insert("other2","tenant-b")
	expectCount(stream,2)
	stop()
	resumed,stopSecond:=open(second)
	defer stopSecond()
	expectCount(resumed,2)
	if err:=writer.Where("event_id = ?","first").Delete(&model.Event{}).Error;err!=nil { t.Fatal(err) }
	expectCount(resumed,1)

	legacyCtx,stopLegacy:=context.WithCancel(ctx)
	defer stopLegacy()
	legacy,err:=second.LiveCounters(legacyCtx,req)
	if err!=nil { t.Fatal(err) }
	expectCount(legacy,5)
	header,err:=legacy.Header()
	if err!=nil || len(header.Get(service.LiveCounterAckKey))!=0 { t.Fatalf("legacy mode changed: %v %v",header,err) }

	// The committed mode cannot be an unscoped global count or silently
	// fallback to the process-local hub if the DB read fails.
	for _,tc:=range []struct{tenant string; modes []string}{
		{"",[]string{service.LiveCounterCommittedMode}},
		{"tenant-a",[]string{"unsupported"}},
		{"tenant-a",[]string{service.LiveCounterCommittedMode,service.LiveCounterCommittedMode}},
	}{
		md:=metadata.MD{}
		md.Set(service.LiveCounterModeKey,tc.modes...)
		c,stop:=context.WithCancel(metadata.NewOutgoingContext(ctx,md))
		s,err:=second.LiveCounters(c,&eyev1.LiveCountersRequest{TenantId:tc.tenant})
		if err==nil { _,err=s.Recv() }
		stop()
		if status.Code(err)!=codes.InvalidArgument { t.Fatalf("invalid mode/scope: %v",err) }
	}
	if err:=writer.Migrator().DropTable(&model.Event{});err!=nil { t.Fatal(err) }
	if _,err:=resumed.Recv();status.Code(err)!=codes.Unavailable { t.Fatalf("read failure fabricated a count: %v",err) }
}
