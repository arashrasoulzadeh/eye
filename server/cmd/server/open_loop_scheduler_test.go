package main

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestOpenLoopSchedulerBoundsWaitingWork(t *testing.T) {
	ctx,cancel:=context.WithTimeout(context.Background(),time.Second)
	defer cancel()
	jobs:=make(chan openLoopBatch,1)
	stats,err:=paceOpenLoop(ctx,time.Now(),4,5,time.Millisecond,jobs)
	if err!=nil {t.Fatal(err)}
	if stats.offered!=20||stats.dropped!=19||len(jobs)!=1 {t.Fatalf("nonblocking pacing: %+v queued=%d",stats,len(jobs))}
}

func TestOpenLoopSchedulerCancelsBeforeOffering(t *testing.T) {
	ctx,cancel:=context.WithCancel(context.Background())
	cancel()
	jobs:=make(chan openLoopBatch,1)
	stats,err:=paceOpenLoop(ctx,time.Now().Add(time.Hour),4,5,time.Second,jobs)
	if err==nil||stats.offered!=0||len(jobs)!=0 {t.Fatalf("cancelled pacing: %+v %v",stats,err)}
}

func TestOpenLoopSchedulerReceiptBackoff(t *testing.T) {
	var waits []time.Duration
	calls:=0
	stats,err:=openLoopLookupWithBackoff(context.Background(),func()(int,http.Header,error){
		calls++
		if calls==1{return 429,http.Header{"Retry-After":[]string{"2"}},nil}
		return 200,nil,nil
	},func(_ context.Context,d time.Duration)error{waits=append(waits,d);return nil})
	if err!=nil||stats.requests!=2||stats.throttled!=1||calls!=2||len(waits)!=2||waits[0]!=25*time.Millisecond||waits[1]<1900*time.Millisecond{t.Fatalf("receipt backoff calls=%d waits=%v err=%v",calls,waits,err)}
}

func TestOpenLoopSchedulerReceiptBackoffBounded(t *testing.T) {
	calls:=0
	stats,err:=openLoopLookupWithBackoff(context.Background(),func()(int,http.Header,error){
		calls++;return 429,nil,nil
	},func(context.Context,time.Duration)error{return nil})
	if err==nil||stats.requests!=3||stats.throttled!=3||calls!=3{t.Fatalf("receipt limit calls=%d err=%v",calls,err)}
	ctx,cancel:=context.WithCancel(context.Background());cancel()
	calls=0
	stats,err=openLoopLookupWithBackoff(ctx,func()(int,http.Header,error){
		calls++;return 200,nil,nil
	},openLoopWait)
	if err==nil||stats.requests!=0||stats.throttled!=0||calls!=0{t.Fatalf("receipt cancellation calls=%d err=%v",calls,err)}
}

func TestOpenLoopSchedulerReceiptCostCountsTerminalFailure(t *testing.T) {
	stats, err := openLoopLookupWithBackoff(context.Background(), func() (int, http.Header, error) {
		return 503, nil, nil
	}, func(context.Context, time.Duration) error { return nil })
	if err == nil || stats.requests != 1 || stats.throttled != 0 {
		t.Fatalf("receipt cost: %+v error=%v", stats, err)
	}
}

func TestOpenLoopSchedulerRequestAmplification(t *testing.T) {
	stats := openLoopReceiptStats{requests: 8, throttled: 2}
	if got := openLoopRequestAmplification(4, 2, stats); got != 3.5 {
		t.Fatalf("request amplification=%v, want 3.5", got)
	}
	if got := openLoopRequestAmplification(4, 0, openLoopReceiptStats{}); got != 1 {
		t.Fatalf("no retry amplification=%v, want 1", got)
	}
}

