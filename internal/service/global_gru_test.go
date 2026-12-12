package service

import (
    "math"
    "encoding/json"
    "os"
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

func TestGlobalGRUPythonParity(t *testing.T) {
    path := os.Getenv("EYE_GRU_PARITY_FIXTURE")
    if path == "" { t.Skip("Python parity fixture not supplied") }
    data,err:=os.ReadFile(path)
    if err!=nil {t.Fatal(err)}
    var fixture struct {
        GRU *GlobalGRU `json:"gru"`
        Events []string `json:"events"`
        Gaps []string `json:"gaps"`
        Next string `json:"next"`
        Probability float64 `json:"probability"`
    }
    if err:=json.Unmarshal(data,&fixture);err!=nil {t.Fatal(err)}
    if err:=fixture.GRU.Validate();err!=nil {t.Fatal(err)}
    next,p:=fixture.GRU.Predict(fixture.Events,fixture.Gaps)
    if next!=fixture.Next || math.Abs(p-fixture.Probability)>1e-5 {
        t.Fatalf("Go=%s %.8f, Python=%s %.8f",next,p,fixture.Next,fixture.Probability)
    }
}
