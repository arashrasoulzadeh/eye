package eyesdk

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSDKDoesNotFollowCredentialedRedirects(t *testing.T) {
	for _,status:=range []int{301,302,303,307,308}{
		t.Run(http.StatusText(status),func(t *testing.T){
			var leaked atomic.Int64
			target:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				leaked.Add(1)
				w.Header().Set("content-type","application/json")
				_,_=w.Write([]byte(`{"ID":"wrong","accepted":1,"rejected":0}`))
			}))
			defer target.Close()
			var redirectRoute atomic.Value
			redirectRoute.Store("/sessions")
			origin:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				if r.URL.Path==redirectRoute.Load().(string){
					w.Header().Set("Location",target.URL+"/destination")
					w.WriteHeader(status)
					return
				}
				w.Header().Set("content-type","application/json")
				if r.URL.Path=="/sessions"{_,_=w.Write([]byte(`{"ID":"session"}`));return}
				_,_=w.Write([]byte(`{"accepted":0,"rejected":1}`))
			}))
			defer origin.Close()
			ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
			supplied:=&http.Client{Timeout:time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return nil}}
			for _,aware:=range []bool{false,true}{
				c:=NewClient(Options{Endpoint:origin.URL,APIKey:"fixture-only",TenantID:"t",HTTPClient:supplied,ReceiptAwareFlush:aware,FlushInterval:-1,BatchSize:100})
				redirectRoute.Store("/sessions")
				if _,err:=c.EnsureSession(ctx);err==nil{t.Fatal("redirected session creation succeeded")}
				redirectRoute.Store("/ingest")
				if _,err:=c.EnsureSession(ctx);err!=nil{t.Fatal(err)}
				if err:=c.Track("x",nil,nil);err!=nil{t.Fatal(err)}
				if err:=c.Flush(ctx);err==nil||c.BufferLen()!=1{t.Fatal("redirected ingest cleared event")}
				if aware {
					redirectRoute.Store("/ingest/receipts")
					if err:=c.Flush(ctx);err==nil||c.BufferLen()!=1{t.Fatal("redirected receipt lookup cleared event")}
				}
				c.Close()
			}
			d,err:=NewDurableClient(DurableOptions{Endpoint:origin.URL,APIKey:"fixture-only",TenantID:"t",QueuePath:t.TempDir()+"/queue.json",HTTPClient:supplied})
			if err!=nil{t.Fatal(err)}
			defer d.Close()
			redirectRoute.Store("/ingest")
			if _,err:=d.EnsureSession(ctx);err!=nil{t.Fatal(err)}
			if err:=d.Track("x",nil,nil);err!=nil{t.Fatal(err)}
			if n,err:=d.Flush(ctx);err==nil||n!=0{t.Fatalf("redirected durable ingest: %d %v",n,err)}
			if got,err:=d.Diagnostics();err!=nil||got.QueuedEvents!=1{t.Fatalf("durable queue lost: %+v %v",got,err)}
			if leaked.Load()!=0{t.Fatalf("redirect reached unintended origin: %d times",leaked.Load())}
			// SDK must not mutate caller-owned HTTP client's redirect policy.
			if err:=supplied.CheckRedirect(nil,nil);err!=nil{t.Fatal("caller client modified")}
		})
	}
}
