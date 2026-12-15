"""Exercise bounded epoch resampling without changing the final holdout."""
import unittest
from unittest.mock import patch

from train.gru import _fit_gru, _vocabulary, examples


class EpochSamplingTest(unittest.TestCase):
    def setUp(self):
        self.rows = [(("navigation", event), "", "", "", (str(i % 4),))
                     for i in range(20)
                     for event in ("engagement", "error", "cart_add", "other", "purchase_confirmed")]
        self.vocab = _vocabulary(self.rows)

    def test_seed_changes_only_reservoir_not_default_evaluation(self):
        original = examples(self.rows, self.vocab, limit=7)
        self.assertEqual(original, examples(self.rows, self.vocab, limit=7, sample_seed=42))
        other = examples(self.rows, self.vocab, limit=7, sample_seed=43)
        self.assertEqual(other, examples(self.rows, self.vocab, limit=7, sample_seed=43))
        self.assertNotEqual(original, other)
        self.assertEqual(len(other[0]), 7)
        self.assertEqual(len(other[1]), 7)
        self.assertEqual(original, examples(self.rows, self.vocab, limit=7))

    def sampled_epochs(self, *, fixed_epochs=False, validation=None, limit=7):
        samples = []
        def record(rows, vocab, *args, **kwargs):
            result = examples(rows, vocab, *args, **kwargs)
            samples.append(result)
            return result
        with patch("train.gru.MAX_EXAMPLES", limit), \
                patch("train.gru.examples", side_effect=record), \
                patch("train.gru._evaluate_model_metrics", return_value={"next_event_accuracy": .5, "known_target_nll": 1.0}):
            weights, epochs = _fit_gru(self.rows, 3, 42, validation=validation, fixed_epochs=fixed_epochs)
        return samples, weights, epochs

    def test_refit_refreshes_bounded_training_sample_reproducibly(self):
        first, weights, epochs = self.sampled_epochs(fixed_epochs=True)
        second, other_weights, _ = self.sampled_epochs(fixed_epochs=True)
        self.assertEqual(epochs, 3)
        self.assertEqual(len(first), 3)
        self.assertEqual(first, second)
        self.assertEqual(weights, other_weights)
        self.assertTrue(all(len(x) == len(y) == 7 for x, y in first))
        self.assertNotEqual(first[0], first[1])
        self.assertNotEqual(first[1], first[2])

    def test_validation_training_refreshes_samples_but_validation_stays_fixed(self):
        validation = examples(self.rows[:5], self.vocab)
        before = ([x[:] for x in validation[0]], validation[1][:])
        samples, _, _ = self.sampled_epochs(validation=validation)
        self.assertEqual(len(samples), 3)
        self.assertNotEqual(samples[0], samples[1])
        self.assertEqual(validation, before)

    def test_small_partition_and_loss_only_fallback_keep_fixed_sample(self):
        samples, _, _ = self.sampled_epochs(fixed_epochs=True, limit=1000)
        self.assertEqual(len(samples), 1)
        self.assertEqual(len(samples[0][0]), len(self.rows))
        samples, _, _ = self.sampled_epochs()
        self.assertEqual(len(samples), 1)
        self.assertEqual(len(samples[0][0]), 7)


if __name__ == "__main__":
    unittest.main()
