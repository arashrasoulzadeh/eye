"""Offline deployment checks using a fake Docker CLI; never restart real services."""
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
SHA = "0123456789abcdef0123456789abcdef01234567"


class DeployRevisionTests(unittest.TestCase):
    def deploy(self, admin=SHA, collector=SHA, server=SHA, **extra):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "deploy").mkdir()
            shutil.copyfile(ROOT / "deploy/deploy.sh", root / "deploy/deploy.sh")
            docker = root / "docker"
            docker.write_text('''#!/usr/bin/env bash
set -eu
if [[ "$1" == compose ]]; then
  for arg in "$@"; do
    if [[ "$arg" == up ]]; then touch "$UP_MARKER"; fi
  done
elif [[ "$1" == image && "$2" == inspect ]]; then
  case "$3" in
    *eye-server:*) printf '%s\\n' "$SERVER_REV" ;;
    *eye-collector:*) printf '%s\\n' "$COLLECTOR_REV" ;;
    *eye-admin:*) printf '%s\\n' "$ADMIN_REV" ;;
    *) exit 2 ;;
  esac
else
  exit 2
fi
''')
            docker.chmod(0o700)
            sleep = root / "sleep"
            sleep.write_text("#!/usr/bin/env bash\nexit 0\n")
            sleep.chmod(0o700)
            env = dict(PATH=str(root) + os.pathsep + os.defpath,
                       ADMIN_KEY="fixture-admin", API_KEY_SALT="fixture-salt",
                       GITHUB_SHA=SHA, SERVER_REV=server, COLLECTOR_REV=collector,
                       ADMIN_REV=admin, UP_MARKER=str(root / "up"), **extra)
            result = subprocess.run(["bash", str(root / "deploy/deploy.sh")],
                                    env=env, capture_output=True, text=True, timeout=15)
            return result, (root / "up").exists()

    def test_raw_admin_revision_is_accepted(self):
        result, started = self.deploy()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(started)
        self.assertIn("Image revisions verified", result.stdout)

    def test_legacy_admin_prefix_and_short_go_revisions_are_accepted(self):
        result, started = self.deploy(admin="sha-" + SHA, server=SHA[:7], collector=SHA[:7])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(started)

    def test_missing_and_stale_labels_report_service_and_refuse_restart(self):
        for admin, server, expected in (("", SHA, "admin=missing"),
                                         (SHA, "a" * 40, "server=" + "a" * 12),
                                         ("unexpected label", SHA, "admin=invalid")):
            with self.subTest(expected=expected):
                result, started = self.deploy(admin=admin, server=server)
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(started)
                self.assertIn("Image revision check 1/60", result.stdout)
                self.assertIn(expected, result.stdout)
                self.assertIn("refusing stale deployment", result.stderr)
                self.assertNotIn("unexpected label", result.stdout + result.stderr)

    def test_admin_publish_step_attaches_metadata_labels(self):
        workflow = (ROOT / ".github/workflows/publish-images.yml").read_text()
        admin = workflow.split("- name: Build and publish admin image", 1)[1].split("- name: Backup Docker metadata", 1)[0]
        self.assertRegex(admin, r"labels: (?:\|\s+)?\$\{\{ steps\.admin-meta\.outputs\.labels \}\}")
        self.assertIn("org.opencontainers.image.revision=${{ needs.prepare.outputs.sha }}", admin)


if __name__ == "__main__":
    unittest.main()
