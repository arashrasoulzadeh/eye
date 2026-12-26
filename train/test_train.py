import contextlib
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from train.gru import split_validation_rows
from train.train import (candidate_improved, fit, load_batches, main, outcome_metrics,
                         regression_metrics, select_outcome_models)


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


    def test_invalid_or_incomparable_scores_fail_closed(self):
        for bad in (float("nan"), float("inf"), -float("inf"), -0.01, 1.01, True, "0.5"):
            for args in ((bad, {}, 0.8, {}), (0.8, {}, bad, {}),
                         (0.8, {"return": bad}, 0.8, {"return": 0.2}),
                         (0.8, {"return": 0.2}, 0.8, {"return": bad})):
                with self.subTest(args=args), self.assertRaises(ValueError):
                    candidate_improved(*args)
        with self.assertRaises(ValueError):
            regression_metrics(0.8, {"return": 0.2}, 0.9, {})
        with self.assertRaises(ValueError):
            regression_metrics(0.8, {}, 0.9, {"return": 0.2})

    def test_invalid_first_release_scores_fail_before_publication(self):
        for baseline, accuracy in ((float("nan"), 0.8), (0.5, float("nan")),
                                   (0.5, 1.1), (0.5, True)):
            with self.subTest(baseline=baseline, accuracy=accuracy), \
                    patch("sys.argv", ["train.py", "--version", "first"]), \
                    patch("train.train.load_batches", return_value=[]), \
                    patch("train.train.split_batches", return_value=([], [])), \
                    patch("train.train.fit", return_value={"next": {"a": "b"}}), \
                    patch("train.train.evaluate", return_value=baseline), \
                    patch("train.train.fit_gru", return_value={}), \
                    patch("train.train.evaluate_gru_metrics", return_value={"next_event_accuracy": accuracy}), \
                    patch("train.train.outcome_metrics", return_value={}), \
                    patch("train.train.Path.write_text") as write:
                with self.assertRaises(ValueError):
                    main()
                write.assert_not_called()


class OutcomeModelSelectionTest(unittest.TestCase):
    def training_rows(self):
        rows = [(("navigation", event), "1", "0", "1", ("1",))
                for event in ("engagement", "other", "error", "cart_add", "purchase_confirmed")] * 20
        _, validation = split_validation_rows(rows)
        withheld = {row[0] for row in validation}
        return [(sequence, purchase, "1" if sequence in withheld else returned, visits, gaps)
                for sequence, purchase, returned, visits, gaps in rows]

    def test_selects_each_outcome_independently_on_training_validation(self):
        rows = self.training_rows()
        previous = {"conversion": {"navigation": 0.1}, "return": {"1": 0.9}}
        bundle = fit(rows)
        refitted_conversion = bundle["conversion"].copy()
        sources = select_outcome_models(bundle, rows, previous)
        self.assertEqual(sources, {"conversion": "refit", "return": "previous"})
        self.assertEqual(bundle["conversion"], refitted_conversion)
        self.assertEqual(bundle["return"], previous["return"])
        self.assertIsNot(bundle["return"], previous["return"])
        self.assertLess(outcome_metrics(bundle, rows)["conversion"],
                        outcome_metrics(previous, rows)["conversion"])

    def test_no_validation_preserves_previous_outcomes_but_not_next_event_model(self):
        rows = [(("navigation", "engagement"), "1", "0", "1", ("1",))] * 10
        previous = {"conversion": {"navigation": 0.1}, "return": {"1": 0.9}}
        bundle = fit(rows)
        expected_next = bundle["next"].copy()
        self.assertEqual(select_outcome_models(bundle, rows, previous),
                         {"conversion": "previous", "return": "previous"})
        self.assertEqual(bundle["next"], expected_next)
        self.assertEqual(bundle["conversion"], previous["conversion"])
        self.assertEqual(bundle["return"], previous["return"])

    def test_retention_validation_can_use_labeled_singleton_sessions(self):
        rows = [((event,), "", "0", "1", ()) for event in
                ("navigation", "engagement", "other", "error", "cart_add")] * 20
        previous = {"conversion": {}, "return": {"1": 0.9}}
        bundle = fit(rows)
        self.assertEqual(select_outcome_models(bundle, rows, previous),
                         {"conversion": "previous", "return": "refit"})
        self.assertLess(bundle["return"]["1"], 0.1)

    def test_first_release_keeps_full_training_estimates(self):
        rows = self.training_rows()
        bundle = fit(rows)
        original = fit(rows)
        self.assertEqual(select_outcome_models(bundle, rows, None),
                         {"conversion": "refit", "return": "refit"})
        self.assertEqual(bundle, original)

    def test_missing_validation_labels_and_ties_keep_previous(self):
        rows = [(sequence, "", "1", "1", gaps) for sequence, _, _, _, gaps in self.training_rows()]
        fitting, _ = split_validation_rows(rows)
        previous = fit(fitting)
        bundle = fit(rows)
        self.assertEqual(select_outcome_models(bundle, rows, previous),
                         {"conversion": "previous", "return": "previous"})

    def test_cli_can_release_improved_gru_with_preserved_retention_model(self):
        rows = self.training_rows()
        holdout = [(("navigation", "engagement"), "1", "1", "1", ("1",))]
        previous = {"schema": 2, "gru": {}, "conversion": {"navigation": 0.1}, "return": {"1": 0.9}}
        self.assertGreater(outcome_metrics(fit(rows), holdout)["return"],
                           outcome_metrics(previous, holdout)["return"])
        with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", "previous.json"]), \
                patch("train.train.load_previous_model", return_value=previous), \
                patch("train.train.load_batches", return_value=[]), \
                patch("train.train.split_batches", return_value=(rows, holdout)), \
                patch("train.train.fit_gru", return_value={}), \
                patch("train.train.evaluate", side_effect=[0.5, 0.7]), \
                patch("train.train.evaluate_gru_metrics", return_value={"next_event_accuracy": 0.8}), \
                patch("train.train.Path.write_text") as write, contextlib.redirect_stdout(io.StringIO()):
            main()
        artifact = json.loads(write.call_args.args[0])
        self.assertEqual(artifact["return"], previous["return"])
        self.assertEqual(artifact["evaluation"]["outcome_model_sources"],
                         {"conversion": "refit", "return": "previous"})
        self.assertEqual(artifact["evaluation"]["outcome_brier_scores"]["return"],
                         outcome_metrics(previous, holdout)["return"])


    def test_cli_still_rejects_a_retention_regression_on_final_holdout(self):
        rows = [(sequence, purchase, "0", visits, gaps)
                for sequence, purchase, _, visits, gaps in self.training_rows()]
        holdout = [(("navigation", "engagement"), "1", "1", "1", ("1",))]
        previous = {"schema": 2, "gru": {}, "conversion": {"navigation": 0.1}, "return": {"1": 0.9}}
        output = io.StringIO()
        with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", "previous.json"]), \
                patch("train.train.load_previous_model", return_value=previous), \
                patch("train.train.load_batches", return_value=[]), \
                patch("train.train.split_batches", return_value=(rows, holdout)), \
                patch("train.train.fit_gru", return_value={}), \
                patch("train.train.evaluate", side_effect=[0.5, 0.7]), \
                patch("train.train.evaluate_gru_metrics", return_value={"next_event_accuracy": 0.8}), \
                patch("train.train.Path.write_text") as write, contextlib.redirect_stdout(output):
            main()
        write.assert_not_called()
        self.assertIn("Candidate regressed on held-out predictions", output.getvalue())
        self.assertIn('"return_brier"', output.getvalue())
        self.assertIn("no release will be created", output.getvalue())


