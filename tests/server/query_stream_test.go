package test

import (
	"context"
	"io"
	"reflect"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

func newQueryStreamTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	// A plain ":memory:" DSN gives each pooled connection its own empty DB;
	// pin to a single connection so every query sees the same data.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.Event{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// startQueryStreamServer boots a real gRPC server over an in-memory
// (bufconn) listener running QueryStreamServer, and returns a connected
// client plus a cleanup func.
func startQueryStreamServer(t *testing.T, qs *service.QueryService, pageSize int) (eyev1.CollectorClient, func()) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	eyev1.RegisterCollectorServer(gs, &service.QueryStreamServer{Svc: qs, PageSize: pageSize})
	go func() { _ = gs.Serve(lis) }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_ = ctx
	client := eyev1.NewCollectorClient(conn)
	return client, func() {
		conn.Close()
		gs.Stop()
	}
}

func seedQueryStreamEvents(t *testing.T, db *gorm.DB, n int, tenant, name string) {
	t.Helper()
	for i := 0; i < n; i++ {
		e := model.Event{
			EventID:   name + "-" + tenant + "-" + time.Now().Add(time.Duration(i)*time.Millisecond).String(),
			SessionID: "s1",
			TenantID:  tenant,
			EventName: name,
			ClientTS:  int64(i),
			Payload:   "{}",
			Dims:      "{}",
			Source:    "client",
		}
		if err := db.Create(&e).Error; err != nil {
			t.Fatalf("seed event %d: %v", i, err)
		}
	}
}

func TestQueryStreamReturnsAllMatchingEventsAcrossMultiplePages(t *testing.T) {
	db := newQueryStreamTestDB(t)
	seedQueryStreamEvents(t, db, 250, "tenant-a", "click")
	seedQueryStreamEvents(t, db, 10, "tenant-b", "click") // different tenant, must be excluded

	qs := &service.QueryService{DB: db}
	client, cleanup := startQueryStreamServer(t, qs, 100) // forces 3 pages for 250 events
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := client.QueryStream(ctx, &eyev1.QueryStreamRequest{TenantId: "tenant-a", EventName: "click"})
	if err != nil {
		t.Fatalf("QueryStream: %v", err)
	}

	total := 0
	pages := 0
	for {
		resp, err := stream.Recv()
		if err != nil {
			break // EOF ends the stream
		}
		pages++
		total += len(resp.GetEvents())
		for _, e := range resp.GetEvents() {
			if e.GetEventName() != "click" {
				t.Fatalf("unexpected event in stream: %+v", e)
			}
		}
	}
	if total != 250 {
		t.Fatalf("expected 250 streamed events, got %d", total)
	}
	if pages < 3 {
		t.Fatalf("expected at least 3 pages for 250 events at page size 100, got %d", pages)
	}
}

func TestQueryStreamRespectsFilters(t *testing.T) {
	db := newQueryStreamTestDB(t)
	seedQueryStreamEvents(t, db, 5, "tenant-a", "click")
	seedQueryStreamEvents(t, db, 5, "tenant-a", "page_view")

	qs := &service.QueryService{DB: db}
	client, cleanup := startQueryStreamServer(t, qs, 100)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := client.QueryStream(ctx, &eyev1.QueryStreamRequest{TenantId: "tenant-a", EventName: "page_view"})
	if err != nil {
		t.Fatalf("QueryStream: %v", err)
	}
	total := 0
	for {
		resp, err := stream.Recv()
		if err != nil {
			break
		}
		total += len(resp.GetEvents())
	}
	if total != 5 {
		t.Fatalf("expected 5 page_view events, got %d", total)
	}
}

func TestQueryStreamEmptyResultClosesCleanly(t *testing.T) {
	db := newQueryStreamTestDB(t)
	qs := &service.QueryService{DB: db}
	client, cleanup := startQueryStreamServer(t, qs, 100)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := client.QueryStream(ctx, &eyev1.QueryStreamRequest{TenantId: "nope"})
	if err != nil {
		t.Fatalf("QueryStream: %v", err)
	}
	if _, err := stream.Recv(); err == nil {
		t.Fatalf("expected immediate stream close for no matching events")
	}
}

