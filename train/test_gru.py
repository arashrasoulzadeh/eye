import unittest
from unittest.mock import patch
from train.gru import fit_gru, predict, load_model, evaluate_gru, examples, evaluate_gru_metrics, make_model, export_model, split_validation_rows, batches


class GRUTest(unittest.TestCase):
    def test_validation_split_is_deterministic_and_sequence_disjoint(self):
        rows = [(("navigation", event), "", "", "", ("1",))
                for event in ("engagement", "other", "error", "cart_add", "purchase_confirmed")] * 2
        training, validation = split_validation_rows(rows)
        self.assertEqual(len(validation), 2)
        self.assertEqual(len(training), 8)
        self.assertFalse({row[0] for row in training} & {row[0] for row in validation})
        self.assertEqual(set(validation), set(split_validation_rows(list(reversed(rows)))[1]))
        self.assertEqual(split_validation_rows(rows[:4]), (rows[:4], []))

    def test_validation_selects_epoch_budget_and_refits_full_training_partition(self):
        rows = [(("navigation", "engagement", event), "", "", "", ("1", "2"))
                for event in ("other", "error", "cart_add", "purchase_confirmed", "entry_point")] * 2
        training, validation = split_validation_rows(rows)
        scores = [{"next_event_accuracy": 0.8, "known_target_nll": 1.0},
                  {"next_event_accuracy": 0.7, "known_target_nll": 0.1},
                  {"next_event_accuracy": 0.8, "known_target_nll": 0.5},
                  {"next_event_accuracy": 0.7, "known_target_nll": 0.01}]
        with patch("train.gru._evaluate_model_metrics", side_effect=scores) as evaluate, \
                patch("train.gru.make_model", wraps=make_model) as make, \
                patch("train.gru.batches", wraps=batches) as batch:
            artifact = fit_gru(rows, epochs=4)
        self.assertEqual(evaluate.call_count, 4)
        self.assertEqual(make.call_count, 2)
        self.assertEqual(len(batch.call_args_list), 7)
        self.assertEqual([len(call.args[0]) for call in batch.call_args_list],
                         [len(training) * 2] * 4 + [len(rows) * 2] * 3)
        self.assertEqual(artifact["vocab"], sorted({"other"} | {event for row in rows for event in row[0]}))
        self.assertFalse({row[0] for row in training} & {row[0] for row in validation})

    def test_validation_without_known_targets_falls_back_to_full_training(self):
        rows = [(("navigation", event), "", "", "", ("1",))
                for event in ("engagement", "error", "cart_add", "purchase_confirmed", "entry_point")] * 2
        with patch("train.gru._evaluate_model_metrics") as evaluate, \
                patch("train.gru.make_model", wraps=make_model) as make:
            artifact = fit_gru(rows, epochs=2)
        evaluate.assert_not_called()
        self.assertEqual(make.call_count, 1)
        self.assertEqual(artifact["vocab"], sorted({"other"} | {event for row in rows for event in row[0]}))

    def test_refit_is_reproducible_with_same_seed(self):
        rows = [(("navigation", "engagement", event), "", "", "", ("1", "2"))
                for event in ("other", "error", "cart_add", "purchase_confirmed", "entry_point")] * 2
        self.assertEqual(fit_gru(rows, epochs=2, seed=42), fit_gru(rows, epochs=2, seed=42))

    def test_examples_keep_gaps_and_bound_context(self):
        rows = [(("navigation", "engagement", "other"), "", "", "", ("1", "3"))]
        vocab = ["engagement", "navigation", "other"]
        x, y = examples(rows, vocab)
        self.assertEqual(x, [[9], [9, 1]])
        self.assertEqual(y, [0, 2])

    def test_training_exports_real_weights(self):
        rows = [(("navigation", "engagement", "other"), "", "", "", ("1", "3"))] * 4
        artifact = fit_gru(rows, epochs=2, seed=42)
        self.assertEqual(len(artifact["layers"]), 3)
        self.assertIn("other", artifact["vocab"])
        model = load_model(artifact)
        probs = predict(model, artifact["vocab"], ["navigation"], [])
        self.assertAlmostEqual(sum(probs), 1.0, places=5)
        self.assertTrue(all(0 <= p <= 1 for p in probs))
        self.assertGreaterEqual(evaluate_gru(artifact, rows), 0.0)

    def test_quality_metrics_count_unknown_targets_as_misses(self):
        import math
        import torch
        vocab = ["engagement", "navigation", "other"]
        model = make_model(vocab, embedding=2, hidden=2, layers=1)
        with torch.no_grad():
            for parameter in model.parameters():
                parameter.zero_()
        artifact = export_model(model, vocab)
        rows = [
            (("navigation", "engagement"), "", "", "", ("1",)),
            (("navigation", "purchase_confirmed"), "", "", "", ("1",)),
            (("navigation", "other"), "", "", "", ("1",)),
        ]
        metrics = evaluate_gru_metrics(artifact, rows)
        self.assertEqual(metrics["held_out_transitions"], 3)
        self.assertEqual(metrics["known_target_transitions"], 2)
        self.assertAlmostEqual(metrics["next_event_accuracy"], 1/3)
        self.assertAlmostEqual(metrics["next_event_top3_accuracy"], 2/3)
        self.assertAlmostEqual(metrics["known_target_nll"], math.log(3), places=5)
        self.assertAlmostEqual(metrics["next_event_ece"], 0, places=5)
        self.assertAlmostEqual(metrics["mean_next_event_confidence"], 1/3, places=5)

    def test_no_known_targets_has_no_conditional_nll(self):
        vocab = ["navigation", "other"]
        artifact = export_model(make_model(vocab, embedding=2, hidden=2, layers=1), vocab)
        rows = [(("navigation", "purchase_confirmed"), "", "", "", ("1",))]
        metrics = evaluate_gru_metrics(artifact, rows)
        self.assertEqual(metrics["known_target_transitions"], 0)
        self.assertEqual(metrics["next_event_accuracy"], 0)
        self.assertIsNone(metrics["known_target_nll"])


if __name__ == "__main__":
    unittest.main()
