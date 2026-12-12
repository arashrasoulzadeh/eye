package test

import (
 "context"
 "errors"
 "net/http"
 "net/http/httptest"
 "github.com/arashrasoulzadeh/eye/internal/handler"
 "encoding/json"
 "fmt"
 "strings"
 "os"
 "testing"
 "time"
 "github.com/arashrasoulzadeh/eye/internal/config"
 "github.com/arashrasoulzadeh/eye/internal/storage"
 "github.com/google/uuid"
 "github.com/arashrasoulzadeh/eye/internal/service"
 "github.com/arashrasoulzadeh/eye/internal/model"
 "gorm.io/driver/sqlite"
 "gorm.io/gorm"
)

func TestQueryExplorer(t *testing.T) {
 db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
 if err != nil { t.Fatal(err) }
 if err := db.AutoMigrate(&model.Event{}); err != nil { t.Fatal(err) }
 for _, e := range []model.Event{
 {EventID:"a",TenantID:"one",EventName:"answer",Payload:`{"streak":3}`,Dims:"{}"},
 {EventID:"b",TenantID:"two",EventName:"answer",Payload:`{"streak":9}`,Dims:"{}"},
 {EventID:"c",TenantID:"one",EventName:"answer",Payload:`{"streak":1}`,Dims:"{}"},
 } { if err := db.Create(&e).Error; err != nil { t.Fatal(err) } }
 q := &service.QueryService{DB:db}
 result, err := q.Explore(context.Background(), "one", "SELECT event_id, streak FROM events WHERE events.type = 'answer' AND event.streak > 1",0,0)
 if err != nil { t.Fatal(err) }
 if len(result.Rows)!=1 || result.Rows[0][0]!="a" { t.Fatalf("unexpected rows: %#v",result.Rows) }
 for _, sql := range []string{
 "SELECT a.event_id FROM events AS a JOIN events AS b ON a.event_id = b.event_id WHERE a.streak > 1",
 "SELECT event_id FROM events WHERE event_id IN (SELECT event_id FROM events WHERE streak > 1)",
 } { result,err:=q.Explore(context.Background(),"one",sql,0,0);if err!=nil {t.Fatal(err)};if len(result.Rows)!=1||result.Rows[0][0]!="a"{t.Fatalf("unexpected scoped result: %#v",result.Rows)} }
 for _, sql := range []string{"DELETE FROM events","SELECT * FROM tenants","SELECT * FROM events; DELETE FROM events","SELECT * FROM events UNION SELECT * FROM tenants","SELECT pg_sleep(10) FROM events","SELECT * FROM events WHERE event_id IN (SELECT id FROM tenants)","SELECT * FROM events JOIN tenants ON 1 = 1"} {
 if _,err := q.Explore(context.Background(),"one",sql,0,0); err == nil { t.Errorf("accepted %q",sql) }
 }
}

