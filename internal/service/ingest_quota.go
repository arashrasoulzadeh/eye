package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"gorm.io/gorm"
)

// The two-integer advisory-lock namespace is independent of the bigint
// erasure lock. Lock all request tenants in deterministic key order before
// reading usage. Hash collisions cause extra serialization, not over-admission.
func lockQuotaTenants(tx *gorm.DB, events []*model.Event) error {
	return lockIngestTenants(tx, events, int32(0x45594551), true)
}

// A separate two-integer advisory namespace leaves quota admissions free to
// read consistent snapshots while drains serialize overlapping tenants.
func lockDrainTenants(tx *gorm.DB, events []*model.Event) error {
	return lockIngestTenants(tx, events, int32(0x45594544), false)
}

func lockIngestTenants(tx *gorm.DB, events []*model.Event, namespace int32, requireTimestamp bool) error {
	if tx.Dialector.Name() != "postgres" && !requireTimestamp { return nil }
	keys := make(map[int32]bool)
	for _, event := range events {
		if event == nil { return fmt.Errorf("nil pending event") }
		if event.TenantID == "" || (requireTimestamp && event.IngestTS.IsZero()) { return fmt.Errorf("missing quota identity or ingest time") }
		hash := sha256.Sum256([]byte(event.TenantID))
		keys[int32(binary.BigEndian.Uint32(hash[:4]))] = true
	}
	if tx.Dialector.Name() != "postgres" { return nil }
	ordered := make([]int32,0,len(keys))
	for key := range keys { ordered = append(ordered,key) }
	sort.Slice(ordered,func(i,j int)bool{return ordered[i]<ordered[j]})
	for _,key := range ordered {
		if err:=tx.Exec("SELECT pg_advisory_xact_lock(CAST(? AS integer), CAST(? AS integer))",namespace,key).Error;err!=nil { return err }
	}
	return nil
}

type queueQuotaKey struct {
	tenant string
	month time.Time
}

func quotaKey(event *model.Event) queueQuotaKey {
	t:=event.IngestTS.UTC()
	return queueQuotaKey{tenant:event.TenantID,month:time.Date(t.Year(),t.Month(),1,0,0,0,0,time.UTC)}
}

type queueQuota struct {
	// Negative means unlimited; otherwise remaining capacity is nonnegative.
	events, bytes int64
}

func (q queueQuota) permits(event *model.Event) bool {
	size:=int64(len(event.Payload))+int64(len(event.Dims))
	return q.events!=0 && (q.bytes<0 || size<=q.bytes)
}
func (q queueQuota) consume(event *model.Event) queueQuota {
	if q.events>0 { q.events-- }
	if q.bytes>=0 { q.bytes-=int64(len(event.Payload))+int64(len(event.Dims)) }
	return q
}

func quotaRemaining(limit, used int64) int64 {
	if limit<=0 { return -1 }
	if used>=limit { return 0 }
	return limit-used
}

func payloadByteLengthSQL(db *gorm.DB, column string) string {
	if db.Dialector.Name()=="postgres" { return "octet_length("+column+")" }
	return "length(CAST("+column+" AS BLOB))"
}

// One statement preserves the snapshot across persisted and pending rows.
// Indexed metadata lets the database aggregate modern pending rows without
// retrieving their JSON. Only pre-upgrade/incomplete rows need decoding.
func currentQueueUsage(tx *gorm.DB,key queueQuotaKey,eventLimit int64,includeBytes bool) (int64,int64,error) {
	return currentQueueUsageMode(tx,key,eventLimit,includeBytes,false)
}

