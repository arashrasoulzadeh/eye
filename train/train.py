"""Build a global bundle from reviewed Eye CSV exports."""
import argparse
from collections import Counter, defaultdict
import csv
import hashlib
import json
import math
from pathlib import Path
import random
import sys

if __package__:
    from .gru import fit_gru, evaluate_gru, evaluate_gru_metrics, examples, split_validation_rows
else:
    from gru import fit_gru, evaluate_gru, evaluate_gru_metrics, examples, split_validation_rows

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


def sample_training_rows(rows, limit=10000):
    """Bound training rows without selecting only an export's first tenants.

    Canonical ordering makes the oversized-batch sample reproducible even if
    the same rows arrive in a different CSV order. Repeated session rows
    retain their multiplicity. Small batches retain their original ordering.
    """
    if limit < 1:
        raise ValueError("Training row limit must be positive")
    if len(rows) <= limit:
        return rows
    ordered = sorted(rows)
    rng = random.Random(42)
    selected = [ordered[index] for index in sorted(rng.sample(range(len(ordered)), limit))]
    if not any(len(row[0]) > 1 for row in selected):
        # A rare transition may otherwise be missed by the cap. Replace one
        # singleton with an eligible transition, not with a holdout row.
        transitions = [row for row in ordered if len(row[0]) > 1]
        if transitions:
            selected[-1] = rng.choice(transitions)
    return selected


def split_batches(batches):
    if len(batches) > 1:
        return [row for batch in batches[:-1] for row in sample_training_rows(batch)], batches[-1][:10000]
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
    return sample_training_rows(training), holdout[:10000]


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


def outcome_examples(rows):
    """Yield the same labeled outcomes used by the release gate."""
    for sequence, purchased, returned, visits, *_ in rows:
        if purchased and len(sequence) > 1 and sequence[0] != "purchase_confirmed":
            yield "conversion", sequence[0], int(purchased)
        if returned and visits:
            yield "return", visits, int(returned)


def outcome_metrics(bundle, rows):
    errors = {"conversion": [], "return": []}
    for outcome, key, actual in outcome_examples(rows):
        probability = bundle[outcome].get(key, 0.5)
        errors[outcome].append((probability - actual) ** 2)
    return {key: sum(values) / len(values) for key, values in errors.items() if values}


def outcome_diagnostics(candidate, rows, previous=None):
    """Aggregate holdout evidence without exposing sequences or identifiers.

    Return probability and its complement (churn) have identical Brier loss
    for the same observed seven-day outcome. Missing labels are excluded.
    """
    totals = {}
    for outcome, key, actual in outcome_examples(rows):
        row = totals.setdefault(outcome, {
            "samples": 0, "positive": 0, "fallbacks": 0,
            "candidate_brier": 0.0, "constant_half_brier": 0.0,
        })
        probability = candidate[outcome].get(key, 0.5)
        row["samples"] += 1
        row["positive"] += actual
        row["fallbacks"] += key not in candidate[outcome]
        row["candidate_brier"] += (probability - actual) ** 2
        row["constant_half_brier"] += (0.5 - actual) ** 2
        if previous is not None:
            row["previous_brier"] = row.get("previous_brier", 0.0) + (
                previous[outcome].get(key, 0.5) - actual
            ) ** 2
    for row in totals.values():
        for metric in ("candidate_brier", "constant_half_brier", "previous_brier"):
            if metric in row:
                row[metric] /= row["samples"]
    return totals


def select_outcome_models(bundle, rows, previous):
    """Choose frequency-based outcome maps independently of the GRU.

    Only training-partition validation can select a new map. Preserve the
    released map on a tie or when no validation labels are available. The
    full-training refit (not the partial validation fit) is used if selected.
    The final holdout is reserved for the unchanged bundle release gate.
    """
    sources = {"conversion": "refit", "return": "refit"}
    if previous is None:
        return sources

    fitting, validation = split_validation_rows(rows, include_singletons=True)
    candidate_scores = outcome_metrics(fit(fitting), validation) if validation else {}
    previous_scores = outcome_metrics(previous, validation)
    validate_scores(0, candidate_scores)
    validate_scores(0, previous_scores)
    if candidate_scores.keys() != previous_scores.keys():
        raise ValueError("Incomparable validation outcome Brier scores")
    for key in sources:
        if key not in candidate_scores or candidate_scores[key] >= previous_scores[key]:
            bundle[key] = previous[key].copy()
            sources[key] = "previous"
    print("Outcome selection (training-only validation): " + json.dumps({
        "sources": sources, "new_map_validation_brier": candidate_scores,
        "previous_validation_brier": previous_scores,
    }, sort_keys=True, allow_nan=False), flush=True)
    return sources


def valid_unit_score(value):
    return type(value) in (int, float) and 0 <= value <= 1


