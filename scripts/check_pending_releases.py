"""Gate Release Please tagging and PR refreshes on verified GHCR publication state.

In manifest mode, Release Please's createReleases() sweeps every merged pull
request still carrying the `autorelease: pending` label, and createPullRequests()
silently aborts with exit 0 if any merged PR still carries that label.

This script closes both failure modes without invoking external CLIs:
- In `publish` mode (`workflow_call` after a release push), it checks every
  merged `autorelease: pending` PR's bumped App(s) against GHCR's OCI registry
  API. If all manifests and declared architectures exist, it allows Release
  Please to tag and create GitHub Releases. If any is still building in another
  active `Build Apps` push run (excluding `--current-run-id`), it defers tagging
  cleanly to that run. If any is missing with no other active build run, it
  fails loudly so an unpublished release can never be locked behind a protected
  Git tag.
- In `refresh-prs` mode (`schedule` / `workflow_dispatch`), it defers cleanly
  while a merged release PR is still publishing in an active `Build Apps` run
  and fails loudly if a merged release PR is stuck without an active run,
  preventing Release Please from silently freezing PR updates.
"""

from __future__ import annotations

import argparse
import base64
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path, PurePosixPath
from typing import Any

import yaml

CONFIG_FILENAMES = ("config.yaml", "config.yml", "config.json")
PENDING_LABEL = "autorelease: pending"
ACTIVE_RUN_STATUSES = frozenset({"queued", "in_progress", "waiting", "pending", "requested"})
HA_TO_OCI_ARCH: dict[str, str] = {
    "amd64": "amd64",
    "aarch64": "arm64",
    "armv7": "arm",
    "armhf": "arm",
    "i386": "386",
}
OCI_MANIFEST_ACCEPT = (
    "application/vnd.oci.image.index.v1+json, "
    "application/vnd.docker.distribution.manifest.list.v2+json, "
    "application/vnd.oci.image.manifest.v1+json, "
    "application/vnd.docker.distribution.manifest.v2+json"
)
LINK_NEXT_RE = re.compile(r'<([^>]+)>;\s*rel="next"')
DEFAULT_MAX_ATTEMPTS = 3
DEFAULT_RETRY_DELAY_SECONDS = 5.0
DEFAULT_HTTP_TIMEOUT_SECONDS = 20.0


class ReleaseGateError(RuntimeError):
    """Raised when release verification fails closed."""


@dataclass(frozen=True)
class HttpResponse:
    status: int
    headers: dict[str, str]
    body: bytes


Transport = Callable[[str, dict[str, str]], HttpResponse]
MAX_PR_FILES_API_LIMIT = 3000


