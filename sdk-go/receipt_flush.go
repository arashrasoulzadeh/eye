package eyesdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const receiptChunkSize = 100
const receiptBodyLimit = 64 << 10

// flushWithReceipts performs at most one admission and one lookup per
// chunk. Unconfirmed events return to the existing bounded buffer; the
// next scheduled or manual Flush may retry them. No busy retry loop.
func (c *Client) flushWithReceipts(ctx context.Context, events []Event) error {
	for len(events) > 0 {
		n := 1
		for n < len(events) && n < receiptChunkSize && events[n].SessionID == events[0].SessionID {
			n++
		}
		chunk := events[:n]
		pending, err := c.flushReceiptChunk(ctx, chunk)
		if err != nil {
			// Don't lose unattempted events from later chunks.
			requeue := append(append([]Event(nil), pending...), events[n:]...)
			c.requeue(requeue)
			return err
		}
		events = events[n:]
	}
	return nil
}

func (c *Client) receiptPost(ctx context.Context, route string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.opts.Endpoint+route, bytes.NewReader(body))
	if err != nil { return 0,nil,err }
	req.Header.Set("content-type","application/json")
	req.Header.Set("x-api-key",c.opts.APIKey)
	resp, err := c.http.Do(req)
	if err != nil { return 0,nil,err }
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body,receiptBodyLimit+1))
	if err == nil && len(raw)>receiptBodyLimit { err=fmt.Errorf("eyesdk: response too large") }
	return resp.StatusCode,raw,err
}

func (c *Client) flushReceiptChunk(ctx context.Context, chunk []Event) ([]Event,error) {
	// Bound even the background flush on a client with no HTTP timeout.
	ctx,cancel:=context.WithTimeout(ctx,10*time.Second)
	defer cancel()
	type identity struct {
		SessionID string `json:"session_id"`
		EventID string `json:"event_id"`
	}
	ids:=make([]identity,0,len(chunk))
	requested:=make(map[string]bool,len(chunk))
	for _,e:=range chunk {
		if e.SessionID=="" || len(e.SessionID)>1024 || e.EventID=="" || len(e.EventID)>1024 || requested[e.EventID] {
			return chunk,fmt.Errorf("eyesdk: invalid receipt lookup identities")
		}
		requested[e.EventID]=true
		ids=append(ids,identity{e.SessionID,e.EventID})
	}
	lookupBody,err:=json.Marshal(map[string]any{"events":ids})
	if err!=nil {return chunk,err}
	if len(lookupBody)>receiptBodyLimit {return chunk,fmt.Errorf("eyesdk: receipt lookup body too large")}
	body,err:=json.Marshal(map[string]any{"events":chunk})
	if err!=nil {return chunk,err}
	status,raw,err:=c.receiptPost(ctx,"/ingest",body)
	if err==nil && status==http.StatusOK {
		var counts struct { Accepted,Rejected *int }
		if json.Unmarshal(raw,&counts)==nil && counts.Accepted!=nil && counts.Rejected!=nil &&
			*counts.Accepted==len(chunk) && *counts.Rejected==0 {
			return nil,nil
		}
	}
	// A partial response, malformed success, transport error or server
	// failure is ambiguous. Only a valid receipt response can narrow it.
	// Permanent HTTP failures are surfaced without another request.
	if err==nil && status>=400 && status<500 && status!=http.StatusTooManyRequests {
		return chunk,fmt.Errorf("eyesdk: flush failed: HTTP %d",status)
	}
	if ctx.Err()!=nil {return chunk,ctx.Err()}
	status,raw,err=c.receiptPost(ctx,"/ingest/receipts",lookupBody)
	if err!=nil {return chunk,fmt.Errorf("eyesdk: receipt lookup failed: %w",err)}
	if status!=http.StatusOK {return chunk,fmt.Errorf("eyesdk: receipt lookup failed: HTTP %d",status)}
	var out struct { AdmittedEventIDs []string `json:"admitted_event_ids"` }
	if err:=json.Unmarshal(raw,&out);err!=nil || out.AdmittedEventIDs==nil {
		return chunk,fmt.Errorf("eyesdk: invalid receipt lookup response")
	}
	confirmed:=make(map[string]bool,len(out.AdmittedEventIDs))
	for _,id:=range out.AdmittedEventIDs {
		if !requested[id] || confirmed[id] {return chunk,fmt.Errorf("eyesdk: unexpected or duplicate receipt identity")}
		confirmed[id]=true
	}
	pending:=make([]Event,0,len(chunk)-len(confirmed))
	for _,e:=range chunk {if !confirmed[e.EventID] {pending=append(pending,e)}}
	if len(pending)==0 {return nil,nil}
	return pending,fmt.Errorf("eyesdk: %d event(s) not confirmed; retained for retry",len(pending))
}