class PreviousModelPreflightTest(unittest.TestCase):
    def test_ambiguous_or_invalid_probability_artifacts_fail_before_training(self):
        for bad in ("NaN", "Infinity", "-Infinity", "1e9999", "-0.1", "1.1", "true", '"0.5"', "null"):
            with self.subTest(bad=bad), tempfile.TemporaryDirectory() as directory:
                previous = Path(directory) / "previous.json"
                previous.write_text('{"next": {}, "conversion": {"navigation": ' + bad + '}, "return": {}}')
                with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(previous)]), \
                        patch("train.train.load_batches") as load, self.assertRaises(SystemExit) as error:
                    main()
                self.assertEqual(error.exception.code, 2)
                load.assert_not_called()
        for raw in ('{"next": {}, "conversion": {}, "return": {}, "return": {}}',
                    '{"next": {}, "conversion": [], "return": {}}',
                    '{"next": {}, "conversion": {}}'):
            with self.subTest(raw=raw), tempfile.TemporaryDirectory() as directory:
                previous = Path(directory) / "previous.json"
                previous.write_text(raw)
                with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(previous)]), \
                        patch("train.train.load_batches") as load, self.assertRaises(SystemExit) as error:
                    main()
                self.assertEqual(error.exception.code, 2)
                load.assert_not_called()

    def test_explicit_missing_previous_model_fails_before_training(self):
        with tempfile.TemporaryDirectory() as directory:
            missing = Path(directory) / "missing.json"
            with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(missing)]), \
                    patch("train.train.load_batches") as load, \
                    self.assertRaises(SystemExit) as error:
                main()
            self.assertEqual(error.exception.code, 2)
            load.assert_not_called()

    def test_invalid_previous_json_fails_before_training(self):
        with tempfile.TemporaryDirectory() as directory:
            invalid = Path(directory) / "invalid.json"
            invalid.write_text("not JSON")
            with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(invalid)]), \
                    patch("train.train.load_batches") as load, \
                    self.assertRaises(SystemExit) as error:
                main()
            self.assertEqual(error.exception.code, 2)
            load.assert_not_called()

    def test_non_object_previous_json_fails_before_training(self):
        with tempfile.TemporaryDirectory() as directory:
            invalid = Path(directory) / "invalid.json"
            invalid.write_text("[]")
            with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(invalid)]), \
                    patch("train.train.load_batches") as load, \
                    self.assertRaises(SystemExit) as error:
                main()
            self.assertEqual(error.exception.code, 2)
            load.assert_not_called()

    def test_first_release_can_omit_previous_model(self):
        with patch("sys.argv", ["train.py", "--version", "first"]), \
                patch("train.train.load_batches", side_effect=RuntimeError("reached data loading")) as load, \
                self.assertRaisesRegex(RuntimeError, "reached data loading"):
            main()
        load.assert_called_once()

    def test_valid_previous_model_reaches_data_loading(self):
        with tempfile.TemporaryDirectory() as directory:
            previous = Path(directory) / "previous.json"
            previous.write_text('{"next": {}, "conversion": {}, "return": {}}')
            with patch("sys.argv", ["train.py", "--version", "candidate", "--previous", str(previous)]), \
                    patch("train.train.load_batches", side_effect=RuntimeError("reached data loading")) as load, \
                    self.assertRaisesRegex(RuntimeError, "reached data loading"):
                main()
            load.assert_called_once()


if __name__ == "__main__":
    unittest.main()
