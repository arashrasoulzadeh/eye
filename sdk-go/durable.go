package eyesdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DurableOptions opts into a separate file-backed receipt-aware client.
// The caller must allocate a private queue path to one process at a time.
type DurableOptions struct {
	Endpoint, APIKey, TenantID, QueuePath string
	HTTPClient *http.Client
	MaxBufferSize int
	MaxQueueBytes int
	MaxEventAge time.Duration
	ReceiptMaxAttempts int
	DisableDeviceInfo bool
	IncludeHostname bool
}

type DurableDiagnostics struct {
	SessionID string
	QueuedEvents, DroppedEvents int
	NotBefore time.Time
}

type durableState struct {
	Version int `json:"version"`
	Endpoint string `json:"endpoint"`
	TenantID string `json:"tenant_id"`
	SessionID string `json:"session_id"`
	Events []Event `json:"events"`
	DroppedEvents int `json:"dropped_events"`
	NotBefore time.Time `json:"not_before"`
}

const maxDurableBytes = 16 << 20

// Reserve paths within the process. This does not substitute for assigning
// separate queue files to separate processes.
var durablePaths sync.Map

type DurableClient struct {
	opts DurableOptions
	wire *Client
	path string
	gate chan struct{}
	state durableState
	closed bool
	replayCancel context.CancelFunc
	replayDone chan struct{}
}

func NewDurableClient(opts DurableOptions) (*DurableClient,error) {
	u,err:=url.Parse(opts.Endpoint)
	if err!=nil||u==nil||(u.Scheme!="http"&&u.Scheme!="https")||u.Host==""||u.User!=nil||u.RawQuery!=""||u.ForceQuery||u.Fragment!="" {
		return nil,errors.New("eyesdk: durable endpoint must be an HTTP(S) base URL without credentials, query or fragment")
	}
	opts.Endpoint=strings.TrimRight(u.String(),"/")
	if strings.TrimSpace(opts.TenantID)==""||strings.TrimSpace(opts.APIKey)==""||strings.TrimSpace(opts.QueuePath)=="" {
		return nil,errors.New("eyesdk: tenant, API key and queue path are required")
	}
	if opts.MaxBufferSize==0 {opts.MaxBufferSize=1000}
	if opts.MaxQueueBytes==0 {opts.MaxQueueBytes=1<<20}
	if opts.MaxEventAge==0 {opts.MaxEventAge=7*24*time.Hour}
	if opts.ReceiptMaxAttempts==0 {opts.ReceiptMaxAttempts=1}
	if opts.MaxBufferSize<1||opts.MaxBufferSize>10000||opts.MaxQueueBytes<2||opts.MaxQueueBytes>maxDurableBytes||
		opts.MaxEventAge<time.Millisecond||opts.MaxEventAge>90*24*time.Hour||opts.ReceiptMaxAttempts<1||opts.ReceiptMaxAttempts>5 {
		return nil,errors.New("eyesdk: invalid durable queue limits")
	}
	if opts.HTTPClient==nil {opts.HTTPClient=http.DefaultClient}
	path,err:=filepath.Abs(opts.QueuePath);if err!=nil{return nil,err}
	// Require an existing directory, canonicalized before reserving the path.
	dir,err:=filepath.EvalSymlinks(filepath.Dir(path));if err!=nil{return nil,err}
	path=filepath.Join(dir,filepath.Base(path))
	if _,loaded:=durablePaths.LoadOrStore(path,struct{}{});loaded{return nil,errors.New("eyesdk: durable queue already open in this process")}
	success:=false
	defer func(){if !success {durablePaths.Delete(path)}}()
	c:=&DurableClient{
		opts:opts,path:path,gate:make(chan struct{},1),
		wire:&Client{opts:Options{Endpoint:opts.Endpoint,APIKey:opts.APIKey,TenantID:opts.TenantID,ReceiptAwareFlush:true,ReceiptMaxAttempts:opts.ReceiptMaxAttempts,DisableDeviceInfo:opts.DisableDeviceInfo,IncludeHostname:opts.IncludeHostname},http:noSDKRedirects(opts.HTTPClient)},
	}
	c.state=c.empty()
	info,err:=os.Lstat(path)
	switch {
	case err==nil:
		if !info.Mode().IsRegular(){return nil,errors.New("eyesdk: durable queue must be a regular file")}
		f,err:=os.Open(path);if err!=nil{return nil,err}
		raw,readErr:=io.ReadAll(io.LimitReader(f,maxDurableBytes+65536+1));closeErr:=f.Close()
		if readErr!=nil{return nil,readErr};if closeErr!=nil{return nil,closeErr}
		if len(raw)>maxDurableBytes+65536{return nil,errors.New("eyesdk: durable queue file too large")}
		dec:=json.NewDecoder(bytes.NewReader(raw));dec.UseNumber()
		if err:=dec.Decode(&c.state);err!=nil{return nil,err}
		if err:=dec.Decode(new(any));err!=io.EOF{return nil,errors.New("eyesdk: invalid trailing queue data")}
		if c.state.Version!=1||c.state.Endpoint!=opts.Endpoint||c.state.TenantID!=opts.TenantID||c.state.DroppedEvents<0 {
			return nil,errors.New("eyesdk: invalid queue or queue belongs to another endpoint or tenant")
		}
	case errors.Is(err,os.ErrNotExist):
		if err:=c.save(c.state);err!=nil{return nil,err}
	default: return nil,err
	}
	c.wire.SetSessionID(c.state.SessionID)
	c.wire.rememberReceiptHint(c.state.NotBefore)
	success=true
	return c,nil
}

