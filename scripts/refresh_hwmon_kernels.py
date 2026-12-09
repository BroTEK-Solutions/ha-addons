"""Refresh hwmon_drivers/kernels.json from Home Assistant's published versions.

For each board the App supports, this reads the stable, beta and dev versions
Home Assistant publishes, and pins for each distinct version: the RAUC bundle's
sha256, the kernel version inside it, the kernel.org source tarball's sha256
and the operating-system commit whose kernel patches built it. The image build
then rebuilds exactly those kernels, checking the bundle and kernel source
against their sha256 and fetching the patches by commit, so a release states
which kernels it supports.

A release resolves to the commit its tag names. A dev build has no tag, so it
resolves to the newest successful dev build run on its date. That is right
for the one daily build the dev channel publishes; a day with two successful
runs could pick the wrong one, which would show only as different patches.

Downloads each bundle it has not pinned before (about 250 MB). Set GH_TOKEN to
avoid GitHub's anonymous API rate limit when a dev build has to be resolved.
"""

from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import os
import re
import struct
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
KERNELS = ROOT / "hwmon_drivers" / "kernels.json"
BOARDS = ("generic-x86-64", "ova")
CHANNELS = ("stable", "beta", "dev")
VERSION_URL = "https://version.home-assistant.io/{channel}.json"
BUNDLE_URL = "https://os-artifacts.home-assistant.io/{version}/haos_{board}-{version}.raucb"
KERNEL_SUMS = "https://cdn.kernel.org/pub/linux/kernel/v{major}.x/sha256sums.asc"
GITHUB_API = "https://api.github.com/repos/home-assistant/operating-system"
DEV_VERSION = re.compile(r"^\d+\.\d+\.dev(\d{8})$")


def fetch(url: str) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": "ha-addons-hwmon-refresh"})
    token = os.environ.get("GH_TOKEN")
    if token and url.startswith(GITHUB_API):
        request.add_header("Authorization", f"Bearer {token}")
    with urllib.request.urlopen(request, timeout=600) as response:
        return response.read()


def download(url: str, destination: Path) -> str:
    digest = hashlib.sha256()
    request = urllib.request.Request(url, headers={"User-Agent": "ha-addons-hwmon-refresh"})
    with urllib.request.urlopen(request, timeout=600) as response, destination.open("wb") as handle:
        while chunk := response.read(1 << 20):
            digest.update(chunk)
            handle.write(chunk)
    return digest.hexdigest()


def kernel_version(bundle: Path, scratch: Path) -> str:
    """The kernel version string from the bzImage setup header in the bundle."""
    for name, source in (("b", bundle), ("k", scratch / "b" / "kernel.img")):
        subprocess.run(
            ["unsquashfs", "-q", "-n", "-f", "-d", str(scratch / name), str(source)],
            check=True,
            stdout=subprocess.DEVNULL,
        )
    image = next((scratch / "k").rglob("bzImage")).read_bytes()
    # boot protocol: kernel_version at 0x20e is an offset from 0x200.
    (pointer,) = struct.unpack_from("<H", image, 0x20E)
    text = image[pointer + 0x200 :].split(b"\0", 1)[0].decode()
    match = re.match(r"(\d+\.\d+\.\d+)-haos", text)
    if not match:
        raise SystemExit(f"unrecognised kernel version string {text!r}")
    return match.group(1)


def kernel_sha256(version: str) -> str:
    sums = fetch(KERNEL_SUMS.format(major=version.split(".")[0])).decode()
    for line in sums.splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[1] == f"linux-{version}.tar.xz":
            return parts[0]
    raise SystemExit(f"kernel.org lists no sha256 for linux-{version}.tar.xz")


def haos_ref(version: str) -> str:
    """The commit a release tag names, or the newest successful dev run that day."""
    dev = DEV_VERSION.match(version)
    if not dev:
        return json.loads(fetch(f"{GITHUB_API}/commits/{version}"))["sha"]
    day = datetime.datetime.strptime(dev.group(1), "%Y%m%d").date()
    runs = json.loads(
        fetch(
            f"{GITHUB_API}/actions/workflows/build.yaml/runs"
            f"?branch=dev&status=success&created={day.isoformat()}&per_page=20"
        )
    )["workflow_runs"]
    if not runs:
        raise SystemExit(f"no successful dev build found for {version}")
    return max(runs, key=lambda run: run["created_at"])["head_sha"]


def main() -> None:
    parser = argparse.ArgumentParser(description="Refresh hwmon_drivers/kernels.json.")
    parser.add_argument("--check", action="store_true", help="fail if kernels.json is not current")
    args = parser.parse_args()

    current = json.loads(KERNELS.read_text()) if KERNELS.exists() else []
    pinned = {(entry["board"], entry["version"]): entry for entry in current}
    wanted: list[dict] = []
    for board in BOARDS:
        versions = []
        for channel in CHANNELS:
            published = json.loads(fetch(VERSION_URL.format(channel=channel)))
            version = published.get("hassos", {}).get(board)
            if version and version not in versions:
                versions.append(version)
        for version in versions:
            if (board, version) in pinned:
                wanted.append(pinned[(board, version)])
                continue
            if args.check:
                raise SystemExit(f"kernels.json lacks {board} {version}: run just hwmon-kernels")
            with tempfile.TemporaryDirectory() as directory:
                scratch = Path(directory)
                bundle = scratch / "bundle.raucb"
                print(f"downloading {board} {version}", file=sys.stderr)
                bundle_sha = download(BUNDLE_URL.format(board=board, version=version), bundle)
                kernel = kernel_version(bundle, scratch)
            wanted.append(
                {
                    "board": board,
                    "version": version,
                    "bundle_sha256": bundle_sha,
                    "kernel": kernel,
                    "kernel_sha256": kernel_sha256(kernel),
                    "haos_ref": haos_ref(version),
                }
            )
    if args.check:
        if wanted != current:
            raise SystemExit("kernels.json lists versions Home Assistant no longer publishes")
        return
    KERNELS.write_text(json.dumps(wanted, indent=2) + "\n")
    print(f"kernels.json: {len(wanted)} entries", file=sys.stderr)


if __name__ == "__main__":
    main()
