import pathlib
import unittest
import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]


class BackupManifest(unittest.TestCase):
    def test_cronjob_uses_canonical_backup_image_and_dedicated_secret(self):
        manifest = yaml.safe_load((ROOT / "deploy/k8s/backup-cronjob.yaml").read_text())
        spec = manifest["spec"]
        self.assertEqual(spec["concurrencyPolicy"], "Forbid")
        self.assertGreater(spec["jobTemplate"]["spec"]["activeDeadlineSeconds"], 0)
        pod = spec["jobTemplate"]["spec"]["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        self.assertEqual(pod["restartPolicy"], "Never")
        container = pod["containers"][0]
        self.assertTrue(container["image"].startswith("ghcr.io/arashrasoulzadeh/eye-backup:"))
        self.assertNotIn("command", container)
        self.assertNotIn("args", container)
        self.assertEqual(container["envFrom"], [{"secretRef": {"name": "eye-backup-secrets"}}])
        env = {row["name"]: row for row in container["env"]}
        self.assertEqual(env["BACKUP_DIR"]["value"], "/backup")
        self.assertEqual(env["BACKUP_REQUIRE_ENCRYPTION"]["value"], "true")
        self.assertEqual(env["BACKUP_REQUIRE_REMOTE"]["value"], "true")
        self.assertEqual(env["BACKUP_REQUIRE_RECONCILIATION"]["value"], "true")
        self.assertEqual(env["BACKUP_AGE_RECIPIENT_FILE"]["value"], "/etc/eye-backup/recipients.txt")
        self.assertIn({"name":"recipients","mountPath":"/etc/eye-backup","readOnly":True},container["volumeMounts"])
        self.assertIn({"name":"recipients","secret":{"secretName":"eye-backup-recipients"}},pod["volumes"])
        self.assertEqual(container["securityContext"]["allowPrivilegeEscalation"], False)
        self.assertEqual(container["securityContext"]["capabilities"]["drop"], ["ALL"])

    def test_image_builds_canonical_script_and_includes_upload_cli(self):
        dockerfile = (ROOT / "deploy/backup/Dockerfile").read_text()
        self.assertIn("COPY deploy/backup/postgres-backup.sh", dockerfile)
        self.assertIn("awscli", dockerfile)
        self.assertIn(" age ", dockerfile)
        self.assertIn('ENTRYPOINT ["/usr/local/bin/eye-postgres-backup"]', dockerfile)


if __name__ == "__main__":
    unittest.main()
