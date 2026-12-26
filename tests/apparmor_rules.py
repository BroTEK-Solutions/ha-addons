"""AppArmor file rule checks for App image contracts."""

import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

_UNEXPECTED_WRITABLE_RULES = (
    "/usr/** a,",
    "owner /data/** rw,",
    "file, # blanket file rule",
)


class ImageContractAppArmorTests(unittest.TestCase):
    def test_rejects_unexpected_writes(self) -> None:
        root = Path(__file__).resolve().parents[1]
        with tempfile.TemporaryDirectory() as directory:
            fixture = Path(directory)
            (fixture / "tests").mkdir()
            shutil.copy2(__file__, fixture / "tests")
            for app in ("grafana_pdc", "smartctl_exporter"):
                app_dir = fixture / app
                shutil.copytree(root / app, app_dir)
                profile = app_dir / "apparmor.txt"
                original = profile.read_text()
                command = [sys.executable, str(app_dir / "tests/image-contract.test.py")]
                baseline = subprocess.run(
                    command, capture_output=True, text=True, check=False, timeout=10
                )
                self.assertEqual(baseline.returncode, 0, baseline.stderr)

                for rule in _UNEXPECTED_WRITABLE_RULES:
                    with self.subTest(app=app, rule=rule):
                        read_rule = "  /{,**} rm,\n"
                        self.assertIn(read_rule, original)
                        profile.write_text(original.replace(read_rule, f"{read_rule}  {rule}\n", 1))
                        result = subprocess.run(
                            command, capture_output=True, text=True, check=False, timeout=10
                        )
                        self.assertEqual(
                            result.returncode, 1, f"{app} accepted unexpected writable rule: {rule}"
                        )
                        self.assertIn(rule, result.stderr)


if __name__ == "__main__":
    unittest.main()
