package service

import (
    "fmt"
    "math"
    "strconv"
)

// GlobalGRU stores portable PyTorch weights, without a Python runtime or lookup table.
type GlobalGRU struct {
    Vocab []string `json:"vocab"`
    EmbeddingSize int `json:"embedding_size"`
    HiddenSize int `json:"hidden_size"`
    Context int `json:"context"`
    Embedding []float64 `json:"embedding"`
    Layers []GlobalGRULayer `json:"layers"`
    OutputWeight []float64 `json:"output_weight"`
    OutputBias []float64 `json:"output_bias"`
}

type GlobalGRULayer struct {
    WeightIH []float64 `json:"weight_ih"`
    WeightHH []float64 `json:"weight_hh"`
    BiasIH []float64 `json:"bias_ih"`
    BiasHH []float64 `json:"bias_hh"`
}

func (g *GlobalGRU) Validate() error {
    if g == nil || len(g.Vocab)<2 || len(g.Vocab)>512 || g.EmbeddingSize<1 || g.EmbeddingSize>128 ||
        g.HiddenSize<1 || g.HiddenSize>128 || g.Context<1 || g.Context>128 || len(g.Layers)<1 || len(g.Layers)>3 {
        return fmt.Errorf("invalid GRU dimensions")
    }
    seen:=map[string]bool{}
    for _,v:=range g.Vocab {
        if v=="" || seen[v] || !globalEventTags[v] && v!="navigation" && v!="engagement" && v!="cart_add" && v!="error" && v!="other" {return fmt.Errorf("invalid GRU vocabulary")}
        seen[v]=true
    }
    if !seen["other"] {return fmt.Errorf("missing unknown event")}
    valid:=func(values []float64, n int) bool {
        if len(values)!=n {return false}
        for _,v:=range values {if math.IsNaN(v)||math.IsInf(v,0)||math.Abs(v)>1000{return false}}
        return true
    }
    h,e,v:=g.HiddenSize,g.EmbeddingSize,len(g.Vocab)
    if !valid(g.Embedding,v*5*e)||!valid(g.OutputWeight,v*h)||!valid(g.OutputBias,v) {return fmt.Errorf("invalid GRU embedding or output")}
    for i,l:=range g.Layers {
        input:=h
        if i==0 {input=e}
        if !valid(l.WeightIH,3*h*input)||!valid(l.WeightHH,3*h*h)||!valid(l.BiasIH,3*h)||!valid(l.BiasHH,3*h) {
            return fmt.Errorf("invalid GRU layer %d",i)
        }
    }
    return nil
}

func gruDot(w,x []float64) float64 {
    var sum float64
    for i,v:=range x {sum+=w[i]*v}
    return sum
}

func gruSigmoid(x float64) float64 {return 1/(1+math.Exp(-x))}

// Predict returns the most likely next normalized event and its softmax probability.
// The caller validates weights once at installation/scoring boundaries.
func (g *GlobalGRU) Predict(events,gaps []string) (string,float64) {
    probs := g.distribution(events,gaps)
    if len(probs)==0 {return "",0}
    best:=0
    for i,p:=range probs {if p>probs[best] {best=i}}
    return g.Vocab[best],probs[best]
}

func (g *GlobalGRU) distribution(events,gaps []string) []float64 {
    if len(events)==0 {return nil}
    ids:=make(map[string]int,len(g.Vocab))
    for i,v:=range g.Vocab {ids[v]=i}
    h,e:=g.HiddenSize,g.EmbeddingSize
    states:=make([][]float64,len(g.Layers))
    scratch:=make([][]float64,len(g.Layers))
    for i:=range states {states[i]=make([]float64,h);scratch[i]=make([]float64,h)}
    start:=max(0,len(events)-g.Context)
    for t:=start;t<len(events);t++ {
        id,ok:=ids[events[t]]
        if !ok {id=ids["other"]}
        gap:=4
        if t>0 && t-1<len(gaps) {if n,err:=strconv.Atoi(gaps[t-1]);err==nil&&n>=0&&n<4 {gap=n}}
        offset:=(id*5+gap)*e
        x:=g.Embedding[offset:offset+e]
        for k,l:=range g.Layers {
            old,next:=states[k],scratch[k]
            d:=len(x)
            for j:=0;j<h;j++ {
                input:=func(row int)float64{return l.BiasIH[row]+gruDot(l.WeightIH[row*d:(row+1)*d],x)}
                recurrent:=func(row int)float64{return l.BiasHH[row]+gruDot(l.WeightHH[row*h:(row+1)*h],old)}
                r:=gruSigmoid(input(j)+recurrent(j))
                z:=gruSigmoid(input(h+j)+recurrent(h+j))
                n:=math.Tanh(input(2*h+j)+r*recurrent(2*h+j))
                next[j]=(1-z)*n+z*old[j]
            }
            states[k],scratch[k]=next,old
            x=next
        }
    }
    last:=states[len(states)-1]
    logits:=make([]float64,len(g.Vocab))
    best:=0
    for i:=range logits {
        logits[i]=g.OutputBias[i]+gruDot(g.OutputWeight[i*h:(i+1)*h],last)
        if logits[i]>logits[best] {best=i}
    }
    var sum float64
    maximum:=logits[best]
    for i,v:=range logits {logits[i]=math.Exp(v-maximum);sum+=logits[i]}
    for i:=range logits {logits[i]/=sum}
    return logits
}
