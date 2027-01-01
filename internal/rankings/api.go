package rankings

import (
 "crypto/rand"
 "encoding/json"
 "errors"
 "io"
 "math"
 "net/http"
 "regexp"
 "slices"
 "strconv"
 "strings"
 "time"

 "github.com/arashrasoulzadeh/eye/internal/model"
 "github.com/arashrasoulzadeh/eye/internal/sessionauth"
 "gorm.io/gorm"
)

type result=map[string]any
func decode(r *http.Request,target any)error{
 dec:=json.NewDecoder(r.Body)
 dec.DisallowUnknownFields()
 if dec.Decode(target)!=nil || dec.Decode(new(any))!=io.EOF {return invalid}
 return nil
}
func (s Service) Handler(admin bool)http.Handler{
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","private, no-store")
  r.Body=http.MaxBytesReader(w,r.Body,65536)
  t:=r.URL.Query().Get("tenant_id")
  if t=="" || len(r.URL.Query()["tenant_id"])!=1 || !admin && (len(r.Header.Values("x-api-key"))!=1 || len(r.Header.Values("Authorization"))>1 || !s.Verify(t,r.Header.Get("x-api-key"))) {http.Error(w,"unauthorized",401);return}
  if !admin && s.AllowClient!=nil {
   allowed,err:=s.AllowClient(t)
   if err!=nil {http.Error(w,"leaderboard unavailable",503);return}
   if !allowed {w.Header().Set("Retry-After","1");http.Error(w,"rate limit exceeded",429);return}
  }
  var data any
  err:=s.transaction(r.Context(),t,func(tx *gorm.DB)error{
   var err error
   if admin {
    var count int64
    if err:=tx.Model(&model.Tenant{}).Where("id=?",t).Count(&count).Error;err!=nil{return err}
    if count!=1{return missing}
    data,err=manage(tx,t,r)
   } else {data,err=public(tx,t,r,s.AllowLegacySessionID)}
   return err
  })
  if err!=nil {
   code:=500
   switch {
   case errors.Is(err,invalid):code=400
   case errors.Is(err,denied):code=403
   case errors.Is(err,missing),errors.Is(err,gorm.ErrRecordNotFound):code=404
   case errors.Is(err,conflict):code=409
   }
   http.Error(w,http.StatusText(code),code);return
  }
  w.Header().Set("Content-Type","application/json")
  _=json.NewEncoder(w).Encode(data)
 })
}
var slug=regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,79}$")
func valid(b Board)bool{
 if !slug.MatchString(b.Slug) || strings.TrimSpace(b.Name)=="" || len(b.Rules)==0 || len(b.Rules)>50 || b.Timezone=="" || b.Timezone=="Local" {return false}
 if _,err:=time.LoadLocation(b.Timezone);err!=nil{return false}
 if !slices.Contains([]string{"daily","weekly","monthly","all","custom"},b.Period) || !slices.Contains([]string{"SUM","AVG","COUNT","UNIQUE_COUNT","MIN","MAX","LAST"},b.Algorithm){return false}
 if b.Period=="custom" && (b.Starts.IsZero() || b.Ends.IsZero()) || !b.Ends.IsZero() && !b.Ends.After(b.Starts){return false}
 for _,r:=range b.Rules {
  if strings.TrimSpace(r.Event)=="" || r.Cooldown<0 || r.Cooldown>31536000 || r.DailyCap<0 || !finite(r.Fixed) || !finite(r.Multiplier) || r.Minimum!=0 && r.Maximum!=0 && r.Minimum>r.Maximum {return false}
 }
 return true
}
func manage(tx *gorm.DB,t string,r *http.Request)(any,error){
 path:=strings.TrimPrefix(r.URL.Path,"/admin/leaderboards")
 now:=time.Now().UTC()
 if r.Method=="GET" {
  switch path {
  case "":
   boards:=[]Board{}
   err:=tx.Where("tenant_id=?",t).Order("name").Find(&boards).Error
   return boards,err
  case "/dimensions":
   var samples []string
   if err:=tx.Model(&model.Event{}).Where("tenant_id=? AND event_name=?",t,r.URL.Query().Get("event")).Order("ingest_ts DESC").Limit(250).Pluck("dims",&samples).Error;err!=nil{return nil,err}
   fields:=map[string]bool{}
   for _,sample:=range samples {
    var dims map[string]any
    if json.Unmarshal([]byte(sample),&dims)==nil {for k:=range dims {fields[k]=true}}
   }
   keys:=[]string{}
   for k:=range fields {keys=append(keys,k)}
   slices.Sort(keys)
   return keys,nil
  case "/versions":
   versions:=[]Revision{}
   err:=tx.Where("tenant_id=? AND board_id=?",t,r.URL.Query().Get("id")).Find(&versions).Error
   return versions,err
  }
  return nil,missing
 }
 if r.Method!="POST" && r.Method!="PUT" {return nil,invalid}
 switch path {
 case "/ticket":
  var in struct{Provider,Subject string}
  if decode(r,&in)!=nil || !slug.MatchString(in.Provider) || in.Subject=="" {return nil,invalid}
  secret:=token()
  ticket:=Ticket{Digest:digest(secret),TenantID:t,External:digest(t+"\x00"+in.Provider+"\x00"+in.Subject),Expires:now.Add(2*time.Minute)}
  if err:=tx.Where("expires <= ? AND tenant_id=?",now,t).Delete(&Ticket{}).Error;err!=nil{return nil,err}
  return result{"identity_token":secret,"expires":ticket.Expires},tx.Create(&ticket).Error
 case "/attest":
  var in struct{EventID string}
  if decode(r,&in)!=nil || in.EventID=="" {return nil,invalid}
  var ev model.Event
  if err:=tx.Where("tenant_id=? AND event_id=?",t,in.EventID).First(&ev).Error;err!=nil{return nil,err}
  return result{"ok":true},tx.Create(&Attestation{TenantID:t,EventID:ev.EventID}).Error
 case "/ban","/adjust":
  var in struct{Player,BoardID,Reason string;Banned bool;Amount float64}
  if decode(r,&in)!=nil || strings.TrimSpace(in.Reason)=="" {return nil,invalid}
  var p Player
  if err:=tx.Where("tenant_id=? AND id=?",t,in.Player).First(&p).Error;err!=nil{return nil,err}
  if path=="/ban" {
   return result{"ok":true},tx.Model(&p).Update("banned",in.Banned).Error
  }
  var b Board
  if !finite(in.Amount) || tx.Where("tenant_id=? AND id=?",t,in.BoardID).First(&b).Error!=nil{return nil,invalid}
  return result{"ok":true},tx.Create(&Adjustment{ID:rand.Text(),TenantID:t,BoardID:b.ID,Player:p.ID,Reason:in.Reason,Amount:in.Amount,At:now}).Error
 case "/rebuild":
  var b Board
  if err:=tx.Where("tenant_id=? AND id=?",t,r.URL.Query().Get("id")).First(&b).Error;err!=nil{return nil,err}
  snap,err:=refresh(tx,b,now)
  return result{"count":len(snap.Rows)},err
 case "","/preview":
  var b Board
  if decode(r,&b)!=nil || !valid(b){return nil,invalid}
  b.TenantID=t
  if path=="/preview" {
   snap,err:=compute(tx,b,now,false)
   return view(snap,"",10,false),err
  }
  if r.Method=="POST" {
   b.ID=rand.Text();b.Version=1
   if err:=tx.Create(&b).Error;err!=nil{return nil,conflict}
  } else {
   b.Version++
   q:=tx.Model(&Board{}).Where("tenant_id=? AND id=? AND version=?",t,b.ID,b.Version-1).Select("*").Updates(&b)
   if q.Error!=nil || q.RowsAffected!=1 {return nil,conflict}
  }
  config,_:=json.Marshal(b)
  if err:=tx.Create(&Revision{ID:rand.Text(),TenantID:t,BoardID:b.ID,Config:string(config)}).Error;err!=nil{return nil,err}
  if b.Active {if _,err:=refresh(tx,b,now);err!=nil{return nil,err}}
  return b,nil
 }
 return nil,missing
}

