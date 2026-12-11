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