func TestOpenLoopSchedulerDrainProfiles(t *testing.T) {
	for _, tc := range []struct {
		floor, cap, want string
	}{
		{"500", "0", "fixed"},
		{"500", "1000", "adaptive"},
		{"", "0", ""},
		{"0", "1000", ""},
		{"50", "0", ""},
		{"500", "", ""},
		{"500", "2000", ""},
		{"500", "-1", ""},
		{"500", "invalid", ""},
	} {
		t.Run(tc.floor+"/"+tc.cap, func(t *testing.T) {
			profile, err := openLoopDrainProfile(tc.floor, tc.cap)
			if tc.want == "" {
				if err == nil { t.Fatal("uncontrolled drain profile accepted") }
				return
			}
			if err != nil || profile != tc.want {
				t.Fatalf("profile=%q err=%v want=%q", profile, err, tc.want)
			}
		})
	}
}

func TestOpenLoopSchedulerTenantWorkloads(t *testing.T) {
	for _, tc := range []struct {
		name string
		want [4]int
		tenants int
		offered []int
	}{
		{"balanced", [4]int{0,1,2,3}, 4, []int{3000,3000,3000,3000}},
		{"skewed", [4]int{0,0,0,1}, 2, []int{9000,3000}},
	} {
		t.Run(tc.name,func(t *testing.T){
			mapping, tenants, err := openLoopTenantWorkload(tc.name)
			if err != nil || mapping != tc.want || tenants != tc.tenants {
				t.Fatalf("mapping=%v tenants=%d err=%v",mapping,tenants,err)
			}
			offered := make([]int, tenants)
			for _, tenant := range mapping { offered[tenant] += 100*30 }
			for i, want := range tc.offered {
				if offered[i] != want { t.Fatalf("tenant=%d offered=%d want=%d",i,offered[i],want) }
			}
		})
	}
	for _, name := range []string{"", "unknown", "SKEWED"} {
		if _,_,err := openLoopTenantWorkload(name); err == nil { t.Fatalf("unsupported workload %q accepted",name) }
	}
}

func TestOpenLoopSchedulerTenantRequestStats(t *testing.T) {
	mapping := [4]int{0,0,0,1}
	stats := make([]openLoopTenantRequestStats, 2)
	for _, a := range []openLoopAttempt{
		{batch: openLoopBatch{tenant:0}, status:200, latency:2*time.Millisecond, scheduledLatency:4*time.Millisecond},
		{batch: openLoopBatch{tenant:2}, status:429, latency:10*time.Millisecond, scheduledLatency:15*time.Millisecond},
		{batch: openLoopBatch{tenant:3}, status:200, latency:3*time.Millisecond, scheduledLatency:6*time.Millisecond},
	} {
		stats[mapping[a.batch.tenant]].recordInitial(a)
	}
	for _, a := range []openLoopAttempt{
		{batch:openLoopBatch{tenant:1},status:503},
		{batch:openLoopBatch{tenant:3},status:200},
	} {
		stats[mapping[a.batch.tenant]].recordRetry(a)
	}
	hot, quiet := stats[0], stats[1]
	if len(hot.latencies)!=2 || hot.initialErrors!=1 || hot.retryRequests!=1 || hot.retryErrors!=1 ||
		openLoopPercentileMS(hot.latencies,95)!=10 || openLoopPercentileMS(hot.scheduledLatencies,95)!=15 {
		t.Fatalf("hot stats=%+v",hot)
	}
	if len(quiet.latencies)!=1 || quiet.initialErrors!=0 || quiet.retryRequests!=1 || quiet.retryErrors!=0 ||
		openLoopPercentileMS(quiet.latencies,99)!=3 || openLoopPercentileMS(quiet.scheduledLatencies,95)!=6 {
		t.Fatalf("quiet stats=%+v",quiet)
	}
}

func TestOpenLoopSchedulerPercentileBoundaries(t *testing.T) {
	values:=[]time.Duration{5*time.Millisecond, time.Millisecond, 3*time.Millisecond, 2*time.Millisecond, 4*time.Millisecond}
	if openLoopPercentileMS(values,50)!=3 || openLoopPercentileMS(values,95)!=5 || openLoopPercentileMS(values,99)!=5 {
		t.Fatal("nearest rank percentile mismatch")
	}
	if values[0]!=5*time.Millisecond || values[1]!=time.Millisecond {
		t.Fatal("percentile calculation mutated input")
	}
	if openLoopPercentileMS(nil,95)!=0 {
		t.Fatal("empty percentile must be zero with zero sample count")
	}
}

