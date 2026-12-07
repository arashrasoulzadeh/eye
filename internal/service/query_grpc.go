package service

import (
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	eyev1 "github.com/arashrasoulzadeh/eye/gen/go/eyev1"
)

// QueryStreamServer implements the Collector gRPC service's QueryStream RPC
// by wrapping QueryService. It embeds UnimplementedCollectorServer so it
// only needs to provide QueryStream — CreateSession/Ingest/IngestStream are
// served by the separate collector binary (server/cmd/collector), which has
// no DB access; this server process owns the DB-backed QueryService instead,
// so QueryStream lives here.
type QueryStreamServer struct {
	eyev1.UnimplementedCollectorServer
	Svc *QueryService
	// PageSize is the default number of events sent per stream message when
	// the request doesn't specify one.
	PageSize int
	// Hub, if set, also serves the LiveCounters RPC (see live_counters_grpc.go)
	// from this same registered server instance — a process can only
	// register one implementation of the Collector service per gRPC server.
	Hub *LiveCounterHub
	LiveCounterPollInterval time.Duration
}

func (s *QueryStreamServer) LiveCounters(req *eyev1.LiveCountersRequest, stream eyev1.Collector_LiveCountersServer) error {
	return liveCounters(s.Hub, s.Svc, s.LiveCounterPollInterval, req, stream)
}

// Query resume metadata uses an exclusive (client_ts, event_id) checkpoint.
// The binary metadata key preserves arbitrary event IDs on the wire. The
// acknowledgement lets clients reject an old replica that ignores metadata.
const MaxQueryPageSize = 1000

const (
	QueryResumeTimestampKey = "eye-query-after-client-ts"
	QueryResumeEventIDKey = "eye-query-after-event-id-bin"
	QueryResumeAckKey = "eye-query-resume"
	QueryResumeVersion = "v1"
)

func (s *QueryStreamServer) QueryStream(req *eyev1.QueryStreamRequest, stream eyev1.Collector_QueryStreamServer) error {
	pageSize := int(req.GetPageSize())
	if pageSize < 0 || pageSize > MaxQueryPageSize {
		return status.Error(codes.InvalidArgument, "page size must be between 0 and 1000")
	}
	if pageSize <= 0 {
		pageSize = s.PageSize
	}
	if pageSize <= 0 {
		pageSize = 100
	}

	if pageSize > MaxQueryPageSize {
		pageSize = MaxQueryPageSize
	}

	filter := EventFilter{
		TenantID:     req.GetTenantId(),
		SessionID:    req.GetSessionId(),
		EventName:    req.GetEventName(),
		DimsContains: req.GetDimsContains(),
	}
	if req.GetFromTs() != 0 {
		v := req.GetFromTs()
		filter.FromTS = &v
	}
	if req.GetToTs() != 0 {
		v := req.GetToTs()
		filter.ToTS = &v
	}

	ctx := stream.Context()
	md, _ := metadata.FromIncomingContext(ctx)
	timestamps, ids := md.Get(QueryResumeTimestampKey), md.Get(QueryResumeEventIDKey)
	if len(timestamps) != 0 || len(ids) != 0 {
		if len(timestamps) != 1 || len(ids) != 1 || ids[0] == "" || len(ids[0]) > 4096 || filter.TenantID == "" {
			return status.Error(codes.InvalidArgument, "resume requires one timestamp, one event ID and a tenant filter")
		}
		ts, err := strconv.ParseInt(timestamps[0], 10, 64)
		if err != nil {
			return status.Error(codes.InvalidArgument, "invalid resume timestamp")
		}
		filter.AfterClientTS, filter.AfterEventID = &ts, ids[0]
		if err := stream.SendHeader(metadata.Pairs(QueryResumeAckKey, QueryResumeVersion)); err != nil {
			return err
		}
	}
	// Never reuse cached pages across streaming requests. Advance by the
	// last returned timestamp and event ID, not an offset that shifts when
	// earlier events are inserted or erased. This is not a snapshot: events
	// committed at or before the cursor during a stream require a new query.
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		events, err := s.Svc.FilterFreshContext(ctx, filter, pageSize, 0)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		pbEvents := make([]*eyev1.Event, 0, len(events))
		for _, e := range events {
			pbEvents = append(pbEvents, &eyev1.Event{
				EventId:       e.EventID,
				EventName:     e.EventName,
				ClientTs:      e.ClientTS,
				Payload:       []byte(e.Payload),
				SessionId:     e.SessionID,
				Source:        e.Source,
				IsAggregated:  e.IsAggregated,
				AggregationId: e.AggregationID,
			})
		}
		if err := stream.Send(&eyev1.QueryStreamResponse{Events: pbEvents}); err != nil {
			return err
		}
		if len(events) < pageSize {
			return nil
		}
		last := events[len(events)-1]
		filter.AfterClientTS = &last.ClientTS
		filter.AfterEventID = last.EventID
	}
}
