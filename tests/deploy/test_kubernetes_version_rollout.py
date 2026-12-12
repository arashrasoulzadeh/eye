"""Unit tests for version evidence collected from ready Service endpoints."""
import unittest

from kubernetes_rollout import fixture_mode, ready_server_images


def pod(ip, image, image_id="sha256:fixture"):
    return {
        "spec": {"containers": [{"name": "server", "image": image}]},
        "status": {"podIP": ip, "containerStatuses": [
            {"name": "server", "imageID": image_id, "ready": True},
        ]},
    }


class VersionEvidenceTests(unittest.TestCase):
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