class _CrossOriginAuthStrippingRedirectHandler(urllib.request.HTTPRedirectHandler):
    """Strip Authorization headers whenever a redirect crosses scheme or authority."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        redirected = super().redirect_request(req, fp, code, msg, headers, newurl)
        if redirected is None:
            return None
        old_parsed = urllib.parse.urlsplit(req.full_url)
        new_parsed = urllib.parse.urlsplit(redirected.full_url)
        if (old_parsed.scheme.lower(), old_parsed.netloc.lower()) != (
            new_parsed.scheme.lower(),
            new_parsed.netloc.lower(),
        ):
            for key in list(redirected.headers):
                if key.lower() == "authorization":
                    del redirected.headers[key]
            for key in list(redirected.unredirected_hdrs):
                if key.lower() == "authorization":
                    del redirected.unredirected_hdrs[key]
        return redirected


_HTTP_OPENER = urllib.request.build_opener(_CrossOriginAuthStrippingRedirectHandler())


def escape_workflow_command(message: str) -> str:
    """Escape characters that terminate or forge GitHub Actions workflow commands."""
    return message.replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")


def default_transport(url: str, headers: dict[str, str]) -> HttpResponse:
    request = urllib.request.Request(url, headers=headers)
    try:
        with _HTTP_OPENER.open(request, timeout=DEFAULT_HTTP_TIMEOUT_SECONDS) as response:
            return HttpResponse(
                status=int(response.status),
                headers={k.lower(): v for k, v in response.headers.items()},
                body=response.read(),
            )
    except urllib.error.HTTPError as error:
        body = error.read() if error.fp is not None else b""
        return HttpResponse(
            status=int(error.code),
            headers={k.lower(): v for k, v in error.headers.items()},
            body=body,
        )
    except urllib.error.URLError as error:
        raise ReleaseGateError(f"HTTP request failed for {url}: {error}") from error


@dataclass(frozen=True)
class PendingReleasePR:
    number: int
    title: str
    merge_commit_sha: str
    changed_files: int | None = None


@dataclass(frozen=True)
class AppTarget:
    app: str
    image: str
    registry_repo: str
    version: str
    oci_arches: frozenset[str]


def github_headers(token: str) -> dict[str, str]:
    headers = {
        "Accept": "application/vnd.github+json",
        "User-Agent": "ha-addons-release-gate",
        "X-GitHub-Api-Version": "2022-11-28",
    }
    if token:
        headers["Authorization"] = f"Bearer {token}"
    return headers


def github_get_json(
    transport: Transport,
    url: str,
    token: str,
) -> tuple[Any, dict[str, str]]:
    response = transport(url, github_headers(token))
    if response.status < 200 or response.status >= 300:
        detail = response.body.decode("utf-8", errors="replace").strip()[:300]
        raise ReleaseGateError(f"GitHub API {url} returned HTTP {response.status}: {detail}")
    try:
        return json.loads(response.body.decode("utf-8")), response.headers
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise ReleaseGateError(f"GitHub API {url} returned invalid JSON: {error}") from error


def github_get_paginated(transport: Transport, url: str, token: str) -> list[Any]:
    items: list[Any] = []
    next_url: str | None = url
    while next_url:
        payload, headers = github_get_json(transport, next_url, token)
        if not isinstance(payload, list):
            raise ReleaseGateError(f"Expected JSON array from {next_url}")
        items.extend(payload)
        link = headers.get("link", "")
        match = LINK_NEXT_RE.search(link)
        next_url = match.group(1) if match else None
    return items


def list_merged_pending_prs(
    transport: Transport,
    repo: str,
    token: str,
    api_base: str = "https://api.github.com",
) -> list[PendingReleasePR]:
    query = urllib.parse.urlencode({"state": "closed", "labels": PENDING_LABEL, "per_page": "100"})
    issues = github_get_paginated(transport, f"{api_base}/repos/{repo}/issues?{query}", token)
    merged: list[PendingReleasePR] = []
    for item in issues:
        if not isinstance(item, dict) or "pull_request" not in item:
            continue
        number = item.get("number")
        if not isinstance(number, int):
            continue
        pr_data, _ = github_get_json(transport, f"{api_base}/repos/{repo}/pulls/{number}", token)
        if not isinstance(pr_data, dict) or not pr_data.get("merged_at"):
            continue
        merge_sha = pr_data.get("merge_commit_sha")
        if not isinstance(merge_sha, str) or not merge_sha:
            raise ReleaseGateError(f"Merged release PR #{number} is missing merge_commit_sha")
        changed_files_raw = pr_data.get("changed_files")
        changed_files = changed_files_raw if isinstance(changed_files_raw, int) else None
        merged.append(
            PendingReleasePR(
                number=number,
                title=str(pr_data.get("title") or ""),
                merge_commit_sha=merge_sha,
                changed_files=changed_files,
            )
        )
    return merged


def parse_app_target(path: str, raw_content: str) -> AppTarget:
    parts = PurePosixPath(path).parts
    app = parts[0]
    data = json.loads(raw_content) if path.endswith(".json") else yaml.safe_load(raw_content)
    if not isinstance(data, dict):
        raise ReleaseGateError(f"{path} did not parse as a mapping")

    image = data.get("image")
    version = data.get("version")
    arches = data.get("arch")
    if not isinstance(image, str) or not image.startswith("ghcr.io/"):
        raise ReleaseGateError(f"{path} has unsupported or missing GHCR image: {image!r}")
    if not isinstance(version, str) or not version.strip():
        raise ReleaseGateError(f"{path} is missing a string root version")
    if not isinstance(arches, list) or not arches:
        raise ReleaseGateError(f"{path} is missing a non-empty arch list")

    oci_arches: set[str] = set()
    for arch in arches:
        if not isinstance(arch, str) or arch not in HA_TO_OCI_ARCH:
            raise ReleaseGateError(f"{path} declares unknown Home Assistant arch {arch!r}")
        oci_arches.add(HA_TO_OCI_ARCH[arch])

    registry_repo = image.removeprefix("ghcr.io/").lower()
    return AppTarget(
        app=app,
        image=image,
        registry_repo=registry_repo,
        version=version.strip(),
        oci_arches=frozenset(oci_arches),
    )


def targets_for_pr(
    transport: Transport,
    repo: str,
    pr: PendingReleasePR,
    token: str,
    api_base: str = "https://api.github.com",
) -> list[AppTarget]:
    if pr.changed_files is not None and pr.changed_files > MAX_PR_FILES_API_LIMIT:
        raise ReleaseGateError(
            f"Merged release PR #{pr.number} reports {pr.changed_files} changed files "
            f"(exceeds GitHub's {MAX_PR_FILES_API_LIMIT}-file API cap); refusing incomplete target scan"
        )
    files = github_get_paginated(
        transport,
        f"{api_base}/repos/{repo}/pulls/{pr.number}/files?per_page=100",
        token,
    )
    config_paths: list[str] = []
    for entry in files:
        if not isinstance(entry, dict) or entry.get("status") == "removed":
            continue
        filename = entry.get("filename")
        if not isinstance(filename, str):
            continue
        parts = PurePosixPath(filename).parts
        if len(parts) == 2 and parts[1] in CONFIG_FILENAMES:
            config_paths.append(filename)

    if not config_paths:
        raise ReleaseGateError(
            f"Merged release PR #{pr.number} ({pr.title}) modified no App config files; "
            "cannot verify published GHCR images"
        )

    targets: list[AppTarget] = []
    for path in sorted(set(config_paths)):
        encoded_path = urllib.parse.quote(path, safe="/")
        ref = urllib.parse.quote(pr.merge_commit_sha, safe="")
        payload, _ = github_get_json(
            transport,
            f"{api_base}/repos/{repo}/contents/{encoded_path}?ref={ref}",
            token,
        )
        encoded_content = payload.get("content") if isinstance(payload, dict) else None
        if not isinstance(encoded_content, str):
            raise ReleaseGateError(f"Could not read {path} at {pr.merge_commit_sha}")
        decoded = base64.b64decode(encoded_content).decode("utf-8")
        targets.append(parse_app_target(path, decoded))
    return targets


def ghcr_pull_token(
    transport: Transport,
    registry_repo: str,
    gh_token: str,
) -> str:
    scope = urllib.parse.quote(f"repository:{registry_repo}:pull", safe=":/")
    url = f"https://ghcr.io/token?service=ghcr.io&scope={scope}"
    headers = {"User-Agent": "ha-addons-release-gate"}
    if gh_token:
        credentials = base64.b64encode(f"x-access-token:{gh_token}".encode()).decode("ascii")
        headers["Authorization"] = f"Basic {credentials}"
    response = transport(url, headers)
    if response.status < 200 or response.status >= 300:
        detail = response.body.decode("utf-8", errors="replace").strip()[:200]
        raise ReleaseGateError(
            f"GHCR token exchange for {registry_repo} failed with HTTP {response.status}: {detail}"
        )
    data = json.loads(response.body.decode("utf-8"))
    token = data.get("token") if isinstance(data, dict) else None
    if not isinstance(token, str) or not token:
        raise ReleaseGateError(f"GHCR token exchange for {registry_repo} returned no token")
    return token


def inspect_ghcr_arches(
    transport: Transport,
    target: AppTarget,
    gh_token: str,
) -> tuple[bool, str]:
    """Return (verified, detail) for a target's GHCR manifest and expected arches."""
    registry_token = ghcr_pull_token(transport, target.registry_repo, gh_token)
    manifest_url = f"https://ghcr.io/v2/{target.registry_repo}/manifests/{target.version}"
    headers = {
        "Accept": OCI_MANIFEST_ACCEPT,
        "Authorization": f"Bearer {registry_token}",
        "User-Agent": "ha-addons-release-gate",
    }
    response = transport(manifest_url, headers)
    if response.status == 404:
        return False, f"{target.image}:{target.version} not found in GHCR"
    if response.status < 200 or response.status >= 300:
        detail = response.body.decode("utf-8", errors="replace").strip()[:200]
        raise ReleaseGateError(
            f"GHCR manifest lookup for {target.image}:{target.version} returned "
            f"HTTP {response.status}: {detail}"
        )

    payload = json.loads(response.body.decode("utf-8"))
    if not isinstance(payload, dict):
        return False, f"{target.image}:{target.version} returned a non-object manifest"

    manifests = payload.get("manifests")
    if isinstance(manifests, list):
        found_arches: set[str] = set()
        for descriptor in manifests:
            if not isinstance(descriptor, dict):
                continue
            annotations = descriptor.get("annotations")
            if (
                isinstance(annotations, dict)
                and annotations.get("vnd.docker.reference.type") == "attestation-manifest"
            ):
                continue
            platform = descriptor.get("platform")
            if not isinstance(platform, dict):
                continue
            arch = platform.get("architecture")
            if isinstance(arch, str) and arch and arch != "unknown":
                found_arches.add(arch)
        missing = sorted(target.oci_arches - found_arches)
        if missing:
            detail = (
                f"{target.image}:{target.version} is missing architecture(s) "
                f"{', '.join(missing)} (found: {', '.join(sorted(found_arches)) or 'none'})"
            )
            return False, detail
        return True, f"{target.image}:{target.version} verified ({', '.join(sorted(found_arches))})"

    config = payload.get("config")
    digest = config.get("digest") if isinstance(config, dict) else None
    if isinstance(digest, str) and digest:
        blob_url = f"https://ghcr.io/v2/{target.registry_repo}/blobs/{digest}"
        blob_response = transport(
            blob_url,
            {"Authorization": f"Bearer {registry_token}", "User-Agent": "ha-addons-release-gate"},
        )
        if blob_response.status < 200 or blob_response.status >= 300:
            detail = (
                f"{target.image}:{target.version} config blob lookup returned "
                f"HTTP {blob_response.status}"
            )
            return False, detail
        config_data = json.loads(blob_response.body.decode("utf-8"))
        arch = config_data.get("architecture") if isinstance(config_data, dict) else None
        found = {arch} if isinstance(arch, str) and arch else set()
        missing = sorted(target.oci_arches - found)
        if missing:
            detail = (
                f"{target.image}:{target.version} single manifest is missing architecture(s) "
                f"{', '.join(missing)} (found: {', '.join(sorted(found)) or 'none'})"
            )
            return False, detail
        return True, f"{target.image}:{target.version} verified ({', '.join(sorted(found))})"

    return (
        False,
        f"{target.image}:{target.version} manifest payload has neither manifests nor config",
    )


