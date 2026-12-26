import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


class DocsFontsTest(unittest.TestCase):
    def test_bundled_assets_validate_without_network(self):
        script = Path(__file__).resolve().parents[2] / "docs/fetch_fonts.py"
        subprocess.run([sys.executable, str(script)], check=True)

    def test_missing_assets_fail_with_clear_message(self):
        script = Path(__file__).resolve().parents[2] / "docs/fetch_fonts.py"
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run(
                [sys.executable, str(script), "--directory", directory],
                capture_output=True, text=True,
            )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Vazirmatn", result.stderr)
