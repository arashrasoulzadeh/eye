package handler

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

var traceParentPattern = regexp.MustCompile(`^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

func traceParent(r *http.Request) (string, string) {
	if value := r.Header.Get("traceparent"); traceParentPattern.MatchString(value) {
		return value, value[3:35]
	}
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	traceID := hex.EncodeToString(buf[:16])
	spanID := hex.EncodeToString(buf[16:])
	return "00-" + traceID + "-" + spanID + "-01", traceID
}

type traceResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *traceResponseWriter) WriteHeader(status int) {
	if w.status != 0 { return }
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *traceResponseWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(body)
}

// Unwrap lets net/http ResponseController reach the original writer for
// write deadlines and other transport capabilities through middleware.
func (w *traceResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Preserve the optional Flusher interface only when the underlying writer
// actually supports it. SSE handlers must not receive a false capability.
type streamingTraceResponseWriter struct { *traceResponseWriter }

func (w *streamingTraceResponseWriter) Flush() { _ = w.FlushError() }
func (w *streamingTraceResponseWriter) FlushError() error {
	if w.status == 0 { w.status = http.StatusOK }
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Bound method labels even for custom methods accepted by net/http.
func observedMethod(method string) string {
	switch method {
	case http.MethodGet,http.MethodHead,http.MethodPost,http.MethodPut,http.MethodPatch,http.MethodDelete,http.MethodConnect,http.MethodOptions,http.MethodTrace:
		return method
	default:
		return "OTHER"
	}
}

// ServeMux may report a concrete path instead of a registered pattern for
// internally generated slash redirects. Never export those paths.
func observedRoute(r *http.Request,status int) string {
	switch status {
	case http.StatusMovedPermanently,http.StatusFound,http.StatusSeeOther,http.StatusTemporaryRedirect,http.StatusPermanentRedirect:
		return "redirect"
	}
	if r.Pattern == "" { return "unmatched" }
	return r.Pattern
}

// Observability adds a low-cardinality request metric and a correlation ID.
func Observability(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parentContext := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		method := observedMethod(r.Method)
		ctx, span := otel.Tracer("eye/http").Start(parentContext, method+" HTTP", trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		r = r.WithContext(ctx)
		traceParentValue, traceID := traceParent(r)
		if spanContext := trace.SpanContextFromContext(ctx); spanContext.IsValid() {
			traceParentValue = "00-" + spanContext.TraceID().String() + "-" + spanContext.SpanID().String() + "-01"
			traceID = spanContext.TraceID().String()
		}
		w.Header().Set("traceparent", traceParentValue)
		w.Header().Set("X-Trace-ID", traceID)
		rw := &traceResponseWriter{ResponseWriter: w}
		started := time.Now()
		var writer http.ResponseWriter = rw
		if _, ok := w.(http.Flusher); ok {
			writer = &streamingTraceResponseWriter{rw}
		}
		next.ServeHTTP(writer, r)
		status := rw.status
		if status == 0 {
			status = http.StatusOK
		}
		route := observedRoute(r,status)
		span.SetName(method+" "+route)
		elapsed := time.Since(started).Seconds()
		metrics.HTTPRequestDuration.WithLabelValues(method, fmt.Sprint(status)).Observe(elapsed)
		metrics.HTTPRouteDuration.WithLabelValues(route, method, fmt.Sprint(status)).Observe(elapsed)
		metrics.RecordHTTPRequest(status)
	})
}
