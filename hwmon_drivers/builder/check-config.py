"""Fail unless a rebuilt kernel config differs from upstream's only as allowed.

Usage:
  check-config.py UPSTREAM_CONFIG NEW_CONFIG DRIVERS_TXT
  check-config.py --drivers DRIVERS_TXT

Allowed differences:
  * a symbol listed in drivers.txt (drivers or `dep:` dependencies) that was
    off or absent upstream and is now built as a module;
  * a new symbol that is off;
  * toolchain identity (compiler and linker versions and capabilities), which
    necessarily differs from upstream's Buildroot toolchain;
  * GCC plugins and native-CPU tuning disappearing or staying off.
Anything else would change how the running kernel's structures are laid out,
so modules built against it could not be trusted.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

TOOLCHAIN = {
    "CC_VERSION_TEXT",
    "GCC_VERSION",
    "AS_VERSION",
    "LD_VERSION",
    "CC_HAS_MARCH_NATIVE",
    "CC_CAN_LINK",
    "CC_CAN_LINK_STATIC",
}
MUST_STAY_OFF = {"GCC_PLUGINS", "X86_NATIVE_CPU"}
SET = re.compile(r"^CONFIG_([A-Za-z0-9_]+)=(.*)$")
UNSET = re.compile(r"^# CONFIG_([A-Za-z0-9_]+) is not set$")
DRIVER_LINE = re.compile(r"^(?:(dep):)?([A-Z0-9_]+)$")


def parse(text: str) -> dict[str, str]:
    values: dict[str, str] = {}
    for line in text.splitlines():
        if match := SET.match(line):
            values[match.group(1)] = match.group(2)
        elif match := UNSET.match(line):
            values[match.group(1)] = "n"
    return values


def parse_drivers(text: str) -> tuple[list[str], list[str]]:
    drivers: list[str] = []
    deps: list[str] = []
    for lineno, raw in enumerate(text.splitlines(), 1):
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        match = DRIVER_LINE.match(line)
        if not match:
            raise ValueError(f"invalid drivers.txt line {lineno}: {raw!r}")
        prefix, symbol = match.groups()
        (deps if prefix == "dep" else drivers).append(symbol)
    return drivers, deps


def allowed_modules(text: str) -> set[str]:
    drivers, deps = parse_drivers(text)
    return set(drivers) | set(deps)


def problems(upstream: dict[str, str], new: dict[str, str], modules: set[str]) -> list[str]:
    found = []
    for symbol in sorted(upstream.keys() | new.keys()):
        before, after = upstream.get(symbol), new.get(symbol)
        if before == after or symbol in TOOLCHAIN:
            continue
        if symbol in MUST_STAY_OFF and before in (None, "n") and after in (None, "n"):
            continue
        if after == "m" and before in (None, "n") and symbol in modules:
            continue
        if before is None and after == "n":
            continue
        found.append(f"CONFIG_{symbol}: {before or 'absent'} -> {after or 'absent'}")
    return found


def main() -> None:
    try:
        if len(sys.argv) == 3 and sys.argv[1] == "--drivers":
            drivers, _ = parse_drivers(Path(sys.argv[2]).read_text())
            for symbol in drivers:
                print(symbol)
            return
        if len(sys.argv) != 4:
            raise SystemExit(__doc__)
        upstream, new, drivers_text = (Path(argument).read_text() for argument in sys.argv[1:])
        found = problems(parse(upstream), parse(new), allowed_modules(drivers_text))
    except ValueError as err:
        raise SystemExit(f"error: {err}") from err
    if found:
        print("config differs from upstream beyond the allowed changes:", file=sys.stderr)
        for line in found:
            print(f"  {line}", file=sys.stderr)
        raise SystemExit(1)


if __name__ == "__main__":
    main()
