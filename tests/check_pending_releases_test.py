"""Unit tests for the pre-tag GHCR verification and stuck-release gate."""

from __future__ import annotations

import base64
import importlib.util
import json
import sys
import unittest
from pathlib import Path

REPOSITORY_ROOT = Path(__file__).resolve().parents[1]
SCRIPT = REPOSITORY_ROOT / "scripts" / "check_pending_releases.py"

spec = importlib.util.spec_from_file_location("check_pending_releases", SCRIPT)
assert spec is not None and spec.loader is not None
gate = importlib.util.module_from_spec(spec)
sys.modules["check_pending_releases"] = gate
spec.loader.exec_module(gate)


def json_response(
    payload: object, status: int = 200, headers: dict[str, str] | None = None
) -> gate.HttpResponse:
    return gate.HttpResponse(
        status=status,
        headers=headers or {},
        body=json.dumps(payload).encode("utf-8"),
    )


def b64_yaml(text: str) -> dict[str, str]:
    return {"content": base64.b64encode(text.encode("utf-8")).decode("ascii")}


class StubTransport:
    """Deterministic HTTP responder for GitHub REST and GHCR OCI requests."""

    def __init__(self, routes: dict[str, list[gate.HttpResponse] | gate.HttpResponse]) -> None:
        self._routes = {
            url: list(value) if isinstance(value, list) else [value]
            for url, value in routes.items()
        }
        self.calls: list[str] = []

    def __call__(self, url: str, headers: dict[str, str]) -> gate.HttpResponse:
        self.calls.append(url)
        responses = self._routes.get(url)
        if not responses:
            return gate.HttpResponse(status=404, headers={}, body=b"not found")
        if len(responses) > 1:
            return responses.pop(0)
        return responses[0]


def make_index(*arches: str, include_attestation: bool = True) -> dict[str, object]:
    manifests: list[dict[str, object]] = [
        {"platform": {"os": "linux", "architecture": arch}} for arch in arches
    ]
    if include_attestation:
        manifests.append(
            {
                "platform": {"os": "unknown", "architecture": "unknown"},
                "annotations": {"vnd.docker.reference.type": "attestation-manifest"},
            }
        )
    return {"mediaType": "application/vnd.oci.image.index.v1+json", "manifests": manifests}


REPO = "BroTEK-Solutions/ha-addons"
ISSUES_URL = f"https://api.github.com/repos/{REPO}/issues?state=closed&labels=autorelease%3A+pending&per_page=100"


