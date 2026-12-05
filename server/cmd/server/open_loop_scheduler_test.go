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
	err:=openLoopLookupWithBackoff(context.Background(),func()(int,http.Header,error){
		calls++
		if calls==1{return 429,http.Header{"Retry-After":[]string{"2"}},nil}
		return 200,nil,nil
	},func(_ context.Context,d time.Duration)error{waits=append(waits,d);return nil})
	if err!=nil||calls!=2||len(waits)!=2||waits[0]!=25*time.Millisecond||waits[1]<1900*time.Millisecond{t.Fatalf("receipt backoff calls=%d waits=%v err=%v",calls,waits,err)}
}

func TestOpenLoopSchedulerReceiptBackoffBounded(t *testing.T) {
	calls:=0
	err:=openLoopLookupWithBackoff(context.Background(),func()(int,http.Header,error){
		calls++;return 429,nil,nil
	},func(context.Context,time.Duration)error{return nil})
	if err==nil||calls!=3{t.Fatalf("receipt limit calls=%d err=%v",calls,err)}
	ctx,cancel:=context.WithCancel(context.Background());cancel()
	calls=0
	err=openLoopLookupWithBackoff(ctx,func()(int,http.Header,error){
		calls++;return 200,nil,nil
	},openLoopWait)
	if err==nil||calls!=0{t.Fatalf("receipt cancellation calls=%d err=%v",calls,err)}
}
