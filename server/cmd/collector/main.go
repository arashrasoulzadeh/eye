package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
	"github.com/arashrasoulzadeh/eye/internal/service"
)

var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))

type server struct {
	eyev1.UnimplementedCollectorServer

	mu       sync.Mutex
	seen     map[string]struct{}
	sessions map[string]*Session
	limiters map[string]*service.Bucket
	apiURL   string
}

type Session struct {
	ID         string
	TenantID   string
	StartedAt  time.Time
	LastSeen   time.Time
	EventCount int64
}

func newServer() *server {
	return &server{
		seen:     map[string]struct{}{},
		sessions: map[string]*Session{},
		limiters: map[string]*service.Bucket{},
		apiURL:   "",
	}
}

const maxProxyResponseBytes = 1024 * 1024

var proxyClient = &http.Client{
	Timeout: 15 * time.Second,
	// x-api-key is a custom header and must never be forwarded to a
	// redirect destination, even when the host happens to match.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func proxyStatus(code int) error {
	switch code {
	case http.StatusBadRequest:
		return status.Error(codes.InvalidArgument, "invalid upstream request")
	case http.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, "upstream authentication failed")
	case http.StatusForbidden:
		return status.Error(codes.PermissionDenied, "upstream authorization failed")
	case http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
		return status.Error(codes.ResourceExhausted, "upstream request limit reached")
	default:
		return status.Error(codes.Unavailable, "upstream request failed")
	}
}

func (s *server) proxy(ctx context.Context, path string, body any) ([]byte, int, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.apiURL+path, bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	md, _ := metadata.FromIncomingContext(ctx)
	keys := md.Get("x-api-key")
	if len(keys) != 1 || keys[0] == "" { return nil, http.StatusUnauthorized, nil }
	req.Header.Set("x-api-key", keys[0])
	req.Header.Set("content-type", "application/json")
	resp, err := proxyClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProxyResponseBytes+1))
	if err != nil { return nil, 0, err }
	if len(data) > maxProxyResponseBytes { return nil, 0, errors.New("upstream response too large") }
	return data, resp.StatusCode, nil
}

func (s *server) authenticate(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "missing metadata")
	}
	keys := md.Get("x-api-key")
	if len(keys) != 1 || keys[0] == "" {
		return "", status.Error(codes.Unauthenticated, "missing api key")
	}
	h := sha256.Sum256([]byte(keys[0]))
	return hex.EncodeToString(h[:8]), nil
}

// bucketFor returns (creating if needed) the per-tenant token bucket used to
// rate-limit ingest calls.
func (s *server) bucketFor(tenant string) *service.Bucket {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.limiters[tenant]
	if !ok {
		b = service.NewBucket(50, 100) // 50 events/sec sustained, burst of 100
		s.limiters[tenant] = b
	}
	return b
}