func TestOpenLoopSchedulerSamplingProfiles(t *testing.T) {
	for _, tc := range []struct {
		low, high, drain, workload, want string
	}{
		{"50", "200", "fixed", "balanced", "baseline"},
		{"50", "200", "adaptive", "balanced", "baseline"},
		{"50", "200", "adaptive", "skewed", "baseline"},
		{"100", "500", "adaptive", "balanced", "raised"},
		{"100", "500", "fixed", "balanced", ""},
		{"100", "500", "adaptive", "skewed", ""},
		{"50", "500", "adaptive", "balanced", ""},
		{"100", "200", "adaptive", "balanced", ""},
		{"", "200", "adaptive", "balanced", ""},
		{"50", "", "adaptive", "balanced", ""},
		{"050", "200", "adaptive", "balanced", ""},
		{"100", "501", "adaptive", "balanced", ""},
		{"0", "200", "adaptive", "balanced", ""},
		{"200", "200", "adaptive", "balanced", ""},
		{"50", "200", "unknown", "balanced", ""},
		{"50", "200", "adaptive", "unknown", ""},
		{"50", "200", "fixed", "skewed", ""},
	} {
		t.Run(tc.low+"/"+tc.high+"/"+tc.drain+"/"+tc.workload, func(t *testing.T) {
			got, err := openLoopSamplingProfile(tc.low, tc.high, tc.drain, tc.workload)
			if tc.want == "" {
				if err == nil { t.Fatalf("uncontrolled sampling profile accepted: %q", got) }
				return
			}
			if err != nil || got != tc.want { t.Fatalf("profile=%q err=%v want=%q", got, err, tc.want) }
		})
	}
}

func TestOpenLoopSchedulerBurstPlan(t *testing.T) {
	for _,name:=range []string{"steady","burst"} {
		t.Run(name,func(t *testing.T){
			plan,err:=openLoopPacingProfile(name,"adaptive","balanced","baseline")
			if err!=nil || len(plan)!=100 { t.Fatalf("plan length=%d err=%v",len(plan),err) }
			var duration time.Duration
			for i,interval:=range plan {
				want:=100*time.Millisecond
				if name=="burst" {
					switch {case i<40: case i<60:want=50*time.Millisecond;default:want=125*time.Millisecond}
				}
				if interval!=want { t.Fatalf("round=%d interval=%v want=%v",i,interval,want) }
				duration+=interval
			}
			if duration!=10*time.Second { t.Fatalf("offered duration=%v",duration) }
		})
	}
	for _,tc:=range [][4]string{{"","adaptive","balanced","baseline"},{"unknown","adaptive","balanced","baseline"},{"burst","fixed","balanced","baseline"},{"burst","adaptive","skewed","baseline"},{"burst","adaptive","balanced","raised"}} {
		if _,err:=openLoopPacingProfile(tc[0],tc[1],tc[2],tc[3]);err==nil { t.Fatalf("unplanned pacing accepted: %v",tc) }
	}
}

