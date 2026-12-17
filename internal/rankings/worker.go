package rankings

import (
 "context"
 "log/slog"
 "reflect"
 "time"

 "gorm.io/gorm"
 "gorm.io/gorm/clause"
)

type Service struct {
 DB *gorm.DB
 Verify func(string,string)bool
 Scope func(*gorm.DB,string)error
}
func (s Service) transaction(ctx context.Context,t string,fn func(*gorm.DB)error)error {
 return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB)error{
  if s.Scope!=nil {if err:=s.Scope(tx,t);err!=nil{return err}}
  return fn(tx)
 })
}

func compute(tx *gorm.DB,b Board,now time.Time)(Snapshot,error){
 loc,err:=time.LoadLocation(b.Timezone)
 if err!=nil{return Snapshot{},invalid}
 from,to:=window(b,now,loc)
 snap:=Snapshot{BoardID:b.ID,TenantID:b.TenantID,Version:b.Version,Updated:now,PeriodKey:from.Format(time.RFC3339Nano)}
 var facts []Fact
 names:=[]string{}
 for _,r:=range b.Rules {names=append(names,r.Event)}
 q:=tx.Table("events AS e").
  Select("p.id AS player,e.event_name AS name,e.dims,e.ingest_ts AS at,CASE WHEN a.event_id IS NULL THEN false ELSE true END AS trusted").
  Joins("JOIN bindings AS b ON b.session_id=e.session_id AND b.tenant_id=e.tenant_id AND b.since<=e.ingest_ts").
  Joins("JOIN players AS p ON p.id=b.player AND p.tenant_id=b.tenant_id AND p.banned=false").
  Joins("LEFT JOIN attestations AS a ON a.event_id=e.event_id AND a.tenant_id=e.tenant_id").
  Where("e.tenant_id=? AND e.event_name IN ? AND e.ingest_ts>=?",b.TenantID,names,from)
 if !to.IsZero(){q=q.Where("e.ingest_ts < ?",to)}
 if err:=q.Order("e.ingest_ts,e.event_id").Scan(&facts).Error;err!=nil{return snap,err}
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
 snap,err:=compute(tx,b,now)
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