def validate_scores(accuracy, outcomes):
    if not valid_unit_score(accuracy):
        raise ValueError("Invalid next-event accuracy")
    if not isinstance(outcomes, dict) or any(not valid_unit_score(value) for value in outcomes.values()):
        raise ValueError("Invalid outcome Brier scores")


def load_previous_model(path):
    def unique_object(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise ValueError("Duplicate JSON member")
            result[key] = value
        return result

    def reject_constant(_):
        raise ValueError("Nonfinite JSON constant")

    def finite_float(value):
        number = float(value)
        if not math.isfinite(number):
            raise ValueError("Nonfinite JSON number")
        return number

    previous = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_object,
                          parse_constant=reject_constant, parse_float=finite_float)
    if not isinstance(previous, dict):
        raise ValueError("Invalid model object")
    for key in ("conversion", "return"):
        probabilities = previous.get(key)
        if not isinstance(probabilities, dict) or any(not valid_unit_score(value) for value in probabilities.values()):
            raise ValueError("Invalid model probabilities")
    return previous


def regression_metrics(previous_accuracy, previous_outcomes, accuracy, outcomes):
    validate_scores(previous_accuracy, previous_outcomes)
    validate_scores(accuracy, outcomes)
    if previous_outcomes.keys() != outcomes.keys():
        raise ValueError("Incomparable outcome Brier scores")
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
    parser.add_argument("--target-diagnostics", action="store_true",
                        help="Log per-target holdout aggregates only with privacy-reviewed data")
    args = parser.parse_args()
    if not 1 <= args.epochs <= 100:
        parser.error("--epochs must be between 1 and 100")
    previous = None
    if args.previous is not None:
        try:
            previous = load_previous_model(args.previous)
        except (OSError, ValueError, RecursionError):
            parser.error("--previous must point to a readable, unambiguous JSON model object with valid probabilities")
    batches = load_batches(args.data)
    training, holdout = split_batches(batches)
    bundle = fit(training)
    outcome_sources = select_outcome_models(bundle, training, previous)
    baseline = evaluate(bundle, holdout)
    validate_scores(baseline, {})
    bundle.update(schema=2, gru=fit_gru(training, args.epochs))
    quality = evaluate_gru_metrics(bundle["gru"], holdout, target_diagnostics=args.target_diagnostics)
    target_metrics = quality.pop("target_metrics", None)
    accuracy = quality["next_event_accuracy"]
    validate_scores(accuracy, {})
    print("GRU holdout quality: " + json.dumps(quality, sort_keys=True, allow_nan=False), flush=True)
    if args.target_diagnostics:
        print("GRU holdout target diagnostics (candidate): " + json.dumps(target_metrics, sort_keys=True, allow_nan=False), flush=True)
    if accuracy < baseline:
        print("GRU regressed against the transition baseline; no release will be created.")
        return
    if not bundle["next"] or accuracy <= 0:
        raise ValueError("Candidate has no predictive coverage on holdout")
    outcomes = outcome_metrics(bundle, holdout)
    validate_scores(accuracy, outcomes)
    print("Candidate holdout outcome Brier scores: " + json.dumps(outcomes, sort_keys=True, allow_nan=False), flush=True)
    if args.target_diagnostics:
        diagnostics = outcome_diagnostics(bundle, holdout, previous)
        print("Holdout outcome diagnostics: " + json.dumps(diagnostics, sort_keys=True, allow_nan=False), flush=True)
    if previous is not None:
        if args.target_diagnostics and previous.get("schema") == 2:
            previous_quality = evaluate_gru_metrics(previous["gru"], holdout, target_diagnostics=True)
            previous_accuracy = previous_quality["next_event_accuracy"]
            print("GRU holdout target diagnostics (previous): " + json.dumps(previous_quality["target_metrics"], sort_keys=True, allow_nan=False), flush=True)
        else:
            previous_accuracy = evaluate(previous, holdout)
        previous_outcomes = outcome_metrics(previous, holdout)
        regressions = regression_metrics(previous_accuracy, previous_outcomes, accuracy, outcomes)
        print("Previous holdout outcome Brier scores: " + json.dumps(previous_outcomes, sort_keys=True, allow_nan=False), flush=True)
        if regressions:
            print("Candidate regressed on held-out predictions: " + json.dumps(regressions, sort_keys=True)
                  + "; no release will be created.", flush=True)
            return
        if previous.get("schema") == 2 and not candidate_improved(previous_accuracy, previous_outcomes, accuracy, outcomes):
            print("Candidate did not improve held-out predictions; no release will be created.")
            return
    bundle.update(schema=2, version=args.version,
                  evaluation={**quality, "transition_baseline": baseline,
                              "outcome_brier_scores": outcomes,
                              "outcome_model_sources": outcome_sources,
                              "architecture": "gru", "max_epochs": args.epochs,
                              "training_sessions": len(training), "held_out_sessions": len(holdout)})
    Path("eye-global-model.json").write_text(json.dumps(bundle, sort_keys=True, allow_nan=False) + "\n")


if __name__ == "__main__":
    main()
