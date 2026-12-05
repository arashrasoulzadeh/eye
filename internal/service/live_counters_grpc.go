package service

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
)

// LiveCountersServer implements the Collector gRPC service's LiveCounters
// RPC by wrapping LiveCounterHub. Like QueryStreamServer, it embeds
// UnimplementedCollectorServer so it only needs to provide this one method.
type LiveCountersServer struct {
	eyev1.UnimplementedCollectorServer
	Hub *LiveCounterHub
	Query *QueryService
	PollInterval time.Duration
}

func (s *LiveCountersServer) LiveCounters(req *eyev1.LiveCountersRequest, stream eyev1.Collector_LiveCountersServer) error {
	return liveCounters(s.Hub, s.Query, s.PollInterval, req, stream)
}

// liveCounters is the shared implementation used by both LiveCountersServer
// (standalone, for unit tests) and QueryStreamServer (the combined type
// actually registered by server/cmd/server/main.go, since only one
// CollectorServer implementation can be registered per gRPC server).
func liveCounters(hub *LiveCounterHub, query *QueryService, interval time.Duration, req *eyev1.LiveCountersRequest, stream eyev1.Collector_LiveCountersServer) error {
	tenantID := req.GetTenantId()
	md, _ := metadata.FromIncomingContext(stream.Context())
	if modes := md.Get(LiveCounterModeKey); len(modes) != 0 {
		if len(modes) != 1 || modes[0] != LiveCounterCommittedMode || tenantID == "" || len(tenantID) > 512 {
			return status.Error(codes.InvalidArgument, "committed counters require one supported mode and a tenant")
		}
		return committedLiveCounters(query,interval,tenantID,stream)
	}
	if hub == nil { return status.Error(codes.Unavailable,"live counters unavailable") }

	// Subscribe before sending the snapshot so no Increment between the
	// snapshot read and the subscription call is ever missed.
	ch, unsubscribe := hub.Subscribe(tenantID)
	defer unsubscribe()

	if err := stream.Send(&eyev1.LiveCountersResponse{Count: hub.Snapshot(tenantID)}); err != nil {
		return err
	}

	ctx := stream.Context()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case count := <-ch:
			if err := stream.Send(&eyev1.LiveCountersResponse{Count: count}); err != nil {
				return err
			}
		}
	}
}

// Metadata negotiation leaves the generated protobuf wire contract and
// existing process-local subscribers unchanged. A missing acknowledgement
// means a client reached an older replica, not a committed counter.
const (
	LiveCounterModeKey = "eye-live-counter-mode"
	LiveCounterCommittedMode = "committed"
	LiveCounterAckKey = "eye-live-counter-mode-ack"
	LiveCounterCommittedAck = "committed-count-v1"
)

func committedLiveCounters(query *QueryService, interval time.Duration, tenantID string, stream eyev1.Collector_LiveCountersServer) error {
	if query == nil || query.DB == nil { return status.Error(codes.Unavailable,"committed counters unavailable") }
	ctx := stream.Context()
	read := func()(int64,error) {
		work,cancel:=context.WithTimeout(ctx,2*time.Second)
		defer cancel()
		count,err:=query.CountContext(work,EventFilter{TenantID:tenantID})
		if err!=nil { return 0,status.Error(codes.Unavailable,"committed counters unavailable") }
		return count,nil
	}
	previous,err:=read()
	if err!=nil { return err }
	if err:=stream.SendHeader(metadata.Pairs(LiveCounterAckKey,LiveCounterCommittedAck));err!=nil { return err }
	if err:=stream.Send(&eyev1.LiveCountersResponse{Count:previous});err!=nil { return err }
	if interval<=0 { interval=2*time.Second }
	ticker:=time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done(): return status.FromContextError(ctx.Err()).Err()
		case <-ticker.C:
			count,err:=read()
			if err!=nil { return err }
			if count==previous { continue }
			if err:=stream.Send(&eyev1.LiveCountersResponse{Count:count});err!=nil { return err }
			previous=count
		}
	}
}
