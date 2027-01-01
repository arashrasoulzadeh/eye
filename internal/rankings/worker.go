package rankings

import (
 "context"
 "encoding/json"
 "sort"
 "log/slog"
 "reflect"
 "time"

 "gorm.io/gorm"
 "gorm.io/gorm/clause"
)

type Service struct {
 DB *gorm.DB
 Verify func(string,string)bool
 AllowClient func(string)(bool,error)
 AllowLegacySessionID bool
 Scope func(*gorm.DB,string)error
}
func (s Service) transaction(ctx context.Context,t string,fn func(*gorm.DB)error)error {
 return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  if s.Scope!=nil {if err:=s.Scope(tx,t);err!=nil{return err}}
  return fn(tx)
 })
}

func compute(tx *gorm.DB,b Board,now time.Time,persist bool)(Snapshot,error){
 loc,err:=time.LoadLocation(b.Timezone)
 if err!=nil{return Snapshot{},invalid}
 from,to:=window(b,now,loc)
 snap:=Snapshot{BoardID:b.ID,TenantID:b.TenantID,Version:b.Version,Updated:now,PeriodKey:from.Format(time.RFC3339Nano)}
 rules,err:=json.Marshal([]any{b.Algorithm,b.Rules})
 if err!=nil{return snap,err}
 hash:=digest(string(rules))
 var facts []Fact
 names:=[]string{}
 for _,r:=range b.Rules {names=append(names,r.Event)}
 q:=tx.Table("events AS e").
  Select("e.session_id,e.event_id,p.id AS player,e.event_name AS name,e.dims,e.ingest_ts AS at,CASE WHEN a.event_id IS NULL THEN false ELSE true END AS trusted").
  Joins("JOIN bindings AS b ON b.session_id=e.session_id AND b.tenant_id=e.tenant_id AND b.since<=e.ingest_ts").
  Joins("JOIN players AS p ON p.id=b.player AND p.tenant_id=b.tenant_id AND p.banned=false").
  Joins("LEFT JOIN attestations AS a ON a.event_id=e.event_id AND a.tenant_id=e.tenant_id").
  Joins("LEFT JOIN score_entries AS saved ON saved.tenant_id=e.tenant_id AND saved.board_id=? AND saved.rules_hash=? AND saved.event_id=e.event_id AND (saved.trusted=true OR a.event_id IS NULL)",b.ID,hash).
  Where("saved.event_id IS NULL AND e.tenant_id=? AND e.event_name IN ? AND e.ingest_ts>=?",b.TenantID,names,from)
 if !to.IsZero(){q=q.Where("e.ingest_ts < ?",to)}
 if err:=q.Order("e.ingest_ts,e.event_id").Scan(&facts).Error;err!=nil{return snap,err}
 entries:=make([]ScoreEntry,0,len(facts))
 replaced:=map[string]bool{}
 for i,f:=range facts {
  facts[i].Values=contributions(b,f)
  replaced[f.EventID]=true
  entries=append(entries,ScoreEntry{TenantID:b.TenantID,BoardID:b.ID,RulesHash:hash,EventID:f.EventID,SessionID:f.SessionID,At:f.At,Trusted:f.Trusted,Values:facts[i].Values})
 }
 if persist && len(entries)>0 {
  if err:=tx.Clauses(clause.OnConflict{Columns:[]clause.Column{{Name:"tenant_id"},{Name:"board_id"},{Name:"rules_hash"},{Name:"event_id"}},
   DoUpdates:clause.AssignmentColumns([]string{"trusted","values"}),Where:clause.Where{Exprs:[]clause.Expression{clause.Expr{SQL:"excluded.trusted=true"}}}}).CreateInBatches(entries,80).Error;err!=nil{return snap,err}
 }
 type savedFact struct {
  EventID,Player string
  At time.Time
  Contributions string
 }
 var saved []savedFact
 sq:=tx.Table("score_entries AS s").Select("s.event_id,b.player,s.at,s.\"values\" AS contributions").
  Joins("JOIN bindings AS b ON b.tenant_id=s.tenant_id AND b.session_id=s.session_id").
  Joins("JOIN players AS p ON p.tenant_id=b.tenant_id AND p.id=b.player AND p.banned=false").
  Where("s.tenant_id=? AND s.board_id=? AND s.rules_hash=? AND s.at>=?",b.TenantID,b.ID,hash,from)
 if !to.IsZero(){sq=sq.Where("s.at < ?",to)}
 if err:=sq.Scan(&saved).Error;err!=nil{return snap,err}
 for _,row:=range saved {
  if replaced[row.EventID] {continue}
  f:=Fact{Player:row.Player,EventID:row.EventID,At:row.At}
  if err:=json.Unmarshal([]byte(row.Contributions),&f.Values);err!=nil{return snap,err}
  facts=append(facts,f)
 }
 sort.Slice(facts,func(i,j int)bool{
  if facts[i].At.Equal(facts[j].At){return facts[i].EventID<facts[j].EventID}
  return facts[i].At.Before(facts[j].At)
 })
 rows:=Calculate(b,facts,loc)
 var changes []Adjustment
 aq:=tx.Table("adjustments AS x").Select("x.*").Joins("JOIN players AS p ON p.id=x.player AND p.tenant_id=x.tenant_id AND p.banned=false").
  Where("x.tenant_id=? AND x.board_id=? AND x.at>=?",b.TenantID,b.ID,from)
 if !to.IsZero(){aq=aq.Where("x.at < ?",to)}
 if err:=aq.Order("x.at,x.id").Scan(&changes).Error;err!=nil{return snap,err}
 indexes:=map[string]int{}
 for i,row:=range rows {indexes[row.Player]=i}
 for _,change:=range changes {
  i,ok:=indexes[change.Player]
  if !ok {i=len(rows);indexes[change.Player]=i;rows=append(rows,Standing{Player:change.Player})}
  rows[i].Score+=change.Amount
 }
 rank(rows,b.Ascending)
 snap.Rows=rows
 return snap,nil
}

