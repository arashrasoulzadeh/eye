import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]

DOCKER = '''#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ["COMMANDS"], "a") as f:
    f.write(json.dumps(args) + "\\n")
if "ps" in args and "--status" in args:
    print("server\\nadmin")
if "/app/eye-migrate" in args and "-sqlite" in args and os.environ["MODE"] == "copy_failure":
    sys.exit(23)
if "up" in args and "--no-build" in args and os.environ["MODE"] == "cutover_failure":
    sys.exit(24)
'''


class MigrationCutoverTest(unittest.TestCase):
    def run_migration(self, mode):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            deploy = root / "deploy"
            deploy.mkdir()
            shutil.copy2(ROOT / "deploy/migrate.sh", deploy / "migrate.sh")
            docker = root / "docker"
            docker.write_text(DOCKER)
            docker.chmod(0o700)
            log = root / "commands.jsonl"
            env = dict(os.environ, PATH=f"{tmp}:{os.environ['PATH']}",
                       POSTGRES_PASSWORD="fixture", CONFIRM_MIGRATION="YES",
                       DB_DRIVER="sqlite", COMMANDS=str(log), MODE=mode,
                       DEPLOY_HEALTH_TIMEOUT="43")
            result = subprocess.run(["bash", str(deploy / "migrate.sh")],
                                    env=env, capture_output=True, text=True, timeout=30)
            return result, [json.loads(line) for line in log.read_text().splitlines()]

    def test_copy_failure_restarts_only_original_running_containers(self):
        result, calls = self.run_migration("copy_failure")
        self.assertEqual(result.returncode, 23, result.stderr)
        self.assertEqual(calls[-1], ["compose", "-f", "docker-compose.yml", "start", "server", "admin"])
        self.assertFalse(any("up" in c and "--no-build" in c for c in calls))

    def test_cutover_failure_stops_new_stack_without_recreating_old(self):
        result, calls = self.run_migration("cutover_failure")
        self.assertEqual(result.returncode, 24, result.stderr)
        self.assertEqual(calls[-1][-4:], ["stop", "server", "collector", "admin"])
        self.assertFalse(any("start" in c for c in calls))
        self.assertEqual(sum("up" in c and "--no-build" in c for c in calls), 1)
        self.assertIn("reconcile", result.stderr.lower())

    def test_success_waits_for_health(self):
        result, calls = self.run_migration("success")
        self.assertEqual(result.returncode, 0, result.stderr)
        cutover = calls[-1]
        self.assertIn("--wait", cutover)
        self.assertEqual(cutover[cutover.index("--wait-timeout") + 1], "43")
        self.assertFalse(any("start" in c for c in calls))


if __name__ == "__main__":
    unittest.main()
