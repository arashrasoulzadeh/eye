import hashlib
import os
import shutil
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parents[2] / 'deploy/backup/postgres-backup.sh'


class BackupPublication(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.backups = self.root / 'backups'
        self.bin = self.root / 'bin'
        self.bin.mkdir()
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ['PATH'],
                        DATABASE_URL='postgres://fixture.invalid/eye', BACKUP_DIR=str(self.backups),
                        BACKUP_RETENTION_DAYS='14', BACKUP_S3_URI='', BACKUP_REQUIRE_ENCRYPTION='false',
                        BACKUP_REQUIRE_REMOTE='false', BACKUP_REQUIRE_RECONCILIATION='false', BACKUP_AGE_RECIPIENT_FILE='', UPLOAD_LOG=str(self.root / 'uploads'))
        self.stub('pg_dump', '''#!/usr/bin/env python3
import os, pathlib, sys
paths = [a.split('=', 1)[1] for a in sys.argv if a.startswith('--file=')]
if paths: pathlib.Path(paths[0]).write_bytes(b'dump fixture')
else: sys.stdout.buffer.write(b'dump fixture')
if os.environ.get('FAIL_DUMP') == '1': sys.exit(1)
''')
        self.stub('date', '#!/bin/sh\nprintf "20260101T000000Z\\n"\n')
        self.stub('aws', '''#!/usr/bin/env python3
import os, sys
from pathlib import Path
with open(os.environ['UPLOAD_LOG'], 'a') as f: f.write(sys.argv[-1] + '\\n')
print('upload progress')
if os.environ.get('FAIL_UPLOAD') == '1' and sys.argv[-1].endswith('.sha256'): sys.exit(1)
''')

    def stub(self, name, body):
        path = self.bin / name
        path.write_text(body)
        path.chmod(0o755)

    def run_backup(self, **overrides):
        return subprocess.run(['bash', str(SCRIPT)], env={**self.env, **overrides},
                              capture_output=True, text=True, check=False)

    def check_pair(self, dump):
        sidecar = Path(str(dump) + '.sha256')
        self.assertEqual(sidecar.read_text().split(), [hashlib.sha256(dump.read_bytes()).hexdigest(), dump.name])
        self.assertEqual(dump.stat().st_mode & 0o777, 0o600)
        self.assertEqual(sidecar.stat().st_mode & 0o777, 0o600)

    def test_concurrent_same_second_backups_have_distinct_valid_pairs(self):
        commands = [subprocess.Popen(['bash', str(SCRIPT)], env=self.env, stdout=subprocess.PIPE,
                                     stderr=subprocess.PIPE, text=True) for _ in range(4)]
        paths = []
        for command in commands:
            stdout, stderr = command.communicate(timeout=10)
            self.assertEqual(command.returncode, 0, stderr)
            paths.append(Path(stdout.strip()))
        self.assertEqual(len(set(paths)), 4)
        for path in paths:
            self.check_pair(path)
        self.assertEqual(len(list(self.backups.iterdir())), 8)

    def test_failed_dump_leaves_no_published_or_staged_files(self):
        result = self.run_backup(FAIL_DUMP='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, '')
        self.assertEqual(list(self.backups.iterdir()), [])

    def test_checksum_failure_leaves_no_published_files(self):
        self.stub('sha256sum', '#!/bin/sh\nexit 1\n')
        result = self.run_backup()
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(list(self.backups.iterdir()), [])

    def test_upload_progress_does_not_pollute_stdout(self):
        result = self.run_backup(BACKUP_S3_URI='s3://fixture/backup/')
        self.assertEqual(result.returncode, 0, result.stderr)
        dump = Path(result.stdout.strip())
        self.check_pair(dump)
        self.assertIn('upload progress', result.stderr)
        self.assertEqual((self.root / 'uploads').read_text().splitlines(),
                         ['s3://fixture/backup/' + dump.name, 's3://fixture/backup/' + dump.name + '.sha256'])

    def test_failed_remote_checksum_upload_preserves_complete_local_pair(self):
        result = self.run_backup(BACKUP_S3_URI='s3://fixture/backup', FAIL_UPLOAD='1')
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(result.stdout, '')
        dumps = list(self.backups.glob('*.dump'))
        self.assertEqual(len(dumps), 1)
        self.check_pair(dumps[0])
        self.assertEqual(len(list(self.backups.iterdir())), 2)

    def test_required_encryption_or_remote_destination_fail_closed(self):
        for overrides in (
            dict(BACKUP_REQUIRE_ENCRYPTION='true'),
            dict(BACKUP_REQUIRE_REMOTE='true'),
            dict(BACKUP_REQUIRE_ENCRYPTION='not-a-bool'),
            dict(BACKUP_REQUIRE_REMOTE='not-a-bool'),
            dict(BACKUP_REQUIRE_RECONCILIATION='true'),
            dict(BACKUP_REQUIRE_RECONCILIATION='not-a-bool'),
            dict(BACKUP_AGE_RECIPIENT_FILE=str(self.root / 'missing')),
        ):
            self.assertNotEqual(self.run_backup(**overrides).returncode, 0)
            self.assertFalse(self.backups.exists())

    @unittest.skipUnless(shutil.which('age') and shutil.which('age-keygen'), 'real age CLI required')
    def test_encrypted_backup_contains_only_ciphertext_and_uploads_pair(self):
        identity = self.root / 'identity'
        recipients = self.root / 'recipients'
        subprocess.run(['age-keygen', '-o', str(identity)], check=True, capture_output=True)
        recipients.write_text(subprocess.check_output(['age-keygen', '-y', str(identity)], text=True))
        result = self.run_backup(BACKUP_AGE_RECIPIENT_FILE=str(recipients),
                                 BACKUP_REQUIRE_ENCRYPTION='true', BACKUP_REQUIRE_REMOTE='true',
                                 BACKUP_S3_URI='s3://fixture/backup')
        self.assertEqual(result.returncode, 0, result.stderr)
        dump = Path(result.stdout.strip())
        self.assertTrue(dump.name.endswith('.dump.age'))
        self.check_pair(dump)
        self.assertNotIn(b'dump fixture', dump.read_bytes())
        self.assertEqual(subprocess.check_output(['age', '-d', '-i', str(identity), str(dump)]), b'dump fixture')
        self.assertEqual(len(list(self.backups.iterdir())), 2)
        self.assertEqual((self.root / 'uploads').read_text().splitlines(),
                         ['s3://fixture/backup/' + dump.name, 's3://fixture/backup/' + dump.name + '.sha256'])
        failed = self.run_backup(BACKUP_AGE_RECIPIENT_FILE=str(recipients), BACKUP_REQUIRE_ENCRYPTION='true', FAIL_DUMP='1')
        self.assertNotEqual(failed.returncode, 0)
        self.assertEqual(len(list(self.backups.iterdir())), 2)

    def test_invalid_retention_fails_before_dump(self):
        self.assertNotEqual(self.run_backup(BACKUP_RETENTION_DAYS='-1').returncode, 0)
        self.assertFalse(self.backups.exists())


if __name__ == '__main__':
    unittest.main()
