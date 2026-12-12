package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/arashrasoulzadeh/eye/internal/service"
)

type NaturalAnalyticsHandler struct{ Svc *service.AnalyticsService }

func (h *NaturalAnalyticsHandler) ServeHTTP(w http.ResponseWriter,r *http.Request) {
	w.Header().Set("Cache-Control","no-store")
	if r.Method!=http.MethodPost {w.Header().Set("Allow",http.MethodPost);w.WriteHeader(http.StatusMethodNotAllowed);return}
	if r.URL.RawQuery!="" {http.Error(w,"invalid question request",400);return}
	r.Body=http.MaxBytesReader(w,r.Body,4096)
	decoder:=json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body *struct {
		TenantID string `json:"tenant_id"`
		FromTS *int64 `json:"from_ts"`
		ToTS *int64 `json:"to_ts"`
		Question string `json:"question"`
	}
	err:=decoder.Decode(&body)
	if err==nil && body!=nil {
		var extra any
		if err=decoder.Decode(&extra);err==io.EOF {err=nil} else if err==nil {err=errors.New("trailing data")}
	}
	if err!=nil || body==nil || body.FromTS==nil || body.ToTS==nil {
		var limit *http.MaxBytesError
		if errors.As(err,&limit) {http.Error(w,"question request too large",413)} else {http.Error(w,"invalid question request",400)}
		return
	}
	result,err:=h.Svc.AskNaturalAnalytics(r.Context(),service.NaturalAnalyticsRequest{TenantID:body.TenantID,FromTS:*body.FromTS,ToTS:*body.ToTS,Question:body.Question})
	if errors.Is(err,service.ErrNaturalAnalyticsInput) {http.Error(w,"unsupported analytics question or scope",400);return}
	if err!=nil {http.Error(w,"analytics answer unavailable",503);return}
	w.Header().Set("Content-Type","application/json")
	_ = json.NewEncoder(w).Encode(result)
}
