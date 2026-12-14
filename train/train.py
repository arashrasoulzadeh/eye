"""Build a global bundle from reviewed Eye CSV exports."""
import argparse
from collections import Counter, defaultdict
import csv
import hashlib
import json
from pathlib import Path
import sys

if __package__:
    from .gru import fit_gru, evaluate_gru, evaluate_gru_metrics, examples
else:
    from gru import fit_gru, evaluate_gru, evaluate_gru_metrics, examples

HEADER = ["schema_version", "event_sequence", "time_gap_buckets", "purchased",
          "returned_within_7d", "prior_visits"]


def load_batches(folder):
    batches = {}
    catalog = Path(__file__).resolve().parents[1] / "internal/service/global_tags.go"
    allowed = set(catalog.read_text().split('"event": strings.Fields(`')[1].split("`")[0].split())
    allowed.update(("navigation", "engagement", "cart_add", "error", "other"))
    for path in sorted(folder.rglob("*.csv")):
        with path.open(newline="", encoding="utf-8") as handle:
            reader = csv.reader(handle)
            if next(reader, None) != HEADER:
                print(f"Skipping {path}: not a supported training CSV", file=sys.stderr)
                continue
            rows = []
            for version, events, gaps, purchase, returned, visits in reader:
                sequence = tuple(events.split("|"))
                gap_values = gaps.split("|") if gaps else []
                if (version != "1" or any(e not in allowed for e in sequence)
                        or len(gap_values) != len(sequence) - 1
                        or any(gap not in ("0", "1", "2", "3") for gap in gap_values)
                        or purchase not in ("", "0", "1") or returned not in ("", "0", "1")
                        or visits not in ("", "0", "1", "2", "3", "4", "5")):
                    raise ValueError(f"{path}: invalid training row")
                rows.append((sequence, purchase, returned, visits, tuple(gap_values)))
        if rows:
            digest = hashlib.sha256(repr(sorted(rows)).encode()).hexdigest()
            batches[digest] = rows
    if not batches:
        raise ValueError("No supported training CSV found; provide at least one nonempty training CSV")
    return [batches[key] for key in sorted(batches)]


