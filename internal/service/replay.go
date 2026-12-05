package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/arashrasoulzadeh/eye/internal/model"
)

type ReplayIngester interface {
	Ingest(events []map[string]any) (int, int)
}

type scopedReplayIngester interface {
	IngestForTenant(tenantID string, events []map[string]any) (int, int)
}

// Bound selection before admitting any events. The request is an additive
// operation over retained originals, not a bulk archival restore mechanism.
const MaxReplayEvents = 500
const maxReplayInputBytes = 16 << 20

var (
	ErrReplayInvalidRange = errors.New("invalid replay tenant, range or operation ID")
	ErrReplayRangeTooLarge = errors.New("replay range exceeds 500 events or 16 MiB; choose a smaller range")
	replayOperationPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
)

type ReplayResult struct {
	Replayed int `json:"replayed"`
	Rejected int `json:"rejected"`
	OperationID string `json:"operation_id"`
}

type ReplayService struct {
	DB *gorm.DB
	Ingest ReplayIngester
}

func randomReplaySuffix() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Use stable identities for retries of the same operation and selection.
// Distinct operation IDs intentionally create new additive replays.
func replayEventID(tenantID string, fromTS, toTS int64, operationID, originalID string) string {
	data,_ := json.Marshal([]any{tenantID,fromTS,toTS,operationID,originalID})
	hash := sha256.Sum256(data)
	return "replay-" + hex.EncodeToString(hash[:])
}

func (rs *ReplayService) Replay(tenantID string, fromTS, toTS int64) (int, error) {
	result,err := rs.ReplayContext(context.Background(),tenantID,fromTS,toTS,"")
	return result.Replayed,err
}

// ReplayContext admits the selected originals through the configured ingest
// path. The production server supplies the scoped durable ingester. Legacy
// embedded callers may still provide their existing synchronous ingester.
func (rs *ReplayService) ReplayContext(ctx context.Context, tenantID string, fromTS, toTS int64, operationID string) (ReplayResult, error) {
	if strings.TrimSpace(tenantID)=="" || len(tenantID)>512 || fromTS>toTS ||
		(operationID!="" && !replayOperationPattern.MatchString(operationID)) {
		return ReplayResult{},ErrReplayInvalidRange
	}
	if operationID=="" { operationID=randomReplaySuffix() }
	result:=ReplayResult{OperationID:operationID}
	readCtx,cancel:=context.WithTimeout(ctx,10*time.Second)
	defer cancel()
	db:=rs.DB.WithContext(readCtx)
	rows,err:=db.Model(&model.Event{}).Where(
		"tenant_id = ? AND client_ts >= ? AND client_ts <= ? AND source != ?",
		tenantID,fromTS,toTS,"replay",
	).Order("client_ts ASC, event_id ASC").Limit(MaxReplayEvents+1).Rows()
	if err!=nil { return result,err }
	defer rows.Close()
	batch:=make([]map[string]any,0)
	inputBytes:=0
	for rows.Next() {
		var event model.Event
		if err:=db.ScanRows(rows,&event);err!=nil { return result,err }
		inputBytes+=len(event.Payload)+len(event.Dims)+len(event.EventID)+len(event.SessionID)+len(event.EventName)
		if len(batch)>=MaxReplayEvents || inputBytes>maxReplayInputBytes { return result,ErrReplayRangeTooLarge }
		var payload,dims any
		// Treat malformed stored JSON as an error before any admission, not
		// an opportunity to silently replace original data with null.
		if event.Payload!="" {
			if err:=json.Unmarshal([]byte(event.Payload),&payload);err!=nil { return result,errors.New("invalid stored replay payload") }
		}
		if event.Dims!="" {
			if err:=json.Unmarshal([]byte(event.Dims),&dims);err!=nil { return result,errors.New("invalid stored replay dimensions") }
		}
		version:=event.EventVersion
		if version<1 { version=1 }
		batch=append(batch,map[string]any{
			"event_id":replayEventID(tenantID,fromTS,toTS,operationID,event.EventID),
			"session_id":event.SessionID,
			"event_name":event.EventName,
			"event_version":float64(version),
			"client_ts":float64(event.ClientTS),
			"payload":payload,
			"dims":dims,
			"source":"replay",
		})
	}
	if err:=rows.Err();err!=nil { return result,err }
	// Release the read connection before admission, including single-
	// connection SQLite deployments.
	if err:=rows.Close();err!=nil { return result,err }
	cancel()
	if err:=ctx.Err();err!=nil { return result,err }
	if len(batch)==0 { return result,nil }
	if scoped,ok:=rs.Ingest.(scopedReplayIngester);ok {
		result.Replayed,result.Rejected=scoped.IngestForTenant(tenantID,batch)
	} else {
		result.Replayed,result.Rejected=rs.Ingest.Ingest(batch)
	}
	return result,nil
}