func currentQueueUsageMode(tx *gorm.DB,key queueQuotaKey,eventLimit int64,includeBytes,materialized bool) (int64,int64,error) {
	end:=key.month.AddDate(0,1,0)
	columns:="CAST(NULL AS TEXT) AS event_id, CAST(NULL AS TEXT) AS payload, CAST(NULL AS TEXT) AS receipt_tenant"
	rawBytes:="0"
	pendingBytes:="0"
	if includeBytes {
		rawBytes="COALESCE(SUM(COALESCE("+payloadByteLengthSQL(tx,"payload")+",0) + COALESCE("+payloadByteLengthSQL(tx,"dims")+",0)),0)"
		pendingBytes="COALESCE(SUM(quota_bytes),0)"
	}
	rawFrom:="events WHERE tenant_id = ? AND ingest_ts >= ? AND ingest_ts < ?"
	args:=[]any{key.tenant,key.month,end}
	// For count-only quotas, scanning beyond the limit cannot affect the
	// admission decision. No payload columns are needed in this branch.
	if !includeBytes && eventLimit>0 {
		rawFrom="(SELECT 1 FROM "+rawFrom+" LIMIT ?) bounded_events"
		args=append(args,eventLimit)
	}
	rawCount:="count(*)"
	if materialized {
		if tx.Dialector.Name()!="postgres" { return 0,0,fmt.Errorf("materialized quota requires PostgreSQL") }
		rawFrom="public.eye_monthly_event_usage WHERE tenant_id = ? AND month_start = ?"
		args=[]any{key.tenant,key.month.Unix()}
		rawCount="COALESCE(SUM(event_count),0)"
		if includeBytes { rawBytes="COALESCE(SUM(storage_bytes),0)" }
	}
	query:="SELECT "+rawCount+" AS event_count, "+rawBytes+" AS storage_bytes, "+columns+" FROM "+rawFrom+
		" UNION ALL SELECT count(*), CASE WHEN MIN(quota_bytes) < 0 THEN -1 ELSE "+pendingBytes+" END, "+columns+
		" FROM pending_stream_events WHERE quota_tenant_id = ? AND quota_month = ? AND quota_bytes IS NOT NULL"+
		" UNION ALL SELECT 0, 0, p.event_id, p.payload, COALESCE(r.tenant_id,'') FROM pending_stream_events p LEFT JOIN ingest_receipts r ON r.event_id = p.event_id"+
		" WHERE (p.quota_tenant_id IS NULL OR p.quota_month IS NULL OR p.quota_bytes IS NULL) AND (r.tenant_id = ? OR r.tenant_id IS NULL OR r.tenant_id = '')"
	args=append(args,key.tenant,key.month.Unix(),key.tenant)
	rows,err:=tx.Raw(query,args...).Rows()
	if err!=nil { return 0,0,err }
	defer rows.Close()
	var count,bytes int64
	for rows.Next() {
		var n,b int64
		var id,payload,owner sql.NullString
		if err:=rows.Scan(&n,&b,&id,&payload,&owner);err!=nil { return 0,0,err }
		if id.Valid {
			var event model.Event
			if !payload.Valid || json.Unmarshal([]byte(payload.String),&event)!=nil || event.EventID!=id.String || event.TenantID=="" || event.IngestTS.IsZero() {
				if owner.String==key.tenant { return 0,0,fmt.Errorf("cannot determine quota usage for malformed attributed pending event") }
				continue
			}
			if owner.String!="" && owner.String!=event.TenantID { return 0,0,fmt.Errorf("pending quota ownership mismatch") }
			if event.TenantID!=key.tenant || event.IngestTS.Before(key.month) || !event.IngestTS.Before(end) { continue }
			n=1
			if includeBytes { b=int64(len(event.Payload))+int64(len(event.Dims)) }
		}
		if n<0 || b<0 || count>math.MaxInt64-n || bytes>math.MaxInt64-b { return 0,0,fmt.Errorf("quota usage overflow") }
		count+=n;bytes+=b
	}
	return count,bytes,rows.Err()
}

func (q *IngestQueue) loadQueueQuota(tx *gorm.DB,key queueQuotaKey) (queueQuota,error) {
	if q.SetTenantContext!=nil {
		if err:=q.SetTenantContext(tx,key.tenant);err!=nil { return queueQuota{},err }
	}
	tenant,err:=loadIngestTenant(tx,key.tenant)
	if err!=nil { return queueQuota{},err }
	if tenant.MonthlyEventLimit<=0 && tenant.MonthlyStorageLimit<=0 { return queueQuota{-1,-1},nil }
	count,bytes,err:=currentQueueUsageMode(tx,key,tenant.MonthlyEventLimit,tenant.MonthlyStorageLimit>0,q.MaterializedQuotaUsage)
	if err!=nil { return queueQuota{},err }
	return queueQuota{quotaRemaining(tenant.MonthlyEventLimit,count),quotaRemaining(tenant.MonthlyStorageLimit,bytes)},nil
}

// Reserve only successfully claimed identities. Flush provisional claims
// when a later event would exceed capacity so duplicates never consume quota
// or incorrectly prevent a later unique event from being accepted.
func (q *IngestQueue) claimWithinQuota(tx *gorm.DB,events []*model.Event,states map[queueQuotaKey]queueQuota) ([]*model.Event,error) {
	accepted:=make([]*model.Event,0,len(events))
	pending:=make([]*model.Event,0,len(events))
	provisional:=make(map[queueQuotaKey]queueQuota)
	flush:=func()error{
		if len(pending)==0 { return nil }
		claimed,err:=claimIngestReceipts(tx,pending)
		if err!=nil { return err }
		for _,event:=range claimed {
			key:=quotaKey(event)
			states[key]=states[key].consume(event)
		}
		accepted=append(accepted,claimed...)
		pending=pending[:0]
		clear(provisional)
		return nil
	}
	for _,event:=range events {
		key:=quotaKey(event)
		state,ok:=states[key]
		if !ok {
			var err error
			state,err=q.loadQueueQuota(tx,key)
			if err!=nil { return nil,err }
			states[key]=state
		}
		tentative,ok:=provisional[key]
		if !ok { tentative=state }
		if !tentative.permits(event) {
			if err:=flush();err!=nil { return nil,err }
			tentative=states[key]
			if !tentative.permits(event) { continue }
		}
		pending=append(pending,event)
		provisional[key]=tentative.consume(event)
	}
	if err:=flush();err!=nil { return nil,err }
	return accepted,nil
}
