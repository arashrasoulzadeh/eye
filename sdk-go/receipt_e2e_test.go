package eyesdk

import (
 "crypto/sha256"
 "encoding/hex"
 "strings"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"testing"
	"time"
)

type receiptFaultTransport struct {
	base http.RoundTripper
	admissions [][]Event
	lookups int
}

func (f *receiptFaultTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Path == "/ingest/receipts" { f.lookups++; return f.base.RoundTrip(req) }
	if req.URL.Path != "/ingest" { return f.base.RoundTrip(req) }
	var body struct{ Events []Event `json:"events"` }
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil { req.Body.Close(); return nil,err }
	req.Body.Close()
	f.admissions = append(f.admissions, body.Events)
	out := req.Clone(req.Context())
	var wire []byte
	if len(f.admissions) == 1 {
		// Reject one real event by removing a mandatory field while preserving
		// its authenticated session and ID. Never synthesize server counts.
		raw, err := json.Marshal(body)
		if err != nil { return nil,err }
		var batch map[string]any
		if err := json.Unmarshal(raw,&batch); err != nil { return nil,err }
		delete(batch["events"].([]any)[1].(map[string]any),"event_name")
		wire,err = json.Marshal(batch)
		if err != nil { return nil,err }
	} else {
		var err error
		wire,err = json.Marshal(body)
		if err != nil { return nil,err }
	}
	out.Body = io.NopCloser(bytes.NewReader(wire))
	out.ContentLength = int64(len(wire))
	out.GetBody = nil
	response,err := f.base.RoundTrip(out)
	if err != nil { return nil,err }
	if len(f.admissions) == 2 && response.StatusCode == 200 {
		// The actual API commits admission, but the caller never sees its response.
		_,_ = io.Copy(io.Discard,response.Body)
		response.Body.Close()
		return nil,errors.New("injected post-commit disconnect")
	}
	return response,nil
}

