"""The config guard accepts only the changes adding driver modules implies."""

from __future__ import annotations

import subprocess
import sys
import tempfile
from pathlib import Path

CHECK = Path(__file__).resolve().parents[1] / "builder" / "check-config.py"
UPSTREAM = """\
CONFIG_CC_VERSION_TEXT="x86_64-buildroot-linux-gnu-gcc 13.4.0"
CONFIG_GCC_VERSION=130400
CONFIG_HZ=300
CONFIG_HWMON=y
CONFIG_SENSORS_CORETEMP=m
# CONFIG_SENSORS_NCT6775 is not set
# CONFIG_SENSORS_IT87 is not set
# CONFIG_GCC_PLUGINS is not set
CONFIG_PRINTK=y
"""
DRIVERS = "# comment\nSENSORS_NCT6775\nSENSORS_NCT6775_CORE\n"
ALLOWED = """\
CONFIG_CC_VERSION_TEXT="x86_64-linux-gnu-gcc-13 13.3.0"
CONFIG_GCC_VERSION=130300
CONFIG_HZ=300
CONFIG_HWMON=y
CONFIG_SENSORS_CORETEMP=m
CONFIG_SENSORS_NCT6775=m
CONFIG_SENSORS_NCT6775_CORE=m
# CONFIG_SENSORS_NCT6775_I2C is not set
# CONFIG_SENSORS_IT87 is not set
CONFIG_PRINTK=y
"""
REJECTED = {
    "a value change": ("CONFIG_HZ=300", "CONFIG_HZ=1000"),
    "built in instead of a module": ("CONFIG_SENSORS_NCT6775=m", "CONFIG_SENSORS_NCT6775=y"),
    "a module not in drivers.txt": ("# CONFIG_SENSORS_IT87 is not set", "CONFIG_SENSORS_IT87=m"),
    "a stock module turned off": (
        "CONFIG_SENSORS_CORETEMP=m",
        "# CONFIG_SENSORS_CORETEMP is not set",
    ),
    "a built-in option dropped": ("CONFIG_PRINTK=y\n", ""),
    "a new option turned on": ("CONFIG_PRINTK=y", "CONFIG_PRINTK=y\nCONFIG_NEW_THING=y"),
    "native CPU tuning": ("CONFIG_PRINTK=y", "CONFIG_PRINTK=y\nCONFIG_X86_NATIVE_CPU=y"),
}


def run(new: str) -> int:
    with tempfile.TemporaryDirectory() as directory:
        paths = []
        for name, text in (("upstream", UPSTREAM), ("new", new), ("drivers", DRIVERS)):
            path = Path(directory) / name
            path.write_text(text)
            paths.append(str(path))
        return subprocess.run(
            [sys.executable, str(CHECK), *paths], capture_output=True, check=False
        ).returncode


failures = []
if run(ALLOWED) != 0:
    failures.append("the allowed changes were rejected")
for case, (old, new) in REJECTED.items():
    if old not in ALLOWED:
        failures.append(f"{case}: fixture does not contain {old!r}")
    elif run(ALLOWED.replace(old, new)) != 1:
        failures.append(f"{case} was accepted")
if failures:
    raise SystemExit("FAIL: " + "; ".join(failures))
print(f"check-config: allowed set accepted, {len(REJECTED)} rejections enforced")
