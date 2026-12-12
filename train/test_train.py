import tempfile
import unittest
from pathlib import Path

from train.train import candidate_improved, load_batches, regression_metrics


class LoadBatchesTest(unittest.TestCase):
    def test_skips_unrelated_csv_exports(self):
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            (folder / "metrics.csv.csv").write_text('"Metric","Value"\n"Events","10"\n')
            (folder / "training.csv").write_text(
                "schema_version,event_sequence,time_gap_buckets,purchased,returned_within_7d,prior_visits\n"
                "1,entry_point|purchase_confirmed,1,1,,\n"
            )

            batches = load_batches(folder)

        self.assertEqual(len(batches), 1)
        self.assertEqual(batches[0][0][0], ("entry_point", "purchase_confirmed"))

    def test_fails_when_no_supported_training_csv_exists(self):
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory)
            (folder / "metrics.csv.csv").write_text('"Metric","Value"\n"Events","10"\n')

            with self.assertRaisesRegex(ValueError, "No supported training CSV"):
                load_batches(folder)


class CandidateImprovementTest(unittest.TestCase):
    def test_regression_diagnostics_report_all_worse_metrics(self):
        self.assertEqual(regression_metrics(0.8, {"conversion": 0.1, "return": 0.3}, 0.7,
                                            {"conversion": 0.2, "return": 0.2}),
                         {"next_event_accuracy": {"previous": 0.8, "candidate": 0.7},
                          "conversion_brier": {"previous": 0.1, "candidate": 0.2}})

    def test_equal_or_improved_metrics_have_no_regressions(self):
        self.assertEqual(regression_metrics(0.5, {"return": 0.2}, 0.6, {"return": 0.2}), {})

    def test_identical_candidate_is_not_an_improvement(self):
        self.assertFalse(candidate_improved(0.5, {"conversion": 0.2}, 0.5, {"conversion": 0.2}))

    def test_better_accuracy_is_an_improvement_without_worse_outcomes(self):
        self.assertTrue(candidate_improved(0.5, {"conversion": 0.2}, 0.6, {"conversion": 0.2}))

    def test_worse_outcome_score_is_not_an_improvement(self):
        self.assertFalse(candidate_improved(0.5, {"conversion": 0.2}, 0.6, {"conversion": 0.3}))


if __name__ == "__main__":
    unittest.main()