def split_batches(batches):
    if len(batches) > 1:
        return [row for batch in batches[:-1] for row in batch[:10000]], batches[-1][:10000]
    groups = defaultdict(list)
    for row in batches[0]:
        groups[row[0]].append(row)
    transition_groups = sum(len(sequence) > 1 for sequence in groups)
    if transition_groups < 2:
        raise ValueError("Single-file evaluation needs two distinct session sequences with transitions")
    sequences = sorted(groups, key=lambda sequence: (
        len(sequence) < 2, hashlib.sha256("|".join(sequence).encode()).digest()
    ))
    cutoff = min(max(1, len(sequences) // 5), transition_groups - 1)
    holdout = [row for sequence in sequences[:cutoff] for row in groups[sequence]]
    training = [row for sequence in sequences[cutoff:] for row in groups[sequence]]
    return training[:10000], holdout[:10000]


def fit(rows):
    transitions = defaultdict(Counter)
    purchases, returns = defaultdict(Counter), defaultdict(Counter)
    for sequence, purchase, returned, visits, *_ in rows:
        already_purchased = False
        for current, following in zip(sequence, sequence[1:]):
            transitions[current][following] += 1
            already_purchased |= current == "purchase_confirmed"
            if purchase and not already_purchased:
                purchases[current][purchase] += 1
        if returned and visits:
            returns[visits][returned] += 1

    def probabilities(counts):
        return {key: (values["1"] + 1) / (values.total() + 2)
                for key, values in counts.items()}

    return {"next": {key: counts.most_common(1)[0][0] for key, counts in transitions.items()},
            "conversion": probabilities(purchases), "return": probabilities(returns)}


def evaluate(bundle, rows):
    if bundle.get("schema") == 2:
        return evaluate_gru(bundle["gru"], rows)
    vocab = sorted({"other"} | {e for sequence, *_ in rows for e in sequence})
    contexts, targets = examples(rows, vocab)
    if not contexts:
        raise ValueError("Holdout needs event transitions")
    hits = 0
    for context, target in zip(contexts, targets):
        events = [vocab[token//5] for token in context[-3:]]
        prediction = bundle.get("sequence_next", {}).get("|".join(events))
        hits += (prediction or bundle["next"].get(events[-1])) == vocab[target]
    return hits / len(contexts)


def outcome_metrics(bundle, rows):
    errors = {"conversion": [], "return": []}
    for sequence, purchased, returned, visits, *_ in rows:
        if purchased and len(sequence) > 1 and sequence[0] != "purchase_confirmed":
            probability = bundle["conversion"].get(sequence[0], 0.5)
            errors["conversion"].append((probability - int(purchased)) ** 2)
        if returned and visits:
            probability = bundle["return"].get(visits, 0.5)
            errors["return"].append((probability - int(returned)) ** 2)
    return {key: sum(values) / len(values) for key, values in errors.items() if values}


def regression_metrics(previous_accuracy, previous_outcomes, accuracy, outcomes):
    regressions = {}
    if accuracy < previous_accuracy:
        regressions["next_event_accuracy"] = {"previous": previous_accuracy, "candidate": accuracy}
    for key, value in outcomes.items():
        if value > previous_outcomes[key]:
            regressions[key + "_brier"] = {"previous": previous_outcomes[key], "candidate": value}
    return regressions


def candidate_improved(previous_accuracy, previous_outcomes, accuracy, outcomes):
    if regression_metrics(previous_accuracy, previous_outcomes, accuracy, outcomes):
        return False
    return accuracy != previous_accuracy or outcomes != previous_outcomes


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--data", type=Path, default=Path("train/data"))
    parser.add_argument("--version", required=True)
    parser.add_argument("--previous", type=Path)
    parser.add_argument("--epochs", type=int, default=30)
    args = parser.parse_args()
    if not 1 <= args.epochs <= 100:
        parser.error("--epochs must be between 1 and 100")
    previous = None
    if args.previous is not None:
        try:
            previous = json.loads(args.previous.read_text(encoding="utf-8"))
        except (OSError, UnicodeError, ValueError):
            parser.error("--previous must point to a readable JSON model object")
        if not isinstance(previous, dict):
            parser.error("--previous must point to a readable JSON model object")
    batches = load_batches(args.data)
    training, holdout = split_batches(batches)
    bundle = fit(training)
    baseline = evaluate(bundle, holdout)
    bundle.update(schema=2, gru=fit_gru(training, args.epochs))
    quality = evaluate_gru_metrics(bundle["gru"], holdout)
    accuracy = quality["next_event_accuracy"]
    print("GRU holdout quality: " + json.dumps(quality, sort_keys=True), flush=True)
    if accuracy < baseline:
        print("GRU regressed against the transition baseline; no release will be created.")
        return
    if not bundle["next"] or accuracy <= 0:
        raise ValueError("Candidate has no predictive coverage on holdout")
    outcomes = outcome_metrics(bundle, holdout)
    if previous is not None:
        previous_accuracy = evaluate(previous, holdout)
        previous_outcomes = outcome_metrics(previous, holdout)
        regressions = regression_metrics(previous_accuracy, previous_outcomes, accuracy, outcomes)
        if regressions:
            raise ValueError("Candidate regressed on held-out predictions: " + json.dumps(regressions, sort_keys=True))
        if previous.get("schema") == 2 and not candidate_improved(previous_accuracy, previous_outcomes, accuracy, outcomes):
            print("Candidate did not improve held-out predictions; no release will be created.")
            return
    bundle.update(schema=2, version=args.version,
                  evaluation={**quality, "transition_baseline": baseline,
                              "outcome_brier_scores": outcomes,
                              "architecture": "gru", "max_epochs": args.epochs,
                              "training_sessions": len(training), "held_out_sessions": len(holdout)})
    Path("eye-global-model.json").write_text(json.dumps(bundle, sort_keys=True) + "\n")


if __name__ == "__main__":
    main()