func TestOpenLoopSchedulerVariableIntervals(t *testing.T) {
	start:=time.Now().Add(-time.Second)
	intervals:=[]time.Duration{4*time.Millisecond,2*time.Millisecond,8*time.Millisecond}
	jobs:=make(chan openLoopBatch,6)
	stats,err:=paceOpenLoopPlan(context.Background(),start,2,intervals,jobs)
	if err!=nil||stats.offered!=6||stats.dropped!=0 { t.Fatalf("pacing=%+v err=%v",stats,err) }
	seen:=map[[2]int]bool{}
	offsets:=[]time.Duration{0,4*time.Millisecond,6*time.Millisecond}
	for i:=0;i<6;i++ {
		b:=<-jobs
		key:=[2]int{b.tenant,b.round}
		want:=start.Add(offsets[b.round]+time.Duration(b.tenant)*intervals[b.round]/2)
		if seen[key]||!b.due.Equal(want) { t.Fatalf("batch=%+v want due=%v",b,want) }
		seen[key]=true
	}
	blocked:=make(chan openLoopBatch,1)
	stats,err=paceOpenLoopPlan(context.Background(),start,2,intervals,blocked)
	if err!=nil||stats.offered!=6||stats.dropped!=5 { t.Fatalf("bounded pacing=%+v err=%v",stats,err) }
}

func TestOpenLoopSchedulerReaderProfiles(t *testing.T) {
	for _,tc:=range []struct{name,drain,workload,sampling,pacing string;want int;invalid bool}{
		{"none","fixed","balanced","baseline","steady",0,false},
		{"none","adaptive","skewed","baseline","steady",0,false},
		{"none","adaptive","balanced","raised","steady",0,false},
		{"none","adaptive","balanced","baseline","burst",0,false},
		{"fresh","adaptive","balanced","baseline","steady",4,false},
		{"fresh","fixed","balanced","baseline","steady",0,true},
		{"fresh","adaptive","skewed","baseline","steady",0,true},
		{"fresh","adaptive","balanced","raised","steady",0,true},
		{"fresh","adaptive","balanced","baseline","burst",0,true},
		{"","adaptive","balanced","baseline","steady",0,true},
	} {
		got,err:=openLoopReaderProfile(tc.name,tc.drain,tc.workload,tc.sampling,tc.pacing)
		if (err!=nil)!=tc.invalid || got!=tc.want { t.Fatalf("profile=%+v got=%d err=%v",tc,got,err) }
	}
}

func TestOpenLoopSchedulerQueryIdentity(t *testing.T) {
	for _,tc:=range []struct{name string;rows []openLoopQueryRow;invalid bool}{
		{"empty",nil,false},
		{"valid",[]openLoopQueryRow{{"event1","tenant1","session1"},{"event2","tenant1","session1"}},false},
		{"foreign tenant",[]openLoopQueryRow{{"event1","tenant2","session1"}},true},
		{"foreign session",[]openLoopQueryRow{{"event1","tenant1","session2"}},true},
		{"empty identity",[]openLoopQueryRow{{"","tenant1","session1"}},true},
		{"duplicate",[]openLoopQueryRow{{"event1","tenant1","session1"},{"event1","tenant1","session1"}},true},
		{"over limit",[]openLoopQueryRow{{"event1","tenant1","session1"},{"event2","tenant1","session1"},{"event3","tenant1","session1"}},true},
	}{
		t.Run(tc.name,func(t *testing.T){
			err:=validateOpenLoopQueryRows(tc.rows,"tenant1","session1",2)
			if (err!=nil)!=tc.invalid { t.Fatalf("identity validation err=%v",err) }
		})
	}
}

