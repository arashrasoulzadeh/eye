package rankings

import (
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "net/http"
 "strings"
 "time"

 "github.com/arashrasoulzadeh/eye/internal/model"
 "gorm.io/gorm"
 "gorm.io/gorm/clause"
)

type Ticket struct {
 Digest string `gorm:"primaryKey"`
 TenantID, External string
 Expires time.Time
}
type Attestation struct {
 EventID string `gorm:"primaryKey"`
 TenantID string
}
var denied=errors.New("invalid player credentials")
var invalid=errors.New("invalid request")
var conflict=errors.New("conflict")
var missing=errors.New("not found")

func token() string {return rand.Text()+rand.Text()}
func digest(s string) string {
 h:=sha256.Sum256([]byte(s))
 return hex.EncodeToString(h[:])
}
func bearer(r *http.Request) string {
 v:=r.Header.Get("Authorization")
 if v=="" {return ""}
 if !strings.HasPrefix(v,"Bearer ") || len(v)<=7 {return "invalid"}
 return v[7:]
}
func authenticate(tx *gorm.DB,t,key string)(Player,error) {
 var p Player
 var c Credential
 if key=="" || tx.Where("tenant_id = ? AND digest = ?",t,digest(key)).First(&c).Error!=nil {return p,denied}
 if tx.Where("tenant_id = ? AND id = ?",t,c.Player).First(&p).Error!=nil || p.Banned {return p,denied}
 return p,nil
}
type resolution struct {
 Session string `json:"session_id"`
 Ticket string `json:"identity_token"`
}
func resolve(tx *gorm.DB,t,key string,in resolution,link bool)(any,error) {
 var session model.Session
 lock:=clause.Locking{Strength:"UPDATE"}
 if in.Session=="" || tx.Clauses(lock).Where("tenant_id = ? AND id = ?",t,in.Session).First(&session).Error!=nil {return nil,invalid}
 var p Player
 var err error
 if key!="" {
  p,err=authenticate(tx,t,key)
  if err!=nil {return nil,err}
 }
 if link && (key=="" || in.Ticket=="") {return nil,invalid}
 var binding Binding
 bound:=tx.Where("tenant_id = ? AND session_id = ?",t,in.Session).Find(&binding)
 if bound.Error!=nil {return nil,bound.Error}
 if bound.RowsAffected>0 && binding.Player!=p.ID {return nil,conflict}
 if in.Ticket!="" {
  var ticket Ticket
  q:=tx.Where("tenant_id = ? AND digest = ? AND expires > ?",t,digest(in.Ticket),time.Now().UTC())
  if q.First(&ticket).Error!=nil || tx.Where("digest = ?",ticket.Digest).Delete(&Ticket{}).RowsAffected!=1 {return nil,denied}
  if p.External!=nil && *p.External!=ticket.External {return nil,conflict}
  var account Player
  got:=tx.Clauses(lock).Where("tenant_id = ? AND external = ?",t,ticket.External).Find(&account)
  if got.Error!=nil {return nil,got.Error}
  if got.RowsAffected>0 {
   if account.Banned {return nil,denied}
   if p.ID!="" && account.ID!=p.ID {
    if !link || p.External!=nil {return nil,conflict}
    for _,m:=range []any{&Binding{},&Adjustment{}} {
     if err:=tx.Model(m).Where("tenant_id = ? AND player = ?",t,p.ID).Update("player",account.ID).Error;err!=nil{return nil,err}
    }
    if err:=tx.Where("tenant_id = ? AND player = ?",t,p.ID).Delete(&Credential{}).Error;err!=nil{return nil,err}
    if err:=tx.Delete(&p).Error;err!=nil{return nil,err}
    key=""
   }
   p=account
  } else {
   p.External=&ticket.External
   if p.ID!="" {
    if tx.Model(&Player{}).Where("id = ? AND tenant_id = ? AND external IS NULL",p.ID,t).Update("external",ticket.External).RowsAffected!=1 {return nil,conflict}
   }
  }
 }
 created:=p.ID==""
 if created {
  p.ID=rand.Text()
  p.TenantID=t
  if err:=tx.Create(&p).Error;err!=nil{return nil,err}
 }
 if key=="" {
  key=token()
  if err:=tx.Create(&Credential{Digest:digest(key),TenantID:t,Player:p.ID}).Error;err!=nil{return nil,err}
 }
 if bound.RowsAffected==0 {
  if err:=tx.Create(&Binding{SessionID:in.Session,Player:p.ID,TenantID:t,Since:time.Now().UTC()}).Error;err!=nil{return nil,err}
 }
 return map[string]any{"player_id":p.ID,"player_key":key,"anonymous":p.External==nil,"created":created},nil
}
