package eyesdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestLegacyFlushSerializesThresholdAndManualRetry(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func(){ once.Do(func(){close(release)}) }
	var mu sync.Mutex
	var batches [][]Event
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		var body struct{Events []Event `json:"events"`}
		if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil{t.Error(err);w.WriteHeader(400);return}
		mu.Lock()
		batches=append(batches,body.Events)
		first:=len(batches)==1
		mu.Unlock()
		if first {
			close(entered)
			select{case <-release:case <-r.Context().Done():return}
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	defer unblock()
	c:=NewClient(Options{Endpoint:server.URL,FlushInterval:-1,BatchSize:1})
	defer c.Close()
	c.SetSessionID("s")
	payload:=map[string]any{"nested":map[string]any{"value":"original"}}
	dims:=map[string]any{"nested":[]any{"original"}}
	// Disable threshold for the first enqueue to mutate caller and diagnostic
	// copies before any transport can encode the event.
	c.opts.BatchSize=100
	if err:=c.Track("first",payload,dims);err!=nil{t.Fatal(err)}
	payload["nested"].(map[string]any)["value"]="changed"
	dims["nested"].([]any)[0]="changed"
	peek:=c.PeekBuffer()
	peek[0].Payload["nested"].(map[string]any)["value"]="diagnostic"
	peek[0].Dims["nested"].([]any)[0]="diagnostic"
	c.opts.BatchSize=1
	ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
	defer cancel()
	firstDone:=make(chan error,1)
	go func(){firstDone<-c.Flush(ctx)}()
	select{case <-entered:case <-ctx.Done():t.Fatal(ctx.Err())}
	if err:=c.Track("second",nil,nil);err!=nil{t.Fatal(err)}
	if err:=c.Flush(ctx);!errors.Is(err,ErrFlushInProgress){t.Fatalf("overlap: %v",err)}
	if c.BufferLen()!=1{t.Fatal("new event detached during in-flight admission")}
	unblock()
	select{case err:=<-firstDone:if err==nil{t.Fatal("expected failure")};case <-ctx.Done():t.Fatal(ctx.Err())}
	if err:=c.Flush(ctx);err!=nil{t.Fatal(err)}
	mu.Lock()
	defer mu.Unlock()
	if len(batches)!=2||len(batches[0])!=1||len(batches[1])!=2{t.Fatalf("unexpected batches: %+v",batches)}
	first,retried:=batches[0][0],batches[1][0]
	if !reflect.DeepEqual(first,retried)||batches[1][1].EventName!="second"{t.Fatalf("retry order or identity changed: %+v",batches)}
	if first.Payload["nested"].(map[string]any)["value"]!="original"||first.Dims["nested"].([]any)[0]!="original"{t.Fatal("queued snapshot changed")}
	if c.BufferLen()!=0{t.Fatal("remaining events")}
}

func TestLegacyTrackRejectsInvalidSnapshot(t *testing.T){
	c:=NewClient(Options{FlushInterval:-1})
	defer c.Close()
	c.SetSessionID("s")
	if err:=c.Track("invalid",map[string]any{"bad":make(chan int)},nil);err==nil{t.Fatal("invalid JSON accepted")}
	if c.BufferLen()!=0{t.Fatal("invalid event queued")}
}
