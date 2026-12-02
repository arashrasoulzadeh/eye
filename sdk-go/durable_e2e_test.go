package eyesdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type durableRestartTransport struct {
	t *testing.T
	phase, fixture string
	admissions, lookups, sessions int
}

func (f *durableRestartTransport) RoundTrip(req *http.Request) (*http.Response,error) {
	if req.URL.Path == "/sessions" { f.sessions++; return http.DefaultTransport.RoundTrip(req) }
	if req.URL.Path == "/ingest/receipts" { f.lookups++; return http.DefaultTransport.RoundTrip(req) }
	if req.URL.Path != "/ingest" { return nil,errors.New("unexpected fixture route") }
	f.admissions++
	var batch struct{ Events []map[string]any `json:"events"` }
	dec:=json.NewDecoder(req.Body)
	dec.UseNumber()
	err:=dec.Decode(&batch)
	req.Body.Close()
	if err!=nil{return nil,err}
	if f.phase=="first" {
		if len(batch.Events)!=3 {f.t.Fatalf("first admission: %d events",len(batch.Events))}
		raw,err:=json.Marshal(batch.Events);if err!=nil{return nil,err}
		if err:=os.WriteFile(f.fixture,raw,0600);err!=nil{return nil,err}
		delete(batch.Events[1],"event_name")
	} else {
		raw,err:=os.ReadFile(f.fixture);if err!=nil{return nil,err}
		var original []map[string]any
		dec:=json.NewDecoder(bytes.NewReader(raw));dec.UseNumber()
		if err:=dec.Decode(&original);err!=nil{return nil,err}
		if len(original)!=3||!reflect.DeepEqual(batch.Events,original[1:2]){f.t.Fatal("unconfirmed event changed across process restart")}
	}
	raw,err:=json.Marshal(batch);if err!=nil{return nil,err}
	out:=req.Clone(req.Context())
	out.Body=io.NopCloser(bytes.NewReader(raw));out.ContentLength=int64(len(raw));out.GetBody=nil
	response,err:=http.DefaultTransport.RoundTrip(out)
	if err!=nil{return nil,err}
	if f.phase=="second" {
		defer response.Body.Close()
		var counts struct{Accepted,Rejected int}
		if err:=json.NewDecoder(io.LimitReader(response.Body,65536)).Decode(&counts);err!=nil||response.StatusCode!=200||counts.Accepted!=1||counts.Rejected!=0{
			f.t.Fatalf("unexpected actual admission status=%d counts=%+v error=%v",response.StatusCode,counts,err)
		}
		return nil,errors.New("injected post-commit disconnect")
	}
	return response,nil
}

func TestDurableReceiptActualAPIProcessRestart(t *testing.T) {
	phase:=os.Getenv("EYE_GO_E2E_PHASE")
	if phase=="" {t.Skip("separate process disposable fixture required")}
	if phase!="first"&&phase!="second"{t.Fatal("invalid phase")}
	endpoint,dir:=os.Getenv("EYE_SDK_E2E_URL"),os.Getenv("EYE_GO_E2E_WORK")
	if endpoint!="http://127.0.0.1:18080"||dir==""{t.Fatal("expected disposable local API fixture")}
	fault:=&durableRestartTransport{t:t,phase:phase,fixture:filepath.Join(dir,"go-original.json")}
	client,err:=NewDurableClient(DurableOptions{
		Endpoint:endpoint,APIKey:os.Getenv("EYE_SDK_E2E_KEY"),TenantID:os.Getenv("EYE_SDK_E2E_TENANT"),
		QueuePath:filepath.Join(dir,"go-queue.json"),ReceiptMaxAttempts:1,
		HTTPClient:&http.Client{Transport:fault,Timeout:10*time.Second},
	})
	if err!=nil{t.Fatal(err)}
	defer client.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second);defer cancel()
	sid,err:=client.EnsureSession(ctx);if err!=nil||sid==""{t.Fatalf("session: %v",err)}
	if phase=="first"{
		for _,name:=range []string{"go-durable-first","go-durable-rejected","go-durable-third"}{
			if err:=client.Track(name,map[string]any{"marker":name,"large":int64(9007199254740993)},nil);err!=nil{t.Fatal(err)}
		}
		if confirmed,err:=client.Flush(ctx);confirmed!=2||err==nil{t.Fatalf("partial: confirmed=%d error=%v",confirmed,err)}
		if fault.sessions!=1{t.Fatal("expected one session creation")}
	} else {
		raw,err:=os.ReadFile(fault.fixture);if err!=nil{t.Fatal(err)}
		var original []Event
		if err:=json.Unmarshal(raw,&original);err!=nil||len(original)!=3||sid!=original[0].SessionID{t.Fatal("session identity not restored")}
		if fault.sessions!=0{t.Fatal("unexpected new session")}
		if confirmed,err:=client.Flush(ctx);confirmed!=1||err!=nil{t.Fatalf("replay: confirmed=%d error=%v",confirmed,err)}
	}
	d,err:=client.Diagnostics()
	want:=1;if phase=="second"{want=0}
	if err!=nil||d.QueuedEvents!=want||d.DroppedEvents!=0||fault.admissions!=1||fault.lookups!=1{
		t.Fatalf("diagnostics=%+v admissions=%d lookups=%d error=%v",d,fault.admissions,fault.lookups,err)
	}
}
