package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/arashrasoulzadeh/eye/internal/metrics"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func receiptLookupMetricValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var metric dto.Metric
	if err := c.Write(&metric); err != nil { t.Fatal(err) }
	return metric.GetCounter().GetValue()
}

func TestReceiptLookupScopeAndOrder(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil { t.Fatal(err) }
	sqlDB, err := db.DB()
	if err != nil { t.Fatal(err) }
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.IngestReceipt{}); err != nil { t.Fatal(err) }
	for _, row := range []model.IngestReceipt{
		{EventID:"a",TenantID:"t1",SessionID:"s1"},
		{EventID:"b",TenantID:"t1",SessionID:"s1"},
		{EventID:"foreign",TenantID:"t2",SessionID:"s2"},
		{EventID:"other-session",TenantID:"t1",SessionID:"s3"},
	} {
		if err := db.Create(&row).Error; err != nil { t.Fatal(err) }
	}
	h := &IngestReceiptLookupHandler{DB:db}
	auth := TenantIngestAuth("", func(tenant,key string) bool { return tenant=="t1" && key=="valid" }, func(session string)(string,bool) {
		switch session { case "s1","s3":return "t1",true;case "s2":return "t2",true }
		return "",false
	},h)
	for _, tc := range []struct {
		name, key, body string
		code int
		want []string
	}{
		{"own receipts only", "valid", `{"events":[{"session_id":"s1","event_id":"b"},{"session_id":"s1","event_id":"foreign"},{"session_id":"s1","event_id":"other-session"},{"session_id":"s1","event_id":"missing"},{"session_id":"s1","event_id":"a"}]}`,200,[]string{"b","a"}},
		{"none", "valid", `{"events":[{"session_id":"s1","event_id":"missing"}]}`,200,[]string{}},
		{"wrong key", "invalid", `{"events":[{"session_id":"s1","event_id":"a"}]}`,401,nil},
		{"foreign session", "valid", `{"events":[{"session_id":"s2","event_id":"foreign"}]}`,401,nil},
		{"mixed tenants", "valid", `{"events":[{"session_id":"s1","event_id":"a"},{"session_id":"s2","event_id":"foreign"}]}`,401,nil},
		{"mixed own sessions", "valid", `{"events":[{"session_id":"s1","event_id":"a"},{"session_id":"s3","event_id":"other-session"}]}`,400,nil},
		{"duplicate ID", "valid", `{"events":[{"session_id":"s1","event_id":"a"},{"session_id":"s1","event_id":"a"}]}`,400,nil},
		{"empty ID", "valid", `{"events":[{"session_id":"s1","event_id":""}]}`,400,nil},
	} {
		t.Run(tc.name,func(t *testing.T){
			beforeConfirmed:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("confirmed"))
			beforeMissing:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("missing"))
			req:=httptest.NewRequest(http.MethodPost,"/ingest/receipts",strings.NewReader(tc.body))
			req.Header.Set("x-api-key",tc.key)
			w:=httptest.NewRecorder()
			auth.ServeHTTP(w,req)
			if w.Code!=tc.code {t.Fatalf("status %d want %d: %s",w.Code,tc.code,w.Body)}
			var wantConfirmed,wantMissing float64
			if tc.code==200 {
				wantConfirmed=float64(len(tc.want))
				var request struct{Events []struct{SessionID,EventID string}}
				if err:=json.Unmarshal([]byte(tc.body),&request);err!=nil{t.Fatal(err)}
				wantMissing=float64(len(request.Events))-wantConfirmed
			}
			if delta:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("confirmed"))-beforeConfirmed;delta!=wantConfirmed{t.Fatalf("confirmed metric delta %g want %g",delta,wantConfirmed)}
			if delta:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("missing"))-beforeMissing;delta!=wantMissing{t.Fatalf("missing metric delta %g want %g",delta,wantMissing)}
			if tc.code==200 {
				var got struct { AdmittedEventIDs []string `json:"admitted_event_ids"` }
				if err:=json.Unmarshal(w.Body.Bytes(),&got);err!=nil {t.Fatal(err)}
				if !reflect.DeepEqual(got.AdmittedEventIDs,tc.want) {t.Fatalf("got %v want %v",got.AdmittedEventIDs,tc.want)}
				if w.Header().Get("Cache-Control")!="no-store" {t.Fatal("missing cache control")}
			}
		})
	}
	// A handler accidentally mounted without auth must fail closed.
	w:=httptest.NewRecorder()
	h.ServeHTTP(w,httptest.NewRequest(http.MethodPost,"/ingest/receipts",strings.NewReader("{}")))
	if w.Code!=401 {t.Fatalf("unscoped lookup status %d",w.Code)}
	// Scope setup failure must not look like a successful empty receipt list.
	h.SetTenantContext=func(*gorm.DB,string)error{return errors.New("scope failed")}
	req:=httptest.NewRequest(http.MethodPost,"/ingest/receipts",strings.NewReader(`{"events":[{"session_id":"s1","event_id":"a"}]}`))
	req=req.WithContext(context.WithValue(req.Context(),authenticatedIngestTenantKey{},"t1"))
	before:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("missing"))
	w=httptest.NewRecorder()
	h.ServeHTTP(w,req)
	if got:=receiptLookupMetricValue(t,metrics.IngestReceiptLookupIDs.WithLabelValues("missing"));got!=before{t.Fatal("failed database lookup counted as missing")}
	if w.Code!=503 {t.Fatalf("scope error status %d: %s",w.Code,w.Body)}
}

func TestReceiptLookupBodyAndCountBounds(t *testing.T) {
	h:=&IngestReceiptLookupHandler{}
	for _, tc:=range []struct{body string;code int}{
		{`{"events":[]}`,400},
		{`{"events":[`+strings.Repeat(`{"session_id":"s","event_id":"e"},`,100)+`{"session_id":"s","event_id":"last"}]}`,400},
		{`{"events":[{"session_id":"s","event_id":"`+strings.Repeat("x",MaxReceiptLookupBytes)+`"}]}`,413},
		{`{"events":[{"session_id":"s","event_id":"`+strings.Repeat("x",maxReceiptLookupIDBytes+1)+`"}]}`,400},
	} {
		req:=httptest.NewRequest(http.MethodPost,"/ingest/receipts",strings.NewReader(tc.body))
		req=req.WithContext(context.WithValue(req.Context(),authenticatedIngestTenantKey{},"t1"))
		w:=httptest.NewRecorder()
		h.ServeHTTP(w,req)
		if w.Code!=tc.code {t.Fatalf("status %d want %d",w.Code,tc.code)}
	}
}