func refresh(tx *gorm.DB,b Board,now time.Time)(Snapshot,error){
 snap,err:=compute(tx,b,now,true)
 if err!=nil{return snap,err}
 var old Snapshot
 result:=tx.Where("tenant_id=? AND board_id=? AND period_key=?",b.TenantID,b.ID,snap.PeriodKey).Find(&old)
 if result.Error!=nil{return snap,result.Error}
 if result.RowsAffected>0 && old.Version==b.Version {
  before:=map[string]Standing{}
  for _,row:=range old.Rows {before[row.Player]=row}
  for i,row:=range snap.Rows {
   if prev,ok:=before[row.Player];ok {
    if prev.Rank==row.Rank {snap.Rows[i].Previous=prev.Previous;snap.Rows[i].Change=prev.Change
    } else {snap.Rows[i].Previous=prev.Rank;snap.Rows[i].Change=prev.Rank-row.Rank}
   }
  }
  if reflect.DeepEqual(old.Rows,snap.Rows) {return old,nil}
 }
 err=tx.Clauses(clause.OnConflict{Columns:[]clause.Column{{Name:"board_id"},{Name:"period_key"}},DoUpdates:clause.AssignmentColumns([]string{"version","updated","rows"}),
  Where:clause.Where{Exprs:[]clause.Expression{clause.Expr{SQL:"snapshots.version < excluded.version OR (snapshots.version = excluded.version AND snapshots.updated < excluded.updated)"}}}}).Create(&snap).Error
 return snap,err
}

func (s Service) Run(ctx context.Context){
 ticker:=time.NewTicker(15*time.Second)
 defer ticker.Stop()
 for {
  var boards []Board
  if err:=s.DB.WithContext(ctx).Where("active = ?",true).Find(&boards).Error;err!=nil {
   if ctx.Err()==nil {slog.Error("leaderboard lookup failed")}
  }
  for _,b:=range boards {
   if ctx.Err()!=nil{return}
   now:=time.Now().UTC()
   if b.Starts.After(now) || !b.Ends.IsZero() && now.After(b.Ends.Add(time.Minute)) {continue}
   err:=s.transaction(ctx,b.TenantID,func(tx *gorm.DB)error{_,err:=refresh(tx,b,now);return err})
   if err!=nil && ctx.Err()==nil {slog.Error("leaderboard refresh failed","board",b.ID)}
  }
  select {case <-ctx.Done():return;case <-ticker.C:}
 }
}

// EraseSession runs in the analytics erasure transaction. Historical standings
// lose the erased player's row. The next refresh restores remaining sessions.
func EraseSession(tx *gorm.DB,t,sid string)error{
 if !tx.Migrator().HasTable(&Binding{}) {return nil}
 var binding Binding
 q:=tx.Where("tenant_id=? AND session_id=?",t,sid).Find(&binding)
 if q.Error!=nil || q.RowsAffected==0 {return q.Error}
 if err:=tx.Where("tenant_id=? AND session_id=?",t,sid).Delete(&ScoreEntry{}).Error;err!=nil{return err}
 if err:=tx.Where("tenant_id=? AND event_id IN (?)",t,tx.Table("events").Select("event_id").Where("tenant_id=? AND session_id=?",t,sid)).Delete(&Attestation{}).Error;err!=nil{return err}
 if err:=tx.Delete(&binding).Error;err!=nil{return err}
 var snapshots []Snapshot
 if err:=tx.Where("tenant_id=?",t).Find(&snapshots).Error;err!=nil{return err}
 for _,snap:=range snapshots {
  rows:=[]Standing{}
  for _,row:=range snap.Rows {
   if row.Player!=binding.Player {row.Rank=len(rows)+1;rows=append(rows,row)}
  }
  if len(rows)!=len(snap.Rows) {
   snap.Rows=rows
   snap.Updated=time.Now().UTC()
   if err:=tx.Save(&snap).Error;err!=nil{return err}
  }
 }
 return nil
}