func TestOpenLoopSchedulerRetryPhaseTiming(t *testing.T) {
	start := time.Unix(100, 0)
	attempts := []openLoopAttempt{
		{batch: openLoopBatch{round: 60}, events: make([]openLoopEvent, 2), status: 200, startedAt: start.Add(3*time.Second)},
		{batch: openLoopBatch{round: 39}, events: make([]openLoopEvent, 3), status: 429, startedAt: start.Add(2*time.Second)},
		{batch: openLoopBatch{round: 0}, events: make([]openLoopEvent, 4), status: 200, startedAt: start.Add(time.Second)},
		{batch: openLoopBatch{round: 40}, events: make([]openLoopEvent, 1), status: 200, err: context.Canceled, startedAt: start.Add(4*time.Second)},
		{batch: openLoopBatch{round: 59}, events: make([]openLoopEvent, 2), status: 200, startedAt: start.Add(5*time.Second)},
		{batch: openLoopBatch{round: 99}, events: make([]openLoopEvent, 1), status: 200, startedAt: start},
	}
	stats, err := openLoopRetryPhaseTiming(attempts, start)
	if err != nil { t.Fatal(err) }
	want := [3]openLoopRetryPhaseStats{
		{requests: 2, events: 7, errors: 1, first: time.Second, last: 2*time.Second},
		{requests: 2, events: 3, errors: 1, first: 4*time.Second, last: 5*time.Second},
		{requests: 2, events: 3, errors: 0, first: 0, last: 3*time.Second},
	}
	if stats != want { t.Fatalf("retry phases=%+v want=%+v", stats, want) }
	empty, err := openLoopRetryPhaseTiming(nil, start)
	if err != nil || empty != ([3]openLoopRetryPhaseStats{}) { t.Fatalf("empty=%+v err=%v", empty, err) }
	for _, invalid := range []openLoopAttempt{
		{batch: openLoopBatch{round: -1}, startedAt: start},
		{batch: openLoopBatch{round: 100}, startedAt: start},
		{batch: openLoopBatch{round: 1}, startedAt: start.Add(-time.Millisecond)},
		{batch: openLoopBatch{round: 1}},
	} {
		if _, err := openLoopRetryPhaseTiming([]openLoopAttempt{invalid}, start); err == nil {
			t.Fatalf("invalid attempt accepted: %+v", invalid)
		}
	}
}

func TestOpenLoopSchedulerRetryOrderProfiles(t *testing.T) {
	for _, tc := range []struct{ name, drain, workload, sampling, pacing, readers string; valid bool }{
		{"completion", "fixed", "balanced", "baseline", "steady", "none", true},
		{"completion", "adaptive", "balanced", "baseline", "burst", "none", true},
		{"newest-first", "adaptive", "balanced", "baseline", "burst", "none", true},
		{"newest-first", "adaptive", "balanced", "baseline", "steady", "none", false},
		{"newest-first", "fixed", "balanced", "baseline", "burst", "none", false},
		{"newest-first", "adaptive", "skewed", "baseline", "burst", "none", false},
		{"newest-first", "adaptive", "balanced", "raised", "burst", "none", false},
		{"newest-first", "adaptive", "balanced", "baseline", "burst", "fresh", false},
		{"", "adaptive", "balanced", "baseline", "burst", "none", false},
		{"unknown", "adaptive", "balanced", "baseline", "burst", "none", false},
	} {
		if err := validateOpenLoopRetryOrder(tc.name,tc.drain,tc.workload,tc.sampling,tc.pacing,tc.readers); (err == nil) != tc.valid {
			t.Fatalf("profile=%+v err=%v", tc, err)
		}
	}
}

func TestOpenLoopSchedulerRetryOrder(t *testing.T) {
	start := time.Unix(100,0)
	work := []openLoopRetryWork{
		{batch: openLoopBatch{tenant: 0, round: 3, due: start}, events: []openLoopEvent{{EventID:"early"}}},
		{batch: openLoopBatch{tenant: 1, round: 99, due: start.Add(9*time.Second)}, events: []openLoopEvent{{EventID:"late1"},{EventID:"late2"}}},
		{batch: openLoopBatch{tenant: 2, round: 50, due: start.Add(4*time.Second)}, events: []openLoopEvent{{EventID:"middle"}}},
		{batch: openLoopBatch{tenant: 3, round: 99, due: start.Add(9*time.Second)}, events: []openLoopEvent{{EventID:"tie"}}},
	}
	orderOpenLoopRetries(work,"completion")
	if work[0].events[0].EventID!="early" || work[1].events[0].EventID!="late1" || work[2].events[0].EventID!="middle" || work[3].events[0].EventID!="tie" { t.Fatal("baseline order changed") }
	orderOpenLoopRetries(work,"newest-first")
	for i,id:=range []string{"late1","tie","middle","early"} {
		if work[i].events[0].EventID!=id { t.Fatalf("position %d: %+v",i,work[i]) }
	}
	if len(work[0].events)!=2 || work[0].events[1].EventID!="late2" || work[0].batch.tenant!=1 || work[0].batch.round!=99 { t.Fatal("retry work changed") }
	orderOpenLoopRetries(nil,"newest-first")
}

