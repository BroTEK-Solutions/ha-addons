"""Fail unless a rebuilt kernel config differs from upstream's only as allowed.

Usage: check-config.py UPSTREAM_CONFIG NEW_CONFIG DRIVERS_TXT

Allowed differences:
  * a symbol listed in drivers.txt (drivers or their dependencies) that was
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


def parse(text: str) -> dict[str, str]:
    values: dict[str, str] = {}
    for line in text.splitlines():
        if match := SET.match(line):
            values[match.group(1)] = match.group(2)
        elif match := UNSET.match(line):
            values[match.group(1)] = "n"
    return values


def allowed_modules(text: str) -> set[str]:
    return {line.strip() for line in text.splitlines() if line.strip() and not line.startswith("#")}


def problems(upstream: dict[str, str], new: dict[str, str], modules: set[str]) -> list[str]:
    found = []
    for symbol in sorted(upstream.keys() | new.keys()):
        before, after = upstream.get(symbol), new.get(symbol)
        if before == after or symbol in TOOLCHAIN:
            continue
        if symbol in MUST_STAY_OFF and after in (None, "n"):
            continue
        if after == "m" and before in (None, "n") and symbol in modules:
            continue
        if before is None and after == "n":
            continue
        found.append(f"CONFIG_{symbol}: {before or 'absent'} -> {after or 'absent'}")
    return found


def main() -> None:
    if len(sys.argv) != 4:
        raise SystemExit(__doc__)
    upstream, new, drivers = (Path(argument).read_text() for argument in sys.argv[1:])
    found = problems(parse(upstream), parse(new), allowed_modules(drivers))
    if found:
        print("config differs from upstream beyond the allowed changes:", file=sys.stderr)
        for line in found:
            print(f"  {line}", file=sys.stderr)
        raise SystemExit(1)


if __name__ == "__main__":
    main()
