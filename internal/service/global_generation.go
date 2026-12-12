package service

import (
	"context"
	"errors"
	"math/rand"
	"strconv"
)

var (
	ErrInvalidGeneration = errors.New("invalid generation input")
	ErrGenerationUnavailable = errors.New("installed GRU unavailable")
	ErrGenerationBusy = errors.New("generation busy")
)

type GlobalGenerationRequest struct {
	Events []string `json:"events"`
	Steps int `json:"steps"`
	GapBucket int `json:"gap_bucket"`
	Seed int64 `json:"seed"`
}

type GlobalGeneratedEvent struct {
	Event string `json:"event"`
	Probability float64 `json:"probability"`
}

type GlobalGenerationResult struct {
	Version string `json:"version"`
	Events []GlobalGeneratedEvent `json:"events"`
	GapBucket int `json:"gap_bucket"`
	Seed int64 `json:"seed"`
}

// Only one interactive generation request per process; no background writes.
var generationSlot = make(chan struct{}, 1)

func (s *UserIntelligenceService) GenerateGlobalJourney(ctx context.Context, req GlobalGenerationRequest) (GlobalGenerationResult, error) {
	if err := ctx.Err(); err != nil { return GlobalGenerationResult{}, err }
	select {
	case generationSlot <- struct{}{}:
		defer func(){ <-generationSlot }()
	default:
		return GlobalGenerationResult{}, ErrGenerationBusy
	}
	bundle, err := cachedGlobalBundle(ctx, s)
	if err != nil || bundle.Schema != 2 || bundle.Version == "" { return GlobalGenerationResult{}, ErrGenerationUnavailable }
	events, err := bundle.GRU.Generate(ctx, req)
	if err != nil { return GlobalGenerationResult{}, err }
	return GlobalGenerationResult{Version:bundle.Version, Events:events, GapBucket:req.GapBucket, Seed:req.Seed}, nil
}

// Generate samples the installed model autoregressively at temperature 1.
// The chosen bucket is an explicit assumption for every transition, including
// the supplied synthetic prefix. There is no learned end-of-session token.
func (g *GlobalGRU) Generate(ctx context.Context, req GlobalGenerationRequest) ([]GlobalGeneratedEvent, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if len(req.Events)<1 || len(req.Events)>16 || req.Steps<1 || req.Steps>8 || req.GapBucket<0 || req.GapBucket>3 || req.Seed<0 || req.Seed>2147483647 {
		return nil, ErrInvalidGeneration
	}
	if err := g.Validate(); err != nil { return nil, ErrGenerationUnavailable }
	vocab := make(map[string]bool,len(g.Vocab))
	for _, event := range g.Vocab { vocab[event]=true }
	for _, event := range req.Events { if !vocab[event] { return nil, ErrInvalidGeneration } }
	events := append([]string(nil), req.Events...)
	gaps := make([]string,len(events)-1)
	gap := strconv.Itoa(req.GapBucket)
	for i:=range gaps {gaps[i]=gap}
	rng := rand.New(rand.NewSource(req.Seed))
	result := make([]GlobalGeneratedEvent,0,req.Steps)
	for i:=0;i<req.Steps;i++ {
		if err:=ctx.Err();err!=nil {return nil,err}
		probs := g.distribution(events,gaps)
		draw:=rng.Float64()
		index:=len(probs)-1
		for j,p:=range probs {draw-=p;if draw<0 {index=j;break}}
		event:=g.Vocab[index]
		result=append(result,GlobalGeneratedEvent{Event:event,Probability:probs[index]})
		events=append(events,event)
		gaps=append(gaps,gap)
	}
	if err:=ctx.Err();err!=nil {return nil,err}
	return result,nil
}
