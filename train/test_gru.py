import unittest
from train.gru import fit_gru, predict, load_model, evaluate_gru, examples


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


if __name__ == "__main__":
    unittest.main()
