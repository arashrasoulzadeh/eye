import unittest

from train.train import outcome_diagnostics, outcome_metrics


class OutcomeDiagnosticsTest(unittest.TestCase):
    def test_counts_holdout_labels_fallbacks_and_baseline_without_identifiers(self):
        rows = [
            (("entry_point", "purchase_confirmed"), "1", "1", "2"),
            (("navigation", "engagement"), "0", "0", "3"),
            (("navigation",), "", "", ""),
        ]
        candidate = {"conversion": {"entry_point": 0.9}, "return": {"2": 0.8}}
        previous = {"conversion": {"entry_point": 0.6}, "return": {"2": 0.5}}
        report = outcome_diagnostics(candidate, rows, previous)
        self.assertEqual(report["return"]["samples"], 2)
        self.assertEqual(report["return"]["positive"], 1)
        self.assertEqual(report["return"]["fallbacks"], 1)
        self.assertAlmostEqual(report["return"]["candidate_brier"], outcome_metrics(candidate, rows)["return"])
        self.assertAlmostEqual(report["return"]["previous_brier"], outcome_metrics(previous, rows)["return"])
        self.assertEqual(report["return"]["constant_half_brier"], 0.25)
        self.assertEqual(report["conversion"]["samples"], 2)

    def test_empty_labels_do_not_produce_quality_claims(self):
        self.assertEqual(outcome_diagnostics({"conversion": {}, "return": {}}, []), {})
