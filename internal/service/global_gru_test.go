package service

import (
    "math"
    "testing"
)

func TestGlobalGRUWeights(t *testing.T) {
    // One-dimensional, one-layer hand-computed GRU: update/reset gates .5,
    // candidate tanh(1), resulting hidden state .5*tanh(1).
    g := &GlobalGRU{
        Vocab: []string{"navigation", "other"},
        EmbeddingSize: 1, HiddenSize: 1, Context: 128,
        Embedding: make([]float64, 10),
        Layers: []GlobalGRULayer{{WeightIH: []float64{0,0,0}, WeightHH: []float64{0,0,0}, BiasIH: []float64{0,0,1}, BiasHH: []float64{0,0,0}}},
        OutputWeight: []float64{0,1}, OutputBias: []float64{0,0},
    }
    if err := g.Validate(); err != nil { t.Fatal(err) }
    next, p := g.Predict([]string{"navigation"}, nil)
    want := 1/(1+math.Exp(-.5*math.Tanh(1)))
    if next != "other" || math.Abs(p-want)>1e-8 { t.Fatalf("got %s %g, want other %g",next,p,want) }
    g.Layers[0].WeightIH = nil
    if g.Validate()==nil {t.Fatal("accepted invalid weights")}
}