func TestPostgresQueryExplorer(t *testing.T) {
 ownerURL, appURL := os.Getenv("DATABASE_URL"), os.Getenv("RLS_DATABASE_URL")
 if ownerURL == "" || appURL == "" {
  t.Skip("DATABASE_URL and RLS_DATABASE_URL are required")
 }
 owner, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: ownerURL})
 if err != nil { t.Fatal(err) }
 ownerPool, err := owner.DB()
 if err != nil { t.Fatal(err) }
 defer ownerPool.Close()
 app, err := storage.OpenDatabase(&config.Config{DBDriver: "postgres", DatabaseURL: appURL})
 if err != nil { t.Fatal(err) }
 appPool, err := app.DB()
 if err != nil { t.Fatal(err) }
 defer appPool.Close()
 prefix := uuid.NewString()
 tenantA, tenantB := prefix+"-a", prefix+"-b"
 now := time.Now()
 fixtures := []model.Event{
  {EventID: prefix+"-1", TenantID: tenantA, EventName: "click", ClientTS: 100, IngestTS: now, Payload: `{"streak":3}`, Dims: "{}"},
  {EventID: prefix+"-2", TenantID: tenantA, EventName: "click", ClientTS: 200, IngestTS: now, Payload: `{"streak":1}`, Dims: "{}"},
  {EventID: prefix+"-3", TenantID: tenantB, EventName: "click", ClientTS: 100, IngestTS: now, Payload: `{"streak":9}`, Dims: "{}"},
 }
 ids := []string{fixtures[0].EventID, fixtures[1].EventID, fixtures[2].EventID}
 defer func() {
  if err := owner.Where("event_id IN ?", ids).Delete(&model.Event{}).Error; err != nil { t.Errorf("cleanup: %v", err) }
 }()
 if err := owner.Create(&fixtures).Error; err != nil { t.Fatal(err) }
 q := &service.QueryService{DB: app, SetTenantContext: storage.SetTenantContext}
 for _, sql := range []string{
  `SELECT events.event_id FROM events WHERE events.type = "click" AND event.streak > 1`,
  `SELECT events.event_id FROM events WHERE events.type = 'click' AND event.streak > 1`,
  `SELECT a.event_id FROM events AS a JOIN events AS b ON a.event_id = b.event_id WHERE a.streak > 1`,
  `SELECT event_id FROM events WHERE event_id IN (SELECT event_id FROM events WHERE streak > 1)`,
 } {
  result, err := q.Explore(context.Background(), tenantA, sql, 0, 0)
  if err != nil { t.Fatalf("%s: %v", sql, err) }
  if len(result.Rows) != 1 || result.Rows[0][0] != ids[0] { t.Fatalf("%s: unexpected scoped result %#v", sql, result.Rows) }
 }
 result, err := q.Explore(context.Background(), tenantA, "SELECT count(*) FROM events ORDER BY timestamp DESC", 50, 150)
 if err != nil { t.Fatal(err) }
 if len(result.Rows) != 1 || result.Rows[0][0] != int64(1) { t.Fatalf("unexpected time-scoped count: %#v", result.Rows) }
 result, err = q.Explore(context.Background(), tenantA, "SELECT event_id FROM events WHERE tenant_id = '"+tenantB+"'", 0, 0)
 if err != nil { t.Fatal(err) }
 if len(result.Rows) != 0 { t.Fatalf("cross-tenant query returned rows: %#v", result.Rows) }
}

func TestQueryExplorerResourceLimits(t *testing.T) {
 db,err:=gorm.Open(sqlite.Open(":memory:"),&gorm.Config{})
 if err!=nil{t.Fatal(err)}
 pool,err:=db.DB();if err!=nil{t.Fatal(err)};defer pool.Close();pool.SetMaxOpenConns(1)
 if err:=db.AutoMigrate(&model.Event{});err!=nil{t.Fatal(err)}
 var events []model.Event
 for i:=0;i<20;i++{
  events=append(events,model.Event{EventID:fmt.Sprintf("large-%d",i),TenantID:"a",ClientTS:int64(i+1),Payload:fmt.Sprintf("{\"large\":%q}",strings.Repeat("x",150*1024)),Dims:"{}"})
 }
 many:=map[string]int{};for i:=0;i<600;i++{many[fmt.Sprintf("key_%04d",i)]=i}
 raw,err:=json.Marshal(many);if err!=nil{t.Fatal(err)}
 events=append(events,model.Event{EventID:"many",TenantID:"a",ClientTS:100,Payload:string(raw),Dims:"{}"},model.Event{EventID:"other",TenantID:"b",ClientTS:101,Payload:`{"aaa_private":1}`,Dims:"{}"})
 if err:=db.CreateInBatches(&events,5).Error;err!=nil{t.Fatal(err)}
 q:=&service.QueryService{DB:db}
 result,err:=q.Explore(context.Background(),"a","SELECT payload FROM events ORDER BY timestamp ASC",0,0)
 if err!=nil{t.Fatal(err)}
 if !result.Truncated||len(result.Rows)==0||len(result.Rows)>=20{t.Fatalf("unexpected result: rows=%d truncated=%v",len(result.Rows),result.Truncated)}
 encoded,err:=json.Marshal(result.Rows);if err!=nil{t.Fatal(err)}
 if len(encoded)>2*1024*1024+2{t.Fatalf("result too large: %d bytes",len(encoded))}
 keys,err:=q.ExplorerProperties(context.Background(),"a");if err!=nil{t.Fatal(err)}
 if len(keys)!=500||keys[0]!="payload.key_0000"||keys[499]!="payload.key_0499"{t.Fatalf("unexpected discovery: count=%d",len(keys))}
}

