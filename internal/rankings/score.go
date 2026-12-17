package rankings

import (
 "encoding/json"
 "fmt"
 "math"
 "sort"
 "strconv"
 "time"
 _ "time/tzdata"
)

type Rule struct {
 Event, Field, Filter, Equals string
 Fixed, Multiplier, DailyCap, Minimum, Maximum float64
 Cooldown int
 Trusted bool
}

type Board struct {
 ID string `gorm:"primaryKey"`
 TenantID string `gorm:"uniqueIndex:board_slug"`
 Slug string `gorm:"uniqueIndex:board_slug"`
 Name, Algorithm, Period, Timezone string
 Active, Ascending, Public bool
 Starts, Ends time.Time
 Version int
 Rules []Rule `gorm:"serializer:json"`
}
type Player struct {
 ID string `gorm:"primaryKey"`
 TenantID string `gorm:"index"`
 External *string `gorm:"uniqueIndex"`
 Banned bool
}
type Credential struct {
 Digest string `gorm:"primaryKey"`
 TenantID, Player string
}
type Binding struct {
 SessionID string `gorm:"primaryKey"`
 TenantID, Player string
 Since time.Time
}
type Revision struct {
 ID string `gorm:"primaryKey"`
 TenantID, BoardID, Config string
}
type Adjustment struct {
 ID string `gorm:"primaryKey"`
 TenantID, BoardID, Player, Reason string
 Amount float64
 At time.Time
}
type Snapshot struct {
 BoardID string `gorm:"primaryKey"`
 PeriodKey string `gorm:"primaryKey"`
 TenantID string `gorm:"index"`
 Version int
 Updated time.Time
 Rows []Standing `gorm:"serializer:json"`
}

func Models() []any {
 return []any{&ScoreEntry{},&Ticket{},&Attestation{},&Board{},&Player{},&Credential{},&Binding{},&Revision{},&Adjustment{},&Snapshot{}}
}
// Persist only the numeric contribution and an opaque distinct-value digest.
// Ownership follows the session binding, including after an account merge.
type ScoreEntry struct {
 TenantID string `gorm:"primaryKey"`
 BoardID string `gorm:"primaryKey"`
 RulesHash string `gorm:"primaryKey"`
 EventID string `gorm:"primaryKey"`
 SessionID string `gorm:"index"`
 At time.Time
 Trusted bool
 Values []Contribution `gorm:"serializer:json"`
}
type Contribution struct {
 Index int
 Value float64
 Key string
}
type Fact struct {
 EventID,SessionID string
 Values []Contribution `gorm:"-"`
 Player,Name,Dims string
 At time.Time
 Trusted bool
}
type Standing struct {
 Player string `json:"player_id"`
 Rank int `json:"rank"`
 Score float64 `json:"score"`
 Previous int `json:"previous_rank,omitempty"`
 Change int `json:"rank_change"`
}
type accumulator struct {
 score float64
 count int
 unique map[string]bool
 last map[int]time.Time
 daily map[string]float64
}
func finite(n float64) bool { return !math.IsNaN(n) && math.Abs(n)<=1e12 }

func contributions(b Board,f Fact) []Contribution{
  out:=[]Contribution{}
  var dims map[string]any
  _=json.Unmarshal([]byte(f.Dims),&dims)
  for i,r:=range b.Rules {
   if r.Event!=f.Name || r.Trusted && !f.Trusted {continue}
   if r.Filter!="" && (dims[r.Filter]==nil || fmt.Sprint(dims[r.Filter])!=r.Equals) {continue}
   value:=r.Fixed
   key:=r.Event
   if r.Field!="" {
    raw:=dims[r.Field]
    if raw==nil {continue}
    key=fmt.Sprint(raw)
    if b.Algorithm=="UNIQUE_COUNT" {
     key=digest(b.TenantID+"\x00"+key)
    } else {
     n,err:=strconv.ParseFloat(key,64)
     if err!=nil || !finite(n) {continue}
     value=n
    }
   }
   if r.Multiplier!=0 {value*=r.Multiplier}
   if !finite(value) || r.Minimum!=0 && value<r.Minimum || r.Maximum!=0 && value>r.Maximum {continue}
   if b.Algorithm!="UNIQUE_COUNT" {key=""}
   out=append(out,Contribution{Index:i,Value:value,Key:key})
  }
  return out
}

// Input is ordered by server ingestion time and event ID.
func Calculate(b Board, facts []Fact, loc *time.Location) []Standing {
 players:=map[string]*accumulator{}
 for _,f:=range facts {
  values:=f.Values
  if values==nil {values=contributions(b,f)}
  for _,c:=range values {
   i,value,key:=c.Index,c.Value,c.Key
   if i<0 || i>=len(b.Rules){continue}
   r:=b.Rules[i]
   a:=players[f.Player]
   if a==nil {
    a=&accumulator{unique:map[string]bool{},last:map[int]time.Time{},daily:map[string]float64{}}
    players[f.Player]=a
   }
   if last,ok:=a.last[i];ok && f.At.Sub(last)<time.Duration(r.Cooldown)*time.Second {continue}
   if b.Algorithm=="COUNT" || b.Algorithm=="UNIQUE_COUNT" {value=1}
   if b.Algorithm=="UNIQUE_COUNT" && a.unique[key] {continue}
   if r.DailyCap>0 {
    day:=strconv.Itoa(i)+":"+f.At.In(loc).Format("2006-01-02")
    value=math.Min(value,r.DailyCap-a.daily[day])
    if value<=0 {continue}
    a.daily[day]+=value
   }
   a.last[i]=f.At
   switch b.Algorithm {
   case "MIN": if a.count==0 || value<a.score {a.score=value}
   case "MAX": if a.count==0 || value>a.score {a.score=value}
   case "LAST": a.score=value
   case "UNIQUE_COUNT": a.unique[key]=true; a.score++
   default: a.score+=value
   }
   a.count++
  }
 }
 rows:=[]Standing{}
 for id,a:=range players {
  if a.count==0 {continue}
  if b.Algorithm=="AVG" {a.score/=float64(a.count)}
  rows=append(rows,Standing{Player:id,Score:a.score})
 }
 rank(rows,b.Ascending)
 return rows
}

func rank(rows []Standing,asc bool) {
 sort.Slice(rows,func(i,j int)bool{
  a,b:=rows[i],rows[j]
  if a.Score==b.Score {return a.Player<b.Player}
  if asc {return a.Score<b.Score}
  return a.Score>b.Score
 })
 for i:=range rows {rows[i].Rank=i+1}
}

func window(b Board,now time.Time,loc *time.Location)(time.Time,time.Time){
 t:=now.In(loc)
 d:=time.Date(t.Year(),t.Month(),t.Day(),0,0,0,0,loc)
 var from,to time.Time
 switch b.Period {
 case "daily": from=d;to=d.AddDate(0,0,1)
 case "weekly": from=d.AddDate(0,0,-(int(d.Weekday())+6)%7);to=from.AddDate(0,0,7)
 case "monthly": from=d.AddDate(0,0,1-d.Day());to=from.AddDate(0,1,0)
 }
 if b.Starts.After(from) {from=b.Starts}
 if !b.Ends.IsZero() && (to.IsZero() || b.Ends.Before(to)) {to=b.Ends}
 return from.UTC(),to.UTC()
}
