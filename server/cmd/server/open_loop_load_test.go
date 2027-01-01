package main

import (
 "github.com/arashrasoulzadeh/eye/internal/sessionauth"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arashrasoulzadeh/eye/internal/model"
	"github.com/google/uuid"
)

type openLoopBatch struct { tenant, round int; due time.Time }
type openLoopPacing struct { offered,dropped int; maxLag time.Duration }

// Each producer owns an absolute schedule. Neither admission nor queue
// capacity can delay it: an overloaded client records dropped work.
func paceOpenLoop(ctx context.Context,start time.Time,producers,rounds int,interval time.Duration,jobs chan<- openLoopBatch)(openLoopPacing,error) {
	intervals:=make([]time.Duration,rounds)
	for i:=range intervals { intervals[i]=interval }
	return paceOpenLoopPlan(ctx,start,producers,intervals,jobs)
}

func paceOpenLoopPlan(ctx context.Context,start time.Time,producers int,intervals []time.Duration,jobs chan<- openLoopBatch)(openLoopPacing,error) {
	results:=make(chan openLoopPacing,producers)
	for tenant:=0;tenant<producers;tenant++ {
		go func(){
			var stats openLoopPacing
			defer func(){results<-stats}()
			var offset time.Duration
			for round,interval:=range intervals {
				due:=start.Add(offset+time.Duration(tenant)*interval/time.Duration(producers))
				offset+=interval
				if ctx.Err()!=nil{return}
				timer:=time.NewTimer(time.Until(due))
				select {case <-ctx.Done():timer.Stop();return;case <-timer.C:}
				if ctx.Err()!=nil{return}
				stats.offered++
				if lag:=time.Since(due);lag>stats.maxLag{stats.maxLag=lag}
				select {case jobs<-openLoopBatch{tenant,round,due}:default:stats.dropped++}
			}
		}()
	}
	var total openLoopPacing
	for i:=0;i<producers;i++ {
		s:=<-results
		total.offered+=s.offered;total.dropped+=s.dropped
		if s.maxLag>total.maxLag{total.maxLag=s.maxLag}
	}
	return total,ctx.Err()
}

type openLoopEvent struct {
	EventID string `json:"event_id"`
	SessionID string `json:"session_id"`
	EventName string `json:"event_name"`
	ClientTS int64 `json:"client_ts"`
	Payload map[string]any `json:"payload"`
	Dims map[string]any `json:"dims"`
}
type openLoopAttempt struct {
	batch openLoopBatch
	events []openLoopEvent
	status int
	accepted,rejected,sampled int
	latency,scheduledLatency time.Duration
	startedAt time.Time
	retryAfter time.Time
	err error
}

type openLoopRetryWork struct {
	batch openLoopBatch
	events []openLoopEvent
}

// Only the matched burst experiment varies selective retry order.
func validateOpenLoopRetryOrder(name, drain, workload, sampling, pacing, readers string) error {
	if name == "completion" || (name == "newest-first" && drain == "adaptive" &&
		workload == "balanced" && sampling == "baseline" && pacing == "burst" && readers == "none") {
		return nil
	}
	return fmt.Errorf("unsupported open-loop retry order profile")
}

func orderOpenLoopRetries(work []openLoopRetryWork, name string) {
	if name == "newest-first" {
		sort.SliceStable(work, func(i,j int) bool { return work[i].batch.due.After(work[j].batch.due) })
	}
}

// Retry phase statistics use the original scheduled offer cohort, but
// measure actual retry starts relative to the selective pass start.
// A zero-request cohort has zero offsets; count disambiguates it.
type openLoopRetryPhaseStats struct {
	requests, events, errors int
	first, last time.Duration
}

func openLoopRetryPhaseTiming(attempts []openLoopAttempt, start time.Time) ([3]openLoopRetryPhaseStats, error) {
	var stats [3]openLoopRetryPhaseStats
	for _, a := range attempts {
		if a.batch.round < 0 || a.batch.round >= 100 || a.startedAt.IsZero() || a.startedAt.Before(start) {
			return [3]openLoopRetryPhaseStats{}, fmt.Errorf("invalid retry phase timing")
		}
		phase := 0
		if a.batch.round >= 60 {
			phase = 2
		} else if a.batch.round >= 40 {
			phase = 1
		}
		s := &stats[phase]
		offset := a.startedAt.Sub(start)
		if s.requests == 0 || offset < s.first { s.first = offset }
		if s.requests == 0 || offset > s.last { s.last = offset }
		s.requests++
		s.events += len(a.events)
		if a.err != nil || a.status != http.StatusOK { s.errors++ }
	}
	return stats, nil
}

// Request measurements are grouped by tenant rather than producer.
// Initial latencies include failed attempts; retry errors count non-200
// responses or transport/response errors, not sampled events.
type openLoopTenantRequestStats struct {
	latencies, scheduledLatencies []time.Duration
	initialErrors, retryRequests, retryErrors int
}

func (s *openLoopTenantRequestStats) recordInitial(a openLoopAttempt) {
	s.latencies = append(s.latencies, a.latency)
	s.scheduledLatencies = append(s.scheduledLatencies, a.scheduledLatency)
	if a.err != nil || a.status != http.StatusOK { s.initialErrors++ }
}

func (s *openLoopTenantRequestStats) recordRetry(a openLoopAttempt) {
	s.retryRequests++
	if a.err != nil || a.status != http.StatusOK { s.retryErrors++ }
}