func TestOpenLoopSchedulerRetryProfiles(t *testing.T) {
	for _, tc := range []struct {
		name, drain, workload, sampling, pacing, readers string
		want time.Duration
		invalid bool
	}{
		{"unpaced","fixed","balanced","baseline","steady","none",0,false},
		{"unpaced","adaptive","balanced","baseline","burst","none",0,false},
		{"unpaced","adaptive","balanced","baseline","steady","fresh",0,false},
		{"paced","adaptive","balanced","baseline","burst","none",20*time.Millisecond,false},
		{"paced","adaptive","balanced","baseline","steady","none",0,true},
		{"paced","fixed","balanced","baseline","burst","none",0,true},
		{"paced","adaptive","skewed","baseline","burst","none",0,true},
		{"paced","adaptive","balanced","raised","burst","none",0,true},
		{"paced","adaptive","balanced","baseline","burst","fresh",0,true},
		{"","adaptive","balanced","baseline","burst","none",0,true},
	} {
		got,err:=openLoopRetryProfile(tc.name,tc.drain,tc.workload,tc.sampling,tc.pacing,tc.readers,"completion")
		if got!=tc.want || (err!=nil)!=tc.invalid { t.Fatalf("profile=%+v gap=%v err=%v",tc,got,err) }
	}
}

func TestOpenLoopSchedulerRetryProfileRejectsCombinedExperiments(t *testing.T) {
	if _,err:=openLoopRetryProfile("paced","adaptive","balanced","baseline","burst","none","newest-first");err==nil {
		t.Fatal("combined pacing and ordering experiment accepted")
	}
	if gap,err:=openLoopRetryProfile("unpaced","adaptive","balanced","baseline","burst","none","newest-first");err!=nil||gap!=0 {
		t.Fatalf("newest-first baseline changed: gap=%v err=%v",gap,err)
	}
}

func TestOpenLoopSchedulerPacedRetryDispatch(t *testing.T) {
	ctx:=context.Background()
	var sent []int
	var waits []time.Duration
	gap:=20*time.Millisecond
	err:=dispatchOpenLoopRetries(ctx,[]int{3,1,2},gap,
		func(_ context.Context,d time.Duration)error{waits=append(waits,d);return nil},
		func(_ context.Context,v int)error{sent=append(sent,v);return nil})
	if err!=nil || len(sent)!=3 || sent[0]!=3 || sent[1]!=1 || sent[2]!=2 || len(waits)!=2 || waits[0]!=gap || waits[1]!=gap {
		t.Fatalf("dispatch sent=%v waits=%v err=%v",sent,waits,err)
	}
	for _, values:=range [][]int{nil,{1}} {
		count,waitCount:=0,0
		err=dispatchOpenLoopRetries(ctx,values,gap,func(context.Context,time.Duration)error{waitCount++;return nil},func(context.Context,int)error{count++;return nil})
		if err!=nil || count!=len(values) || waitCount!=0 { t.Fatal("empty or single dispatch") }
	}
	cancelled,cancel:=context.WithCancel(ctx)
	cancel()
	count:=0
	err=dispatchOpenLoopRetries(cancelled,[]int{1,2},gap,openLoopWait,func(context.Context,int)error{count++;return nil})
	if err==nil||count!=0 { t.Fatal("cancelled retry was dispatched") }
	cancelled,cancel=context.WithCancel(ctx)
	defer cancel()
	err=dispatchOpenLoopRetries(cancelled,[]int{1,2},gap,func(context.Context,time.Duration)error{cancel();return cancelled.Err()},func(context.Context,int)error{count++;return nil})
	if err==nil||count!=1 { t.Fatal("dispatch continued after cancelled wait") }
}
