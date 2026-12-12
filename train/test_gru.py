import unittest
from train.gru import fit_gru, predict, load_model, evaluate_gru, examples, evaluate_gru_metrics, make_model, export_model


class GRUTest(unittest.TestCase):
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
