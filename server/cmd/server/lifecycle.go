package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/status"
)

// Cancel streaming requests independently from ordinary requests. In-flight
// admissions may finish while subscribers reconnect to another replica.
type serverLifecycle struct {
	ctx context.Context
	stop context.CancelFunc
}

func newServerLifecycle() *serverLifecycle {
	ctx, cancel := context.WithCancel(context.Background())
	return &serverLifecycle{ctx: ctx, stop: cancel}
}

func (l *serverLifecycle) httpHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.ctx.Err() != nil && r.URL.Path != "/healthz" {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "server draining", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/live-events", "/live-session", "/live-counters":
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(l.ctx, cancel)
			defer stop()
			original := r
			r = r.WithContext(ctx)
			// ServeMux sets Pattern on the cloned request; propagate only its
			// route metadata to the enclosing observability middleware.
			defer func() { original.Pattern = r.Pattern }()
		}
		next.ServeHTTP(w, r)
	})
}

type lifecycleStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *lifecycleStream) Context() context.Context { return s.ctx }

func (l *serverLifecycle) streamInterceptor(srv any, stream grpc.ServerStream, _ *grpc.StreamServerInfo, next grpc.StreamHandler) error {
	if l.ctx.Err() != nil {
		return status.Error(codes.Unavailable, "server draining")
	}
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	stop := context.AfterFunc(l.ctx, cancel)
	defer stop()
	return next(srv, &lifecycleStream{ServerStream: stream, ctx: ctx})
}

// Shut both listeners down concurrently with one deadline. Force-close
// uncooperative streams rather than consuming the pod termination budget.
// Ordinary requests keep their original contexts until the deadline.
func serveUntilShutdown(ctx context.Context, lifecycle *serverLifecycle, httpServer *http.Server, httpLis net.Listener, gs *grpc.Server, grpcLis net.Listener, healthSrv *health.Server, timeout time.Duration) error {
	serveErrors := make(chan error, 2)
	go func() { serveErrors <- httpServer.Serve(httpLis) }()
	go func() { serveErrors <- gs.Serve(grpcLis) }()

	var serveErr error
	select {
	case <-ctx.Done():
	case err := <-serveErrors:
		serveErr = fmt.Errorf("listener stopped unexpectedly: %w", err)
	}

	lifecycle.stop()
	healthSrv.Shutdown()
	drainCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	httpDone := make(chan error, 1)
	grpcDone := make(chan struct{})
	go func() { httpDone <- httpServer.Shutdown(drainCtx) }()
	go func() { gs.GracefulStop(); close(grpcDone) }()
	for httpDone != nil || grpcDone != nil {
		select {
		case err := <-httpDone:
			httpDone = nil
			if err != nil {
				_ = httpServer.Close()
				gs.Stop()
				return errors.Join(serveErr, err)
			}
		case <-grpcDone:
			grpcDone = nil
		case <-drainCtx.Done():
			_ = httpServer.Close()
			gs.Stop()
			return errors.Join(serveErr, drainCtx.Err())
		}
	}
	return serveErr
}
