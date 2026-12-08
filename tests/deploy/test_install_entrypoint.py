import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]


class InstallEntrypointTest(unittest.TestCase):
    def test_install_delegates_to_canonical_deploy(self):
        for status in (0, 17):
            with self.subTest(status=status), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp) / "checkout with spaces"
                deploy = root / "deploy"
                deploy.mkdir(parents=True)
                shutil.copy2(ROOT / "deploy/install.sh", deploy / "install.sh")
                delegate = deploy / "deploy.sh"
                delegate.write_text(
                    '#!/usr/bin/env bash\n'
                    'printf "%s\\n" "$DB_DRIVER" "$1" "$2"\n'
                    f'exit {status}\n'
                )
                delegate.chmod(0o700)
                env = dict(os.environ, DB_DRIVER="postgres", ADMIN_KEY="", API_KEY_SALT="")
                result = subprocess.run(
                    ["bash", str(deploy / "install.sh"), "first argument", "second"],
                    cwd=tmp, env=env, capture_output=True, text=True, timeout=5,
                )
                self.assertEqual(result.returncode, status, result.stderr)
                self.assertEqual(result.stdout.splitlines(), ["postgres", "first argument", "second"])


if __name__ == "__main__":
    unittest.main()