func TestQueryStreamFreshAfterPreviouslyCachedPages(t *testing.T) {
	db := newQueryStreamTestDB(t)
	insert := func(id string, ts int64) {
		t.Helper()
		if err := db.Create(&model.Event{EventID: id, TenantID: "tenant-a", SessionID: "s1", EventName: "click", ClientTS: ts, Payload: "{}", Dims: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	insert("a", 1)
	insert("c", 1)
	insert("d", 2)
	qs := &service.QueryService{DB: db}
	client, cleanup := startQueryStreamServer(t, qs, 1)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	read := func(want []string) {
		t.Helper()
		stream, err := client.QueryStream(ctx, &eyev1.QueryStreamRequest{TenantId: "tenant-a", EventName: "click", PageSize: 1})
		if err != nil { t.Fatal(err) }
		var ids []string
		for {
			page, err := stream.Recv()
			if err == io.EOF { break }
			if err != nil { t.Fatal(err) }
			if len(page.GetEvents()) != 1 { t.Fatalf("unexpected page: %v", page) }
			ids = append(ids, page.GetEvents()[0].GetEventId())
		}
		if !reflect.DeepEqual(ids, want) { t.Fatalf("got %v want %v", ids, want) }
	}
	read([]string{"a", "c", "d"})
	// Reproduce a cached offset result including the terminal empty page.
	f := service.EventFilter{TenantID: "tenant-a", EventName: "click"}
	for offset := 0; offset <= 3; offset++ {
		if _, err := qs.FilterContext(ctx, f, 1, offset); err != nil { t.Fatal(err) }
	}
	insert("b", 1) // same timestamp, between existing IDs
	read([]string{"a", "b", "c", "d"})
	if err := db.Delete(&model.Event{}, "event_id = ?", "a").Error; err != nil { t.Fatal(err) }
	read([]string{"b", "c", "d"})
}

type queryMutationStream struct {
	eyev1.Collector_QueryStreamServer
	ctx context.Context
	onSend func(*eyev1.QueryStreamResponse) error
}

func (s *queryMutationStream) Context() context.Context { return s.ctx }
func (s *queryMutationStream) Send(page *eyev1.QueryStreamResponse) error { return s.onSend(page) }

func TestQueryStreamKeysetSurvivesEarlierRowMutation(t *testing.T) {
	db := newQueryStreamTestDB(t)
	insert := func(id string, ts int64) error {
		return db.Create(&model.Event{EventID: id, TenantID: "tenant-a", SessionID: "s1", EventName: "click", ClientTS: ts, Payload: "{}", Dims: "{}"}).Error
	}
	for i, id := range []string{"a", "b", "c"} {
		if err := insert(id, int64(i+1)); err != nil { t.Fatal(err) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ids []string
	stream := &queryMutationStream{ctx: ctx, onSend: func(page *eyev1.QueryStreamResponse) error {
		for _, e := range page.GetEvents() { ids = append(ids, e.GetEventId()) }
		if len(ids) == 1 {
			// Removing a previously returned row shifts offsets. A newly
			// inserted earlier row is outside this stream's forward cursor.
			if err := db.Delete(&model.Event{}, "event_id = ?", "a").Error; err != nil { return err }
			// Insert two earlier rows so offset pagination would repeat or
			// include an already passed key rather than continue at b.
			if err := insert("early-1", 0); err != nil { return err }
			return insert("early-2", 0)
		}
		return nil
	}}
	server := &service.QueryStreamServer{Svc: &service.QueryService{DB: db}, PageSize: 1}
	if err := server.QueryStream(&eyev1.QueryStreamRequest{TenantId: "tenant-a", EventName: "click"}, stream); err != nil { t.Fatal(err) }
	if want := []string{"a", "b", "c"}; !reflect.DeepEqual(ids, want) { t.Fatalf("got %v want %v", ids, want) }
}

func TestQueryStreamResumeAcrossIndependentServers(t *testing.T) {
	db := newQueryStreamTestDB(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := db.Create(&model.Event{EventID: id, TenantID: "tenant-a", SessionID: "s1", EventName: "click", ClientTS: 0, Payload: "{}", Dims: "{}"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// A different tenant must not be included by a cursor request.
	if err := db.Create(&model.Event{EventID: "other", TenantID: "tenant-b", SessionID: "s1", EventName: "click", ClientTS: 1, Payload: "{}", Dims: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	first, closeFirst := startQueryStreamServer(t, &service.QueryService{DB: db}, 1)
	defer closeFirst()
	second, closeSecond := startQueryStreamServer(t, &service.QueryService{DB: db}, 1)
	defer closeSecond()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req := &eyev1.QueryStreamRequest{TenantId: "tenant-a", SessionId: "s1", EventName: "click", PageSize: 1}
	initial, stop := context.WithCancel(ctx)
	stream, err := first.QueryStream(initial, req)
	if err != nil { stop(); t.Fatal(err) }
	page, err := stream.Recv()
	stop() // Simulate abandoning a partially consumed stream.
	if err != nil || len(page.GetEvents()) != 1 || page.GetEvents()[0].GetEventId() != "a" {
		t.Fatalf("initial page: %v %v", page, err)
	}
	read := func(id string, want []string) {
		t.Helper()
		resume := metadata.AppendToOutgoingContext(ctx, service.QueryResumeTimestampKey, "0", service.QueryResumeEventIDKey, id)
		stream, err := second.QueryStream(resume, req)
		if err != nil { t.Fatal(err) }
		header, err := stream.Header()
		if err != nil || !reflect.DeepEqual(header.Get(service.QueryResumeAckKey), []string{service.QueryResumeVersion}) {
			t.Fatalf("resume acknowledgement: %v %v", header, err)
		}
		var got []string
		for {
			page, err := stream.Recv()
			if err == io.EOF { break }
			if err != nil { t.Fatal(err) }
			for _, e := range page.GetEvents() { got = append(got, e.GetEventId()) }
		}
		if !reflect.DeepEqual(got, want) { t.Fatalf("resume after %q: got %v want %v", id, got, want) }
	}
	read("a", []string{"b", "c"})
	// Checkpoint need not still exist (e.g. retention removed it).
	if err := db.Delete(&model.Event{}, "event_id = ?", "a").Error; err != nil { t.Fatal(err) }
	read("a", []string{"b", "c"})
	read("c", nil)
}

func TestQueryStreamRejectsMalformedResumeMetadata(t *testing.T) {
	db := newQueryStreamTestDB(t)
	client, cleanup := startQueryStreamServer(t, &service.QueryService{DB: db}, 1)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, tc := range []struct {
		name, tenant string
		pairs []string
	}{
		{"timestamp only", "a", []string{service.QueryResumeTimestampKey, "0"}},
		{"id only", "a", []string{service.QueryResumeEventIDKey, "a"}},
		{"bad timestamp", "a", []string{service.QueryResumeTimestampKey, "bad", service.QueryResumeEventIDKey, "a"}},
		{"duplicate timestamp", "a", []string{service.QueryResumeTimestampKey, "0", service.QueryResumeTimestampKey, "1", service.QueryResumeEventIDKey, "a"}},
		{"empty ID", "a", []string{service.QueryResumeTimestampKey, "0", service.QueryResumeEventIDKey, ""}},
		{"missing tenant", "", []string{service.QueryResumeTimestampKey, "0", service.QueryResumeEventIDKey, "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream, err := client.QueryStream(metadata.AppendToOutgoingContext(ctx, tc.pairs...), &eyev1.QueryStreamRequest{TenantId: tc.tenant})
			if err == nil { _, err = stream.Recv() }
			if status.Code(err) != codes.InvalidArgument { t.Fatalf("want InvalidArgument, got %v", err) }
		})
	}
}

func TestQueryStreamRejectsOversizedPageBeforeRead(t *testing.T) {
	server:=&service.QueryStreamServer{}
	for _,size:=range []int32{1001,2147483647,-1}{
		stream:=&queryMutationStream{ctx:context.Background(),onSend:func(*eyev1.QueryStreamResponse)error{t.Fatal("unexpected response");return nil}}
		if err:=server.QueryStream(&eyev1.QueryStreamRequest{PageSize:size},stream);status.Code(err)!=codes.InvalidArgument{t.Fatalf("page size=%d error=%v",size,err)}
	}
}
