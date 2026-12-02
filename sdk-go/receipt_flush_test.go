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

func TestReceiptAwareFlushSelectiveRetry(t *testing.T) {
	var mu sync.Mutex
	var sent [][]Event
	var lookupIDs []string
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock();defer mu.Unlock()
		if r.Header.Get("x-api-key")!="key" {w.WriteHeader(401);return}
		var req struct { Events []Event `json:"events"` }
		if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil {w.WriteHeader(400);return}
		switch r.URL.Path {
		case "/ingest":
			sent=append(sent,req.Events)
			if len(sent)==1 {json.NewEncoder(w).Encode(map[string]int{"accepted":1,"rejected":2});return}
			json.NewEncoder(w).Encode(map[string]int{"accepted":len(req.Events),"rejected":0})
		case "/ingest/receipts":
			for _,e:=range req.Events {lookupIDs=append(lookupIDs,e.EventID)}
			json.NewEncoder(w).Encode(map[string]any{"admitted_event_ids":[]string{sent[0][1].EventID}})
		default:w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",TenantID:"t",ReceiptAwareFlush:true,FlushInterval:-1,BatchSize:1000})
	defer c.Close()
	c.SetSessionID("s")
	for _,name:=range []string{"a","b","c"} {if err:=c.Track(name,map[string]any{"value":name},nil);err!=nil {t.Fatal(err)}}
	initial:=c.PeekBuffer()
	if err:=c.Flush(context.Background());err==nil {t.Fatal("expected unresolved events")}
	if got:=c.PeekBuffer();!reflect.DeepEqual(got,[]Event{initial[0],initial[2]}) {t.Fatalf("wrong pending events: %v",got)}
	if err:=c.Flush(context.Background());err!=nil {t.Fatal(err)}
	if c.BufferLen()!=0 {t.Fatal("buffer not cleared")}
	mu.Lock();defer mu.Unlock()
	if len(sent)!=2 || len(sent[1])!=2 || !reflect.DeepEqual(sent[1],[]Event{sent[0][0],sent[0][2]}) {t.Fatalf("retry changed events: %v",sent)}
	if !reflect.DeepEqual(lookupIDs,[]string{initial[0].EventID,initial[1].EventID,initial[2].EventID}) {t.Fatalf("lookup IDs %v",lookupIDs)}
}

func TestReceiptAwareFlushAmbiguousAndMalformedLookup(t *testing.T) {
	for _,tc:=range []struct{name string;status int;result string;wantPending int}{
		{"committed despite 503",200,`{"admitted_event_ids":["a"]}`,0},
		{"older server",404,"not found",1},
		{"foreign ID",200,`{"admitted_event_ids":["foreign"]}`,1},
		{"duplicate ID",200,`{"admitted_event_ids":["a","a"]}`,1},
		{"missing list",200,`{}`,1},
		{"null list",200,`{"admitted_event_ids":null}`,1},
		{"empty list",200,`{"admitted_event_ids":[]}`,1},
	} {
		t.Run(tc.name,func(t *testing.T){
			server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path=="/ingest" {w.WriteHeader(503);return}
				w.WriteHeader(tc.status)
				_,_=w.Write([]byte(tc.result))
			}))
			defer server.Close()
			c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,FlushInterval:-1})
			defer c.Close()
			c.buffer=[]Event{{EventID:"a",SessionID:"s"}}
			err:=c.Flush(context.Background())
			if (err!=nil)!=(tc.wantPending>0) || c.BufferLen()!=tc.wantPending {t.Fatalf("err=%v pending=%d",err,c.BufferLen())}
		})
	}
}

func TestReceiptAwareFlushSessionAndChunkBounds(t *testing.T) {
	var mu sync.Mutex
	var sizes []int
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		mu.Lock();defer mu.Unlock()
		if r.URL.Path!="/ingest" {w.WriteHeader(500);return}
		var req struct {Events []Event `json:"events"`}
		if err:=json.NewDecoder(r.Body).Decode(&req);err!=nil {w.WriteHeader(400);return}
		n:=len(req.Events)
		if n==0 || n>100 {w.WriteHeader(400);return}
		for _,e:=range req.Events {if e.SessionID!=req.Events[0].SessionID {w.WriteHeader(400);return}}
		sizes=append(sizes,n)
		json.NewEncoder(w).Encode(map[string]int{"accepted":n,"rejected":0})
	}))
	defer server.Close()
	c:=NewClient(Options{Endpoint:server.URL,APIKey:"key",ReceiptAwareFlush:true,FlushInterval:-1,BatchSize:1000})
	defer c.Close()
	for _,n:=range []int{101,2} {
		c.SetSessionID(randomEventID())
		for i:=0;i<n;i++ {if err:=c.Track("event",nil,nil);err!=nil {t.Fatal(err)}}
	}
	if err:=c.Flush(context.Background());err!=nil {t.Fatal(err)}
	mu.Lock();defer mu.Unlock()
	if !reflect.DeepEqual(sizes,[]int{100,1,2}) {t.Fatalf("chunk sizes %v",sizes)}
}
