package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type detailsSampler struct {
	decisions []bool
	next int
}
func (s *detailsSampler) Accept() bool {
	allow := s.decisions[s.next]
	s.next++
	return allow
}

type detailsIngester struct {
	tenant string
	ids []string
	scoped bool
}
func (s *detailsIngester) Ingest(events []map[string]any) (int, int) {
	for _, e := range events { s.ids = append(s.ids, e["event_id"].(string)) }
	if len(events) == 0 { return 0, 0 }
	return 1, len(events)-1
}
func (s *detailsIngester) IngestForTenant(tenant string, events []map[string]any) (int, int) {
	s.tenant, s.scoped = tenant, true
	return s.Ingest(events)
}

func TestIngestSamplingDetails(t *testing.T) {
	for _, route := range []string{"/ingest", "/ingest/stream"} {
		for _, tc := range []struct {
			name, query string
			decisions []bool
			wantIDs []string
			wantJSON string
		}{
			{"legacy", "", []bool{true,false,true,false}, []string{"a","c"}, `{"accepted":1,"rejected":3}`},
			{"opt-in", "?sampling_details=1", []bool{true,false,true,false}, []string{"a","c"}, `{"accepted":1,"rejected":3,"sampled":2,"sampled_indices":[1,3]}`},
			{"none sampled", "?sampling_details=1", []bool{true,true,true,true}, []string{"a","b","c","d"}, `{"accepted":1,"rejected":3,"sampled":0,"sampled_indices":[]}`},
			{"all sampled", "?sampling_details=1", []bool{false,false,false,false}, nil, `{"accepted":0,"rejected":4,"sampled":4,"sampled_indices":[0,1,2,3]}`},
			{"disabled", "?sampling_details=0", []bool{true,false,true,false}, []string{"a","c"}, `{"accepted":1,"rejected":3}`},
		} {
			t.Run(route+"/"+tc.name, func(t *testing.T) {
				svc := &detailsIngester{}
				h := &IngestHandler{Svc:svc, Sampler:&detailsSampler{decisions:tc.decisions}}
				req := httptest.NewRequest(http.MethodPost, route+tc.query, strings.NewReader(`{"events":[{"event_id":"a"},{"event_id":"b"},{"event_id":"c"},{"event_id":"d"}]}`))
				req = req.WithContext(context.WithValue(req.Context(), authenticatedIngestTenantKey{}, "tenant-a"))
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != http.StatusOK { t.Fatalf("status %d: %s", w.Code, w.Body) }
				var got,want map[string]any
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil { t.Fatal(err) }
				if err := json.Unmarshal([]byte(tc.wantJSON), &want); err != nil { t.Fatal(err) }
				if !reflect.DeepEqual(got,want) { t.Fatalf("got %v want %v",got,want) }
				if !svc.scoped || svc.tenant != "tenant-a" || !reflect.DeepEqual(svc.ids,tc.wantIDs) {
					t.Fatalf("unexpected service call: %+v",svc)
				}
			})
		}
	}
}

func TestIngestSamplingDetailsWithoutSampler(t *testing.T) {
	h := &IngestHandler{Svc:&detailsIngester{}}
	req := httptest.NewRequest(http.MethodPost, "/ingest?sampling_details=1", strings.NewReader(`{"events":[]}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w,req)
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"accepted":0,"rejected":0,"sampled":0,"sampled_indices":[]}` {
		t.Fatalf("status %d: %s",w.Code,w.Body)
	}
}
