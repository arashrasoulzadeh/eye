"""Synthetic, aggregate-only diagnostics for model regression investigations."""
import contextlib
import io
import json
import unittest
from unittest.mock import patch

from train.gru import evaluate_gru_metrics, examples, export_model, make_model
from train.train import main


class TargetDiagnosticsTest(unittest.TestCase):
    @staticmethod
    def artifact(vocab, favored):
        import torch
        torch.set_num_threads(2)
        model = make_model(vocab, embedding=2, hidden=2, layers=1)
        with torch.no_grad():
            for parameter in model.parameters():
                parameter.zero_()
            model.head.bias[vocab.index(favored)] = 2
        return export_model(model, vocab)

    def test_metadata_follows_reservoir_replacement_and_is_vocab_independent(self):
        rows = [(("navigation", event), "", "", "", ("1",))
                for event in ("engagement", "error", "cart_add", "other", "purchase_confirmed")] * 20
        first, second = [], []
        vocab = ["navigation", "engagement", "other"]
        expected = examples(rows, vocab, limit=7)
        self.assertEqual(examples(rows, vocab, limit=7, target_metadata=first), expected)
        _, other_targets = examples(rows, ["navigation", "error", "other"], limit=7, target_metadata=second)
        self.assertEqual(first, second)
        self.assertEqual(len(first), 7)
        self.assertEqual(expected[1], [vocab.index(event) if event in vocab else -1 for event, _ in first])
        self.assertEqual(other_targets, [["navigation", "error", "other"].index(event)
                                         if event in ("navigation", "error", "other") else -1 for event, _ in second])
        for event, row in first:
            self.assertEqual(event, rows[row][0][-1])

    def test_target_support_and_unknown_targets_use_same_sample_as_release_gate(self):
        candidate = self.artifact(["engagement", "navigation", "other"], "engagement")
        previous = self.artifact(["navigation", "other", "purchase_confirmed"], "purchase_confirmed")
        rows = ([( ("navigation", "engagement"), "", "", "", ("1",))] * 20
                + [( ("navigation", "purchase_confirmed"), "", "", "", ("1",))] * 21
                + [( ("navigation", "error"), "", "", "", ("1",))] * 19
                + [(tuple(["navigation"] + ["cart_add"] * 25), "", "", "", tuple(["1"] * 25))])
        standard = evaluate_gru_metrics(candidate, rows)
        detailed = evaluate_gru_metrics(candidate, rows, target_diagnostics=True)
        targets = detailed.pop("target_metrics")
        self.assertEqual(standard, detailed)
        self.assertNotIn("target_metrics", standard)
        self.assertEqual(set(targets), {"engagement", "purchase_confirmed"})
        self.assertEqual(targets["engagement"], {"transitions": 20, "input_rows": 20,
                                                "known_targets": 20, "top1_hits": 20, "top3_hits": 20})
        self.assertEqual(targets["purchase_confirmed"], {"transitions": 21, "input_rows": 21,
                                                        "known_targets": 0, "top1_hits": 0, "top3_hits": 0})
        prior = evaluate_gru_metrics(previous, rows, target_diagnostics=True)["target_metrics"]
        self.assertEqual(prior["purchase_confirmed"]["top1_hits"], 21)
        for key in targets:
            self.assertEqual(targets[key]["transitions"], prior[key]["transitions"])
            self.assertEqual(targets[key]["input_rows"], prior[key]["input_rows"])

    def run_candidate(self, *, diagnostics, regresses=False):
        argv = ["train.py", "--version", "candidate", "--previous", "previous.json"]
        if diagnostics:
            argv.append("--target-diagnostics")
        previous = {"schema": 2, "gru": {"name": "previous"}, "conversion": {}, "return": {}}
        bundle = {"next": {"navigation": "engagement"}, "conversion": {}, "return": {}}
        holdout = [(("navigation", "engagement"), "", "", "", ("1",))]
        candidate_accuracy = 0.6 if regresses else 0.9
        def quality(artifact, rows, *, target_diagnostics=False):
            self.assertEqual(rows, holdout)
            result = {"next_event_accuracy": candidate_accuracy if artifact["name"] == "candidate" else 0.8}
            if target_diagnostics:
                result["target_metrics"] = {"engagement": {"transitions": 20, "input_rows": 20}}
            return result
        out = io.StringIO()
        with patch("sys.argv", argv), patch("train.train.load_previous_model", return_value=previous), \
                patch("train.train.load_batches", return_value=[]), \
                patch("train.train.split_batches", return_value=([], holdout)), \
                patch("train.train.fit", return_value=bundle), \
                patch("train.train.fit_gru", return_value={"name": "candidate"}), \
                patch("train.train.evaluate", side_effect=[0.5, 0.8]), \
                patch("train.train.evaluate_gru_metrics", side_effect=quality) as evaluate, \
                patch("train.train.Path.write_text") as write, contextlib.redirect_stdout(out):
            if regresses:
                main()
                write.assert_not_called()
            else:
                main()
                write.assert_called_once()
                self.assertNotIn("target_metrics", json.loads(write.call_args.args[0])["evaluation"])
            self.assertEqual(evaluate.call_count, 2 if diagnostics else 1)
        return out.getvalue()

    def test_cli_diagnostics_are_opt_in_and_not_published(self):
        self.assertNotIn("target diagnostics", self.run_candidate(diagnostics=False))
        output = self.run_candidate(diagnostics=True)
        self.assertIn("GRU holdout target diagnostics (candidate)", output)
        self.assertIn("GRU holdout target diagnostics (previous)", output)
        self.assertNotIn('"target_metrics"', output)

    def test_opt_in_diagnostics_do_not_bypass_release_gate(self):
        output = self.run_candidate(diagnostics=True, regresses=True)
        self.assertIn("GRU holdout target diagnostics (previous)", output)
        self.assertIn("Candidate regressed on held-out predictions", output)
        self.assertIn("no release will be created", output)


if __name__ == "__main__":
    unittest.main()
