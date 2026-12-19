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
DRIVERS = """\
# comment
SENSORS_NCT6775
# Selected by the drivers above - must not stop direct driver selection.
SENSORS_JC42
dep:SENSORS_NCT6775_CORE
dep:HWMON_VID
"""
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
    "an off option dropped": ("# CONFIG_SENSORS_IT87 is not set\n", ""),
    "a new option turned on": ("CONFIG_PRINTK=y", "CONFIG_PRINTK=y\nCONFIG_NEW_THING=y"),
    "native CPU tuning": ("CONFIG_PRINTK=y", "CONFIG_PRINTK=y\nCONFIG_X86_NATIVE_CPU=y"),
}


def run_check(
    new: str, *, upstream: str = UPSTREAM, drivers: str = DRIVERS
) -> subprocess.CompletedProcess[str]:
    with tempfile.TemporaryDirectory() as directory:
        paths = []
        for name, text in (("upstream", upstream), ("new", new), ("drivers", drivers)):
            path = Path(directory) / name
            path.write_text(text)
            paths.append(str(path))
        return subprocess.run(
            [sys.executable, str(CHECK), *paths],
            capture_output=True,
            text=True,
            check=False,
        )


def run_drivers(drivers: str) -> subprocess.CompletedProcess[str]:
    with tempfile.TemporaryDirectory() as directory:
        path = Path(directory) / "drivers.txt"
        path.write_text(drivers)
        return subprocess.run(
            [sys.executable, str(CHECK), "--drivers", str(path)],
            capture_output=True,
            text=True,
            check=False,
        )


failures: list[str] = []
if run_check(ALLOWED).returncode != 0:
    failures.append("the allowed changes were rejected")
for case, (old, new) in REJECTED.items():
    if old not in ALLOWED:
        failures.append(f"{case}: fixture does not contain {old!r}")
    elif run_check(ALLOWED.replace(old, new)).returncode != 1:
        failures.append(f"{case} was accepted")

upstream_gcc_plugins = UPSTREAM.replace("# CONFIG_GCC_PLUGINS is not set", "CONFIG_GCC_PLUGINS=y")
gcc_y_to_n = run_check(ALLOWED + "# CONFIG_GCC_PLUGINS is not set\n", upstream=upstream_gcc_plugins)
if gcc_y_to_n.returncode != 1 or "CONFIG_GCC_PLUGINS: y -> n" not in gcc_y_to_n.stderr:
    failures.append("GCC_PLUGINS y -> n was not rejected as expected")
gcc_y_to_absent = run_check(ALLOWED, upstream=upstream_gcc_plugins)
if (
    gcc_y_to_absent.returncode != 1
    or "CONFIG_GCC_PLUGINS: y -> absent" not in gcc_y_to_absent.stderr
):
    failures.append("GCC_PLUGINS y -> absent was not rejected as expected")
if run_check(ALLOWED + "# CONFIG_X86_NATIVE_CPU is not set\n").returncode != 0:
    failures.append("X86_NATIVE_CPU absent -> n was rejected")

listed = run_drivers(DRIVERS)
if listed.returncode != 0:
    failures.append(f"--drivers failed: {listed.stderr.strip()}")
elif listed.stdout.splitlines() != ["SENSORS_NCT6775", "SENSORS_JC42"]:
    failures.append(f"--drivers returned {listed.stdout.splitlines()!r}")

real_drivers = Path(__file__).resolve().parents[1] / "builder" / "drivers.txt"
real_listed = subprocess.run(
    [sys.executable, str(CHECK), "--drivers", str(real_drivers)],
    capture_output=True,
    text=True,
    check=False,
)
if real_listed.returncode != 0 or not real_listed.stdout.strip():
    failures.append(f"builder/drivers.txt failed to parse: {real_listed.stderr.strip()}")

for bad_line in ("dep:\n", "select:HWMON_VID\n", "SENSORS NCT6775\n"):
    if run_drivers(bad_line).returncode == 0:
        failures.append(f"--drivers accepted malformed line {bad_line!r}")
    if run_check(ALLOWED, drivers=bad_line).returncode == 0:
        failures.append(f"check accepted malformed drivers line {bad_line!r}")

if failures:
    raise SystemExit("FAIL: " + "; ".join(failures))
print(
    f"check-config: allowed set accepted, {len(REJECTED) + 2} rejections and driver parsing enforced"
)