def verify_target_with_retries(
    transport: Transport,
    target: AppTarget,
    gh_token: str,
    *,
    max_attempts: int = DEFAULT_MAX_ATTEMPTS,
    retry_delay: float = DEFAULT_RETRY_DELAY_SECONDS,
    sleep: Callable[[float], None] = time.sleep,
) -> tuple[bool, str]:
    last_detail = ""
    for attempt in range(1, max_attempts + 1):
        try:
            verified, detail = inspect_ghcr_arches(transport, target, gh_token)
            if verified:
                return True, detail
            last_detail = detail
        except ReleaseGateError as error:
            last_detail = str(error)
        if attempt < max_attempts:
            sleep(retry_delay)
    return False, last_detail


def lookup_active_build_run(
    transport: Transport,
    repo: str,
    commit_sha: str,
    token: str,
    *,
    current_run_id: int | None = None,
    api_base: str = "https://api.github.com",
    max_attempts: int = DEFAULT_MAX_ATTEMPTS,
    retry_delay: float = DEFAULT_RETRY_DELAY_SECONDS,
    sleep: Callable[[float], None] = time.sleep,
) -> tuple[bool, str]:
    """Return whether another build is active, with observations on refusal."""
    query = urllib.parse.urlencode({"head_sha": commit_sha, "event": "push", "per_page": "100"})
    url = f"{api_base}/repos/{repo}/actions/workflows/builder.yaml/runs?{query}"
    observed: dict[str, None] = {}
    last_error: ReleaseGateError | None = None
    for attempt in range(1, max_attempts + 1):
        try:
            payload, _ = github_get_json(transport, url, token)
            runs = payload.get("workflow_runs") if isinstance(payload, dict) else None
            if not isinstance(runs, list):
                raise ReleaseGateError(f"Unexpected workflow_runs response for commit {commit_sha}")
        except ReleaseGateError as error:
            last_error = error
        else:
            last_error = None
            for run in runs:
                if not isinstance(run, dict):
                    continue
                run_id = run.get("id")
                status = run.get("status")
                conclusion = run.get("conclusion")
                excluded = current_run_id is not None and run_id == current_run_id
                if not excluded and isinstance(status, str) and status in ACTIVE_RUN_STATUSES:
                    return True, ""
                note = " (current run excluded)" if excluded else ""
                observed[f"id={run_id!r}, status={status!r}, conclusion={conclusion!r}{note}"] = (
                    None
                )
        if attempt < max_attempts:
            sleep(retry_delay)

    detail = f"observed runs: {', '.join(observed) or 'none'}"
    if last_error is not None:
        raise ReleaseGateError(f"{last_error}; {detail}") from last_error
    return False, detail


