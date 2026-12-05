package eyesdk

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "sync/atomic"
 "path/filepath"
 "testing"
 "time"
)

func TestDurableAutoReplayCancellation(t *testing.T) {
 c, err := NewDurableClient(DurableOptions{Endpoint:"https://example.test",APIKey:"key",TenantID:"tenant",QueuePath:filepath.Join(t.TempDir(),"queue.json")})
 if err != nil { t.Fatal(err) }
 defer c.Close()
 ctx,cancel := context.WithCancel(context.Background())
 defer cancel()
 if _,err := c.StartAutoReplay(ctx,0,nil); err == nil { t.Fatal("invalid interval accepted") }
 done,err := c.StartAutoReplay(ctx,time.Second,nil)
 if err != nil { t.Fatal(err) }
 cancel()
 select {
 case <-done:
 case <-time.After(time.Second): t.Fatal("replay did not stop")
 }
}

func TestDurableScheduledAndManualFlushDoNotDuplicate(t *testing.T) {
 ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
 defer cancel()
 entered,release:=make(chan struct{}),make(chan struct{})
 var calls atomic.Int64
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.URL.Path=="/sessions" {_,_=w.Write([]byte(`{"ID":"s"}`));return}
  if r.URL.Path!="/ingest" {w.WriteHeader(404);return}
  var body struct{Events []Event}
  if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Error(err);w.WriteHeader(400);return}
  if calls.Add(1)==1 {
   close(entered)
   select{case <-release:case <-r.Context().Done():return}
  }
  _=json.NewEncoder(w).Encode(map[string]int{"accepted":len(body.Events),"rejected":0})
 }))
 defer server.Close()
 c,err:=NewDurableClient(DurableOptions{Endpoint:server.URL,APIKey:"key",TenantID:"t",QueuePath:filepath.Join(t.TempDir(),"queue.json")})
 if err!=nil{t.Fatal(err)}
 defer c.Close()
 if _,err:=c.EnsureSession(ctx);err!=nil{t.Fatal(err)}
 if err:=c.Track("first",nil,nil);err!=nil{t.Fatal(err)}
 replayCtx,stop:=context.WithCancel(ctx)
 defer stop()
 done,err:=c.StartAutoReplay(replayCtx,time.Hour,nil)
 if err!=nil{t.Fatal(err)}
 select{case <-entered:case <-ctx.Done():t.Fatal(ctx.Err())}
 type outcome struct{n int;err error}
 manual:=make(chan outcome,1)
 go func(){n,err:=c.Flush(ctx);manual<-outcome{n,err}}()
 close(release)
 select{case r:=<-manual:if r.err!=nil||r.n!=0{t.Fatalf("manual flush: %+v",r)};case <-ctx.Done():t.Fatal(ctx.Err())}
 stop()
 select{case <-done:case <-ctx.Done():t.Fatal(ctx.Err())}
 if err:=c.Track("second",nil,nil);err!=nil{t.Fatal(err)}
 if n,err:=c.Flush(ctx);err!=nil||n!=1{t.Fatalf("second flush: %d %v",n,err)}
 if calls.Load()!=2{t.Fatalf("admission calls: %d",calls.Load())}
 if d,err:=c.Diagnostics();err!=nil||d.QueuedEvents!=0{t.Fatalf("queue: %+v %v",d,err)}
}
