package service

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
	"github.com/arashrasoulzadeh/eye/internal/model"
)

// Release the preflight connection before queue admission, which requires
// another transaction on the same limited pool. A read-only transaction
// prevents a future change in preparation from accidentally persisting data.
func runScopedIngestPreflight(db *gorm.DB, setTenant func(*gorm.DB,string) error, tenantID string, prepare func(*gorm.DB)) error {
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
	defer cancel()
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err:=setTenant(tx,tenantID);err!=nil { return err }
		prepare(tx)
		return ctx.Err()
	},&sql.TxOptions{ReadOnly:true})
}

func loadIngestTenant(db *gorm.DB, tenantID string) (*model.Tenant,error) {
	var tenant model.Tenant
	err:=db.Select("id","tier","monthly_event_limit","monthly_storage_limit").First(&tenant,"id = ?",tenantID).Error
	return &tenant,err
}

// Keep the original global event ID contract for historical rows that may
// not have a receipt. Do not fetch payloads or tenant identities. A failure
// rejects the entire prepared batch rather than weakening deduplication.
func filterHistoricalEventIDs(db *gorm.DB, events []*model.Event) ([]*model.Event,int,error) {
	if len(events)==0 { return events,0,nil }
	ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
	defer cancel()
	conflicts:=make(map[string]bool)
	for start:=0;start<len(events);start+=200 {
		end:=min(start+200,len(events))
		ids:=make([]string,0,end-start)
		for _,event:=range events[start:end] { ids=append(ids,event.EventID) }
		var found []string
		if err:=db.WithContext(ctx).Model(&model.Event{}).Where("event_id IN ?",ids).Distinct("event_id").Pluck("event_id",&found).Error;err!=nil { return nil,0,err }
		for _,id:=range found { conflicts[id]=true }
	}
	accepted:=make([]*model.Event,0,len(events))
	for _,event:=range events { if !conflicts[event.EventID] { accepted=append(accepted,event) } }
	return accepted,len(events)-len(accepted),nil
}
