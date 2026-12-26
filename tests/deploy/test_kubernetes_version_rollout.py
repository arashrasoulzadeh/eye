"""Unit tests for version evidence collected from ready Service endpoints."""
import unittest
from unittest.mock import patch

from kubernetes_rollout import fixture_mode, ready_server_images, prepare_fixture_schema, PREVIOUS_IMAGE, SERVER_IMAGE


def pod(ip, image, image_id="sha256:fixture"):
    return {
        "spec": {"containers": [{"name": "server", "image": image}]},
        "status": {"podIP": ip, "containerStatuses": [
            {"name": "server", "imageID": image_id, "ready": True},
        ]},
    }


class VersionEvidenceTests(unittest.TestCase):
    @patch("kubernetes_rollout.run")
    def test_mixed_version_expands_schema_before_external_runtime_starts(self, run):
        prepare_fixture_schema(True, "@db:5432/eye?sslmode=disable")
        self.assertEqual([call.args[-1] for call in run.call_args_list], [PREVIOUS_IMAGE, SERVER_IMAGE])
        for call in run.call_args_list:
            self.assertIn("DB_MIGRATION_MODE=only", call.args)

    @patch("kubernetes_rollout.run")
    def test_same_version_migrates_once(self, run):
        prepare_fixture_schema(False, "@db:5432/eye?sslmode=disable")
        self.assertEqual([call.args[-1] for call in run.call_args_list], [SERVER_IMAGE])

    def test_explicit_fixture_modes(self):
        self.assertEqual(fixture_mode(None), "same-version")
        self.assertEqual(fixture_mode("same-version"), "same-version")
        self.assertEqual(fixture_mode("mixed-version"), "mixed-version")
        for value in ("", "production", "mixed", "unknown"):
            with self.subTest(value=value), self.assertRaises(RuntimeError):
                fixture_mode(value)

    def test_only_serving_endpoints_count(self):
        ready = [pod("10.0.0.1", "old"), pod("10.0.0.2", "new")]
        self.assertEqual(ready_server_images(ready, {"10.0.0.1"}), {"old"})
        self.assertEqual(ready_server_images(ready, {"10.0.0.1", "10.0.0.2"}), {"old", "new"})
        self.assertEqual(ready_server_images(ready, set()), set())

    def test_missing_runtime_image_is_not_evidence(self):
        ready = [pod("10.0.0.1", "old"), pod("10.0.0.2", "new", "")]
        self.assertEqual(ready_server_images(ready, {"10.0.0.1", "10.0.0.2"}), {"old"})
        ready[1]["status"]["containerStatuses"][0]["imageID"] = "sha256:new"
        ready[1]["status"]["containerStatuses"][0]["ready"] = False
        self.assertEqual(ready_server_images(ready, {"10.0.0.1", "10.0.0.2"}), {"old"})


if __name__ == "__main__":
    unittest.main()
