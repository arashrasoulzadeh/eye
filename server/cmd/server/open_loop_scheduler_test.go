package main

import (
	"context"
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
