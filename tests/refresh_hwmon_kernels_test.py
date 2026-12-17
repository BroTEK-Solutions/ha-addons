"""Tests for how the kernel refresh resolves a dev build to the commit that built it."""

from __future__ import annotations

import datetime
import importlib.util
import json
import unittest
from pathlib import Path
from unittest import mock

REPOSITORY_ROOT = Path(__file__).resolve().parents[1]
SCRIPT = REPOSITORY_ROOT / "scripts" / "refresh_hwmon_kernels.py"

spec = importlib.util.spec_from_file_location("refresh_hwmon_kernels", SCRIPT)
assert spec is not None and spec.loader is not None
refresh = importlib.util.module_from_spec(spec)
spec.loader.exec_module(refresh)


def utc(stamp: str) -> datetime.datetime:
    return datetime.datetime.fromisoformat(stamp).replace(tzinfo=datetime.UTC)


def run(head: str, created: str, updated: str) -> dict[str, str]:
    return {"head_sha": head, "created_at": created, "updated_at": updated}


class DevBuildRefTest(unittest.TestCase):
    def resolve(self, version: str, built: str, runs: list[dict[str, str]]) -> tuple[str, str]:
        urls: list[str] = []

        def fake_fetch(url: str) -> bytes:
            urls.append(url)
            return json.dumps({"workflow_runs": runs}).encode()

        with mock.patch.object(refresh, "fetch", fake_fetch):
            return refresh.haos_ref(version, utc(built)), urls[0]

    def test_reproducible_build_stamped_before_its_run_was_created(self) -> None:
        # Stamped with the head commit's time, 39 seconds before the run was created.
        runs = [run("a" * 40, "2026-12-15T17:28:27Z", "2026-12-15T22:55:11Z")]
        ref, _ = self.resolve("19.0.dev20261215", "2026-12-15T17:27:48", runs)
        self.assertEqual(ref, "a" * 40)

    def test_reproducible_build_ignores_a_run_that_was_running_when_the_commit_landed(self) -> None:
        # An earlier run still going at the commit's time is not the run that built it.
        runs = [
            run("e" * 40, "2026-12-15T09:00:00Z", "2026-12-15T18:00:00Z"),
            run("a" * 40, "2026-12-15T17:28:27Z", "2026-12-15T22:55:11Z"),
        ]
        ref, _ = self.resolve("19.0.dev20261215", "2026-12-15T17:27:48", runs)
        self.assertEqual(ref, "a" * 40)

    def test_reproducible_build_whose_run_starts_on_a_later_day_than_the_commit(self) -> None:
        runs = [run("a" * 40, "2026-12-16T00:10:00Z", "2026-12-16T04:00:00Z")]
        ref, url = self.resolve("19.0.dev20261216", "2026-12-15T17:27:48", runs)
        self.assertEqual(ref, "a" * 40)
        self.assertIn("created=2026-12-14..2026-12-16", url)

    def test_older_build_stamped_while_its_run_was_running(self) -> None:
        runs = [run("b" * 40, "2026-12-06T17:29:18Z", "2026-12-06T21:02:32Z")]
        ref, _ = self.resolve("19.0.dev20261206", "2026-12-06T18:30:00", runs)
        self.assertEqual(ref, "b" * 40)

    def test_two_runs_on_the_version_day_stay_ambiguous(self) -> None:
        runs = [
            run("a" * 40, "2026-12-15T17:28:27Z", "2026-12-15T22:55:11Z"),
            run("c" * 40, "2026-12-15T19:00:00Z", "2026-12-15T23:30:00Z"),
        ]
        with self.assertRaises(SystemExit) as caught:
            self.resolve("19.0.dev20261215", "2026-12-15T17:27:48", runs)
        self.assertIn("expected exactly one", str(caught.exception))

    def test_no_matching_run_stops(self) -> None:
        runs = [run("d" * 40, "2026-12-14T08:00:00Z", "2026-12-14T12:00:00Z")]
        with self.assertRaises(SystemExit) as caught:
            self.resolve("19.0.dev20261215", "2026-12-15T17:27:48", runs)
        self.assertIn("0 successful dev build runs", str(caught.exception))


if __name__ == "__main__":
    unittest.main()
