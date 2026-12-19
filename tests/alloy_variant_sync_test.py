"""Contracts for scripts/sync_alloy_variants.py: source enumeration and isolation."""

from __future__ import annotations

import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import NoReturn

ROOT = Path(__file__).resolve().parents[1]
SYNC_SCRIPT = ROOT / "scripts/sync_alloy_variants.py"


def fail(message: str) -> NoReturn:
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


def run_git(repo: Path, *args: str) -> str:
    result = subprocess.run(
        ["git", "-C", str(repo), *args],
        check=True,
        text=True,
        capture_output=True,
    )
    return result.stdout


def run_sync(repo: Path, *args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(repo / "scripts/sync_alloy_variants.py"), *args],
        cwd=repo,
        text=True,
        capture_output=True,
        check=False,
    )


def seed_minimal_repo(repo: Path) -> None:
    (repo / "scripts").mkdir(parents=True)
    shutil.copy2(SYNC_SCRIPT, repo / "scripts/sync_alloy_variants.py")
    shutil.copy2(ROOT / ".release-please-manifest.json", repo / ".release-please-manifest.json")

    for source_root, destination_root in (
        (ROOT / "alloy", repo / "alloy"),
        (ROOT / "alloy_host_overlay", repo / "alloy_host_overlay"),
    ):
        tracked = run_git(ROOT, "ls-files", "-z", "--", source_root.name).split("\0")
        for rel in tracked:
            if not rel:
                continue
            src = ROOT / rel
            dst = repo / rel
            dst.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dst)

    (repo / "alloy_host").mkdir(parents=True, exist_ok=True)
    (repo / "alloy_host/CHANGELOG.md").write_text("# Changelog\n\nVariant-owned.\n")

    run_git(repo, "init", "-q")
    run_git(repo, "config", "user.email", "test@example.invalid")
    run_git(repo, "config", "user.name", "Test")
    run_git(repo, "add", ".")
    run_git(repo, "commit", "-q", "-m", "seed")


def check_checkout(checkout: Path, label: str) -> None:
    # Untracked junk in alloy/ or alloy_host_overlay/ must never reach alloy_host/
    # and must not break --check.
    untracked_src = checkout / "alloy/.DS_Store"
    untracked_overlay = checkout / "alloy_host_overlay/backup~"
    untracked_src.write_text("stray 127.0.0.1:12345 8099 homeassistant alloy\n")
    untracked_overlay.write_text("stray overlay\n")

    sync = run_sync(checkout)
    if sync.returncode != 0:
        fail(f"{label}: initial sync failed: {sync.stdout}{sync.stderr}")
    if (checkout / "alloy_host/.DS_Store").exists():
        fail(f"{label}: untracked file in alloy/ was copied into alloy_host/")
    if (checkout / "alloy_host/backup~").exists():
        fail(f"{label}: untracked file in alloy_host_overlay/ was copied into alloy_host/")
    if "Variant-owned." not in (checkout / "alloy_host/CHANGELOG.md").read_text():
        fail(f"{label}: variant-owned CHANGELOG.md was overwritten or removed")

    check = run_sync(checkout, "--check")
    if check.returncode != 0:
        fail(f"{label}: --check failed when only untracked source files exist: {check.stderr}")

    untracked_src.unlink()
    untracked_overlay.unlink()

    # Each standard-App forbidden token in a newly tracked file must fail sync.
    stray_cases = (
        ("loopback", "http://127.0.0.1:12345/metrics\n"),
        ("ingress port", "LISTEN_PORT=8099\n"),
        ("default instance", 'INSTANCE="homeassistant"\n'),
        ("collector slug", 'COLLECTOR="alloy"\n'),
    )
    stray_file = checkout / "alloy/rootfs/usr/share/alloy/stray.conf"
    for case_name, content in stray_cases:
        stray_file.write_text(content)
        run_git(checkout, "add", str(stray_file.relative_to(checkout)))
        failed_sync = run_sync(checkout)
        if failed_sync.returncode == 0:
            fail(f"{label}: stray {case_name} token did not fail sync_alloy_variants.py")
        if "leaked standard-App identifier" not in failed_sync.stderr:
            fail(
                f"{label}: stray {case_name} failed without isolation diagnostic: {failed_sync.stderr}"
            )
        failed_check = run_sync(checkout, "--check")
        if failed_check.returncode == 0:
            fail(f"{label}: stray {case_name} token did not fail --check")

    run_git(checkout, "rm", "-qf", str(stray_file.relative_to(checkout)))


def main() -> None:
    live = subprocess.run(
        [sys.executable, str(SYNC_SCRIPT), "--check"],
        cwd=ROOT,
        text=True,
        capture_output=True,
        check=False,
    )
    if live.returncode != 0:
        fail(f"live alloy_host/ is stale: {live.stdout}{live.stderr}")

    with tempfile.TemporaryDirectory() as tmp:
        tmp_path = Path(tmp)
        main_repo = tmp_path / "main"
        seed_minimal_repo(main_repo)
        check_checkout(main_repo, "main checkout")

        worktree = tmp_path / "linked-wt"
        run_git(main_repo, "worktree", "add", "-q", "-b", "test-wt", str(worktree))
        check_checkout(worktree, "linked worktree")

    print("Alloy variant generator isolation and git-tracked enumeration verified")


if __name__ == "__main__":
    main()