func (s *server) CreateSession(ctx context.Context, req *eyev1.CreateSessionRequest) (*eyev1.CreateSessionResponse, error) {
	if req.GetTenantId() == "" {
		return nil, status.Error(codes.InvalidArgument, "tenant_id required")
	}
	if s.apiURL != "" {
		data, code, err := s.proxy(ctx, "/sessions", map[string]string{"tenant_id": req.GetTenantId()})
		if err != nil {
			return nil, status.Error(codes.Unavailable, "upstream transport failed")
		}
		if code < 200 || code >= 300 {
			return nil, proxyStatus(code)
		}
		var session struct {
			ID string `json:"ID"`
		}
		if err := json.Unmarshal(data, &session); err != nil || strings.TrimSpace(session.ID) == "" {
			return nil, status.Error(codes.Internal, "invalid upstream session response")
		}
		return &eyev1.CreateSessionResponse{SessionId: session.ID, ExpiresAt: time.Now().Add(24 * time.Hour).Unix()}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := hex.EncodeToString([]byte(req.GetTenantId() + ":" + time.Now().String()))[:32]
	sess := &Session{ID: id, TenantID: req.GetTenantId(), StartedAt: time.Now(), LastSeen: time.Now()}
	s.sessions[id] = sess
	expires := time.Now().Add(24 * time.Hour).Unix()
	return &eyev1.CreateSessionResponse{SessionId: id, ExpiresAt: expires}, nil
}

func (s *server) Ingest(ctx context.Context, req *eyev1.IngestRequest) (*eyev1.IngestResponse, error) {
	if s.apiURL != "" {
		events := make([]map[string]any, 0, len(req.GetEvents()))
		for _, event := range req.GetEvents() {
			events = append(events, map[string]any{"event_id": event.GetEventId(), "event_name": event.GetEventName(), "client_ts": event.GetClientTs(), "payload": json.RawMessage(event.GetPayload()), "dims": event.GetDims(), "session_id": event.GetSessionId(), "source": event.GetSource()})
		}
		data, code, err := s.proxy(ctx, "/ingest", map[string]any{"events": events})
		if err != nil {
			return nil, status.Error(codes.Unavailable, "upstream transport failed")
		}
		if code < 200 || code >= 300 {
			return nil, proxyStatus(code)
		}
		var result struct {
			Accepted *int32 `json:"accepted"`
			Rejected *int32 `json:"rejected"`
		}
		if err := json.Unmarshal(data, &result); err != nil || result.Accepted == nil || result.Rejected == nil ||
			*result.Accepted < 0 || *result.Rejected < 0 ||
			int64(*result.Accepted)+int64(*result.Rejected) != int64(len(events)) {
			return nil, status.Error(codes.Internal, "invalid upstream ingest acknowledgement")
		}
		return &eyev1.IngestResponse{Accepted: *result.Accepted, Rejected: *result.Rejected}, nil
	}
	tenant, err := s.authenticate(ctx)
	if err != nil {
		return nil, err
	}
	if !s.bucketFor(tenant).Allow() {
		return nil, status.Error(codes.ResourceExhausted, "rate limit exceeded")
	}

	accepted, rejected := 0, 0
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range req.GetEvents() {
		sessionID := e.GetSessionId()

		// Session validation: the event's session must belong to this tenant.
		sess, ok := s.sessions[sessionID]
		if sessionID != "" && ok && sess.TenantID != tenant {
			rejected++
			continue
		}

		// Idempotency: dedup on (session_id, event_id).
		key := tenant + ":" + sessionID + ":" + e.GetEventId()
		if _, dup := s.seen[key]; dup {
			rejected++
			continue
		}
		s.seen[key] = struct{}{}

		if sessionID != "" {
			if !ok {
				sess = &Session{ID: sessionID, TenantID: tenant, StartedAt: time.Now()}
				s.sessions[sessionID] = sess
			}
			sess.LastSeen = time.Now()
			sess.EventCount++
		}
		accepted++
	}
	return &eyev1.IngestResponse{Accepted: int32(accepted), Rejected: int32(rejected)}, nil
}

func (s *server) IngestStream(stream grpc.ClientStreamingServer[eyev1.IngestRequest, eyev1.IngestResponse]) error {
	totalAccepted, totalRejected := int32(0), int32(0)
	for {
		req, err := stream.Recv()
		if err != nil {
			break
		}
		resp, err := s.Ingest(stream.Context(), req)
		if err != nil {
			return err
		}
		totalAccepted += resp.GetAccepted()
		totalRejected += resp.GetRejected()
	}
	return stream.SendAndClose(&eyev1.IngestResponse{Accepted: totalAccepted, Rejected: totalRejected})
}

// The in-memory implementation accepts synthetic keys and has no durable
// storage. Only an explicitly selected loopback demo may use it.
func collectorConfig(backend, demo string) (string, string, error) {
	backend = strings.TrimSpace(backend)
	if demo != "" && demo != "false" && demo != "true" {
		return "", "", errors.New("EYE_COLLECTOR_DEMO must be true or false")
	}
	if demo == "true" {
		if backend != "" {
			return "", "", errors.New("demo mode cannot be combined with EYE_API_URL")
		}
		return "", "127.0.0.1:50051", nil
	}
	u, err := url.Parse(backend)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(backend, "#") {
		return "", "", errors.New("EYE_API_URL must be an HTTP(S) backend URL without credentials, query or fragment")
	}
	return strings.TrimRight(backend, "/"), ":50051", nil
}

func main() {
	apiURL, addr, err := collectorConfig(os.Getenv("EYE_API_URL"), os.Getenv("EYE_COLLECTOR_DEMO"))
	if err != nil {
		logger.Error("invalid collector configuration", "err", err)
		os.Exit(1)
	}
	if apiURL == "" {
		logger.Warn("local demo collector: synthetic credentials and volatile data only")
	}
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Error("listen failed", "err", err)
		os.Exit(1)
	}
	gs := grpc.NewServer()
	collector := newServer()
	collector.apiURL = apiURL
	eyev1.RegisterCollectorServer(gs, collector)

	healthSrv := health.NewServer()
	healthSrv.SetServingStatus("eye.v1.Collector", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(gs, healthSrv)

	reflection.Register(gs)

	logger.Info("collector listening", "addr", addr)
	if err := gs.Serve(lis); err != nil {
		logger.Error("serve failed", "err", err)
		os.Exit(1)
	}
}
