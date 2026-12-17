package rankings_test

import (
 "testing"
 "time"
 "github.com/arashrasoulzadeh/eye/internal/rankings"
)

func TestBoards(t *testing.T) {
 b:=rankings.Board{Algorithm:"SUM", Rules:[]rankings.Rule{
  {Event:"login",Fixed:10,DailyCap:10},
  {Event:"finish",Field:"score",Filter:"level",Equals:"2",Multiplier:2},
 }}
 at:=time.Date(2026,1,1,0,0,0,0,time.UTC)
 events:=[]rankings.Fact{
  {Player:"a",Name:"login",At:at},
  {Player:"a",Name:"login",At:at},
  {Player:"b",Name:"finish",Dims:`{"level":2,"score":"14"}`,At:at},
  {Player:"a",Name:"finish",Dims:`{"level":2,"score":"NaN"}`,At:at},
  {Player:"a",Name:"finish",Dims:`{"level":1,"score":999}`,At:at},
 }
 rows:=rankings.Calculate(b,events,time.UTC)
 if len(rows)!=2 || rows[0].Player!="b" || rows[0].Score!=28 || rows[1].Score!=10 {t.Fatal(rows)}
 b.Ascending=true
 if rankings.Calculate(b,events,time.UTC)[0].Player!="a" {t.Fatal("ascending order")}
}
