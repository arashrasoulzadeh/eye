"""CPU GRU training and portable inference weights (PyTorch reset/update/new gate order)."""
import hashlib
import random

CONTEXT = 128
EMBEDDING = 64
HIDDEN = 64
LAYERS = 3
MAX_EXAMPLES = 50000
MIN_TARGET_ROWS = 20


def encode(vocab, events, gaps):
    ids = {event: i for i, event in enumerate(vocab)}
    unknown = ids["other"]
    return [5 * ids.get(event, unknown) + (int(gaps[i-1]) if i and i-1 < len(gaps) else 4)
            for i, event in enumerate(events)]


def examples(rows, vocab, limit=MAX_EXAMPLES, *, target_metadata=None, sample_seed=42):
    """Optionally collect target names and row indices in the same reservoir."""
    ids = {event: i for i, event in enumerate(vocab)}
    x, y = [], []
    rng = random.Random(sample_seed)
    seen = 0
    if target_metadata is not None:
        target_metadata.clear()
    for row_index, (sequence, _, _, _, gaps) in enumerate(rows):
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
                if target_metadata is not None:
                    target_metadata.append((sequence[i], row_index))
            else:
                x[index], y[index] = context, target
                if target_metadata is not None:
                    target_metadata[index] = (sequence[i], row_index)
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


