"""Keep the held-out comparison fixed while sampling all training-batch rows."""
import hashlib
import unittest

from train.train import split_batches


def row(*events):
    return (events, "", "", "", ("0",) * (len(events) - 1))


class TrainingBatchCoverageTest(unittest.TestCase):
    def test_large_training_batch_includes_later_rows_and_is_order_invariant(self):
        first = row("navigation", "engagement")
        later = row("cart_add", "purchase_confirmed")
        batch = [first] * 11000 + [later] * 1000
        held = [row("error", "other")] * 10000 + [row("navigation", "error")]
        training, holdout = split_batches([batch, held])
        self.assertEqual(len(training), 10000)
        self.assertIn(first, training)
        self.assertIn(later, training)
        self.assertGreater(training.count(first), 1)
        self.assertGreater(training.count(later), 1)
        self.assertEqual(holdout, held[:10000])
        self.assertEqual(split_batches([batch, held]), (training, holdout))
        self.assertEqual(split_batches([list(reversed(batch)), held]), (training, holdout))

    def test_every_training_batch_keeps_its_own_cap(self):
        a = row("navigation", "engagement")
        b = row("cart_add", "purchase_confirmed")
        c = row("other", "error")
        training, holdout = split_batches([[a] * 11000, [b] * 12000, [c]])
        self.assertEqual(len(training), 20000)
        self.assertEqual(training.count(a), 10000)
        self.assertEqual(training.count(b), 10000)
        self.assertEqual(holdout, [c])

    def test_small_batches_keep_original_order_and_multiplicity(self):
        batch = [row("error", "navigation"), row("cart_add", "engagement"),
                 row("error", "navigation")]
        held = [row("navigation", "purchase_confirmed")]
        self.assertEqual(split_batches([batch, held]), (batch, held))

    def test_single_file_keeps_original_sequence_holdout_but_samples_all_training_groups(self):
        groups = [row("navigation", event) for event in
                  ("engagement", "error", "cart_add", "purchase_confirmed", "other", "navigation")]
        batch = [item for item in reversed(groups) for _ in range(3000)]
        ordered = sorted(groups, key=lambda item: hashlib.sha256("|".join(item[0]).encode()).digest())
        training, holdout = split_batches([batch])
        self.assertEqual(len(training), 10000)
        self.assertEqual(holdout, [ordered[0]] * 3000)
        self.assertEqual(set(training), set(ordered[1:]))
        self.assertTrue(set(training).isdisjoint(holdout))
        self.assertEqual(split_batches([batch]), (training, holdout))

    def test_rare_transition_is_not_lost_by_the_training_cap(self):
        from train.train import sample_training_rows
        singleton = row("navigation")
        rare = row("other", "purchase_confirmed")
        rows = [singleton] * 100 + [rare]
        result = sample_training_rows(rows, limit=2)
        self.assertEqual(len(result), 2)
        self.assertIn(rare, result)
        self.assertEqual(sample_training_rows(list(reversed(rows)), limit=2), result)


if __name__ == "__main__":
    unittest.main()
