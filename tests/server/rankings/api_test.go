package rankings_test

import (
 "encoding/json"
 "fmt"
 "net/http/httptest"
 "strings"
 "testing"
 "time"

 "github.com/arashrasoulzadeh/eye/internal/model"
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
  if want==200 {if err:=json.Unmarshal(w.Body.Bytes(),&out);err!=nil{t.Fatal(err)}}
  return out
 }
 key:=""
 for _,id:=range []string{"s1","s2"} {
  add(&model.Session{ID:id,TenantID:"one"})
  body:=fmt.Sprintf(`{"session_id":"%s"}`,id)
  player:=call("POST","/players/resolve","one",key,body,200)
  key=player["player_key"].(string)
  call("POST","/players/resolve","one","",body,409)
  add(&model.Event{TenantID:"one",SessionID:id,EventID:"evt-"+id,EventName:"game",IngestTS:time.Now().UTC(),Dims:`{"points":"21"}`})
 }
 call("GET","/players/me","two",key,"",403)
 ticket:=call("POST","/admin/leaderboards/ticket","one","",`{"Provider":"bazaar","Subject":"42"}`,200)
 link:=fmt.Sprintf(`{"session_id":"s2","identity_token":"%s"}`,ticket["identity_token"])
 call("POST","/players/link","one",key,link,200)
 call("POST","/players/link","one",key,link,403)
 config:=`{"Name":"Weekly","Slug":"game","Timezone":"Asia/Tehran","Period":"all","Active":true,"Algorithm":"SUM","Rules":[{"Event":"game","Field":"points"}]}`
 board:=call("POST","/admin/leaderboards","one","",config,200)
 path:="/leaderboards/game/standings"
 call("GET",path,"two","","",404)
 call("GET",path,"one","","",404)
 data:=call("GET",path,"one",key,"",200)
 me:=data["me"].(map[string]any)
 rebuild:="/admin/leaderboards/rebuild?id="+board["ID"].(string)
 call("POST",rebuild,"one","","{}",200)
 if err:=db.Where("tenant_id=?","one").Delete(&model.Event{}).Error;err!=nil {t.Fatal(err)}
 call("POST",rebuild,"one","","{}",200)
 after:=call("GET",path,"one",key,"",200)
 if after["me"].(map[string]any)["score"]!=float64(42){t.Fatal(after)}
 if err:=rankings.EraseSession(db,"one","s1");err!=nil {t.Fatal(err)}
 call("POST",rebuild,"one","","{}",200)
 erased:=call("GET",path,"one",key,"",200)
 if erased["me"].(map[string]any)["score"]!=float64(21){t.Fatal(erased)}
 for i:=0;i<12;i++ {
  id:=fmt.Sprintf("extra%d",i)
  add(&model.Session{ID:id,TenantID:"one"})
  call("POST","/players/resolve","one","",fmt.Sprintf(`{"session_id":"%s"}`,id),200)
  add(&model.Event{TenantID:"one",SessionID:id,EventID:id,EventName:"game",IngestTS:time.Now().UTC(),Dims:`{"points":100}`})
 }
 call("POST",rebuild,"one","","{}",200)
 outside:=call("GET",path,"one",key,"",200)
 if len(outside["top"].([]any))!=10 || outside["me"].(map[string]any)["rank"]!=float64(13){t.Fatal(outside)}
 if me["score"]!=float64(42) || me["rank"]!=float64(1) {t.Fatal(data)}
}