def split_validation_rows(rows, *, include_singletons=False):
    """Reserve deterministic sequence groups from training, never the final holdout.

    Outcome validation can include singleton sessions, which have no next-event
    targets but can carry a return label.
    """
    groups = {row[0] for row in rows if include_singletons or len(row[0]) > 1}
    if len(groups) < 5:
        return rows, []
    ordered = sorted(groups, key=lambda sequence: hashlib.sha256(repr(sequence).encode()).digest())
    validation_groups = set(ordered[:len(ordered) // 5])
    return ([row for row in rows if row[0] not in validation_groups],
            [row for row in rows if row[0] in validation_groups])


def _vocabulary(rows):
    return sorted({"other"} | {event for sequence, *_ in rows for event in sequence})


def fit_gru(rows, epochs, seed=42):
    training, validation = split_validation_rows(rows)
    vx, vy = examples(validation, _vocabulary(training))
    if vx and any(target >= 0 for target in vy):
        print(f"GRU checkpoint validation: {len(validation)} sessions, {len(vx)} transitions", flush=True)
        _, selected_epochs = _fit_gru(training, epochs, seed, validation=(vx, vy))
        # The final holdout is not passed to either stage. Reinitialize from
        # the same seed and make every training row eligible for the existing
        # bounded sample, including the rows reserved for epoch selection.
        print(f"GRU refit: {len(rows)} training sessions, {selected_epochs} selected epochs", flush=True)
        weights, _ = _fit_gru(rows, selected_epochs, seed, fixed_epochs=True)
    else:
        print("GRU checkpoint validation unavailable or without known targets; selecting by training loss", flush=True)
        weights, _ = _fit_gru(rows, epochs, seed)
    return weights


def _fit_gru(rows, epochs, seed, *, validation=None, fixed_epochs=False):
    import torch
    from torch import nn
    torch.set_num_threads(2)
    torch.manual_seed(seed)
    vocab = _vocabulary(rows)
    if len(vocab) < 2:
        raise ValueError("GRU training needs at least two vocabulary events")
    x, y = examples(rows, vocab, limit=MAX_EXAMPLES)
    if not x:
        raise ValueError("GRU training needs event transitions")
    model = make_model(vocab)
    optimizer = torch.optim.AdamW(model.parameters(), lr=.001)
    best, patience, weights, selected_epochs = None, 0, None, 0
    # When independent validation chooses the epoch budget (or that budget
    # is being refit), expose the model to a fresh bounded reservoir each epoch.
    # The loss-only fallback deliberately keeps a fixed sample so its
    # training-loss checkpoint scores remain comparable. Evaluation retains
    # the original sample seed and never sees these training reservoirs.
    refresh_samples = ((validation is not None or fixed_epochs)
                       and sum(max(0, len(row[0]) - 1) for row in rows) > MAX_EXAMPLES)
    for epoch in range(epochs):
        if epoch and refresh_samples:
            x, y = examples(rows, vocab, limit=MAX_EXAMPLES, sample_seed=42 + epoch)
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
        stage = "refit" if fixed_epochs else "epoch"
        print(f"GRU {stage} {epoch+1}/{epochs}: training loss {loss:.5f}", flush=True)
        if fixed_epochs:
            continue
        if validation is not None:
            metrics = _evaluate_model_metrics(model, *validation)
            nll = metrics["known_target_nll"]
            score = (-metrics["next_event_accuracy"], nll if nll is not None else float("inf"))
            print(f"GRU validation accuracy {-score[0]:.5f}, known-target NLL {score[1]:.5f}", flush=True)
            improved = best is None or score < best
        else:
            score = loss
            improved = best is None or score < best - 1e-4
        if improved:
            best, patience, selected_epochs = score, 0, epoch+1
            # Only the small-data fallback needs to retain checkpoint weights.
            if validation is None:
                weights = export_model(model, vocab)
        else:
            patience += 1
            if patience >= 5:
                break
    if fixed_epochs:
        return export_model(model, vocab), epochs
    return weights, selected_epochs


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


def evaluate_gru_metrics(artifact, rows, *, target_diagnostics=False):
    """Report quality over the same bounded deterministic holdout sample.

    Unknown targets are misses for top-k and calibration, but excluded from
    the conditional negative log likelihood because the model cannot emit them.
    """
    model = load_model(artifact)
    metadata = [] if target_diagnostics else None
    x, y = examples(rows, artifact["vocab"], target_metadata=metadata)
    if not x:
        raise ValueError("Holdout needs event transitions")
    return _evaluate_model_metrics(model, x, y, target_metadata=metadata)


def _evaluate_model_metrics(model, x, y, *, target_metadata=None):
    import torch
    model.eval()
    hits = top3_hits = known = 0
    nll = confidence_sum = 0.0
    bin_counts = [0] * 10
    bin_confidence = [0.0] * 10
    bin_hits = [0] * 10
    target_groups = {}
    offset = 0
    with torch.no_grad():
        for tokens, lengths, targets in batches(x, y, list(range(len(x)))):
            logits = model(tokens, lengths)
            log_probs = logits.log_softmax(-1)
            confidence, predictions = log_probs.exp().max(-1)
            correct = predictions == targets
            hits += correct.sum().item()
            # Stable tie ordering agrees with argmax and the Go vocabulary order.
            top = logits.argsort(dim=-1, descending=True, stable=True)[:, :min(3, logits.shape[-1])]
            top3_correct = (top == targets[:, None]).any(-1)
            top3_hits += top3_correct.sum().item()
            mask = targets >= 0
            known += mask.sum().item()
            nll -= log_probs[mask, targets[mask]].sum().item()
            for probability, hit in zip(confidence.tolist(), correct.tolist()):
                bucket = min(9, int(probability * 10))
                bin_counts[bucket] += 1
                bin_confidence[bucket] += probability
                bin_hits[bucket] += int(hit)
                confidence_sum += probability
            if target_metadata is not None:
                for (event, row), is_known, hit, top3_hit in zip(
                        target_metadata[offset:offset+len(targets)], mask.tolist(),
                        correct.tolist(), top3_correct.tolist()):
                    group = target_groups.setdefault(event, {"transitions": 0, "input_rows": set(),
                                                             "known_targets": 0, "top1_hits": 0, "top3_hits": 0})
                    group["transitions"] += 1
                    group["input_rows"].add(row)
                    group["known_targets"] += int(is_known)
                    group["top1_hits"] += int(hit)
                    group["top3_hits"] += int(top3_hit)
                offset += len(targets)
    count = len(x)
    metrics = {
        "held_out_transitions": count,
        "known_target_transitions": known,
        "next_event_accuracy": hits / count,
        "next_event_top3_accuracy": top3_hits / count,
        "known_target_fraction": known / count,
        "known_target_nll": nll / known if known else None,
        "mean_next_event_confidence": confidence_sum / count,
        "next_event_ece": sum(abs(c-h) for c, h in zip(bin_confidence, bin_hits)) / count,
    }
    if target_metadata is not None:
        # Suppress groups supported by too few input rows; repeated transitions
        # in one session row cannot satisfy the threshold by themselves.
        metrics["target_metrics"] = {
            event: {**group, "input_rows": len(group["input_rows"])}
            for event, group in target_groups.items() if len(group["input_rows"]) >= MIN_TARGET_ROWS
        }
    return metrics


def evaluate_gru(artifact, rows):
    return evaluate_gru_metrics(artifact, rows)["next_event_accuracy"]
