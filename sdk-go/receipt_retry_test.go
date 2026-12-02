package eyesdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestReceiptRetrySelectiveAndRetryAfter(t *testing.T) {
	var mu sync.Mutex
	var sent [][]Event
	var times []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock(); defer mu.Unlock()
		var body struct{ Events []Event `json:"events"` }
		if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {w.WriteHeader(400);return}
		if r.URL.Path=="/ingest" {
			sent=append(sent,body.Events);times=append(times,time.Now())
			if len(sent)==1 {
				w.Header().Set("Retry-After","1")
				w.WriteHeader(429);return
			}
			json.NewEncoder(w).Encode(map[string]int{"accepted":len(body.Events),"rejected":0});return
		}
		if r.URL.Path=="/ingest/receipts" {
			json.NewEncoder(w).Encode(map[string]any{"admitted_event_ids":[]string{sent[0][0].EventID}});return
		}
		w.WriteHeader(404)
	}))
	defer server.Close()
	c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,ReceiptMaxAttempts:3,FlushInterval:-1,BatchSize:1000})
	defer c.Close()
	c.SetSessionID("s")
	for _,name:=range []string{"a","b"} {if err:=c.Track(name,nil,nil);err!=nil {t.Fatal(err)}}
	if err:=c.Flush(context.Background());err!=nil {t.Fatal(err)}
	if c.BufferLen()!=0 {t.Fatal("buffer not cleared")}
	mu.Lock();defer mu.Unlock()
	if len(sent)!=2 || !reflect.DeepEqual(sent[1],sent[0][1:]) {t.Fatalf("incorrect retry %v",sent)}
	if times[1].Sub(times[0])<time.Second {t.Fatalf("retried before Retry-After: %v",times[1].Sub(times[0]))}
}

func TestReceiptRetryAttemptBudget(t *testing.T) {
	var mu sync.Mutex
	admissions,lookups:=0,0
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock();defer mu.Unlock()
		if r.URL.Path=="/ingest" {admissions++;w.WriteHeader(503);return}
		lookups++;json.NewEncoder(w).Encode(map[string]any{"admitted_event_ids":[]string{}})
	}))
	defer server.Close()
	c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,ReceiptMaxAttempts:3,FlushInterval:-1})
	defer c.Close()
	c.buffer=[]Event{{EventID:"a",SessionID:"s"}}
	if err:=c.Flush(context.Background());err==nil || c.BufferLen()!=1 {t.Fatalf("err=%v pending=%d",err,c.BufferLen())}
	mu.Lock();defer mu.Unlock()
	if admissions!=3 || lookups!=3 {t.Fatalf("admissions=%d lookups=%d",admissions,lookups)}
}

func TestReceiptRetryPermanentErrorsAndDeadline(t *testing.T) {
	for _,tc:=range []struct{name string; ingest,lookup int; retryAfter string; wantLookups int}{
		{"unauthorized",401,200,"",0},
		{"bad request",400,200,"",0},
		{"old server",503,404,"",1},
		{"retry-after exceeds budget",429,200,"120",1},
		{"lookup retry-after exceeds budget",503,429,"120",1},
	} {
		t.Run(tc.name,func(t *testing.T){
			var mu sync.Mutex
			admissions,lookups:=0,0
			server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				mu.Lock();defer mu.Unlock()
				if r.URL.Path=="/ingest" {
					admissions++
					if tc.ingest==429 {w.Header().Set("Retry-After",tc.retryAfter)}
					w.WriteHeader(tc.ingest);return
				}
				lookups++
				if tc.lookup==429 {w.Header().Set("Retry-After",tc.retryAfter)}
				w.WriteHeader(tc.lookup)
				if tc.lookup==200 {json.NewEncoder(w).Encode(map[string]any{"admitted_event_ids":[]string{}})}
			}))
			defer server.Close()
			c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,ReceiptMaxAttempts:5,FlushInterval:-1})
			defer c.Close()
			c.buffer=[]Event{{EventID:"a",SessionID:"s"}}
			if err:=c.Flush(context.Background());err==nil || c.BufferLen()!=1 {t.Fatalf("err=%v pending=%d",err,c.BufferLen())}
			mu.Lock();defer mu.Unlock()
			if admissions!=1 || lookups!=tc.wantLookups {t.Fatalf("admissions=%d lookups=%d",admissions,lookups)}
		})
	}
}

func TestReceiptRetryCancellation(t *testing.T) {
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	admissions:=0
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock();defer mu.Unlock()
		if r.URL.Path=="/ingest" {admissions++;w.WriteHeader(503);return}
		json.NewEncoder(w).Encode(map[string]any{"admitted_event_ids":[]string{}})
		cancel()
	}))
	defer server.Close()
	c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,ReceiptMaxAttempts:5,FlushInterval:-1})
	defer c.Close()
	c.buffer=[]Event{{EventID:"a",SessionID:"s"}}
	if err:=c.Flush(ctx);err==nil || c.BufferLen()!=1 {t.Fatalf("err=%v pending=%d",err,c.BufferLen())}
	mu.Lock();defer mu.Unlock()
	if admissions!=1 {t.Fatalf("admissions=%d",admissions)}
}

func TestReceiptRetryDelayAndRetryAfterParsing(t *testing.T) {
	now:=time.Date(2026,12,2,12,0,0,0,time.UTC)
	for _,tc:=range []struct{header string;want time.Time}{
		{"3",now.Add(3*time.Second)},
		{now.Add(time.Minute).Format(http.TimeFormat),now.Add(time.Minute)},
		{"-1",time.Time{}},{"garbage",time.Time{}},
		{now.Add(-time.Minute).Format(http.TimeFormat),time.Time{}},
	} {if got:=parseReceiptRetryAfter(tc.header,now);!got.Equal(tc.want){t.Fatalf("%q: got %v want %v",tc.header,got,tc.want)}}
	for i:=1;i<=5;i++ {
		cap:=100*time.Millisecond*time.Duration(1<<(i-1))
		for j:=0;j<20;j++ {if d:=receiptBackoff(i);d<cap/2||d>cap {t.Fatalf("attempt %d delay %v outside [%v,%v]",i,d,cap/2,cap)}}
	}
}
