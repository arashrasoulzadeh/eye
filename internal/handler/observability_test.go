package handler

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
