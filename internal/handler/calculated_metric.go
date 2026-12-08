package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type CalculatedMetricHandler struct{ Svc *service.AnalyticsService }

func (h *CalculatedMetricHandler) ServeHTTP(w http.ResponseWriter,r *http.Request) {
	w.Header().Set("Cache-Control","no-store")
	if r.Method!=http.MethodGet {
		w.Header().Set("Allow",http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	q,err:=url.ParseQuery(r.URL.RawQuery)
	if err!=nil || len(r.URL.RawQuery)>8192 {http.Error(w,"invalid metric request",400);return}
	for _,key:=range []string{"tenant_id","from_ts","to_ts","left_event","right_event","left_kind","right_kind","operation"} {
		if len(q[key])!=1 {http.Error(w,"invalid metric request",400);return}
	}
	from,e1:=strconv.ParseInt(q.Get("from_ts"),10,64)
	to,e2:=strconv.ParseInt(q.Get("to_ts"),10,64)
	if e1!=nil || e2!=nil {http.Error(w,"invalid metric time range",400);return}
	result,err:=h.Svc.CalculatedMetric(r.Context(),q.Get("tenant_id"),from,to,
		service.MetricOperand{Event:q.Get("left_event"),Kind:q.Get("left_kind")},
		service.MetricOperand{Event:q.Get("right_event"),Kind:q.Get("right_kind")},q.Get("operation"))
	if errors.Is(err,service.ErrCalculatedMetricInput) {http.Error(w,"invalid calculated metric",400);return}
	if err!=nil {http.Error(w,"calculated metric unavailable",503);return}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(result)
}
