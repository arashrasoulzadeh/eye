package eyesdk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDurableReceiptReplayAfterRestart(t *testing.T) {
	var sent [][]Event
	var sessions int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type","application/json")
		switch r.URL.Path {
		case "/sessions":
			sessions++
			_,_ = w.Write([]byte(`{"ID":"session"}`))
		case "/ingest":
			var body struct{Events []Event}
			dec:=json.NewDecoder(r.Body); dec.UseNumber()
			if err:=dec.Decode(&body);err!=nil {t.Error(err);w.WriteHeader(400);return}
			sent=append(sent,body.Events)
			if len(sent)==1 {_,_=w.Write([]byte(`{"accepted":1,"rejected":2}`));return}
			_ = json.NewEncoder(w).Encode(map[string]int{"accepted":len(body.Events),"rejected":0})
		case "/ingest/receipts":
			var body struct{Events []struct{EventID string `json:"event_id"`;SessionID string `json:"session_id"`}}
			if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Error(err);w.WriteHeader(400);return}
			if len(body.Events)!=3||body.Events[1].EventID!=sent[0][1].EventID||body.Events[1].SessionID!="session" {t.Errorf("unexpected lookup: %+v",body)}
			_ = json.NewEncoder(w).Encode(map[string][]string{"admitted_event_ids":{sent[0][1].EventID}})
		default: w.WriteHeader(404)
		}
	}))
	defer server.Close()
	opts:=DurableOptions{Endpoint:server.URL,APIKey:"private-key",TenantID:"tenant",QueuePath:filepath.Join(t.TempDir(),"queue.json")}
	client,err:=NewDurableClient(opts);if err!=nil{t.Fatal(err)}
	defer client.Close()
	ctx:=context.Background()
	if id,err:=client.EnsureSession(ctx);err!=nil||id!="session"{t.Fatalf("session: %q %v",id,err)}
	payload:=map[string]any{"nested":map[string]any{"value":"original"},"big":json.Number("9007199254740993")}
	for _,name:=range []string{"a","b","c"}{if err:=client.Track(name,payload,nil);err!=nil{t.Fatal(err)}}
	payload["nested"].(map[string]any)["value"]="mutated"
	if n,err:=client.Flush(ctx);err==nil||n!=1{t.Fatalf("partial: %d %v",n,err)}
	d,err:=client.Diagnostics();if err!=nil||d.QueuedEvents!=2{t.Fatalf("diagnostics: %+v %v",d,err)}
	raw,err:=os.ReadFile(opts.QueuePath);if err!=nil{t.Fatal(err)}
	if strings.Contains(string(raw),opts.APIKey){t.Fatal("API key persisted")}
	if err:=client.Close();err!=nil{t.Fatal(err)}
	reopened,err:=NewDurableClient(opts);if err!=nil{t.Fatal(err)}
	defer reopened.Close()
	if id,err:=reopened.EnsureSession(ctx);err!=nil||id!="session"||sessions!=1{t.Fatalf("reopened session: %q %v %d",id,err,sessions)}
	if n,err:=reopened.Flush(ctx);err!=nil||n!=2{t.Fatalf("replay: %d %v",n,err)}
	if !reflect.DeepEqual(sent[1],[]Event{sent[0][0],sent[0][2]}){t.Fatalf("changed replay: %+v",sent)}
	if sent[0][0].Payload["nested"].(map[string]any)["value"]!="original"||sent[0][0].Payload["big"]!=json.Number("9007199254740993"){t.Fatalf("changed snapshot: %+v",sent[0][0])}
	d,err=reopened.Diagnostics();if err!=nil||d.QueuedEvents!=0{t.Fatalf("drain: %+v %v",d,err)}
}

func TestDurableQueueScopeQuotaExpiryAndClear(t *testing.T) {
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){_,_=w.Write([]byte(`{"ID":"s"}`))}));defer server.Close()
	opts:=DurableOptions{Endpoint:server.URL,APIKey:"key",TenantID:"tenant",QueuePath:filepath.Join(t.TempDir(),"queue.json"),MaxQueueBytes:600,MaxEventAge:time.Hour}
	c,err:=NewDurableClient(opts);if err!=nil{t.Fatal(err)};defer c.Close()
	if _,err:=NewDurableClient(opts);err==nil{t.Fatal("duplicate writer accepted")}
	if _,err:=c.EnsureSession(context.Background());err!=nil{t.Fatal(err)}
	if err:=c.Track("small",nil,nil);err!=nil{t.Fatal(err)}
	if err:=c.Track("oversized",map[string]any{"text":strings.Repeat("界",1000)},nil);err!=nil{t.Fatal(err)}
	d,err:=c.Diagnostics();if err!=nil||d.QueuedEvents!=1||d.DroppedEvents!=1{t.Fatalf("quota: %+v %v",d,err)}
	if err:=c.Close();err!=nil{t.Fatal(err)}
	foreign:=opts;foreign.TenantID="other"
	if _,err:=NewDurableClient(foreign);err==nil{t.Fatal("foreign queue accepted")}
	expiry:=opts;expiry.MaxEventAge=time.Millisecond
	time.Sleep(10*time.Millisecond)
	c2,err:=NewDurableClient(expiry);if err!=nil{t.Fatal(err)};defer c2.Close()
	d,err=c2.Diagnostics();if err!=nil||d.QueuedEvents!=0||d.DroppedEvents!=2{t.Fatalf("expiry: %+v %v",d,err)}
	if err:=c2.ClearQueue();err!=nil{t.Fatal(err)}
	d,err=c2.Diagnostics();if err!=nil||d.SessionID!=""||d.DroppedEvents!=0{t.Fatalf("clear: %+v %v",d,err)}
	if err:=c2.Close();err!=nil{t.Fatal(err)}
	if _,err:=NewDurableClient(foreign);err==nil{t.Fatal("clear reassigned queue ownership")}
}

func TestDurableRetryAfterPersistsAcrossRestart(t *testing.T) {
	admissions:=0
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/sessions": _,_=w.Write([]byte(`{"ID":"s"}`))
		case "/ingest": admissions++;w.Header().Set("Retry-After","60");w.WriteHeader(429)
		case "/ingest/receipts": _,_=w.Write([]byte(`{"admitted_event_ids":[]}`))
		}
	}));defer server.Close()
	opts:=DurableOptions{Endpoint:server.URL,APIKey:"key",TenantID:"tenant",QueuePath:filepath.Join(t.TempDir(),"queue.json")}
	c,err:=NewDurableClient(opts);if err!=nil{t.Fatal(err)};defer c.Close()
	ctx:=context.Background()
	if _,err:=c.EnsureSession(ctx);err!=nil{t.Fatal(err)}
	if err:=c.Track("a",nil,nil);err!=nil{t.Fatal(err)}
	if _,err:=c.Flush(ctx);err==nil{t.Fatal("expected unresolved admission")}
	if err:=c.Close();err!=nil{t.Fatal(err)}
	next,err:=NewDurableClient(opts);if err!=nil{t.Fatal(err)};defer next.Close()
	var deferred *ReceiptRetryDeferredError
	if _,err:=next.Flush(ctx);!errors.As(err,&deferred)||admissions!=1{t.Fatalf("cooldown: %v admissions=%d",err,admissions)}
}