func openLoopPercentileMS(values []time.Duration, p int) float64 {
	if len(values) == 0 { return 0 }
	sorted := append([]time.Duration(nil), values...)
	sort.Slice(sorted, func(i,j int) bool { return sorted[i] < sorted[j] })
	return float64(sorted[(p*len(sorted)+99)/100-1])/float64(time.Millisecond)
}

func openLoopRetryAfter(value string,now time.Time)time.Time{
	if seconds,err:=strconv.ParseUint(strings.TrimSpace(value),10,64);err==nil {
		return now.Add(time.Duration(min(seconds,86400))*time.Second)
	}
	if stamp,err:=http.ParseTime(value);err==nil{return stamp}
	return time.Time{}
}

func openLoopWait(ctx context.Context, delay time.Duration) error {
	timer:=time.NewTimer(delay)
	defer timer.Stop()
	select {case <-ctx.Done():return ctx.Err();case <-timer.C:return ctx.Err()}
}

type openLoopReceiptStats struct { requests, throttled int }

func (s *openLoopReceiptStats) add(other openLoopReceiptStats) {
	s.requests += other.requests
	s.throttled += other.throttled
}

func openLoopRequestAmplification(initial, retries int, receipts openLoopReceiptStats) float64 {
	if initial == 0 { return 0 }
	return float64(initial+retries+receipts.requests)/float64(initial)
}

func openLoopLookupWithBackoff(ctx context.Context, post func()(int,http.Header,error), wait func(context.Context,time.Duration)error) (openLoopReceiptStats,error) {
	var stats openLoopReceiptStats
	if err:=wait(ctx,25*time.Millisecond);err!=nil{return stats,err}
	for attempt:=0;attempt<3;attempt++{
		if err:=ctx.Err();err!=nil{return stats,err}
		stats.requests++
		status,headers,err:=post()
		if status==http.StatusTooManyRequests{stats.throttled++}
		if err!=nil{return stats,err}
		if status>=200&&status<300{return stats,nil}
		if status!=http.StatusTooManyRequests||attempt==2{return stats,fmt.Errorf("receipt reconciliation status=%d",status)}
		delay:=max(time.Second,time.Until(openLoopRetryAfter(headers.Get("Retry-After"),time.Now())))
		if err:=wait(ctx,delay);err!=nil{return stats,err}
	}
	return stats,fmt.Errorf("receipt reconciliation exhausted")
}

// Only compare the two predeclared drain profiles in an isolated CI fixture.
func openLoopDrainProfile(floor, cap string) (string, error) {
	if floor == "500" {
		switch cap {
		case "0":
			return "fixed", nil
		case "1000":
			return "adaptive", nil
		}
	}
	return "", fmt.Errorf("unsupported open-loop drain profile")
}

// Keep the total offered workload fixed while concentrating three producers
// on a single tenant. Producer identity still determines unique event IDs.
func openLoopTenantWorkload(name string) ([4]int, int, error) {
	switch name {
	case "balanced":
		return [4]int{0, 1, 2, 3}, 4, nil
	case "skewed":
		return [4]int{0, 0, 0, 1}, 2, nil
	default:
		return [4]int{}, 0, fmt.Errorf("unsupported open-loop tenant workload")
	}
}

// Keep raised sampling thresholds matched to the balanced adaptive-drain
// profile. Reject accidental combinations so CI evidence remains comparable.
func openLoopSamplingProfile(low, high, drain, workload string) (string, error) {
	if low == "50" && high == "200" {
		if (drain == "fixed" && workload == "balanced") ||
			(drain == "adaptive" && (workload == "balanced" || workload == "skewed")) {
			return "baseline", nil
		}
	}
	if low == "100" && high == "500" && drain == "adaptive" && workload == "balanced" {
		return "raised", nil
	}
	return "", fmt.Errorf("unsupported open-loop sampling profile")
}

// Keep the total workload and nominal duration fixed. The burst profile
// shifts work into a one-second high-rate window followed by recovery.
func openLoopPacingProfile(name,drain,workload,sampling string)([]time.Duration,error) {
	if name!="steady" && (name!="burst" || drain!="adaptive" || workload!="balanced" || sampling!="baseline") {
		return nil,fmt.Errorf("unsupported open-loop pacing profile")
	}
	plan:=make([]time.Duration,100)
	for i:=range plan {
		plan[i]=100*time.Millisecond
		if name=="burst" {
			switch {case i<40: case i<60:plan[i]=50*time.Millisecond;default:plan[i]=125*time.Millisecond}
		}
	}
	return plan,nil
}

type openLoopQueryRow struct { EventID, TenantID, SessionID string }

func openLoopReaderProfile(name,drain,workload,sampling,pacing string)(int,error) {
	if name=="none" { return 0,nil }
	if name=="fresh" && drain=="adaptive" && workload=="balanced" && sampling=="baseline" && pacing=="steady" { return 4,nil }
	return 0,fmt.Errorf("unsupported open-loop reader profile")
}

func validateOpenLoopQueryRows(rows []openLoopQueryRow,tenant,session string,limit int) error {
	if len(rows)>limit { return fmt.Errorf("query row limit exceeded") }
	seen:=map[string]bool{}
	for _,r:=range rows {
		if r.EventID=="" || r.TenantID!=tenant || r.SessionID!=session || seen[r.EventID] {
			return fmt.Errorf("unexpected or duplicate query identity")
		}
		seen[r.EventID]=true
	}
	return nil
}

type openLoopReadResult struct {
	tenant int
	status int
	latency time.Duration
	rows []openLoopQueryRow
	err error
}

