"""Refresh hwmon_drivers/kernels.json from Home Assistant's published versions.

For each board the App supports, this pins the stable, beta and dev versions
Home Assistant publishes, every release of the stable major and the major
before it, and the last release of the major before that. Home Assistant's
opt-in analytics (December 2026) put those three majors at about 95% of x86-64
and OVA installs; most of the rest run something older still. A release with no
bundle for a board (18.5 was Raspberry Pi only) is skipped for that board.

For each distinct version it pins: the RAUC bundle's
sha256, the kernel version inside it, the kernel.org source tarball's sha256
and the operating-system commit whose kernel patches built it. The image build
then rebuilds exactly those kernels, checking the bundle and kernel source
against their sha256 and fetching the patches by commit, so a release states
which kernels it supports.

A release resolves to the commit its tag names. A dev build has no tag, so it
resolves to the one successful dev build run that built it, or the refresh stops
rather than guess. Since Home Assistant OS made its builds reproducible
(operating-system#5266, 14 December 2026) the kernel's build timestamp
(`uname -v`) is the time of the last commit that changed the build, not the time
the build ran, so it precedes its run. The run is then the one successful run
created on the dev version's date, at or after that timestamp. An older build
stamped the time it ran, which must fall inside exactly one run.

`--check` makes no changes and fails when the stable release of any board is
not pinned, which is what users lose their sensors to first.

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
import urllib.error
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
RELEASE_VERSION = re.compile(r"^(\d+)\.(\d+)$")
# Every release of this many majors, counting the stable one, then the last
# release of one more.
ALL_RELEASE_MAJORS = 2


def fetch(url: str) -> bytes:
    request = urllib.request.Request(url, headers={"User-Agent": "ha-addons-hwmon-refresh"})
    token = os.environ.get("GH_TOKEN")
    if token and url.startswith(GITHUB_API):
        request.add_header("Authorization", f"Bearer {token}")
    with urllib.request.urlopen(request, timeout=600) as response:
        return response.read()


def published(url: str) -> bool:
    """Whether a URL answers a HEAD request, following redirects."""
    request = urllib.request.Request(
        url, method="HEAD", headers={"User-Agent": "ha-addons-hwmon-refresh"}
    )
    try:
        with urllib.request.urlopen(request, timeout=60):
            return True
    except urllib.error.HTTPError as error:
        if error.code == 404:
            return False
        raise


def download(url: str, destination: Path) -> str:
    digest = hashlib.sha256()
    request = urllib.request.Request(url, headers={"User-Agent": "ha-addons-hwmon-refresh"})
    with urllib.request.urlopen(request, timeout=600) as response, destination.open("wb") as handle:
        while chunk := response.read(1 << 20):
            digest.update(chunk)
            handle.write(chunk)
    return digest.hexdigest()


def kernel_identity(bundle: Path, scratch: Path) -> tuple[str, datetime.datetime]:
    """The kernel version and build time from the bzImage setup header in the bundle."""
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
    match = re.match(
        r"(\d+\.\d+\.\d+)-haos .*\) #\S+ .* (\w{3} \w{3} +\d+ [\d:]{8} UTC \d{4})$", text
    )
    if not match:
        raise SystemExit(f"unrecognised kernel version string {text!r}")
    built = datetime.datetime.strptime(match.group(2), "%a %b %d %H:%M:%S UTC %Y")
    return match.group(1), built.replace(tzinfo=datetime.UTC)


def kernel_sha256(version: str) -> str:
    sums = fetch(KERNEL_SUMS.format(major=version.split(".")[0])).decode()
    for line in sums.splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[1] == f"linux-{version}.tar.xz":
            return parts[0]
    raise SystemExit(f"kernel.org lists no sha256 for linux-{version}.tar.xz")


def haos_ref(version: str, built: datetime.datetime) -> str:
    """The commit a release tag names, or the dev build run that built this kernel."""
    if not DEV_VERSION.match(version):
        return json.loads(fetch(f"{GITHUB_API}/commits/{version}"))["sha"]
    day = datetime.datetime.strptime(version[-8:], "%Y%m%d").replace(tzinfo=datetime.UTC).date()
    since = (built - datetime.timedelta(days=1)).date().isoformat()
    until = max(built.date(), day).isoformat()
    runs = json.loads(
        fetch(
            f"{GITHUB_API}/actions/workflows/build.yaml/runs"
            f"?branch=dev&status=success&created={since}..{until}&per_page=100"
        )
    )["workflow_runs"]

    def moment(stamp: str) -> datetime.datetime:
        return datetime.datetime.fromisoformat(stamp)

    # A reproducible build is stamped with a commit's time, before its run was created.
    reproducible = [
        run
        for run in runs
        if moment(run["created_at"]).date() == day and built <= moment(run["created_at"])
    ]
    # An older build is stamped when it ran: after its run started, before it finished.
    running = [
        run for run in runs if moment(run["created_at"]) <= built <= moment(run["updated_at"])
    ]
    matches = reproducible or running
    if len(matches) != 1:
        raise SystemExit(
            f"{version}: {len(matches)} successful dev build runs match its kernel built at"
            f" {built.isoformat()}; expected exactly one"
        )
    return matches[0]["head_sha"]


def releases() -> list[str]:
    """The stable releases to support, newest first, whatever the board.

    Read from the tags, not the releases API: a page of releases carries every
    release note and runs to megabytes. A release is tagged X.Y (candidates are
    X.Y.rcN), and a tag with no bundle for a board is skipped later.
    """
    refs = json.loads(fetch(f"{GITHUB_API}/git/matching-refs/tags/"))
    tags = sorted(
        (
            (int(match.group(1)), int(match.group(2)))
            for ref in refs
            if (match := RELEASE_VERSION.match(ref["ref"].removeprefix("refs/tags/")))
        ),
        reverse=True,
    )
    newest = tags[0][0]
    keep = [tag for tag in tags if tag[0] > newest - ALL_RELEASE_MAJORS]
    older = [tag for tag in tags if tag[0] == newest - ALL_RELEASE_MAJORS]
    return [f"{major}.{minor}" for major, minor in keep + older[:1]]


def main() -> None:
    parser = argparse.ArgumentParser(description="Refresh hwmon_drivers/kernels.json.")
    parser.add_argument("--check", action="store_true", help="fail if kernels.json is not current")
    args = parser.parse_args()

    current = json.loads(KERNELS.read_text()) if KERNELS.exists() else []
    pinned = {(entry["board"], entry["version"]): entry for entry in current}
    channels = {
        channel: json.loads(fetch(VERSION_URL.format(channel=channel))).get("hassos", {})
        for channel in CHANNELS
    }
    if args.check:
        stale = [
            f"{board} {channels['stable'][board]}"
            for board in BOARDS
            if (board, channels["stable"].get(board)) not in pinned
        ]
        if stale:
            raise SystemExit(
                f"kernels.json lacks stable {', '.join(stale)}: run just hwmon-kernels"
            )
        return
    supported = releases()
    wanted: list[dict] = []
    for board in BOARDS:
        versions = [
            channels[channel][board] for channel in CHANNELS if channels[channel].get(board)
        ]
        versions += supported
        for version in dict.fromkeys(versions):
            if (board, version) in pinned:
                wanted.append(pinned[(board, version)])
                continue
            url = BUNDLE_URL.format(board=board, version=version)
            if not published(url):
                print(f"skipping {board} {version}: no bundle", file=sys.stderr)
                continue
            with tempfile.TemporaryDirectory() as directory:
                scratch = Path(directory)
                bundle = scratch / "bundle.raucb"
                print(f"downloading {board} {version}", file=sys.stderr)
                bundle_sha = download(url, bundle)
                kernel, built = kernel_identity(bundle, scratch)
            wanted.append(
                {
                    "board": board,
                    "version": version,
                    "bundle_sha256": bundle_sha,
                    "kernel": kernel,
                    "kernel_sha256": kernel_sha256(kernel),
                    "haos_ref": haos_ref(version, built),
                }
            )
    KERNELS.write_text(json.dumps(wanted, indent=2) + "\n")
    print(f"kernels.json: {len(wanted)} entries", file=sys.stderr)


if __name__ == "__main__":
    main()