def evaluate_gate(
    *,
    mode: str,
    repo: str,
    token: str,
    current_run_id: int | None,
    transport: Transport = default_transport,
    max_attempts: int = DEFAULT_MAX_ATTEMPTS,
    retry_delay: float = DEFAULT_RETRY_DELAY_SECONDS,
    sleep: Callable[[float], None] = time.sleep,
) -> tuple[bool, list[str]]:
    """Return (run_release_please, messages) or raise ReleaseGateError to fail closed."""
    pending_prs = list_merged_pending_prs(transport, repo, token)
    messages: list[str] = []

    if mode == "refresh-prs":
        if not pending_prs:
            messages.append("No merged autorelease: pending PRs; proceeding with PR refresh.")
            return True, messages
        stuck: list[str] = []
        active: list[PendingReleasePR] = []
        for pr in pending_prs:
            has_active, detail = lookup_active_build_run(
                transport,
                repo,
                pr.merge_commit_sha,
                token,
                current_run_id=current_run_id,
                max_attempts=max_attempts,
                retry_delay=retry_delay,
                sleep=sleep,
            )
            if has_active:
                active.append(pr)
            else:
                stuck.append(f"#{pr.number} ({pr.merge_commit_sha[:7]}): {detail}")
        if stuck:
            summary = " | ".join(stuck)
            raise ReleaseGateError(
                f"Merged release PR(s) still carry '{PENDING_LABEL}' with no active Build Apps "
                f"run: {summary}. Recover the failed publication run before refreshing release PRs."
            )
        summary = ", ".join(f"#{pr.number}" for pr in active)
        notice = escape_workflow_command(
            f"Deferring release PR refresh while merged release PR(s) {summary} "
            "are still publishing on main."
        )
        messages.append(f"::notice::{notice}")
        return False, messages

    if mode != "publish":
        raise ReleaseGateError(f"Unsupported mode: {mode!r}")

    if not pending_prs:
        messages.append(
            "No merged autorelease: pending PRs found; skipping Release Please publish step."
        )
        return False, messages

    missing_by_pr: list[tuple[PendingReleasePR, list[str]]] = []
    for pr in pending_prs:
        targets = targets_for_pr(transport, repo, pr, token)
        pr_failures: list[str] = []
        for target in targets:
            verified, detail = verify_target_with_retries(
                transport,
                target,
                token,
                max_attempts=max_attempts,
                retry_delay=retry_delay,
                sleep=sleep,
            )
            if verified:
                messages.append(f"PR #{pr.number}: {detail}")
            else:
                pr_failures.append(detail)
        if pr_failures:
            missing_by_pr.append((pr, pr_failures))

    if not missing_by_pr:
        messages.append(
            f"Verified GHCR manifests for all {len(pending_prs)} merged pending release PR(s)."
        )
        return True, messages

    deferred: list[str] = []
    stuck_details: list[str] = []
    for pr, failures in missing_by_pr:
        has_active, detail = lookup_active_build_run(
            transport,
            repo,
            pr.merge_commit_sha,
            token,
            current_run_id=current_run_id,
            max_attempts=max_attempts,
            retry_delay=retry_delay,
            sleep=sleep,
        )
        if has_active:
            deferred.append(f"#{pr.number} ({'; '.join(failures)})")
        else:
            stuck_details.append(
                f"PR #{pr.number} ({pr.merge_commit_sha[:7]}): {'; '.join(failures)}; {detail}"
            )

    if stuck_details:
        raise ReleaseGateError(
            "Refusing to run Release Please tagging while unpublished release image(s) have no "
            f"active Build Apps run: {' | '.join(stuck_details)}. "
            "Rerun the failed Build Apps push run before tagging."
        )

    notice = escape_workflow_command(
        "Deferring release tagging to the in-flight Build Apps push run while "
        f"merged PR(s) finish publishing: {', '.join(deferred)}"
    )
    messages.append(f"::notice::{notice}")
    return False, messages


def write_output(run_release_please: bool, output_path: str | None) -> None:
    value = "true" if run_release_please else "false"
    if output_path:
        with Path(output_path).open("a", encoding="utf-8") as handle:
            handle.write(f"run_release_please={value}\n")
    else:
        print(f"run_release_please={value}")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=("publish", "refresh-prs"), required=True)
    parser.add_argument("--repo", required=True)
    parser.add_argument("--current-run-id", type=int, default=None)
    args = parser.parse_args(argv)

    token = os.environ.get("GH_TOKEN", "")
    try:
        run_release_please, messages = evaluate_gate(
            mode=args.mode,
            repo=args.repo,
            token=token,
            current_run_id=args.current_run_id,
        )
    except ReleaseGateError as error:
        print(f"::error::{escape_workflow_command(str(error))}", file=sys.stderr)
        return 1

    for message in messages:
        print(message)
    write_output(run_release_please, os.environ.get("GITHUB_OUTPUT"))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
