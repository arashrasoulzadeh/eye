package handler

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestObservabilityAddsTraceID(t *testing.T) {
	h := Observability(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusAccepted) }))
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusAccepted {
		t.Fatalf("status=%d", w.Code)
	}
	if len(w.Header().Get("X-Trace-ID")) != 32 {
		t.Fatalf("trace id=%q", w.Header().Get("X-Trace-ID"))
	}
}

func TestObservabilityPropagatesW3CTraceParent(t *testing.T) {
	h := Observability(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
			t.Fatalf("traceparent=%q", got)
		}
	}))
	r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Header().Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Fatalf("response traceparent=%q", got)
	}
}

func TestObservabilityPreservesStreamingFlushAndDeadlines(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(Observability(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			http.Error(w, "streaming interface hidden", http.StatusInternalServerError)
			return
		}
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(2*time.Second)); err != nil {
			http.Error(w, "write deadline unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type","text/event-stream")
		_, _ = w.Write([]byte("data: first\n\n"))
		if err := controller.Flush(); err != nil { return }
		_ = controller.SetWriteDeadline(time.Time{})
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})))
	defer server.Close()
	defer close(release)
	client := &http.Client{Timeout: 3*time.Second}
	response, err := client.Get(server.URL)
	if err != nil { t.Fatal(err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { t.Fatalf("status=%d",response.StatusCode) }
	scanner := bufio.NewScanner(response.Body)
	if !scanner.Scan() || scanner.Text() != "data: first" { t.Fatalf("first frame not flushed: %s (%v)",scanner.Text(),scanner.Err()) }
	if response.Header.Get("X-Trace-ID")=="" { t.Fatal("missing trace header") }
}

type nonFlushingWriter struct { http.ResponseWriter }

func TestObservabilityDoesNotAdvertiseUnsupportedFlush(t *testing.T) {
	h := Observability(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _,ok:=w.(http.Flusher);ok { t.Fatal("wrapper falsely advertises flush") }
		w.WriteHeader(http.StatusAccepted)
	}))
	recorder:=httptest.NewRecorder()
	h.ServeHTTP(nonFlushingWriter{recorder},httptest.NewRequest(http.MethodGet,"/test",nil))
	if recorder.Code!=http.StatusAccepted { t.Fatalf("status=%d",recorder.Code) }
}

func routeSampleCount(t *testing.T, route, method, status string) uint64 {
	t.Helper()
	h := metrics.HTTPRouteDuration.WithLabelValues(route, method, status)
	var m dto.Metric
	if err := h.(prometheus.Metric).Write(&m); err != nil { t.Fatal(err) }
	return m.GetHistogram().GetSampleCount()
}

func TestObservabilityBoundsRouteAndMethodLabels(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/test-observe/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/test-observe-redirect/{id}/", func(w http.ResponseWriter,r *http.Request){})
	h := Observability(mux)
	cases := []struct{ method, path, route, label, status string }{
		{"GET", "/test-observe/private-id", "/test-observe/{id}", "GET", "202"},
		{"GET", "/unmatched-private-id", "unmatched", "GET", "404"},
		{"PRIVATE-METHOD", "/unmatched-private-id", "unmatched", "OTHER", "404"},
	}
	for _, tc := range cases {
		before := routeSampleCount(t,tc.route,tc.label,tc.status)
		w := httptest.NewRecorder()
		h.ServeHTTP(w,httptest.NewRequest(tc.method,tc.path,nil))
		if strconv.Itoa(w.Code)!=tc.status{t.Fatalf("HTTP status=%d want=%s",w.Code,tc.status)}
		if got:=routeSampleCount(t,tc.route,tc.label,tc.status);got!=before+1 {
			t.Fatalf("route=%s method=%s status=%s samples=%d want=%d",tc.route,tc.label,tc.status,got,before+1)
		}
	}
	// The mux may change its redirect status between Go releases. Compare
	// with its actual unwrapped response instead of assuming 301.
	redirectPath := "/test-observe-redirect/private-id"
	raw := httptest.NewRecorder()
	mux.ServeHTTP(raw,httptest.NewRequest(http.MethodGet,redirectPath,nil))
	if raw.Code < 300 || raw.Code >= 400 {t.Fatalf("mux did not redirect: %d",raw.Code)}
	status := strconv.Itoa(raw.Code)
	before := routeSampleCount(t,"redirect","GET",status)
	w := httptest.NewRecorder()
	h.ServeHTTP(w,httptest.NewRequest(http.MethodGet,redirectPath,nil))
	if w.Code!=raw.Code||routeSampleCount(t,"redirect","GET",status)!=before+1{
		t.Fatalf("redirect status=%d want=%d or metric missing",w.Code,raw.Code)
	}

}

func TestObservabilityImplicitAndInformationalStatus(t *testing.T) {
	w := &traceResponseWriter{ResponseWriter:httptest.NewRecorder()}
	w.WriteHeader(http.StatusEarlyHints)
	if w.status != 0 {t.Fatal("informational status treated as final")}
	w.WriteHeader(http.StatusCreated)
	w.WriteHeader(http.StatusInternalServerError)
	if w.status != http.StatusCreated {t.Fatalf("status=%d",w.status)}
	w = &traceResponseWriter{ResponseWriter:httptest.NewRecorder()}
	_,_ = w.Write([]byte("ok"))
	w.WriteHeader(http.StatusInternalServerError)
	if w.status != http.StatusOK {t.Fatalf("implicit status=%d",w.status)}
}
