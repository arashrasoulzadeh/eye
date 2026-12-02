package eyesdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
)

func TestReceiptTrackSnapshotsPayloadDimensionsAndTraits(t *testing.T) {
	var mu sync.Mutex
	var admissions []json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/ingest/receipts" {
			_, _ = w.Write([]byte(`{"admitted_event_ids":[]}`))
			return
		}
		var body struct{ Events []json.RawMessage `json:"events"` }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Events) != 1 {
			w.WriteHeader(400)
			return
		}
		admissions = append(admissions, body.Events[0])
		if len(admissions) == 1 {
			_, _ = w.Write([]byte(`{"accepted":0,"rejected":1}`))
		} else {
			_, _ = w.Write([]byte(`{"accepted":1,"rejected":0}`))
		}
	}))
	defer server.Close()
	c := NewClient(Options{Endpoint:server.URL, ReceiptAwareFlush:true, FlushInterval:-1, BatchSize:1000})
	defer c.Close()
	c.SetSessionID("s")
	nested := map[string]any{"value":"original"}
	traits := map[string]any{"trait":map[string]any{"value":"original"}}
	dims := map[string]any{"dim":[]any{"original"}}
	payload := map[string]any{"nested":nested, "large":uint64(18446744073709551615)}
	c.Identify("u",traits)
	if err := c.Track("event", payload, dims); err != nil { t.Fatal(err) }
	nested["value"] = "mutated"
	dims["dim"].([]any)[0] = "mutated"
	traits["trait"].(map[string]any)["value"] = "mutated"
	peek := c.PeekBuffer()
	peek[0].Payload["nested"].(map[string]any)["value"] = "diagnostic mutation"
	peek[0].Dims["dim"].([]any)[0] = "diagnostic mutation"
	if err := c.Flush(context.Background()); err == nil { t.Fatal("expected unresolved admission") }
	nested["value"] = "mutated again"
	if err := c.Flush(context.Background()); err != nil { t.Fatal(err) }
	mu.Lock()
	defer mu.Unlock()
	if len(admissions) != 2 || !reflect.DeepEqual(admissions[0], admissions[1]) {
		t.Fatalf("wire content changed: %s", admissions)
	}
	var event struct {
		Payload map[string]json.RawMessage `json:"payload"`
		Dims map[string]json.RawMessage `json:"dims"`
	}
	if err := json.Unmarshal(admissions[0], &event); err != nil { t.Fatal(err) }
	if string(event.Payload["nested"]) != `{"value":"original"}` ||
		string(event.Payload["large"]) != "18446744073709551615" ||
		string(event.Dims["dim"]) != `["original"]` ||
		string(event.Dims["trait"]) != `{"value":"original"}` ||
		string(event.Dims["user_id"]) != `"u"` {
		t.Fatalf("wrong initial snapshot: %s", admissions[0])
	}
}

func TestReceiptTrackRejectsNonJSONWithoutPoisoningBuffer(t *testing.T) {
	c := NewClient(Options{ReceiptAwareFlush:true, FlushInterval:-1, BatchSize:1000})
	defer c.Close()
	c.SetSessionID("s")
	for _, tc := range []struct{ payload, dims map[string]any }{
		{map[string]any{"bad":make(chan int)},nil},
		{nil,map[string]any{"bad":func(){}}},
	} {
		if err := c.Track("bad",tc.payload,tc.dims); err == nil { t.Fatal("expected serialization error") }
	}
	if c.BufferLen() != 0 { t.Fatal("invalid event buffered") }
	if err := c.Track("valid",nil,nil); err != nil { t.Fatal(err) }
	if c.BufferLen() != 1 { t.Fatal("valid event not buffered") }
}

func TestReceiptSnapshotPreservesNilAndEmptyMaps(t *testing.T) {
    nilMap, err := snapshotReceiptMap(nil)
    if err != nil || nilMap != nil { t.Fatalf("nil snapshot: %v %v", nilMap, err) }
    empty, err := snapshotReceiptMap(map[string]any{})
    if err != nil || empty == nil || len(empty) != 0 { t.Fatalf("empty snapshot: %v %v", empty, err) }
    if cloned := cloneReceiptMap(empty); cloned == nil || len(cloned) != 0 { t.Fatalf("empty clone: %v", cloned) }
}