func view(s Snapshot,id string,limit int,around bool)result{
 start,end:=0,min(len(s.Rows),limit)
 var me any
 if id!="" {
  me=result{"player_id":id,"rank":nil,"score":0,"in_top":false}
  for i,row:=range s.Rows {
   if row.Player!=id {continue}
   var gap any
   if i>0 {gap=math.Abs(s.Rows[i-1].Score-row.Score)}
   me=result{"player_id":id,"rank":row.Rank,"score":row.Score,"previous_rank":row.Previous,"rank_change":row.Change,"in_top":i<limit,"gap_to_previous":gap}
   if around {start=max(0,i-limit/2);end=min(len(s.Rows),start+limit)}
   break
  }
 }
 return result{"top":s.Rows[start:end],"me":me,"total_players":len(s.Rows),"period":s.PeriodKey,"updated":s.Updated}
}
func public(tx *gorm.DB,t string,r *http.Request,allowLegacy bool)(any,error){
 key:=bearer(r)
 if r.Method=="POST" && (r.URL.Path=="/players/resolve" || r.URL.Path=="/players/link"){
  var in resolution
  if decode(r,&in)!=nil{return nil,invalid}
  id,ok:=sessionauth.ClientID(in.Session,allowLegacy)
  if !ok {return nil,denied}
  in.Session=id
  return resolve(tx,t,key,in,r.URL.Path=="/players/link")
 }
 var p Player
 if key!="" {
  var err error
  p,err=authenticate(tx,t,key)
  if err!=nil{return nil,err}
 }
 if r.URL.Path=="/players/me" {
  if p.ID=="" {return nil,denied}
  if r.Method=="DELETE" {return result{"ok":true},tx.Where("tenant_id=? AND digest=?",t,digest(key)).Delete(&Credential{}).Error}
  if r.Method=="GET" {return result{"player_id":p.ID,"anonymous":p.External==nil},nil}
 }
 if r.Method!="GET" {return nil,invalid}
 q:=tx.Model(&Board{}).Where("tenant_id=? AND active=?",t,true)
 if p.ID=="" || p.External==nil {q=q.Where("public=?",true)}
 if r.URL.Path=="/leaderboards" {
  boards:=[]struct{ID,Slug,Name,Period string}{}
  err:=q.Select("id,slug,name,period").Find(&boards).Error
  return boards,err
 }
 parts:=strings.Split(strings.Trim(r.URL.Path,"/"),"/")
 if len(parts)!=3 || parts[0]!="leaderboards" {return nil,missing}
 var b Board
 if err:=q.Where("(id=? OR slug=?)",parts[1],parts[1]).First(&b).Error;err!=nil{return nil,err}
 now:=time.Now().UTC()
 loc,err:=time.LoadLocation(b.Timezone)
 if err!=nil{return nil,invalid}
 from,to:=window(b,now,loc)
 snaps:=tx.Model(&Snapshot{}).Where("tenant_id=? AND board_id=?",t,b.ID)
 switch parts[2] {
 case "periods":
  periods:=[]string{}
  err:=snaps.Order("period_key DESC").Pluck("period_key",&periods).Error
  return periods,err
 case "history":
  if p.ID=="" {return nil,denied}
  history:=[]result{}
  var past []Snapshot
  if err:=snaps.Order("period_key DESC").Limit(50).Find(&past).Error;err!=nil{return nil,err}
  for _,snap:=range past {history=append(history,result{"period":snap.PeriodKey,"me":view(snap,p.ID,10,false)["me"]})}
  return history,nil
 case "around-me": if p.ID=="" {return nil,denied}
 case "standings":
 default:return nil,missing
 }
 limit:=10
 if raw:=r.URL.Query().Get("limit");raw!="" {
  limit,err=strconv.Atoi(raw)
  if err!=nil || limit<1 || limit>100{return nil,invalid}
 }
 period:=r.URL.Query().Get("period")
 if period=="" {period=from.Format(time.RFC3339Nano)}
 var snap Snapshot
 found:=snaps.Where("period_key=?",period).Find(&snap)
 if found.Error!=nil{return nil,found.Error}
 if found.RowsAffected==0 {
  if period!=from.Format(time.RFC3339Nano){return nil,missing}
  snap=Snapshot{PeriodKey:period,Rows:[]Standing{}}
 }
 res:=view(snap,p.ID,limit,parts[2]=="around-me")
 res["leaderboard"]=result{"id":b.ID,"slug":b.Slug,"name":b.Name,"period":b.Period,"ends_at":to,"ascending":b.Ascending}
 return res,nil
}