func TestReceiptAgainstActualAPIServer(t *testing.T) {
	endpoint := os.Getenv("EYE_SDK_E2E_URL")
	if endpoint == "" { t.Skip("disposable real API fixture required") }
	key,tenant := os.Getenv("EYE_SDK_E2E_KEY"),os.Getenv("EYE_SDK_E2E_TENANT")
	foreignKey,foreignTenant := os.Getenv("EYE_SDK_E2E_FOREIGN_KEY"),os.Getenv("EYE_SDK_E2E_FOREIGN_TENANT")
	admin := os.Getenv("EYE_SDK_E2E_ADMIN")
	if key=="" || tenant=="" || foreignKey=="" || foreignTenant=="" || admin=="" { t.Fatal("missing disposable fixture configuration") }
	ctx,cancel := context.WithTimeout(context.Background(),60*time.Second)
	defer cancel()
	fault := &receiptFaultTransport{base:http.DefaultTransport}
	client := NewClient(Options{Endpoint:endpoint,APIKey:key,TenantID:tenant,ReceiptAwareFlush:true,ReceiptMaxAttempts:1,FlushInterval:-1,BatchSize:1000,HTTPClient:&http.Client{Transport:fault,Timeout:10*time.Second}})
	defer client.Close()
	sid,err := client.EnsureSession(ctx)
	if err != nil || sid=="" { t.Fatalf("session: %q %v",sid,err) }
	for _,name := range []string{"go-first","go-rejected","go-third"} {
		if err := client.Track(name,map[string]any{"marker":name},nil); err != nil { t.Fatal(err) }
	}
	if err := client.Flush(ctx); err == nil { t.Fatal("expected actual partial admission") }
	if client.BufferLen()!=1 || client.PeekBuffer()[0].EventName!="go-rejected" { t.Fatalf("wrong pending batch: %+v",client.PeekBuffer()) }
	if err := client.Flush(ctx); err != nil { t.Fatalf("post-commit disconnect reconciliation: %v",err) }
	if client.BufferLen()!=0 || len(fault.admissions)!=2 || fault.lookups!=2 || !reflect.DeepEqual(fault.admissions[1],fault.admissions[0][1:2]) {
		t.Fatalf("unexpected selective replay: admissions=%d lookups=%d pending=%d",len(fault.admissions),fault.lookups,client.BufferLen())
	}

	post := func(route,key string,body any) (int,[]byte) {
		t.Helper()
		raw,err := json.Marshal(body)
		if err != nil { t.Fatal(err) }
		req,err := http.NewRequestWithContext(ctx,http.MethodPost,endpoint+route,bytes.NewReader(raw))
		if err != nil { t.Fatal(err) }
		req.Header.Set("content-type","application/json")
		req.Header.Set("x-api-key",key)
		res,err := http.DefaultClient.Do(req)
		if err != nil { t.Fatal(err) }
		defer res.Body.Close()
		raw,err = io.ReadAll(io.LimitReader(res.Body,64<<10))
		if err != nil { t.Fatal(err) }
		return res.StatusCode,raw
	}
	type identity struct { Session string `json:"session_id"`; ID string `json:"event_id"` }
	original := fault.admissions[0]
	ids := []identity{}
	for _,event := range original { ids=append(ids,identity{sid,event.EventID}) }
	code,raw := post("/ingest/receipts",key,map[string]any{"events":ids})
	var confirmed struct { IDs []string `json:"admitted_event_ids"` }
	if code!=200 || json.Unmarshal(raw,&confirmed)!=nil || len(confirmed.IDs)!=3 { t.Fatalf("actual receipts: status=%d count=%d",code,len(confirmed.IDs)) }
	if code,_ := post("/ingest/receipts",foreignKey,map[string]any{"events":ids}); code!=401 { t.Fatalf("foreign key status=%d",code) }
	for _,fixture := range []struct{tenant,key string}{{tenant,key},{foreignTenant,foreignKey}} {
		code,raw := post("/sessions",fixture.key,map[string]any{"tenant_id":fixture.tenant})
		var session struct{ ID string }
		if code<200 || code>=300 || json.Unmarshal(raw,&session)!=nil || session.ID=="" { t.Fatalf("isolation fixture session status=%d",code) }
		code,raw = post("/ingest/receipts",fixture.key,map[string]any{"events":[]identity{{session.ID,original[0].EventID}}})
		confirmed.IDs=nil
		if code!=200 || json.Unmarshal(raw,&confirmed)!=nil || confirmed.IDs==nil || len(confirmed.IDs)!=0 { t.Fatalf("receipt leaked across session/tenant: status=%d",code) }
	}

	expected := map[string]bool{}
	for _,e := range original { expected[e.EventID]=true }
	canonical:=sid
 if strings.HasPrefix(sid,"es1_"){sum:=sha256.Sum256([]byte(sid));canonical=hex.EncodeToString(sum[:])}
 q := url.Values{"tenant_id":{tenant},"session_id":{canonical},"limit":{"100"}}
	for {
		req,err := http.NewRequestWithContext(ctx,http.MethodGet,endpoint+"/query?"+q.Encode(),nil)
		if err != nil { t.Fatal(err) }
		req.Header.Set("x-admin-key",admin)
		res,err := http.DefaultClient.Do(req)
		if err != nil { t.Fatal(err) }
		var rows []struct{ EventID string }
		err = json.NewDecoder(io.LimitReader(res.Body,1<<20)).Decode(&rows)
		res.Body.Close()
		if err!=nil || res.StatusCode!=200 { t.Fatalf("materialization query: status=%d err=%v",res.StatusCode,err) }
		found := map[string]bool{}
		for _,row := range rows { if expected[row.EventID] { if found[row.EventID] { t.Fatal("duplicate materialized identity") };found[row.EventID]=true } }
		if len(found)==len(expected) { break }
		select { case <-ctx.Done(): t.Fatal("confirmed events never materialized"); case <-time.After(100*time.Millisecond): }
	}
}