func (c *DurableClient) empty() durableState {
	return durableState{Version:1,Endpoint:c.opts.Endpoint,TenantID:c.opts.TenantID,Events:[]Event{}}
}

func (c *DurableClient) lock(ctx context.Context) error {
	select {case <-ctx.Done():return ctx.Err();case c.gate<-struct{}{}:}
	if c.closed {c.unlock();return errors.New("eyesdk: durable client closed")}
	if err:=ctx.Err();err!=nil{c.unlock();return err}
	return nil
}
func (c *DurableClient) unlock(){<-c.gate}

// Close releases this process's reservation. It does not erase the file.
func (c *DurableClient) Close() error {
	c.gate<-struct{}{}
	defer c.unlock()
	if !c.closed {c.closed=true;if c.replayCancel!=nil {c.replayCancel()};durablePaths.Delete(c.path)}
	return nil
}

// Commit new state only after the private temporary file is flushed and
// replaced. Atomic rename protects process-crash replay; filesystem and
// physical-disk durability (including directory fsync) are not guaranteed.
func (c *DurableClient) save(next durableState) error {
	if next.Events==nil {next.Events=[]Event{}}
	raw,err:=json.Marshal(next);if err!=nil{return err}
	if len(raw)>maxDurableBytes+65536{return errors.New("eyesdk: durable queue state exceeds file limit")}
	f,err:=os.CreateTemp(filepath.Dir(c.path),".eye-queue-*");if err!=nil{return err}
	name:=f.Name()
	defer os.Remove(name)
	if _,err=f.Write(raw);err!=nil{_ = f.Close();return err}
	if err=f.Sync();err!=nil{_ = f.Close();return err}
	if err=f.Close();err!=nil{return err}
	if err=os.Rename(name,c.path);err!=nil{return err}
	c.state=next
	return nil
}

func (c *DurableClient) bound(events []Event,now time.Time)([]Event,error){
	fresh:=make([]Event,0,len(events))
	for _,e:=range events{
		if now.Sub(time.UnixMilli(e.ClientTS))<c.opts.MaxEventAge {fresh=append(fresh,e)}
	}
	if len(fresh)>c.opts.MaxBufferSize {fresh=fresh[len(fresh)-c.opts.MaxBufferSize:]}
	used,start:=2,len(fresh)
	for start>0 {
		raw,err:=json.Marshal(fresh[start-1]);if err!=nil{return nil,err}
		size:=len(raw);if start<len(fresh){size++}
		if used+size>c.opts.MaxQueueBytes {break}
		used+=size;start--
	}
	return fresh[start:],nil
}

func (c *DurableClient) prune() error {
	events,err:=c.bound(c.state.Events,time.Now());if err!=nil{return err}
	dropped:=len(c.state.Events)-len(events)
	if dropped==0{return nil}
	next:=c.state;next.Events=events;next.DroppedEvents+=dropped
	return c.save(next)
}

func (c *DurableClient) EnsureSession(ctx context.Context)(string,error){
	if err:=c.lock(ctx);err!=nil{return "",err};defer c.unlock()
	if err:=c.prune();err!=nil{return "",err}
	if c.state.SessionID!=""{return c.state.SessionID,nil}
	id,err:=c.wire.EnsureSession(ctx);if err!=nil{return "",err}
	if id==""{return "",errors.New("eyesdk: session response returned no ID")}
	next:=c.state;next.SessionID=id
	if err:=c.save(next);err!=nil{return "",err}
	return id,nil
}

