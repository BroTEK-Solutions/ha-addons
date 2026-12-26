"""AppArmor file rule checks for App image contracts."""

import re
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


_APPARMOR_FILE_PERMS = re.compile(r"^[rwalkmxipPuUcC]+$")
_APPARMOR_FILE_QUALIFIERS = frozenset({"audit", "deny", "allow", "owner", "file"})


def _strip_apparmor_comment(line: str) -> str:
    in_quotes = False
    escaped = False
    for idx, ch in enumerate(line):
        if escaped:
            escaped = False
            continue
        if ch == "\\":
            escaped = True
            continue
        if ch == '"':
            in_quotes = not in_quotes
            continue
        if ch == "#" and not in_quotes:
            return line[:idx].strip()
    return line.strip()


def _is_apparmor_path(token: str) -> bool:
    unquoted = token[1:-1] if len(token) >= 2 and token[0] == '"' and token[-1] == '"' else token
    return unquoted.startswith(("/", "@{"))


def is_writable_file_rule(rule: str) -> bool:
    """Return True if an AppArmor file rule grants write or append access."""
    body = _strip_apparmor_comment(rule)
    if body == "file,":
        return True
    if not body.endswith(","):
        return False
    body = body[:-1].strip()
    raw_tokens = re.findall(r'"(?:\\.|[^"\\])*"|\S+', body)
    tokens: list[str] = []
    for token in raw_tokens:
        if not token.startswith('"') and "->" in token:
            head = token.split("->", 1)[0]
            if head:
                tokens.append(head)
            break
        tokens.append(token)

    idx = 0
    denied = False
    while idx < len(tokens) and tokens[idx] in _APPARMOR_FILE_QUALIFIERS:
        if tokens[idx] == "deny":
            denied = True
        idx += 1
    if denied:
        return False

    rest = tokens[idx:]
    if len(rest) != 2:
        return False

    first, second = rest
    if _is_apparmor_path(first) and _APPARMOR_FILE_PERMS.fullmatch(second):
        perms = second
    elif _is_apparmor_path(second) and _APPARMOR_FILE_PERMS.fullmatch(first):
        perms = first
    else:
        return False

    return "w" in perms or "a" in perms


WRITABLE_RULE_CASES = (
    *_UNEXPECTED_WRITABLE_RULES,
    "/usr/** mrw,",
    "/usr/** kw,",
    "/usr/** ra,",
    "/usr/bin/helper rwPx,",
    "/usr/bin/helper rwPx -> helper,",
    "/usr/** rw, # trailing comment",
)
NON_WRITABLE_RULE_CASES = (
    "/{,**} rm,",
    "/etc/passwd r,",
    "@{PROC}/** r,",
    "/usr/bin/alloy ix,",
    "/etc/passwd r, # rw in comment",
    "network netlink raw,",
    "capability chown,",
    "capability dac_read_search,",
    "deny /tmp/** w,",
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
