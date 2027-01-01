package rankings_test

import (
 "encoding/json"
 "fmt"
 "net/http/httptest"
 "strings"
 "testing"
 "time"

 "github.com/arashrasoulzadeh/eye/internal/model"
 "github.com/arashrasoulzadeh/eye/internal/sessionauth"
 "github.com/arashrasoulzadeh/eye/internal/rankings"
 "gorm.io/driver/sqlite"
 "gorm.io/gorm"
)

func TestLeaderboardAPI(t *testing.T) {
 db,err:=gorm.Open(sqlite.Open(t.TempDir()+"/eye.db"),&gorm.Config{})
 if err!=nil {t.Fatal(err)}
 if err=db.AutoMigrate(append(rankings.Models(),&model.Session{},&model.Event{},&model.Tenant{})...);err!=nil {t.Fatal(err)}
 svc:=rankings.Service{DB:db,Verify:func(t,k string)bool{return t==k}}
 add:=func(v any){t.Helper();if err:=db.Create(v).Error;err!=nil{t.Fatal(err)}}
 add(&model.Tenant{ID:"one"})
 add(&model.Tenant{ID:"two"})
 call:=func(method,path,tenant,key,body string,want int)map[string]any{
  t.Helper()
  req:=httptest.NewRequest(method,path+map[bool]string{true:"&",false:"?"}[strings.Contains(path,"?")]+"tenant_id="+tenant,strings.NewReader(body))
  req.Header.Set("x-api-key",tenant)
  if key!="" {req.Header.Set("Authorization","Bearer "+key)}
  w:=httptest.NewRecorder()
  svc.Handler(strings.HasPrefix(path,"/admin/")).ServeHTTP(w,req)
  if w.Code!=want {t.Fatalf("%s: %d %s",path,w.Code,w.Body.String())}
  out:=map[string]any{}
  if want==200 {var result any;if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil{t.Fatal(err)};if obj,ok:=result.(map[string]any);ok{out=obj}else{out["items"]=result}}
  return out
 }
 key:=""
 var ids, caps []string
 for range 2 {
  cap,id,err:=sessionauth.Issue();if err!=nil{t.Fatal(err)}
  ids=append(ids,id);caps=append(caps,cap)
  add(&model.Session{ID:id,TenantID:"one"})
  body:=fmt.Sprintf(`{"session_id":"%s"}`,cap)
  call("POST","/players/resolve","one","",fmt.Sprintf(`{"session_id":"%s"}`,id),403)
  player:=call("POST","/players/resolve","one",key,body,200)
  key=player["player_key"].(string)
  call("POST","/players/resolve","one","",body,409)
  add(&model.Event{TenantID:"one",SessionID:id,EventID:"evt-"+id,EventName:"game",IngestTS:time.Now().UTC(),Dims:`{"points":"21"}`})
 }
 call("GET","/players/me","two",key,"",403)
 ticket:=call("POST","/admin/leaderboards/ticket","one","",`{"Provider":"bazaar","Subject":"42"}`,200)
 link:=fmt.Sprintf(`{"session_id":"%s","identity_token":"%s"}`,caps[1],ticket["identity_token"])
 call("POST","/players/link","one",key,link,200)
 call("POST","/players/link","one",key,link,403)
 config:=`{"Name":"Weekly","Slug":"game","Timezone":"Asia/Tehran","Period":"all","Active":true,"Algorithm":"SUM","Rules":[{"Event":"game","Field":"points"}]}`
 board:=call("POST","/admin/leaderboards","one","",config,200)
 path:="/leaderboards/game/standings"
 call("GET",path,"two","","",404)
 call("GET",path,"one","","",404)
 anonCap,anonID,err:=sessionauth.Issue();if err!=nil{t.Fatal(err)}
 add(&model.Session{ID:anonID,TenantID:"one"})
 anonymous:=call("POST","/players/resolve","one","",fmt.Sprintf(`{"session_id":"%s"}`,anonCap),200)["player_key"].(string)
 call("GET",path,"one",anonymous,"",404)
 call("GET","/leaderboards/game/periods","one",anonymous,"",404)
 publicConfig:=`{"Name":"Public","Slug":"public-game","Timezone":"Asia/Tehran","Period":"all","Active":true,"Public":true,"Algorithm":"SUM","Rules":[{"Event":"game","Field":"points","Trusted":true}]}`
 publicBoard:=call("POST","/admin/leaderboards","one","",publicConfig,200)
 publicPath:="/leaderboards/public-game/standings"
 before:=call("GET",publicPath,"one","","",200)
 if len(before["top"].([]any))!=0{t.Fatal("untrusted events scored")}
 call("GET",publicPath,"one",anonymous,"",200)
 for _,credential:=range []string{"",anonymous} {
  list:=call("GET","/leaderboards","one",credential,"",200)["items"].([]any)
  if len(list)!=1||list[0].(map[string]any)["Slug"]!="public-game"{t.Fatal("non-public board exposed in list")}
  call("GET","/leaderboards/public-game/periods","one",credential,"",200)
 }

 call("POST","/admin/leaderboards/attest","one","",fmt.Sprintf(`{"EventID":"evt-%s"}`,ids[0]),200)
 call("POST","/admin/leaderboards/rebuild?id="+publicBoard["ID"].(string),"one","","{}",200)
 verified:=call("GET",publicPath,"one","","",200)
 if len(verified["top"].([]any))!=1||verified["top"].([]any)[0].(map[string]any)["score"]!=float64(21){t.Fatal("trusted rule did not distinguish attestation")}

 data:=call("GET",path,"one",key,"",200)
 me:=data["me"].(map[string]any)
 rebuild:="/admin/leaderboards/rebuild?id="+board["ID"].(string)
 call("POST",rebuild,"one","","{}",200)
 if err:=db.Where("tenant_id=?","one").Delete(&model.Event{}).Error;err!=nil {t.Fatal(err)}
 call("POST",rebuild,"one","","{}",200)
 after:=call("GET",path,"one",key,"",200)
 if after["me"].(map[string]any)["score"]!=float64(42){t.Fatal(after)}
 if err:=rankings.EraseSession(db,"one",ids[0]);err!=nil {t.Fatal(err)}
 call("POST",rebuild,"one","","{}",200)
 erased:=call("GET",path,"one",key,"",200)
 if erased["me"].(map[string]any)["score"]!=float64(21){t.Fatal(erased)}
 for i:=0;i<12;i++ {
  cap,id,err:=sessionauth.Issue();if err!=nil{t.Fatal(err)}
  add(&model.Session{ID:id,TenantID:"one"})
  call("POST","/players/resolve","one","",fmt.Sprintf(`{"session_id":"%s"}`,cap),200)
  add(&model.Event{TenantID:"one",SessionID:id,EventID:id,EventName:"game",IngestTS:time.Now().UTC(),Dims:`{"points":100}`})
 }
 call("POST",rebuild,"one","","{}",200)
 outside:=call("GET",path,"one",key,"",200)
 if len(outside["top"].([]any))!=10 || outside["me"].(map[string]any)["rank"]!=float64(13){t.Fatal(outside)}
 if me["score"]!=float64(42) || me["rank"]!=float64(1) {t.Fatal(data)}
}

func TestLeaderboardClientBudgetAndRepeatedCredentials(t *testing.T) {
 calls:=0
 svc:=rankings.Service{Verify:func(t,k string)bool{return t=="tenant"&&k=="key"},AllowClient:func(string)(bool,error){calls++;return false,nil}}
 for _,tc:=range []struct{keys []string;auth []string;want int}{{[]string{"wrong"},nil,401},{[]string{"key","key"},nil,401},{[]string{"key"},[]string{"Bearer x","Bearer y"},401},{[]string{"key"},nil,429}}{
  req:=httptest.NewRequest("GET","/leaderboards?tenant_id=tenant",nil)
  for _,key:=range tc.keys{req.Header.Add("x-api-key",key)}
  for _,value:=range tc.auth{req.Header.Add("Authorization",value)}
  w:=httptest.NewRecorder();svc.Handler(false).ServeHTTP(w,req)
  if w.Code!=tc.want{t.Fatalf("status=%d want=%d",w.Code,tc.want)}
  if tc.want==429&&w.Header().Get("Retry-After")==""{t.Fatal("missing retry advice")}
 }
 if calls!=1{t.Fatal("invalid credentials used the tenant request budget")}
}
