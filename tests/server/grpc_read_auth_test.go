package test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/handler"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestAdminGRPCReadAuthentication(t *testing.T) {
	db:=newQueryStreamTestDB(t)
	if err:=db.AutoMigrate(&model.AdminSession{},&model.AdminUser{});err!=nil { t.Fatal(err) }
	if err:=db.Create(&model.Event{EventID:"private",TenantID:"tenant-a",SessionID:"s1",ClientTS:1,Payload:"{}",Dims:"{}"}).Error;err!=nil { t.Fatal(err) }
	const adminKey="fixture-admin-key"
	const token="fixture-admin-session"
	hash:=sha256.Sum256([]byte(token))
	if err:=db.Create(&model.AdminUser{ID:"user-a",Email:"admin@example.test",Role:"admin",Status:"active"}).Error;err!=nil { t.Fatal(err) }
	session:=model.AdminSession{ID:"admin-session",UserID:"user-a",Email:"admin@example.test",TokenHash:hex.EncodeToString(hash[:]),CreatedAt:time.Now().Unix(),ExpiresAt:time.Now().Add(time.Hour).Unix()}
	if err:=db.Create(&session).Error;err!=nil { t.Fatal(err) }
	hub:=service.NewLiveCounterHub()
	hub.Increment("tenant-a")
	lis:=bufconn.Listen(1<<20)
	gs:=grpc.NewServer(grpc.StreamInterceptor(handler.AdminGRPCStreamAuth(db,adminKey)))
	eyev1.RegisterCollectorServer(gs,&service.QueryStreamServer{Svc:&service.QueryService{DB:db},Hub:hub,PageSize:1})
	healthSrv:=health.NewServer()
	healthSrv.SetServingStatus("eye.v1.Collector",healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(gs,healthSrv)
	go func(){ _=gs.Serve(lis) }()
	defer gs.Stop()
	defer lis.Close()
	conn,err:=grpc.NewClient("passthrough:///bufnet",grpc.WithContextDialer(func(ctx context.Context,_ string)(net.Conn,error){ return lis.DialContext(ctx) }),grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err!=nil { t.Fatal(err) }
	defer conn.Close()
	client:=eyev1.NewCollectorClient(conn)
	ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
	defer cancel()
	query:=&eyev1.QueryStreamRequest{TenantId:"tenant-a"}
	counter:=&eyev1.LiveCountersRequest{TenantId:"tenant-a"}
	for _,tc:=range []struct{name string; pairs []string}{
		{"missing",nil},
		{"wrong",[]string{"x-admin-key","wrong"}},
		{"ingest-only",[]string{"x-api-key","tenant-ingestion-key"}},
		{"duplicate",[]string{"x-admin-key",adminKey,"x-admin-key","wrong"}},
		{"invalid-session",[]string{"x-admin-session","unknown"}},
		{"invalid-session-with-key",[]string{"x-admin-session","unknown","x-admin-key",adminKey}},
	}{
		t.Run(tc.name,func(t *testing.T){
			c,stop:=context.WithCancel(metadata.AppendToOutgoingContext(ctx,tc.pairs...))
			defer stop()
			q,err:=client.QueryStream(c,query)
			if err==nil { _,err=q.Recv() }
			if status.Code(err)!=codes.Unauthenticated { t.Fatalf("query: %v",err) }
			live,err:=client.LiveCounters(c,counter)
			if err==nil { _,err=live.Recv() }
			if status.Code(err)!=codes.Unauthenticated { t.Fatalf("counter: %v",err) }
		})
	}
	// The same admin credential policy as the REST read endpoints; public
	// tenant ingestion keys never grant access to raw analytics.
	for _,pair:=range [][]string{{"x-admin-key",adminKey},{"x-admin-session",token}}{
		c,stop:=context.WithCancel(metadata.AppendToOutgoingContext(ctx,pair...))
		q,err:=client.QueryStream(c,query)
		if err!=nil { stop();t.Fatal(err) }
		page,err:=q.Recv()
		stop()
		if err!=nil || len(page.GetEvents())!=1 || page.GetEvents()[0].GetEventId()!="private" { t.Fatalf("authorized query: %v %v",page,err) }
	}
	c,stop:=context.WithCancel(metadata.AppendToOutgoingContext(ctx,"x-admin-session",token))
	defer stop()
	live,err:=client.LiveCounters(c,counter)
	if err!=nil { t.Fatal(err) }
	first,err:=live.Recv()
	if err!=nil || first.GetCount()!=1 { t.Fatalf("authorized counter: %v %v",first,err) }
	if err:=db.Model(&session).Update("revoked_at",time.Now().Unix()).Error;err!=nil { t.Fatal(err) }
	hub.Increment("tenant-a")
	if _,err:=live.Recv();status.Code(err)!=codes.Unauthenticated && status.Code(err)!=codes.Canceled { t.Fatalf("revoked active stream delivered data: %v",err) }
	q,err:=client.QueryStream(metadata.AppendToOutgoingContext(ctx,"x-admin-session",token),query)
	if err==nil { _,err=q.Recv() }
	if status.Code(err)!=codes.Unauthenticated { t.Fatalf("revoked query: %v",err) }

	// The unprivileged infrastructure health probe remains available.
	watch,err:=healthpb.NewHealthClient(conn).Watch(ctx,&healthpb.HealthCheckRequest{Service:"eye.v1.Collector"})
	if err!=nil { t.Fatal(err) }
	healthState,err:=watch.Recv()
	if err!=nil || healthState.GetStatus()!=healthpb.HealthCheckResponse_SERVING { t.Fatalf("health watch: %v %v",healthState,err) }
}