class CheckPendingReleasesTest(unittest.TestCase):
    def test_refresh_prs_proceeds_when_no_pending_merged_prs(self) -> None:
        transport = StubTransport({ISSUES_URL: json_response([])})

        run_rp, _ = gate.evaluate_gate(
            mode="refresh-prs",
            repo=REPO,
            token="tok",
            current_run_id=999,
            transport=transport,
            sleep=lambda _: None,
        )
        self.assertTrue(run_rp)

    def test_refresh_prs_defers_while_merged_release_has_active_build_run(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 500, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/500": json_response(
                    {
                        "number": 500,
                        "title": "release alloy",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "aaa111",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=aaa111&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 1001, "status": "in_progress"}]}
                ),
            }
        )

        run_rp, messages = gate.evaluate_gate(
            mode="refresh-prs",
            repo=REPO,
            token="tok",
            current_run_id=2002,
            transport=transport,
            sleep=lambda _: None,
        )
        self.assertFalse(run_rp)
        self.assertTrue(any("Deferring release PR refresh" in msg for msg in messages))

    def test_refresh_prs_fails_loudly_when_merged_release_is_stuck_without_active_run(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 501, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/501": json_response(
                    {
                        "number": 501,
                        "title": "release alloy",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "bbb222",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=bbb222&event=push&per_page=100": json_response(
                    {
                        "workflow_runs": [
                            {"id": 1001, "status": "completed", "conclusion": "failure"}
                        ]
                    }
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"no active Build Apps run.*#501"):
            gate.evaluate_gate(
                mode="refresh-prs",
                repo=REPO,
                token="tok",
                current_run_id=2002,
                transport=transport,
                sleep=lambda _: None,
            )

    def test_publish_skips_when_no_pending_merged_prs(self) -> None:
        transport = StubTransport({ISSUES_URL: json_response([])})

        run_rp, _ = gate.evaluate_gate(
            mode="publish",
            repo=REPO,
            token="tok",
            current_run_id=1001,
            transport=transport,
            sleep=lambda _: None,
        )
        self.assertFalse(run_rp)

    def test_publish_allows_tagging_when_all_pending_manifests_and_arches_verified(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 510, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/510": json_response(
                    {
                        "number": 510,
                        "title": "release alloy 2.7.0",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "ccc333",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/510/files?per_page=100": json_response(
                    [
                        {"filename": "alloy/config.yaml", "status": "modified"},
                        {"filename": "alloy/CHANGELOG.md", "status": "modified"},
                    ]
                ),
                f"https://api.github.com/repos/{REPO}/contents/alloy/config.yaml?ref=ccc333": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-alloy\nversion: 2.7.0\narch:\n  - amd64\n  - aarch64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-alloy:pull": json_response(
                    {"token": "ghcr-tok"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-alloy/manifests/2.7.0": json_response(
                    make_index("amd64", "arm64")
                ),
            }
        )

        run_rp, _ = gate.evaluate_gate(
            mode="publish",
            repo=REPO,
            token="tok",
            current_run_id=1001,
            transport=transport,
            sleep=lambda _: None,
        )
        self.assertTrue(run_rp)

    def test_publish_retries_transient_404_before_passing(self) -> None:
        sleeps: list[float] = []
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 511, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/511": json_response(
                    {
                        "number": 511,
                        "title": "release hwmon 0.3.3",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "ddd444",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/511/files?per_page=100": json_response(
                    [{"filename": "hwmon_drivers/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/contents/hwmon_drivers/config.yaml?ref=ddd444": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-hwmon-drivers\nversion: 0.3.3\narch:\n  - amd64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-hwmon-drivers:pull": json_response(
                    {"token": "ghcr-tok"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-hwmon-drivers/manifests/0.3.3": [
                    gate.HttpResponse(status=404, headers={}, body=b"not found"),
                    json_response(
                        {
                            "mediaType": "application/vnd.oci.image.manifest.v1+json",
                            "config": {"digest": "sha256:cfg1"},
                        }
                    ),
                ],
                "https://ghcr.io/v2/brotek-solutions/app-hwmon-drivers/blobs/sha256:cfg1": json_response(
                    {"architecture": "amd64"}
                ),
            }
        )

        run_rp, _ = gate.evaluate_gate(
            mode="publish",
            repo=REPO,
            token="tok",
            current_run_id=1001,
            transport=transport,
            max_attempts=3,
            retry_delay=1.5,
            sleep=sleeps.append,
        )
        self.assertTrue(run_rp)
        self.assertEqual(sleeps, [1.5])

    def test_publish_never_defers_to_current_run_id_when_own_manifest_missing(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 512, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/512": json_response(
                    {
                        "number": 512,
                        "title": "release alloy 2.7.0",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "eee555",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/512/files?per_page=100": json_response(
                    [{"filename": "alloy/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/contents/alloy/config.yaml?ref=eee555": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-alloy\nversion: 2.7.0\narch:\n  - amd64\n  - aarch64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-alloy:pull": json_response(
                    {"token": "ghcr-tok"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-alloy/manifests/2.7.0": gate.HttpResponse(
                    status=404, headers={}, body=b"not found"
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=eee555&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 7777, "status": "in_progress"}]}
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"PR #512.*not found in GHCR"):
            gate.evaluate_gate(
                mode="publish",
                repo=REPO,
                token="tok",
                current_run_id=7777,
                transport=transport,
                max_attempts=2,
                retry_delay=0,
                sleep=lambda _: None,
            )

    def test_publish_defers_for_back_to_back_merged_pr_queued_in_other_run(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response(
                    [{"number": 520, "pull_request": {}}, {"number": 521, "pull_request": {}}]
                ),
                f"https://api.github.com/repos/{REPO}/pulls/520": json_response(
                    {
                        "number": 520,
                        "title": "release alloy",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha520",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/521": json_response(
                    {
                        "number": 521,
                        "title": "release pdc",
                        "merged_at": "2026-12-20T00:00:30Z",
                        "merge_commit_sha": "sha521",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/520/files?per_page=100": json_response(
                    [{"filename": "alloy/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/pulls/521/files?per_page=100": json_response(
                    [{"filename": "grafana_pdc/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/contents/alloy/config.yaml?ref=sha520": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-alloy\nversion: 2.7.0\narch:\n  - amd64\n  - aarch64\n"
                    )
                ),
                f"https://api.github.com/repos/{REPO}/contents/grafana_pdc/config.yaml?ref=sha521": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-grafana-pdc\nversion: 1.3.3\narch:\n  - amd64\n  - aarch64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-alloy:pull": json_response(
                    {"token": "tok-alloy"}
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-grafana-pdc:pull": json_response(
                    {"token": "tok-pdc"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-alloy/manifests/2.7.0": json_response(
                    make_index("amd64", "arm64")
                ),
                "https://ghcr.io/v2/brotek-solutions/app-grafana-pdc/manifests/1.3.3": gate.HttpResponse(
                    status=404, headers={}, body=b"not found"
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=sha521&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 8888, "status": "queued"}]}
                ),
            }
        )

        run_rp, messages = gate.evaluate_gate(
            mode="publish",
            repo=REPO,
            token="tok",
            current_run_id=7777,
            transport=transport,
            max_attempts=1,
            retry_delay=0,
            sleep=lambda _: None,
        )
        self.assertFalse(run_rp)
        self.assertTrue(
            any("Deferring release tagging" in msg and "#521" in msg for msg in messages)
        )

    def test_publish_fails_when_multi_arch_manifest_is_missing_one_architecture(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 522, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/522": json_response(
                    {
                        "number": 522,
                        "title": "release pdc",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha522",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/522/files?per_page=100": json_response(
                    [{"filename": "grafana_pdc/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/contents/grafana_pdc/config.yaml?ref=sha522": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-grafana-pdc\nversion: 1.3.3\narch:\n  - amd64\n  - aarch64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-grafana-pdc:pull": json_response(
                    {"token": "tok-pdc"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-grafana-pdc/manifests/1.3.3": json_response(
                    make_index("amd64")
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=sha522&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 7777, "status": "in_progress"}]}
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"missing architecture\(s\) arm64"):
            gate.evaluate_gate(
                mode="publish",
                repo=REPO,
                token="tok",
                current_run_id=7777,
                transport=transport,
                max_attempts=1,
                retry_delay=0,
                sleep=lambda _: None,
            )

    def test_publish_fails_closed_when_pending_pr_modifies_no_app_config(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 523, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/523": json_response(
                    {
                        "number": 523,
                        "title": "weird release",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha523",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/523/files?per_page=100": json_response(
                    [{"filename": ".release-please-manifest.json", "status": "modified"}]
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"modified no App config files"):
            gate.evaluate_gate(
                mode="publish",
                repo=REPO,
                token="tok",
                current_run_id=7777,
                transport=transport,
                max_attempts=1,
                retry_delay=0,
                sleep=lambda _: None,
            )


if __name__ == "__main__":
    unittest.main()
