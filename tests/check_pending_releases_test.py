"""Unit tests for the pre-tag GHCR verification and stuck-release gate."""

from __future__ import annotations

import base64
import importlib.util
import io
import json
import os
import sys
import tempfile
import unittest
import urllib.request
from contextlib import redirect_stderr, redirect_stdout
from email.message import Message
from pathlib import Path
from unittest import mock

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

    def test_refresh_prs_build_run_lookup_defers_when_active_run_appears(self) -> None:
        for statuses, expected_sleeps in [(("in_progress",), []), ((None, "queued"), [1.5])]:
            with self.subTest(statuses=statuses):
                sleeps: list[float] = []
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
                        f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=aaa111&event=push&per_page=100": [
                            json_response(
                                {
                                    "workflow_runs": [{"id": 1001, "status": status}]
                                    if status
                                    else []
                                }
                            )
                            for status in statuses
                        ],
                    }
                )

                run_rp, messages = gate.evaluate_gate(
                    mode="refresh-prs",
                    repo=REPO,
                    token="tok",
                    current_run_id=2002,
                    transport=transport,
                    max_attempts=2,
                    retry_delay=1.5,
                    sleep=sleeps.append,
                )
                self.assertFalse(run_rp)
                self.assertTrue(any("Deferring release PR refresh" in msg for msg in messages))
                self.assertEqual(sleeps, expected_sleeps)

    def test_refresh_prs_build_run_lookup_fails_with_all_observations(self) -> None:
        sleeps: list[float] = []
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
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=bbb222&event=push&per_page=100": [
                    json_response(
                        {
                            "workflow_runs": [
                                {"id": 1001, "status": "completed", "conclusion": "failure"}
                            ]
                        }
                    ),
                    json_response(
                        {
                            "workflow_runs": [
                                {"id": 1002, "status": "completed", "conclusion": "cancelled"},
                                {"id": 1003, "status": [], "conclusion": None},
                            ]
                        }
                    ),
                ],
            }
        )

        with self.assertRaisesRegex(
            gate.ReleaseGateError, r"no active Build Apps run.*#501"
        ) as exc:
            gate.evaluate_gate(
                mode="refresh-prs",
                repo=REPO,
                token="tok",
                current_run_id=2002,
                transport=transport,
                max_attempts=2,
                retry_delay=1.5,
                sleep=sleeps.append,
            )
        message = str(exc.exception)
        self.assertIn("id=1001, status='completed', conclusion='failure'", message)
        self.assertIn("id=1002, status='completed', conclusion='cancelled'", message)
        self.assertIn("id=1003, status=[], conclusion=None", message)
        self.assertEqual(sleeps, [1.5])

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

    def test_publish_build_run_lookup_reports_but_excludes_current_run(self) -> None:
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

        with self.assertRaisesRegex(gate.ReleaseGateError, r"PR #512.*not found in GHCR") as exc:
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

        self.assertIn("id=7777, status='in_progress', conclusion=None", str(exc.exception))
        self.assertIn("current run excluded", str(exc.exception))

    def test_publish_build_run_lookup_defers_for_late_queued_run(self) -> None:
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
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=sha521&event=push&per_page=100": [
                    json_response({"workflow_runs": []}),
                    json_response({"workflow_runs": [{"id": 8888, "status": "queued"}]}),
                ],
            }
        )

        run_rp, messages = gate.evaluate_gate(
            mode="publish",
            repo=REPO,
            token="tok",
            current_run_id=7777,
            transport=transport,
            max_attempts=2,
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

    def test_pagination_filters_non_prs_and_unmerged_closed_prs(self) -> None:
        page2 = f"{ISSUES_URL}&page=2"
        transport = StubTransport(
            {
                ISSUES_URL: json_response(
                    [
                        {"number": 600},
                        {"number": 601, "pull_request": {}},
                    ],
                    headers={"link": f'<{page2}>; rel="next"'},
                ),
                page2: json_response([{"number": 602, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/601": json_response(
                    {"number": 601, "title": "closed unmerged", "merged_at": None}
                ),
                f"https://api.github.com/repos/{REPO}/pulls/602": json_response(
                    {
                        "number": 602,
                        "title": "merged release",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha602",
                        "changed_files": 2,
                    }
                ),
            }
        )

        prs = gate.list_merged_pending_prs(transport, REPO, "tok")
        self.assertEqual(len(prs), 1)
        self.assertEqual(prs[0].number, 602)
        self.assertEqual(prs[0].changed_files, 2)

    def test_publish_fails_closed_when_pr_changed_files_exceeds_api_cap(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response([{"number": 603, "pull_request": {}}]),
                f"https://api.github.com/repos/{REPO}/pulls/603": json_response(
                    {
                        "number": 603,
                        "title": "giant release",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha603",
                        "changed_files": 3001,
                    }
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"exceeds GitHub's 3000-file API cap"):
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

    def test_publish_fails_loudly_when_one_pr_is_stuck_and_another_is_queued(self) -> None:
        transport = StubTransport(
            {
                ISSUES_URL: json_response(
                    [
                        {"number": 610, "pull_request": {}},
                        {"number": 611, "pull_request": {}},
                    ]
                ),
                f"https://api.github.com/repos/{REPO}/pulls/610": json_response(
                    {
                        "number": 610,
                        "title": "stuck alloy",
                        "merged_at": "2026-12-20T00:00:00Z",
                        "merge_commit_sha": "sha610",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/611": json_response(
                    {
                        "number": 611,
                        "title": "queued pdc",
                        "merged_at": "2026-12-20T00:00:30Z",
                        "merge_commit_sha": "sha611",
                    }
                ),
                f"https://api.github.com/repos/{REPO}/pulls/610/files?per_page=100": json_response(
                    [{"filename": "alloy/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/pulls/611/files?per_page=100": json_response(
                    [{"filename": "grafana_pdc/config.yaml", "status": "modified"}]
                ),
                f"https://api.github.com/repos/{REPO}/contents/alloy/config.yaml?ref=sha610": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-alloy\nversion: 2.7.0\narch:\n  - amd64\n"
                    )
                ),
                f"https://api.github.com/repos/{REPO}/contents/grafana_pdc/config.yaml?ref=sha611": json_response(
                    b64_yaml(
                        "image: ghcr.io/brotek-solutions/app-grafana-pdc\nversion: 1.3.3\narch:\n  - amd64\n"
                    )
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-alloy:pull": json_response(
                    {"token": "tok-alloy"}
                ),
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-grafana-pdc:pull": json_response(
                    {"token": "tok-pdc"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-alloy/manifests/2.7.0": gate.HttpResponse(
                    status=404, headers={}, body=b"not found"
                ),
                "https://ghcr.io/v2/brotek-solutions/app-grafana-pdc/manifests/1.3.3": gate.HttpResponse(
                    status=404, headers={}, body=b"not found"
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=sha610&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 7777, "status": "in_progress"}]}
                ),
                f"https://api.github.com/repos/{REPO}/actions/workflows/builder.yaml/runs?head_sha=sha611&event=push&per_page=100": json_response(
                    {"workflow_runs": [{"id": 8888, "status": "queued"}]}
                ),
            }
        )

        with self.assertRaisesRegex(gate.ReleaseGateError, r"PR #610"):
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

    def test_ghcr_unauthorized_manifest_fails_closed(self) -> None:
        transport = StubTransport(
            {
                "https://ghcr.io/token?service=ghcr.io&scope=repository:brotek-solutions/app-alloy:pull": json_response(
                    {"token": "tok-alloy"}
                ),
                "https://ghcr.io/v2/brotek-solutions/app-alloy/manifests/2.7.0": gate.HttpResponse(
                    status=403, headers={}, body=b"denied"
                ),
            }
        )
        target = gate.AppTarget(
            app="alloy",
            image="ghcr.io/brotek-solutions/app-alloy",
            registry_repo="brotek-solutions/app-alloy",
            version="2.7.0",
            oci_arches=frozenset({"amd64"}),
        )
        with self.assertRaisesRegex(gate.ReleaseGateError, r"HTTP 403"):
            gate.inspect_ghcr_arches(transport, target, "tok")

    def test_cross_origin_redirect_strips_authorization_header(self) -> None:
        handler = gate._CrossOriginAuthStrippingRedirectHandler()
        req = urllib.request.Request(
            "https://ghcr.io/v2/brotek-solutions/app-hwmon-drivers/blobs/sha256:abc",
            headers={"Authorization": "Bearer secret-token", "Accept": "application/json"},
        )
        headers = Message()
        cross = handler.redirect_request(
            req,
            io.BytesIO(),
            307,
            "Temporary Redirect",
            headers,
            "https://pkg-containers.githubusercontent.com/blobs/sha256:abc",
        )
        assert cross is not None
        self.assertNotIn("Authorization", cross.headers)
        self.assertNotIn("Authorization", cross.unredirected_hdrs)
        self.assertEqual(cross.headers.get("Accept"), "application/json")

        same = handler.redirect_request(
            req,
            io.BytesIO(),
            307,
            "Temporary Redirect",
            headers,
            "https://ghcr.io/v2/brotek-solutions/app-hwmon-drivers/blobs/sha256:def",
        )
        assert same is not None
        self.assertEqual(same.headers.get("Authorization"), "Bearer secret-token")

    def test_main_writes_github_output_and_escapes_workflow_commands(self) -> None:
        with tempfile.TemporaryDirectory() as tmpdir:
            output_file = Path(tmpdir) / "github_output"
            stdout = io.StringIO()
            stderr = io.StringIO()
            with (
                mock.patch.dict(
                    os.environ, {"GH_TOKEN": "tok", "GITHUB_OUTPUT": str(output_file)}, clear=False
                ),
                mock.patch.object(
                    gate, "evaluate_gate", return_value=(True, ["Verified all releases"])
                ),
                redirect_stdout(stdout),
                redirect_stderr(stderr),
            ):
                rc = gate.main(["--mode", "publish", "--repo", REPO, "--current-run-id", "7777"])
            self.assertEqual(rc, 0)
            self.assertEqual(output_file.read_text(encoding="utf-8"), "run_release_please=true\n")
            self.assertIn("Verified all releases", stdout.getvalue())

        stdout = io.StringIO()
        stderr = io.StringIO()
        with (
            mock.patch.dict(os.environ, {"GH_TOKEN": "tok"}, clear=False),
            mock.patch.object(
                gate,
                "evaluate_gate",
                side_effect=gate.ReleaseGateError("100% failed\r\n::set-output name=x::y"),
            ),
            redirect_stdout(stdout),
            redirect_stderr(stderr),
        ):
            rc = gate.main(["--mode", "publish", "--repo", REPO, "--current-run-id", "7777"])
        self.assertEqual(rc, 1)
        self.assertEqual(
            stderr.getvalue().strip(),
            "::error::100%25 failed%0D%0A::set-output name=x::y",
        )


if __name__ == "__main__":
    unittest.main()