// Limit this experimental alternative to the existing matched burst fixture.
func openLoopRetryProfile(name,drain,workload,sampling,pacing,readers,order string)(time.Duration,error) {
	if name=="unpaced" { return 0,nil }
	if name=="paced" && drain=="adaptive" && workload=="balanced" && sampling=="baseline" && pacing=="burst" && readers=="none" && order=="completion" { return 20*time.Millisecond,nil }
	return 0,fmt.Errorf("unsupported open-loop retry profile")
}

// Wait after each successful handoff rather than trying to catch up with
// missed deadlines. The caller supplies a cancellation-aware bounded send.
func dispatchOpenLoopRetries[T any](ctx context.Context, values []T, gap time.Duration, wait func(context.Context,time.Duration)error, send func(context.Context,T)error) error {
	for i,v:=range values {
		if err:=ctx.Err();err!=nil { return err }
		if i>0 {
			if err:=wait(ctx,gap);err!=nil { return err }
		}
		if err:=ctx.Err();err!=nil { return err }
		if err:=send(ctx,v);err!=nil { return err }
	}
	return ctx.Err()
}

func TestPostgresOpenLoopAPI(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("EYE_TEST_OPEN_LOOP")!="1"||os.Getenv("EYE_TEST_MATERIALIZED_QUOTA")!="1"{t.Skip("isolated Actions open-loop fixture only")}
	profile, profileErr := openLoopDrainProfile(os.Getenv("INGEST_DRAIN_MIN_EVENTS"), os.Getenv("INGEST_DRAIN_ADAPTIVE_MAX_EVENTS"))
	if profileErr != nil { t.Fatal(profileErr) }
	t.Logf("OPEN_LOOP_PROFILE profile=%s drain_floor=500 adaptive_cap=%s", profile, os.Getenv("INGEST_DRAIN_ADAPTIVE_MAX_EVENTS"))
	for env,user:=range map[string]string{"RUNTIME_DATABASE_URL":"eye_runtime","INGEST_DATABASE_URL":"eye_ingest"} {
		u,err:=url.Parse(os.Getenv(env))
		if err!=nil||u.Host!="127.0.0.1:5432"||u.Path!="/eye_open_loop"||u.User==nil||u.User.Username()!=user {t.Fatal("unexpected disposable database configuration")}
	}
	const endpoint="http://127.0.0.1:18082"
	admin:=os.Getenv("ADMIN_KEY")
	if !strings.HasPrefix(admin,"ci-open-loop-"){t.Fatal("disposable administrator credential required")}
	workload := os.Getenv("EYE_TEST_OPEN_LOOP_WORKLOAD")
	tenantMapping, tenantCount, workloadErr := openLoopTenantWorkload(workload)
	if workloadErr != nil { t.Fatal(workloadErr) }
	t.Logf("OPEN_LOOP_WORKLOAD workload=%s tenants=%d producers=%d", workload, tenantCount, len(tenantMapping))
	lowDepth, highDepth := os.Getenv("INGEST_SAMPLING_LOW_DEPTH"), os.Getenv("INGEST_SAMPLING_HIGH_DEPTH")
	samplingProfile, samplingErr := openLoopSamplingProfile(lowDepth, highDepth, profile, workload)
	if samplingErr != nil { t.Fatal(samplingErr) }
	t.Logf("OPEN_LOOP_SAMPLING profile=%s low_depth=%s high_depth=%s", samplingProfile, lowDepth, highDepth)
	pacingName:=os.Getenv("EYE_TEST_OPEN_LOOP_PACING")
	intervals,pacingErr:=openLoopPacingProfile(pacingName,profile,workload,samplingProfile)
	if pacingErr!=nil { t.Fatal(pacingErr) }
	readerName:=os.Getenv("EYE_TEST_OPEN_LOOP_READERS")
	readerCount,readerErr:=openLoopReaderProfile(readerName,profile,workload,samplingProfile,pacingName)
	if readerErr!=nil { t.Fatal(readerErr) }
	t.Logf("OPEN_LOOP_READERS profile=%s readers=%d",readerName,readerCount)
	retryOrder:=os.Getenv("EYE_TEST_OPEN_LOOP_RETRY_ORDER")
	if err:=validateOpenLoopRetryOrder(retryOrder,profile,workload,samplingProfile,pacingName,readerName);err!=nil { t.Fatal(err) }
	t.Logf("OPEN_LOOP_RETRY_ORDER profile=%s",retryOrder)
	retryProfile:=os.Getenv("EYE_TEST_OPEN_LOOP_RETRIES")
	retryGap,retryProfileErr:=openLoopRetryProfile(retryProfile,profile,workload,samplingProfile,pacingName,readerName,retryOrder)
	if retryProfileErr!=nil { t.Fatal(retryProfileErr) }
	t.Logf("OPEN_LOOP_RETRY_PROFILE profile=%s dispatch_gap_ms=%d",retryProfile,retryGap.Milliseconds())
	var plannedDuration time.Duration
	for _,interval:=range intervals { plannedDuration+=interval }
	t.Logf("OPEN_LOOP_PACING profile=%s rounds=%d planned_ms=%d",pacingName,len(intervals),plannedDuration.Milliseconds())
	rounds:=len(intervals)
	const batchSize,workerCount,queueSize=30,8,16
	producers := len(tenantMapping)
	tenantOffered := make([]int, tenantCount)
	for _, tenant := range tenantMapping { tenantOffered[tenant] += rounds*batchSize }
	ctx,cancel:=context.WithTimeout(context.Background(),150*time.Second)
	defer cancel()
	runtime,_:=restartTestWorker(t,ctx)
	db:=runtime.WithContext(ctx)
	for _,table:=range []any{&model.Tenant{},&model.Event{},&model.PendingStreamEvent{},&model.IngestReceipt{}} {
		var n int64
		if err:=db.Model(table).Count(&n).Error;err!=nil||n!=0{t.Fatalf("fixture must start empty: %T %d %v",table,n,err)}
	}
	client:=&http.Client{Timeout:12*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	defer client.CloseIdleConnections()
	post:=func(method,path,header,key string,body any,dst any)(int,http.Header,error){
		raw,err:=json.Marshal(body);if err!=nil{return 0,nil,err}
		req,err:=http.NewRequestWithContext(ctx,method,endpoint+path,bytes.NewReader(raw));if err!=nil{return 0,nil,err}
		req.Header.Set(header,key);req.Header.Set("Content-Type","application/json")
		res,err:=client.Do(req);if err!=nil{return 0,nil,err}
		defer res.Body.Close()
		data,err:=io.ReadAll(io.LimitReader(res.Body,65537));if err!=nil||len(data)>65536{return res.StatusCode,res.Header,fmt.Errorf("response unreadable or oversized")}
		if res.StatusCode>=200&&res.StatusCode<300&&dst!=nil{err=json.Unmarshal(data,dst)}
		return res.StatusCode,res.Header,err
	}
	must:=func(method,path,header,key string,body,dst any){
		t.Helper()
		status,_,err:=post(method,path,header,key,body,dst)
		if err!=nil||status<200||status>=300{t.Fatalf("fixture %s %s status=%d err=%v",method,path,status,err)}
	}
	type scope struct{id,session,key,canonical string}
	scopes:=make([]scope,tenantCount)
	prefix:=uuid.NewString()
	for i:=range scopes{
		key:="ci-open-loop-tenant-"+uuid.NewString()
		var tenant,session struct{ID string}
		must("POST","/tenants","x-admin-key",admin,map[string]string{"Name":fmt.Sprintf("open-loop-%d",i),"APIKey":key},&tenant)
		if tenant.ID==""{t.Fatal("missing tenant")}
		must("PUT","/tenants/"+tenant.ID+"/tier","x-admin-key",admin,map[string]string{"tier":"enterprise"},nil)
		must("PUT","/tenants/"+tenant.ID+"/quota","x-admin-key",admin,map[string]int{"event_limit":tenantOffered[i],"storage_limit":tenantOffered[i]*2048},nil)
		must("POST","/sessions","x-api-key",key,map[string]string{"tenant_id":tenant.ID},&session)
		if session.ID==""{t.Fatal("missing session")}
		canonical,ok:=sessionauth.Canonical(session.ID);if !ok{t.Fatal("expected session capability")}
 scopes[i]=scope{tenant.ID,session.ID,key,canonical}
	}
	// Use the stream route for all offered events and retries: unlike /ingest,
	// it maintains AggregateCount as well as the shared minute buckets.
	// IDs and content are generated once; selective retries reuse them.
	makeEvents:=func(b openLoopBatch)[]openLoopEvent{
		events:=make([]openLoopEvent,batchSize)
		for j:=range events{
			events[j]=openLoopEvent{EventID:fmt.Sprintf("%s-%d-%d-%d",prefix,b.tenant,b.round,j),SessionID:scopes[tenantMapping[b.tenant]].session,
				EventName:[]string{"pageview","click","search"}[j%3],ClientTS:b.due.UnixMilli()+int64(j),
				Payload:map[string]any{"synthetic":true,"text":strings.Repeat("x界",48),"step":j},
				Dims:map[string]any{"platform":[]string{"web","mobile"}[j%2],"region":fmt.Sprintf("r%d",tenantMapping[b.tenant])}}
		}
		return events
	}
	admit:=func(b openLoopBatch,events []openLoopEvent)openLoopAttempt{
		a:=openLoopAttempt{batch:b,events:events}
		var counts struct{Accepted,Rejected,Sampled *int}
		start:=time.Now()
		a.startedAt=start
		status,headers,err:=post("POST","/ingest/stream?sampling_details=1","x-api-key",scopes[tenantMapping[b.tenant]].key,map[string]any{"events":events},&counts)
		a.latency=time.Since(start);a.scheduledLatency=time.Since(b.due);a.status=status;a.err=err
		if status==200&&err==nil{
			if counts.Accepted==nil||counts.Rejected==nil||counts.Sampled==nil||*counts.Accepted<0||*counts.Rejected<0||*counts.Sampled<0||*counts.Sampled>*counts.Rejected||*counts.Accepted+*counts.Rejected!=len(events){
				a.err=fmt.Errorf("invalid admission response")
			}else{a.accepted=*counts.Accepted;a.rejected=*counts.Rejected;a.sampled=*counts.Sampled}
		}
		a.retryAfter=openLoopRetryAfter(headers.Get("Retry-After"),time.Now())
		return a
	}
	lookup:=func(a openLoopAttempt, stats *openLoopReceiptStats)map[string]bool{
		t.Helper()
		items:=make([]map[string]string,len(a.events));requested:=map[string]bool{}
		for i,e:=range a.events{items[i]=map[string]string{"session_id":e.SessionID,"event_id":e.EventID};requested[e.EventID]=true}
		var body struct{IDs []string `json:"admitted_event_ids"`}
		// Reconciliation is outside the offered-load phase. Pace it below
		// the server's default 50-request/s receipt bucket; honor 429
		// explicitly rather than mistaking throttling for missing receipts.
		cost,lookupErr:=openLoopLookupWithBackoff(ctx,func()(int,http.Header,error){
			return post("POST","/ingest/receipts","x-api-key",scopes[tenantMapping[a.batch.tenant]].key,map[string]any{"events":items},&body)
		},openLoopWait)
		stats.add(cost)
		if lookupErr!=nil{t.Fatal(lookupErr)}
		if body.IDs==nil{t.Fatal("missing receipt array")}
		confirmed:=map[string]bool{}
		for _,id:=range body.IDs{if !requested[id]||confirmed[id]{t.Fatal("foreign or duplicate receipt")};confirmed[id]=true}
		return confirmed
	}
	type dbStats struct{Commits,Rollbacks,BlocksRead,BlocksHit,Deadlocks,TempBytes int64}
	databaseStats:=func()dbStats{
		var s dbStats
		if err:=db.Raw("SELECT xact_commit AS commits,xact_rollback AS rollbacks,blks_read AS blocks_read,blks_hit AS blocks_hit,deadlocks,temp_bytes FROM pg_stat_database WHERE datname=current_database()").Scan(&s).Error;err!=nil{t.Fatal(err)}
		return s
	}
	before:=databaseStats()
	// Observe queue pressure independently of producers and HTTP workers.
	type queueSample struct{Depth,OldestMS int64}
	sampleCtx,stopSample:=context.WithCancel(ctx)
	samples:=make(chan queueSample,1)
	sampleDone:=make(chan struct{})
	go func(){
		defer close(sampleDone)
		var peak queueSample
		defer func(){samples<-peak}()
		ticker:=time.NewTicker(250*time.Millisecond);defer ticker.Stop()
		for {
			select{case <-sampleCtx.Done():return;case <-ticker.C:}
			var row queueSample
			err:=runtime.WithContext(sampleCtx).Raw("SELECT count(*) AS depth,COALESCE(EXTRACT(EPOCH FROM (now()-min(created_at)))*1000,0)::bigint AS oldest_ms FROM public.pending_stream_events").Scan(&row).Error
			if err!=nil{if sampleCtx.Err()!=nil{return};t.Error("queue sample failed");return}
			peak.Depth=max(peak.Depth,row.Depth);peak.OldestMS=max(peak.OldestMS,row.OldestMS)
		}
	}()
	defer func(){stopSample();<-sampleDone}()
	jobs:=make(chan openLoopBatch,queueSize)
	results:=make(chan openLoopAttempt,producers*rounds)
	var wg sync.WaitGroup
	for i:=0;i<workerCount;i++{wg.Add(1);go func(){defer wg.Done();for b:=range jobs{results<-admit(b,makeEvents(b))}}()}
	// The reader profile uses its own bounded nonblocking schedule. Reads
	// are fresh, scoped administrator history requests, not tenant-key auth.
	const readRounds, readLimit=10,20
	type readerSummary struct{ pacing openLoopPacing; err error; results []openLoopReadResult }
	readerDone:=make(chan readerSummary,1)
	start:=time.Now()
	if readerCount>0 {
		go func(){
			var summary readerSummary
			defer func(){readerDone<-summary}()
			readJobs:=make(chan openLoopBatch,readerCount)
			readResults:=make(chan openLoopReadResult,readerCount*readRounds)
			var readers sync.WaitGroup
			for i:=0;i<readerCount;i++ {
				readers.Add(1)
				go func(){
					defer readers.Done()
					for b:=range readJobs {
						s:=scopes[b.tenant]
						values:=url.Values{"tenant_id":{s.id},"session_id":{s.canonical},"fresh":{"true"},"limit":{strconv.Itoa(readLimit)},"sort":{"desc"}}
						result:=openLoopReadResult{tenant:b.tenant}
						readStart:=time.Now()
						readCtx,readCancel:=context.WithTimeout(ctx,2*time.Second)
						func(){
							defer readCancel()
							req,err:=http.NewRequestWithContext(readCtx,http.MethodGet,endpoint+"/query?"+values.Encode(),nil)
							if err!=nil { result.err=err;return }
							req.Header.Set("x-admin-key",admin)
							res,err:=client.Do(req)
							if err!=nil { result.err=err;return }
							defer res.Body.Close()
							result.status=res.StatusCode
							if res.StatusCode!=http.StatusOK { return }
							raw,err:=io.ReadAll(io.LimitReader(res.Body,65537))
							if err!=nil || len(raw)>65536 { result.err=fmt.Errorf("query response unreadable or oversized");return }
							if err=json.Unmarshal(raw,&result.rows);err!=nil { result.err=fmt.Errorf("invalid query response");return }
							result.err=validateOpenLoopQueryRows(result.rows,s.id,s.canonical,readLimit)
						}()
						result.latency=time.Since(readStart)
						readResults<-result
					}
				}()
			}
			summary.pacing,summary.err=paceOpenLoop(ctx,start,readerCount,readRounds,time.Second,readJobs)
			close(readJobs);readers.Wait();close(readResults)
			for result:=range readResults { summary.results=append(summary.results,result) }
		}()
	} else { readerDone<-readerSummary{} }
	pacing,err:=paceOpenLoopPlan(ctx,start,producers,intervals,jobs)
	offerElapsed:=time.Since(start)
	close(jobs);wg.Wait();close(results)
	if err!=nil{t.Fatal(err)}
	firstDone:=time.Now()
	readerEvidence:=<-readerDone
	if readerEvidence.err!=nil { t.Fatal(readerEvidence.err) }
	if readerEvidence.pacing.offered!=readerCount*readRounds || len(readerEvidence.results)+readerEvidence.pacing.dropped!=readerEvidence.pacing.offered { t.Fatal("reader offered accounting mismatch") }
	attempts:=make([]openLoopAttempt,0,pacing.offered)
	var initialSampled,initialRejected,initialReportedAccepted,transient,transportErrors int
	var latencies,scheduledLatencies []time.Duration
	tenantRequestStats := make([]openLoopTenantRequestStats, tenantCount)
	for a:=range results{
		tenantRequestStats[tenantMapping[a.batch.tenant]].recordInitial(a)
		attempts=append(attempts,a)
		latencies=append(latencies,a.latency);scheduledLatencies=append(scheduledLatencies,a.scheduledLatency)
		initialSampled+=a.sampled;initialRejected+=a.rejected;initialReportedAccepted+=a.accepted
		if a.err!=nil{transportErrors++}
		switch a.status{case 0,200:case 408,429,500,502,503,504:transient++;default:t.Fatalf("unexpected admission status %d",a.status)}
	}
	if pacing.offered!=producers*rounds||len(attempts)+pacing.dropped!=pacing.offered{t.Fatalf("offered accounting %+v attempted=%d",pacing,len(attempts))}
	if len(attempts)==0{t.Fatal("no workload reached HTTP workers")}
	// Drain before reconciliation so the recovery pass does not compete
	// with the offered-load phase. The fixture never assumes all events fit.
	waitEmpty:=func(){
		t.Helper()
		deadline:=time.Now().Add(45*time.Second)
		for{
			var n int64
			if err:=db.Model(&model.PendingStreamEvent{}).Count(&n).Error;err!=nil{t.Fatal(err)}
			if n==0{return}
			if time.Now().After(deadline)||ctx.Err()!=nil{t.Fatalf("queue did not drain: %d",n)}
			time.Sleep(250*time.Millisecond)
		}
	}
	waitEmpty()
	firstDrained:=time.Now()
	initial:=map[string]bool{}
	var initialReceiptStats,finalReceiptStats openLoopReceiptStats
	retries:=make([]openLoopRetryWork,0)
	var retryEvents,retryDeferred int
	for _,a:=range attempts{
		confirmed:=lookup(a,&initialReceiptStats)
		if a.status==200&&a.err==nil&&len(confirmed)<a.accepted{t.Fatal("reported admission missing receipt")}
		for id:=range confirmed{initial[id]=true}
		var pending []openLoopEvent
		for _,e:=range a.events{if !confirmed[e.EventID]{pending=append(pending,e)}}
		if len(pending)==0{continue}
		if time.Now().Before(a.retryAfter){retryDeferred+=len(pending);continue}
		retries=append(retries,openLoopRetryWork{a.batch,pending});retryEvents+=len(pending)
	}
	// One bounded selective retry pass; never send confirmed events again.
	orderOpenLoopRetries(retries,retryOrder)
	recoveryCapacity:=len(retries)
	if retryGap>0 { recoveryCapacity=0 }
	recovery:=make(chan openLoopRetryWork,recoveryCapacity)
	recoveryResults:=make(chan openLoopAttempt,len(retries))
	if retryGap==0 {
		for _,r:=range retries{recovery<-r};close(recovery)
	}
	retryStart:=time.Now()
	for i:=0;i<workerCount;i++{wg.Add(1);go func(){defer wg.Done();for r:=range recovery{recoveryResults<-admit(r.batch,r.events)}}()}
	var dispatchErr error
	if retryGap>0 {
		dispatchErr=dispatchOpenLoopRetries(ctx,retries,retryGap,openLoopWait,func(ctx context.Context,r openLoopRetryWork)error{
			select { case <-ctx.Done():return ctx.Err();case recovery<-r:return nil }
		})
		close(recovery)
	}
	wg.Wait();close(recoveryResults)
	retryElapsed:=time.Since(retryStart)
	if dispatchErr!=nil { t.Fatal(dispatchErr) }
	t.Logf("OPEN_LOOP_RETRY_PASS profile=%s requests=%d elapsed_ms=%.3f",retryProfile,len(retries),float64(retryElapsed)/float64(time.Millisecond))
	var retryErrors int
	var measuredRetryAttempts []openLoopAttempt
	for r:=range recoveryResults{
		if pacingName=="burst" { measuredRetryAttempts=append(measuredRetryAttempts,r) }
		tenantRequestStats[tenantMapping[r.batch.tenant]].recordRetry(r)
		if r.err!=nil||r.status!=200{retryErrors++}
	}
	waitEmpty()
	stopSample()
	peak:=<-samples
	final:=map[string]bool{}
	perTenant:=make([]int64,tenantCount)
	tenantAttempted:=make([]int,tenantCount)
	tenantInitial:=make([]int,tenantCount)
	for _,a:=range attempts { tenant:=tenantMapping[a.batch.tenant]; tenantAttempted[tenant]+=len(a.events); for _,e:=range a.events { if initial[e.EventID] { tenantInitial[tenant]++ } } }
	for _,a:=range attempts{for id:=range lookup(a,&finalReceiptStats){final[id]=true;perTenant[tenantMapping[a.batch.tenant]]++}}
	for id:=range initial{if !final[id]{t.Fatal("confirmed receipt disappeared")}}
	if len(final)==0{t.Fatal("no events confirmed")}
	// Independent database oracle: exact event and receipt sets, session
	// counters, bucket and aggregate totals and the materialized quota ledger.
	var rows []struct{EventID,TenantID,SessionID string}
	if err:=db.Model(&model.Event{}).Select("event_id,tenant_id,session_id").Find(&rows).Error;err!=nil{t.Fatal(err)}
	expectedScope:=map[string]scope{}
	for _,a:=range attempts{for _,e:=range a.events{expectedScope[e.EventID]=scopes[tenantMapping[a.batch.tenant]]}}
	seen:=map[string]bool{}
	for _,r:=range rows{
		s,ok:=expectedScope[r.EventID]
		if !ok||!final[r.EventID]||seen[r.EventID]||r.TenantID!=s.id||r.SessionID!=s.canonical{t.Fatal("unexpected, duplicate or wrong-scope materialized event")}
		seen[r.EventID]=true
	}
	if len(seen)!=len(final){t.Fatal("receipt-confirmed events missing")}
	if readerCount>0 {
		var latencies []time.Duration
		successes, failures, returned:=0,0,0
		nonempty:=make([]bool,readerCount)
		for _,result:=range readerEvidence.results {
			latencies=append(latencies,result.latency)
			if result.status==http.StatusOK {
				if result.err!=nil { t.Fatal(result.err) }
				successes++
				if len(result.rows)>0 { nonempty[result.tenant]=true }
				for _,row:=range result.rows {
					scope,known:=expectedScope[row.EventID]
					if !known || scope.id!=row.TenantID || scope.canonical!=row.SessionID || !final[row.EventID] || !seen[row.EventID] { t.Fatal("query returned event absent from scoped durable reconciliation") }
					returned++
				}
			} else {
				if result.status!=0 && result.status!=429 && result.status!=500 && result.status!=503 && result.status!=504 { t.Fatalf("unexpected query status %d",result.status) }
				failures++
			}
		}
		for i,ok:=range nonempty { if !ok { t.Fatalf("no nonempty successful fresh query for tenant=%d",i) } }
		t.Logf("OPEN_LOOP_QUERY offered=%d attempted=%d dropped=%d successful=%d failed=%d returned_rows=%d http_p50_ms=%.3f http_p95_ms=%.3f http_p99_ms=%.3f",
			readerEvidence.pacing.offered,len(readerEvidence.results),readerEvidence.pacing.dropped,successes,failures,returned,openLoopPercentileMS(latencies,50),openLoopPercentileMS(latencies,95),openLoopPercentileMS(latencies,99))
	}

	var receipts []struct{EventID,TenantID,SessionID string}
	if err:=db.Model(&model.IngestReceipt{}).Select("event_id,tenant_id,session_id").Find(&receipts).Error;err!=nil{t.Fatal(err)}
	if len(receipts)!=len(final){t.Fatal("receipt total mismatch")}
	for _,r:=range receipts{s:=expectedScope[r.EventID];if !final[r.EventID]||r.TenantID!=s.id||r.SessionID!=s.canonical{t.Fatal("receipt identity mismatch")}}
	for i,s:=range scopes{
		n:=perTenant[i]
		if n == 0 { t.Fatalf("no confirmed events for tenant=%d",i) }
		var session model.Session
		if err:=db.First(&session,"id = ?",s.canonical).Error;err!=nil||session.EventCount!=n{t.Fatalf("session count mismatch tenant=%d",i)}
		for _,table:=range []any{&model.AggregateCount{},&model.EventBucket{}}{
			q:=db.Model(table).Where("tenant_id = ?",s.id)
			if _,ok:=table.(*model.EventBucket);ok{q=q.Where("bucket = ?","minute")}
			var total int64
			if err:=q.Select("COALESCE(SUM(count),0)").Scan(&total).Error;err!=nil||total!=n{t.Fatalf("derived count mismatch tenant=%d table=%T got=%d want=%d err=%v",i,table,total,n,err)}
		}
		var usage struct{EventCount,StorageBytes int64}
		if err:=db.Raw("SELECT COALESCE(SUM(event_count),0) AS event_count,COALESCE(SUM(storage_bytes),0) AS storage_bytes FROM public.eye_monthly_event_usage WHERE tenant_id = ?",s.id).Scan(&usage).Error;err!=nil{t.Fatal(err)}
		var rawBytes int64
		if err:=db.Model(&model.Event{}).Where("tenant_id = ?",s.id).Select("COALESCE(SUM(octet_length(payload)::bigint+octet_length(dims)::bigint),0)").Scan(&rawBytes).Error;err!=nil||usage.EventCount!=n||usage.StorageBytes!=rawBytes{t.Fatalf("quota mismatch tenant=%d",i)}
	}
	var measuredInitial, measuredRetries, measuredRetryErrors int
	for i, stats := range tenantRequestStats {
		if len(stats.latencies)*batchSize != tenantAttempted[i] || len(stats.scheduledLatencies) != len(stats.latencies) {
			t.Fatalf("tenant request accounting mismatch tenant=%d", i)
		}
		measuredInitial += len(stats.latencies)
		measuredRetries += stats.retryRequests
		measuredRetryErrors += stats.retryErrors
		t.Logf("OPEN_LOOP_TENANT_REQUESTS tenant=%d initial_requests=%d initial_errors=%d http_p50_ms=%.3f http_p95_ms=%.3f http_p99_ms=%.3f scheduled_p95_ms=%.3f retry_requests=%d retry_errors=%d",
			i,len(stats.latencies),stats.initialErrors,openLoopPercentileMS(stats.latencies,50),openLoopPercentileMS(stats.latencies,95),openLoopPercentileMS(stats.latencies,99),openLoopPercentileMS(stats.scheduledLatencies,95),stats.retryRequests,stats.retryErrors)
	}
	if measuredInitial != len(attempts) || measuredRetries != len(retries) || measuredRetryErrors != retryErrors {
		t.Fatal("tenant request totals disagree with workload totals")
	}
	for i,n := range perTenant {
		t.Logf("OPEN_LOOP_TENANT tenant=%d offered=%d attempted=%d initial_confirmed=%d final_confirmed=%d client_dropped=%d unconfirmed=%d",i,tenantOffered[i],tenantAttempted[i],tenantInitial[i],n,tenantOffered[i]-tenantAttempted[i],int64(tenantOffered[i])-n)
	}
	if pacingName=="burst" {
		var phaseAttempted,phaseInitial,phaseFinal int
		for _,phase:=range []struct{name string;first,last int}{
			{"preburst",0,40},{"burst",40,60},{"recovery",60,100},
		} {
			offered:=producers*(phase.last-phase.first)*batchSize
			var attempted,initialConfirmed,finalConfirmed,sampled int
			var latencies []time.Duration
			for _,a:=range attempts {
				if a.batch.round<phase.first || a.batch.round>=phase.last { continue }
				attempted+=len(a.events)
				sampled+=a.sampled
				latencies=append(latencies,a.latency)
				for _,e:=range a.events {
					if initial[e.EventID] { initialConfirmed++ }
					if final[e.EventID] { finalConfirmed++ }
				}
			}
			phaseAttempted+=attempted;phaseInitial+=initialConfirmed;phaseFinal+=finalConfirmed
			t.Logf("OPEN_LOOP_PHASE phase=%s offered=%d attempted=%d dropped=%d initial_confirmed=%d initial_sampled=%d final_confirmed=%d initial_requests=%d http_p95_ms=%.3f",
				phase.name,offered,attempted,offered-attempted,initialConfirmed,sampled,finalConfirmed,len(latencies),openLoopPercentileMS(latencies,95))
		}
		if phaseAttempted!=len(attempts)*batchSize || phaseInitial!=len(initial) || phaseFinal!=len(final) { t.Fatal("burst phase totals disagree with workload totals") }
		stats,err:=openLoopRetryPhaseTiming(measuredRetryAttempts,retryStart)
		if err!=nil { t.Fatal(err) }
		var requests,events,errors int
		for i,name:=range []string{"preburst","burst","recovery"} {
			s:=stats[i]
			requests+=s.requests;events+=s.events;errors+=s.errors
			t.Logf("OPEN_LOOP_RETRY_PHASE phase=%s requests=%d events=%d errors=%d first_start_ms=%.3f last_start_ms=%.3f",
				name,s.requests,s.events,s.errors,float64(s.first)/float64(time.Millisecond),float64(s.last)/float64(time.Millisecond))
		}
		if requests!=len(retries) || events!=retryEvents || errors!=retryErrors { t.Fatal("burst retry phase totals disagree with retry totals") }
	}
	after:=databaseStats()
	allReceiptStats:=initialReceiptStats
	allReceiptStats.add(finalReceiptStats)
	t.Logf("OPEN_LOOP_REQUEST_COST initial_ingest_requests=%d retry_ingest_requests=%d initial_receipt_requests=%d final_receipt_requests=%d receipt_throttled=%d ingest_request_amplification=%.4f total_request_amplification=%.4f",
		len(attempts),len(retries),initialReceiptStats.requests,finalReceiptStats.requests,allReceiptStats.throttled,
		openLoopRequestAmplification(len(attempts),len(retries),openLoopReceiptStats{}),
		openLoopRequestAmplification(len(attempts),len(retries),allReceiptStats))
	offered:=pacing.offered*batchSize
	attempted:=len(attempts)*batchSize
	t.Logf("OPEN_LOOP_LOAD nominal_offered_eps=%d route=/ingest/stream offered=%d attempted=%d client_dropped=%d offer_seconds=%.3f producer_max_lag_ms=%.3f initial_request_seconds=%.3f initial_drain_seconds=%.3f initial_reported_accepted=%d initial_confirmed=%d initial_sampled=%d initial_reported_rejected=%d transient_http=%d transport_or_response_errors=%d retry_requests=%d retry_events=%d retry_deferred=%d retry_errors=%d final_confirmed=%d unconfirmed_attempted=%d total_not_confirmed=%d initial_confirmed_eps=%.2f total_seconds=%.3f completed_eps=%.2f http_p50_ms=%.3f http_p95_ms=%.3f http_p99_ms=%.3f scheduled_p95_ms=%.3f sampled_peak_pending=%d sampled_oldest_pending_ms=%d db_commits_delta=%d db_rollbacks_delta=%d db_blocks_read_delta=%d db_blocks_hit_delta=%d db_temp_bytes_delta=%d db_deadlocks_delta=%d per_tenant=%v",
		int(float64(producers*rounds*batchSize)/plannedDuration.Seconds()),offered,attempted,pacing.dropped*batchSize,offerElapsed.Seconds(),float64(pacing.maxLag)/float64(time.Millisecond),firstDone.Sub(start).Seconds(),firstDrained.Sub(firstDone).Seconds(),initialReportedAccepted,len(initial),initialSampled,initialRejected,transient,transportErrors,len(retries),retryEvents,retryDeferred,retryErrors,len(final),attempted-len(final),offered-len(final),float64(len(initial))/firstDone.Sub(start).Seconds(),time.Since(start).Seconds(),float64(len(final))/time.Since(start).Seconds(),openLoopPercentileMS(latencies,50),openLoopPercentileMS(latencies,95),openLoopPercentileMS(latencies,99),openLoopPercentileMS(scheduledLatencies,95),peak.Depth,peak.OldestMS,after.Commits-before.Commits,after.Rollbacks-before.Rollbacks,after.BlocksRead-before.BlocksRead,after.BlocksHit-before.BlocksHit,after.TempBytes-before.TempBytes,after.Deadlocks-before.Deadlocks,perTenant)
}
