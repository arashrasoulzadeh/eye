"""CPU GRU training and portable inference weights (PyTorch reset/update/new gate order)."""
import random

CONTEXT = 128
EMBEDDING = 64
HIDDEN = 64
LAYERS = 3
MAX_EXAMPLES = 50000


def encode(vocab, events, gaps):
    ids = {event: i for i, event in enumerate(vocab)}
    unknown = ids["other"]
    return [5 * ids.get(event, unknown) + (int(gaps[i-1]) if i and i-1 < len(gaps) else 4)
            for i, event in enumerate(events)]


def examples(rows, vocab, limit=MAX_EXAMPLES):
    ids = {event: i for i, event in enumerate(vocab)}
    x, y = [], []
    rng = random.Random(42)
    seen = 0
    for sequence, _, _, _, gaps in rows:
        tokens = encode(vocab, sequence, gaps)
        for i in range(1, len(tokens)):
            seen += 1
            index = len(x) if len(x) < limit else rng.randrange(seen)
            if index >= limit:
                continue
            context = tokens[max(0, i-CONTEXT):i]
            target = ids.get(sequence[i], -1)
            if index == len(x):
                x.append(context)
                y.append(target)
            else:
                x[index], y[index] = context, target
    return x, y


def make_model(vocab, embedding=EMBEDDING, hidden=HIDDEN, layers=LAYERS):
    import torch
    from torch import nn

    class Predictor(nn.Module):
        def __init__(self):
            super().__init__()
            self.embedding = nn.Embedding(len(vocab)*5, embedding)
            self.gru = nn.GRU(embedding, hidden, layers, batch_first=True,
                              dropout=.15 if layers > 1 else 0)
            self.head = nn.Linear(hidden, len(vocab))

        def forward(self, tokens, lengths):
            states, _ = self.gru(self.embedding(tokens))
            return self.head(states[torch.arange(len(tokens)), lengths-1])

    return Predictor()


def batches(x, y, order, batch_size=128):
    import torch
    for start in range(0, len(order), batch_size):
        indices = order[start:start+batch_size]
        lengths = torch.tensor([len(x[i]) for i in indices])
        tokens = torch.tensor([x[i]+[0]*(int(lengths.max())-len(x[i])) for i in indices])
        yield tokens, lengths, torch.tensor([y[i] for i in indices])


def export_model(model, vocab):
    def flat(tensor):
        return [round(float(v), 9) for v in tensor.detach().reshape(-1).tolist()]
    return {"vocab": vocab, "embedding_size": model.embedding.embedding_dim,
            "hidden_size": model.gru.hidden_size, "context": CONTEXT,
            "embedding": flat(model.embedding.weight),
            "layers": [{name: flat(getattr(model.gru, name+"_l"+str(i)))
                        for name in ("weight_ih", "weight_hh", "bias_ih", "bias_hh")}
                       for i in range(model.gru.num_layers)],
            "output_weight": flat(model.head.weight), "output_bias": flat(model.head.bias)}


def fit_gru(rows, epochs, seed=42):
    import torch
    from torch import nn
    torch.set_num_threads(2)
    torch.manual_seed(seed)
    vocab = sorted({"other"} | {e for sequence, *_ in rows for e in sequence})
    if len(vocab) < 2:
        raise ValueError("GRU training needs at least two vocabulary events")
    x, y = examples(rows, vocab)
    if not x:
        raise ValueError("GRU training needs event transitions")
    model = make_model(vocab)
    optimizer = torch.optim.AdamW(model.parameters(), lr=.001)
    best, patience, weights = float("inf"), 0, None
    for epoch in range(epochs):
        model.train()
        total = 0.
        for tokens, lengths, targets in batches(x, y, torch.randperm(len(x)).tolist()):
            optimizer.zero_grad()
            loss = nn.functional.cross_entropy(model(tokens, lengths), targets)
            loss.backward()
            nn.utils.clip_grad_norm_(model.parameters(), 1.)
            optimizer.step()
            total += loss.item()*len(targets)
        loss = total/len(x)
        print(f"GRU epoch {epoch+1}/{epochs}: training loss {loss:.5f}", flush=True)
        if loss < best - 1e-4:
            best, patience, weights = loss, 0, export_model(model, vocab)
        else:
            patience += 1
            if patience >= 5:
                break
    return weights


def load_model(artifact):
    import torch
    vocab = artifact["vocab"]
    model = make_model(vocab, artifact["embedding_size"], artifact["hidden_size"], len(artifact["layers"]))
    state = {"embedding.weight": artifact["embedding"], "head.weight": artifact["output_weight"],
             "head.bias": artifact["output_bias"]}
    for i, layer in enumerate(artifact["layers"]):
        for name, value in layer.items():
            state[f"gru.{name}_l{i}"] = value
    model.load_state_dict({name: torch.tensor(state[name]).reshape(value.shape)
                           for name, value in model.state_dict().items()})
    return model.eval()


def predict(model, vocab, events, gaps):
    import torch
    tokens = encode(vocab, events, gaps)[-CONTEXT:]
    with torch.no_grad():
        return model(torch.tensor([tokens]), torch.tensor([len(tokens)])).softmax(-1)[0].tolist()


def evaluate_gru_metrics(artifact, rows):
    """Report quality over the same bounded deterministic holdout sample.

    Unknown targets are misses for top-k and calibration, but excluded from
    the conditional negative log likelihood because the model cannot emit them.
    """
    import torch
    model = load_model(artifact)
    x, y = examples(rows, artifact["vocab"])
    if not x:
        raise ValueError("Holdout needs event transitions")
    hits = top3_hits = known = 0
    nll = confidence_sum = 0.0
    bin_counts = [0] * 10
    bin_confidence = [0.0] * 10
    bin_hits = [0] * 10
    with torch.no_grad():
        for tokens, lengths, targets in batches(x, y, list(range(len(x)))):
            logits = model(tokens, lengths)
            log_probs = logits.log_softmax(-1)
            confidence, predictions = log_probs.exp().max(-1)
            correct = predictions == targets
            hits += correct.sum().item()
            # Stable tie ordering agrees with argmax and the Go vocabulary order.
            top = logits.argsort(dim=-1, descending=True, stable=True)[:, :min(3, logits.shape[-1])]
            top3_hits += (top == targets[:, None]).any(-1).sum().item()
            mask = targets >= 0
            known += mask.sum().item()
            nll -= log_probs[mask, targets[mask]].sum().item()
            for probability, hit in zip(confidence.tolist(), correct.tolist()):
                bucket = min(9, int(probability * 10))
                bin_counts[bucket] += 1
                bin_confidence[bucket] += probability
                bin_hits[bucket] += int(hit)
                confidence_sum += probability
    count = len(x)
    return {
        "held_out_transitions": count,
        "known_target_transitions": known,
        "next_event_accuracy": hits / count,
        "next_event_top3_accuracy": top3_hits / count,
        "known_target_fraction": known / count,
        "known_target_nll": nll / known if known else None,
        "mean_next_event_confidence": confidence_sum / count,
        "next_event_ece": sum(abs(c-h) for c, h in zip(bin_confidence, bin_hits)) / count,
    }


def evaluate_gru(artifact, rows):
    return evaluate_gru_metrics(artifact, rows)["next_event_accuracy"]
