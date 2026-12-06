package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestServerShutdownPreservesInFlightWritesAndEndsStreams(t *testing.T) {
	lifecycle := newServerLifecycle()
	defer lifecycle.stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	writeStarted, releaseWrite := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/ingest", func(w http.ResponseWriter, r *http.Request) {
		close(writeStarted)
		select {
		case <-releaseWrite:
			w.WriteHeader(http.StatusAccepted)
		case <-r.Context().Done():
			t.Error("in-flight ingestion canceled before completing")
		}
	})
	mux.HandleFunc("/live-events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: ready\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	httpLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	defer httpLis.Close()
	grpcLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	defer grpcLis.Close()
	httpServer := &http.Server{Handler: lifecycle.httpHandler(mux)}
	gs := grpc.NewServer(grpc.StreamInterceptor(lifecycle.streamInterceptor))
	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(gs, healthSrv)
	result := make(chan error, 1)
	go func() { result <- serveUntilShutdown(ctx, lifecycle, httpServer, httpLis, gs, grpcLis, healthSrv, 5*time.Second) }()
	defer httpServer.Close()
	defer gs.Stop()

	client := &http.Client{Timeout: 8*time.Second}
	defer client.CloseIdleConnections()
	url := "http://" + httpLis.Addr().String()
	live, err := client.Get(url + "/live-events")
	if err != nil { t.Fatal(err) }
	defer live.Body.Close()
	writeResult := make(chan int, 1)
	go func() {
		resp, err := client.Post(url+"/ingest", "application/json", nil)
		if err != nil { writeResult <- 0; return }
		defer resp.Body.Close()
		writeResult <- resp.StatusCode
	}()
	select {
	case <-writeStarted:
	case <-time.After(5*time.Second): t.Fatal("write never started")
	}
	conn, err := grpc.NewClient(grpcLis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil { t.Fatal(err) }
	defer conn.Close()
	watchCtx, stopWatch := context.WithTimeout(context.Background(), 8*time.Second)
	defer stopWatch()
	watch, err := healthpb.NewHealthClient(conn).Watch(watchCtx, &healthpb.HealthCheckRequest{})
	if err != nil { t.Fatal(err) }
	initial, err := watch.Recv()
	if err != nil || initial.GetStatus() != healthpb.HealthCheckResponse_SERVING { t.Fatalf("initial health: %v %v", initial, err) }

	cancel()
	select {
	case <-lifecycle.ctx.Done():
	case <-time.After(5*time.Second): t.Fatal("readiness not withdrawn")
	}
	if _, err := io.ReadAll(live.Body); err != nil { t.Fatalf("live SSE not cleanly released: %v", err) }
	for {
		msg, err := watch.Recv()
		if err != nil { 
			if watchCtx.Err() != nil { t.Fatalf("health stream not released: %v", err) }
			break
		}
		if msg.GetStatus() == healthpb.HealthCheckResponse_SERVING { t.Error("health stayed serving during shutdown") }
	}
	select {
	case err := <-result: t.Fatalf("shutdown abandoned active write: %v", err)
	default:
	}
	close(releaseWrite)
	if status := <-writeResult; status != http.StatusAccepted { t.Fatalf("write status %d", status) }
	select {
	case err := <-result: if err != nil { t.Fatal(err) }
	case <-time.After(6*time.Second): t.Fatal("shutdown exceeded deadline")
	}
}

func TestDrainingGateRejectsNewWork(t *testing.T) {
	lifecycle := newServerLifecycle()
	lifecycle.stop()
	h := lifecycle.httpHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("new request admitted during drain") }))
	for _, path := range []string{"/readyz", "/ingest", "/live-events"} {
		r, err := http.NewRequest(http.MethodGet, path, nil)
		if err != nil { t.Fatal(err) }
		w := &shutdownStatusWriter{header: make(http.Header)}
		h.ServeHTTP(w, r)
		if w.status != http.StatusServiceUnavailable { t.Errorf("%s status %d", path, w.status) }
	}
}

type shutdownStatusWriter struct {
	header http.Header
	status int
}
func (w *shutdownStatusWriter) Header() http.Header { return w.header }
func (w *shutdownStatusWriter) WriteHeader(status int) { w.status = status }
func (w *shutdownStatusWriter) Write(p []byte) (int, error) { return len(p), nil }

func TestServerShutdownForcesStalledRequestAtDeadline(t *testing.T) {
	lifecycle := newServerLifecycle()
	defer lifecycle.stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	httpLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	defer httpLis.Close()
	grpcLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil { t.Fatal(err) }
	defer grpcLis.Close()
	httpServer := &http.Server{Handler: lifecycle.httpHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	}))}
	gs := grpc.NewServer()
	defer gs.Stop()
	defer httpServer.Close()
	healthSrv := health.NewServer()
	done := make(chan error, 1)
	go func() { done <- serveUntilShutdown(ctx, lifecycle, httpServer, httpLis, gs, grpcLis, healthSrv, 150*time.Millisecond) }()
	client := &http.Client{Timeout: 3*time.Second}
	defer client.CloseIdleConnections()
	go func() { if r, err := client.Get("http://"+httpLis.Addr().String()+"/ingest"); err == nil { r.Body.Close() } }()
	select {
	case <-started:
	case <-time.After(3*time.Second): t.Fatal("request never entered")
	}
	cancel()
	select {
	case err := <-done: if !errors.Is(err, context.DeadlineExceeded) { t.Fatalf("expected shutdown deadline, got %v", err) }
	case <-time.After(3*time.Second): t.Fatal("forced shutdown did not finish")
	}
}

func TestLifecyclePreservesLiveRoutePattern(t *testing.T) {
	lifecycle:=newServerLifecycle()
	defer lifecycle.stop()
	mux:=http.NewServeMux()
	mux.HandleFunc("/live-events",func(w http.ResponseWriter,r *http.Request){
		w.WriteHeader(http.StatusAccepted)
	})
	r:=httptest.NewRequest(http.MethodGet,"/live-events?tenant_id=private",nil)
	w:=httptest.NewRecorder()
	lifecycle.httpHandler(mux).ServeHTTP(w,r)
	if w.Code!=http.StatusAccepted||r.Pattern!="/live-events"{
		t.Fatalf("status=%d pattern=%q",w.Code,r.Pattern)
	}
}