func TestQueryExplorerRequestBoundaries(t *testing.T) {
 db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
 if err != nil { t.Fatal(err) }
 pool, err := db.DB()
 if err != nil { t.Fatal(err) }
 defer pool.Close()
 pool.SetMaxOpenConns(1)
 if err := db.AutoMigrate(&model.Event{}); err != nil { t.Fatal(err) }
 if err := db.Create(&model.Event{EventID:"fixture-event",TenantID:"one",Payload:"{}",Dims:"{}"}).Error; err != nil { t.Fatal(err) }
 q := &service.QueryService{DB:db}
 h := &handler.QueryExplorerHandler{Svc:q}
 call := func(method,path,body string) *httptest.ResponseRecorder {
  t.Helper()
  w:=httptest.NewRecorder()
  h.ServeHTTP(w,httptest.NewRequest(method,path,strings.NewReader(body)))
  if w.Header().Get("Cache-Control")!="no-store" { t.Errorf("%s %s response is cacheable",method,path) }
  return w
 }
 valid := `{"tenant_id":"one","sql":"SELECT event_id FROM events"}`
 for _, mode := range []string{"","?mode=dimensions"} {
  body := valid
  if mode!="" { body=`{"tenant_id":"one"}` }
  for _,tc:=range []struct{body string;status int}{
   {body+" {}",400}, {body+" trailing",400}, {"null",400}, {"[]",400},
   {"",400}, {`{"unknown_fixture_field":true}`,400},
   {body+strings.Repeat(" ",32769-len(body)),413},
  } {
   if w:=call(http.MethodPost,"/query-explorer"+mode,tc.body);w.Code!=tc.status {
    t.Errorf("mode=%q length=%d status=%d want=%d",mode,len(tc.body),w.Code,tc.status)
   }
  }
 }
 for _,path:=range []string{"/query-explorer?tenant_id=one&tenant_id=two","/query-explorer?tenant_id=one&tenant_id=one","/query-explorer?tenant_id=one&bad=%zz"} {
  if w:=call(http.MethodGet,path,"");w.Code!=400 { t.Errorf("ambiguous discovery accepted: %d",w.Code) }
 }
 for _,path:=range []string{"/query-explorer?mode=sql&mode=dimensions","/query-explorer?mode=sql&bad=%zz"} {
  if w:=call(http.MethodPost,path,valid);w.Code!=400 { t.Errorf("ambiguous query mode accepted: %d",w.Code) }
 }
 if w:=call(http.MethodPost,"/query-explorer",valid+strings.Repeat(" ",32768-len(valid)));w.Code!=200 || !strings.Contains(w.Body.String(),"fixture-event") {
  t.Fatalf("valid exact-limit query failed: %d",w.Code)
 }
 if w:=call(http.MethodGet,"/query-explorer?tenant_id=one","");w.Code!=200 { t.Fatalf("valid discovery failed: %d",w.Code) }
 if w:=call(http.MethodDelete,"/query-explorer","");w.Code!=405 || w.Header().Get("Allow")!="GET, POST" { t.Fatalf("unexpected method response: %d",w.Code) }
 // An injected database-context failure must never reach the HTTP body.
 q.SetTenantContext=func(*gorm.DB,string)error{return errors.New("private database diagnostic fixture")}
 if w:=call(http.MethodPost,"/query-explorer",valid);w.Code!=400 || w.Body.String()!="query failed\n" {
  t.Errorf("query failure not sanitized: %d %q",w.Code,w.Body.String())
 }
 if w:=call(http.MethodGet,"/query-explorer?tenant_id=one","");w.Code!=400 || w.Body.String()!="schema discovery failed\n" {
  t.Errorf("discovery failure not sanitized: %d %q",w.Code,w.Body.String())
 }
}
