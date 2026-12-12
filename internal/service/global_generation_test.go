package service

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func generationModel() *GlobalGRU {
	return &GlobalGRU{
		Vocab: []string{"navigation", "other"}, EmbeddingSize: 1, HiddenSize: 1, Context: 128,
		Embedding: make([]float64, 10),
		Layers: []GlobalGRULayer{{WeightIH: make([]float64, 3), WeightHH: make([]float64, 3), BiasIH: make([]float64, 3), BiasHH: make([]float64, 3)}},
		OutputWeight: []float64{0, 0}, OutputBias: []float64{0, 2},
	}
}

func TestGRUGenerateReproducibleAndBounded(t *testing.T) {
	g := generationModel()
	req := GlobalGenerationRequest{Events: []string{"navigation"}, Steps: 8, GapBucket: 1, Seed: 42}
	first, err := g.Generate(context.Background(), req)
	if err != nil { t.Fatal(err) }
	second, err := g.Generate(context.Background(), req)
	if err != nil || len(first) != req.Steps || !reflect.DeepEqual(first, second) {
		t.Fatalf("generated path is not bounded/reproducible: %+v %+v %v", first, second, err)
	}
	for _, event := range first {
		want := 1 / (1 + math.Exp(-2))
		if event.Event == "navigation" { want = 1 - want } else if event.Event != "other" { t.Fatalf("unknown event: %+v", event) }
		if math.Abs(event.Probability-want) > 1e-8 { t.Fatalf("invalid probability: %+v", event) }
	}
	if len(req.Events) != 1 || req.Events[0] != "navigation" { t.Fatal("input modified") }
}

func TestGRUGenerateRejectsInvalidInputAndCancellation(t *testing.T) {
	g := generationModel()
	for _, req := range []GlobalGenerationRequest{
		{Events: []string{"navigation"}, Steps: 9, GapBucket: 1},
		{Events: []string{"navigation"}, Steps: 0, GapBucket: 1},
		{Events: []string{"raw-private-event"}, Steps: 2, GapBucket: 1},
		{Events: []string{"navigation"}, Steps: 2, GapBucket: 4},
		{Events: make([]string, 17), Steps: 2, GapBucket: 1},
		{Steps: 2, GapBucket: 1},
	} {
		if _, err := g.Generate(context.Background(), req); !errors.Is(err, ErrInvalidGeneration) { t.Fatalf("accepted invalid request: %+v, %v", req, err) }
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := g.Generate(ctx, GlobalGenerationRequest{Events: []string{"navigation"}, Steps: 1, GapBucket: 0}); !errors.Is(err, context.Canceled) { t.Fatalf("cancellation ignored: %v", err) }
}