func (c *DurableClient) Track(name string,payload,dims map[string]any)error{
	if strings.TrimSpace(name)==""{return errors.New("eyesdk: event name required")}
	payload,err:=snapshotReceiptMap(payload);if err!=nil{return err}
	dims,err=snapshotReceiptMap(dims);if err!=nil{return err}
	if err=c.lock(context.Background());err!=nil{return err};defer c.unlock()
	if c.state.SessionID==""{return errors.New("eyesdk: call EnsureSession first")}
	event:=Event{EventID:randomEventID(),SessionID:c.state.SessionID,EventName:name,ClientTS:time.Now().UnixMilli(),Payload:payload,Dims:dims}
	raw,err:=json.Marshal(event);if err!=nil{return err}
	events:=append([]Event(nil),c.state.Events...)
	if len(raw)+2<=c.opts.MaxQueueBytes{events=append(events,event)}
	events,err=c.bound(events,time.Now());if err!=nil{return err}
	next:=c.state;next.Events=events;next.DroppedEvents+=len(c.state.Events)+1-len(events)
	return c.save(next)
}

// Flush returns confirmed count even on partial failure. Every reconciled
// chunk commits before attempting the next one.
func (c *DurableClient) Flush(ctx context.Context)(int,error){
	if err:=c.lock(ctx);err!=nil{return 0,err};defer c.unlock()
	if err:=c.prune();err!=nil{return 0,err}
	total:=0
	for len(c.state.Events)>0 {
		if err:=ctx.Err();err!=nil{return total,err}
		if err:=c.wire.receiptCooldownError();err!=nil{return total,err}
		n:=1
		for n<len(c.state.Events)&&n<receiptChunkSize&&c.state.Events[n].SessionID==c.state.Events[0].SessionID{n++}
		pending,flushErr:=c.wire.flushReceiptChunk(ctx,c.state.Events[:n])
		next:=c.state
		next.Events=append(append([]Event(nil),pending...),c.state.Events[n:]...)
		c.wire.mu.Lock();next.NotBefore=c.wire.receiptNotBefore;c.wire.mu.Unlock()
		if err:=c.save(next);err!=nil{return total,fmt.Errorf("eyesdk: persist receipt reconciliation: %w",err)}
		total+=n-len(pending)
		if flushErr!=nil{return total,flushErr}
		if len(pending)>0{return total,errors.New("eyesdk: unresolved receipt events")}
		if err:=c.prune();err!=nil{return total,err}
	}
	return total,nil
}

func (c *DurableClient) Diagnostics()(DurableDiagnostics,error){
	if err:=c.lock(context.Background());err!=nil{return DurableDiagnostics{},err};defer c.unlock()
	if err:=c.prune();err!=nil{return DurableDiagnostics{},err}
	return DurableDiagnostics{SessionID:c.state.SessionID,QueuedEvents:len(c.state.Events),DroppedEvents:c.state.DroppedEvents,NotBefore:c.state.NotBefore},nil
}

// ClearQueue deletes local events, cached session and diagnostics while
// retaining ownership. It does not erase server-side data or backups.
func (c *DurableClient) ClearQueue()error{
	if err:=c.lock(context.Background());err!=nil{return err};defer c.unlock()
	if err:=c.save(c.empty());err!=nil{return err}
	c.wire.SetSessionID("")
	c.wire.mu.Lock();c.wire.receiptNotBefore=time.Time{};c.wire.mu.Unlock()
	return nil
}


// StartAutoReplay starts immediate and periodic receipt-aware delivery.
// Cancellation stops future attempts and propagates to active HTTP requests.
// Wait for the returned channel before starting another replay loop.
// Error callbacks execute on the replay goroutine and must return promptly.
func (c *DurableClient) StartAutoReplay(ctx context.Context, interval time.Duration, onError func(error)) (<-chan struct{}, error) {
	if interval < time.Second || interval > time.Hour {
		return nil, errors.New("eyesdk: replay interval must be between one second and one hour")
	}
	if err := c.lock(ctx); err != nil { return nil, err }
	defer c.unlock()
	if c.replayDone != nil {
		select {
		case <-c.replayDone:
		default: return nil, errors.New("eyesdk: automatic replay already running")
		}
	}
	replayCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	c.replayCancel, c.replayDone = cancel, done
	go func() {
		defer close(done)
		defer cancel()
		for {
			if replayCtx.Err() != nil { return }
			_, err := c.Flush(replayCtx)
			if err != nil && replayCtx.Err() == nil && onError != nil { onError(err) }
			timer := time.NewTimer(interval)
			select {
			case <-replayCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
	return done, nil
}
