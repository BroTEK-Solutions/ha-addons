"""Regression checks for the multi-App build and test orchestration."""

from __future__ import annotations

import ast
import itertools
import json
import os
import re
import runpy
import struct
import subprocess
import sys
import tomllib
from pathlib import Path
from typing import NoReturn

import yaml

ROOT = Path(__file__).resolve().parents[1]


def fail(message: str) -> NoReturn:
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


def pinned_action(steps: list[dict], action: str, context: str) -> dict:
    matches = [step for step in steps if str(step.get("uses", "")).split("@", 1)[0] == action]
    if len(matches) != 1:
        fail(f"{context} must run exactly one {action} step")
    step = matches[0]
    if not re.fullmatch(re.escape(action) + r"@[0-9a-f]{40}", step["uses"]):
        fail(f"{context} must pin {action} to a full commit SHA")
    return step


def pinned_version(step: dict, key: str, context: str) -> str:
    version = str((step.get("with") or {}).get(key, ""))
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        fail(f"{context} must pin an explicit {key} version")
    return version


def third_party_imports(source: str) -> set[str]:
    """Top-level imports this repository does not ship and Python does not bundle."""
    modules: set[str] = set()
    for node in ast.walk(ast.parse(source)):
        if isinstance(node, ast.Import):
            modules.update(alias.name.split(".", 1)[0] for alias in node.names)
        elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
            modules.add(node.module.split(".", 1)[0])
    return {module for module in modules if module not in sys.stdlib_module_names}


def check_python_invocation(justfile: str) -> None:
    """Run owned scripts on the same locked interpreter and direct dependencies."""
    project = tomllib.loads((ROOT / "pyproject.toml").read_text())
    if (
        project["project"]["requires-python"] != ">=3.15"
        or (ROOT / ".python-version").read_text().strip() != "3.15"
        or project["tool"]["ruff"].get("per-file-target-version")
    ):
        fail("repository Python must use the 3.15 floor without per-file Ruff overrides")

    dev_requirements = project["dependency-groups"]["dev"]
    for script in sorted(ROOT.glob("**/*.py")):
        relative_path = script.relative_to(ROOT)
        if relative_path.parts[0] in {".git", ".venv"}:
            continue
        relative = relative_path.as_posix()
        source = script.read_text()
        for module in third_party_imports(source):
            distribution = "pyyaml" if module == "yaml" else module
            if not any(
                requirement.startswith(f"{distribution}==") for requirement in dev_requirements
            ):
                fail(f"{relative} imports {module} without pinning {distribution} in the project")
        if relative not in justfile:
            continue
        for line in justfile.splitlines():
            if line.lstrip().startswith("#"):
                continue
            if relative in line and f"uv run --locked python {relative}" not in line:
                fail(f"the justfile must invoke {relative} with `uv run --locked python`")

    for path in (
        "justfile",
        ".github/workflows/builder.yaml",
        "scripts/cloud-environment-setup.sh",
    ):
        if "pip install" in (ROOT / path).read_text():
            fail(f"{path} must provision Python through uv, not pip")


def check_python_ci(jobs: dict) -> None:
    """The jobs invoking Python must not rely on the runner's ambient interpreter."""
    for job, key, value in (
        ("init", "id", "filter"),
        ("synthetic-monitoring-test", "run", "just test-sm-image </dev/null"),
    ):
        steps = jobs[job]["steps"]
        setup = pinned_action(steps, "rknightion/.github/.github/actions/setup-uv", job)
        consumers = [step for step in steps if step.get(key) == value]
        if (
            len(consumers) != 1
            or steps.index(setup) >= steps.index(consumers[0])
            or setup.get("if")
            or setup.get("continue-on-error")
        ):
            fail(f"{job} must set up uv before its locked Python command")


def check_app_lint_results(steps: list[dict]) -> None:
    """Every App gets diagnostics, but continuing past a linter never hides failure."""
    linters = [
        step
        for step in steps
        if str(step.get("uses", "")).startswith("frenck/action-addon-linter@")
    ]
    apps = {
        "alloy",
        "grafana_pdc",
        "grafana_sm",
        "grafana_sm_browser",
        "hwmon_drivers",
        "alloy_host",
        "smartctl_exporter",
    }
    if {step.get("with", {}).get("path", "").removeprefix("./") for step in linters} != apps:
        fail("metadata lint must cover every App")
    for step in linters:
        if step.get("continue-on-error") is not True or step.get("if") != "${{ !cancelled() }}":
            fail("every App linter must run after earlier failures and preserve its outcome")
    aggregate = next((step for step in steps if step.get("id") == "app_lint_result"), None)
    if (
        not aggregate
        or aggregate.get("if") != "${{ !cancelled() }}"
        or aggregate.get("continue-on-error")
    ):
        fail("App lint results must be aggregated even after other quality failures")
    references = {f"${{{{ steps.{step['id']}.outcome }}}}": step for step in linters}
    if set(aggregate.get("env", {}).values()) != set(references):
        fail("App lint aggregation must consume every linter's outcome, not its conclusion")
    # Execute the shipped aggregation script. Two failures must both be reported;
    # a skipped linter must not accidentally turn an incomplete run green.
    cases = (
        (dict.fromkeys(apps, "success"), True),
        ({app: "failure" if app in {"alloy", "grafana_pdc"} else "success" for app in apps}, False),
        ({app: "skipped" if app == "grafana_sm" else "success" for app in apps}, False),
    )
    for outcomes, success in cases:
        environment = os.environ.copy()
        for key, reference in aggregate["env"].items():
            app = references[reference]["with"]["path"].removeprefix("./")
            environment[key] = outcomes[app]
        result = subprocess.run(
            ["bash", "-euo", "pipefail", "-c", aggregate["run"]],
            env=environment,
            capture_output=True,
            text=True,
            timeout=10,
            check=False,
        )
        if (result.returncode == 0) != success:
            fail(f"App lint aggregation returned {result.returncode} for {outcomes}")
        for app, outcome in outcomes.items():
            if outcome != "success" and f"{app}: {outcome}" not in result.stdout + result.stderr:
                fail(f"App lint aggregation hid {app}'s {outcome} result")


def check_image_calls(jobs: dict, reusable: dict) -> None:
    calls = {
        name
        for name, job in jobs.items()
        if job.get("uses") == "./.github/workflows/build-app.yaml"
    }
    for name, flag, apps, publish in (
        ("build-app", "build_required", "build_apps", False),
        ("publish-app", "published", "publish_apps", True),
    ):
        job = jobs[name]
        permissions = {"contents": "read"}
        if publish:
            permissions.update({"packages": "write", "id-token": "write"})
        if job.get("permissions") != permissions:
            fail(f"{name} must use the permissions for its image mode")
        for output in (flag, apps):
            if jobs["init"]["outputs"].get(output) != "${{ steps.filter.outputs." + output + " }}":
                fail(f"{name} must receive {output} from the App selector")
        if (
            job.get("with") != {"app": "${{ matrix.app }}", "publish": publish}
            or job.get("if") != f"needs.init.outputs.{flag} == 'true'"
            or job["strategy"]["matrix"]
            != {"app": "${{ fromJSON(needs.init.outputs." + apps + ") }}"}
        ):
            fail(f"{name} must process its selected Apps in the corresponding mode")
    if calls != {"build-app", "publish-app"}:
        fail("each image mode needs its own caller")
    if reusable["jobs"]["prepare"].get("permissions") != {"contents": "read"}:
        fail("App preparation must use contents read access")
    if "permissions" in reusable or any(
        "permissions" in reusable["jobs"][name] for name in ("build", "manifest")
    ):
        fail("image and manifest jobs must inherit the caller's permissions")
    images = [
        step
        for step in reusable["jobs"]["build"]["steps"]
        if "/build-image@" in step.get("uses", "")
    ]
    if len(images) != 2 or {step.get("if") for step in images} != {
        "${{ !inputs.publish }}",
        "inputs.publish",
    }:
        fail("the image steps must run in mutually exclusive modes")
    for step in images:
        publish = step["if"] == "inputs.publish"
        image = step["with"]
        if (
            image.get("push") != ("${{ inputs.publish }}" if publish else "false")
            or image.get("cosign") != ("true" if publish else "false")
            or image.get("container-registry-password")
            != ("${{ secrets.GITHUB_TOKEN }}" if publish else "")
        ):
            fail("the image action must use the selected publication mode")
    manifest = reusable["jobs"]["manifest"]
    if (
        manifest.get("if") != "inputs.publish"
        or manifest["steps"][0]["with"].get("cosign") != "true"
    ):
        fail("manifest signing must run for published Apps")


def check_required_job_outcomes(jobs: dict, prerequisites: set[str]) -> None:
    """Exercise the shipped required-check decision against real job-result shapes."""
    gate = jobs["ci-success"]
    steps = gate["steps"]
    if gate.get("if") != "always()" or len(steps) != 1:
        fail("the required gate must always evaluate all prerequisite results")
    step = steps[0]
    if (
        step.get("if")
        or step.get("continue-on-error")
        or step.get("env")
        != {
            "NEEDS_JSON": "${{ toJSON(needs) }}",
            "EVENT_NAME": "${{ github.event_name }}",
            "SAME_REPO": "${{ github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository }}",
        }
    ):
        fail(
            "the required gate must consume actual needs results without skipping or tolerating failure"
        )
    successful: dict[str, dict[str, str | dict[str, str]]] = {
        name: {"result": "success"} for name in prerequisites
    }
    successful["init"]["outputs"] = {"build_required": "true", "published": "false"}
    successful["publish-app"]["result"] = "skipped"
    pull_request_only = {"backlog-freeze"}
    # Each case is (needs, event name, same_repo, expected success).
    cases = [
        (successful, "pull_request", "true", True),
        (successful, "push", "true", True),
    ]

    def changed_case(
        job: str,
        result: str,
        changed: str = "true",
        published: str = "false",
    ) -> dict:
        case = json.loads(json.dumps(successful))
        case[job]["result"] = result
        case["init"]["outputs"]["build_required"] = changed
        case["init"]["outputs"]["published"] = published
        return case

    cases.append((changed_case("build-app", "skipped", "false"), "push", "true", True))
    cases.append((changed_case("publish-app", "success", "true", "true"), "push", "true", True))
    publish_only = changed_case("publish-app", "success", "false", "true")
    publish_only["build-app"]["result"] = "skipped"
    cases.append((publish_only, "push", "true", True))
    for job in prerequisites:
        for result in ("skipped", "failure", "cancelled"):
            for event in ("pull_request", "push"):
                # Only the pull-request-only jobs may be skipped off a pull request.
                allowed = (
                    job in pull_request_only and result == "skipped" and event != "pull_request"
                )
                published = "true" if job == "publish-app" else "false"
                cases.append(
                    (changed_case(job, result, published=published), event, "true", allowed)
                )
    cases.append((changed_case("security", "skipped"), "pull_request", "false", True))
    cases.append((changed_case("security", "failure"), "pull_request", "false", False))
    for changed in ("", "unknown"):
        cases.append((changed_case("build-app", "success", changed), "push", "true", False))
        cases.append((changed_case("build-app", "skipped", changed), "push", "true", False))
    for published in ("", "unknown"):
        cases.append(
            (changed_case("build-app", "success", "true", published), "push", "true", False)
        )
    cases.append((changed_case("init", "skipped", "false"), "push", "true", False))
    for needs, event, same_repo, success in cases:
        result = subprocess.run(
            ["bash", "-euo", "pipefail", "-c", step["run"]],
            env={
                **os.environ,
                "NEEDS_JSON": json.dumps(needs),
                "EVENT_NAME": event,
                "SAME_REPO": same_repo,
            },
            text=True,
            capture_output=True,
            timeout=10,
            check=False,
        )
        if (result.returncode == 0) != success:
            fail(
                f"required gate returned {result.returncode} for {event} same_repo={same_repo} {needs}: {result.stdout}{result.stderr}"
            )
    for job in sorted(pull_request_only):
        if jobs[job].get("if") != "github.event_name == 'pull_request'":
            fail(
                f"{job} must run on pull requests only, because its reusable fails on any other event"
            )
        if "uses" in jobs[job] and not re.fullmatch(
            r"rknightion/\.github/\.github/workflows/[a-z-]+\.yml@[0-9a-f]{40}", jobs[job]["uses"]
        ):
            fail(f"{job} must call its reusable workflow by full commit SHA")


def check_publication_concurrency(caller: dict) -> None:
    """Validate publication concurrency and ensure workflow lint uses no ignore exemptions."""
    expected = {
        "group": "${{ github.event_name == 'pull_request' && format('build-apps-pr-{0}', github.ref) || 'app-publication' }}",
        "cancel-in-progress": "${{ github.event_name == 'pull_request' }}",
        "queue": "${{ github.event_name == 'pull_request' && 'single' || 'max' }}",
    }
    if caller.get("concurrency") != expected:
        fail(
            "PRs must supersede their own checks; publications must share a non-cancelling max queue"
        )
    for path in sorted((ROOT / ".github/workflows").glob("*")):
        if path.suffix not in {".yml", ".yaml"}:
            continue
        workflow = yaml.safe_load(path.read_text())
        concurrency = workflow.get("concurrency")
        if path.name != "builder.yaml" and isinstance(concurrency, dict) and "queue" in concurrency:
            fail(f"unsupported additional queue context in {path.name}")
        for job in workflow.get("jobs", {}).values():
            concurrency = job.get("concurrency")
            if isinstance(concurrency, dict) and "queue" in concurrency:
                fail(f"unsupported job-level queue context in {path.name}")
    security = yaml.safe_load((ROOT / ".github/workflows/security.yml").read_text())
    lint_job = security["jobs"]["actionlint"]
    steps = lint_job.get("steps", [])
    guard_index = next(
        (i for i, step in enumerate(steps) if step.get("run") == "just test-workflows </dev/null"),
        -1,
    )
    lint_index = next(
        (i for i, step in enumerate(steps) if step.get("name") == "Run actionlint"), -1
    )
    if (
        lint_job.get("if") != "github.event_name != 'pull_request'"
        or lint_job.get("continue-on-error")
        or not 0 <= guard_index < lint_index
    ):
        fail("the mandatory queue guard must precede workflow lint off pull requests")
    for index in (guard_index, lint_index):
        if steps[index].get("if") or steps[index].get("continue-on-error"):
            fail("queue validation and workflow lint must not skip or tolerate failures")
    lint_script = steps[lint_index]["run"]
    if "arbitre --profile correctness --color=always" not in lint_script:
        fail("workflow lint must run arbitre --profile correctness --color=always")
    if re.search(r"(^|\s)(-ignore|--ignore|-i|--no-ignores)\b", lint_script):
        fail("workflow lint must not ignore diagnostics")


def check_queued_publication_selection(caller: dict) -> None:
    """Version pushes keep publishing work even when intervening pushes select nothing."""
    repository_class = runpy.run_path(str(ROOT / "tests/app_version_changed_test.py"))[
        "TemporaryRepository"
    ]
    repository = repository_class()
    try:
        repository.write(
            "scripts/app_version_changed.py", (ROOT / "scripts/app_version_changed.py").read_text()
        )
        for name in ("pyproject.toml", ".python-version", "uv.lock"):
            repository.write(name, (ROOT / name).read_text())
        repository.write(".gitignore", "/.venv/\n")
        repository.write("example/config.yaml", 'version: "1.0.0"\n')
        repository.write("other/config.yaml", 'version: "1.0.0"\n')
        base = repository.commit("initial")
        selector = next(
            step for step in caller["jobs"]["init"]["steps"] if step.get("id") == "filter"
        )
        # A running version push, a queued tracker push, another queued version
        # push, and another tracker push. Default single-pending concurrency
        # would discard work; check_publication_concurrency forbids that policy.
        for name, content, event, builds, publications in (
            ("example/config.yaml", 'version: "1.0.1"\n', "push", [], ["example"]),
            ("tracker", "first update\n", "push", [], []),
            ("example/config.yaml", 'version: "1.0.2"\n', "push", ["other"], ["example"]),
            ("tracker", "second update\n", "push", [], []),
            ("example/config.yaml", 'version: "1.0.3"\n', "pull_request", ["example", "other"], []),
        ):
            repository.write(name, content)
            head = repository.commit("fixture update")
            output = repository.path / "outputs"
            output.write_text("")
            environment = {
                **os.environ,
                "APPS": "example other",
                "CHANGED_FILES": name + (" other/config.yaml" if builds else ""),
                "EVENT_NAME": event,
                "TRIGGER_REF": "refs/heads/main",
                "BASE_SHA": base,
                "HEAD_SHA": head,
                "MONITORED_FILES": caller["env"]["MONITORED_FILES"],
                "GITHUB_OUTPUT": str(output),
            }
            result = subprocess.run(
                ["bash", "-euo", "pipefail", "-c", selector["run"]],
                env=environment,
                cwd=repository.path,
                text=True,
                capture_output=True,
                timeout=10,
                check=False,
            )
            if result.returncode:
                fail(f"queued App selection failed: {result.stderr}")
            values = dict(line.split("=", 1) for line in output.read_text().splitlines())
            if (
                values.get("build_required") != str(bool(builds)).lower()
                or values.get("published") != str(bool(publications)).lower()
                or json.loads(values["build_apps"]) != builds
                or json.loads(values["publish_apps"]) != publications
            ):
                fail(f"unexpected image selection for {event} {name}: {values}")
            base = head
    finally:
        repository.close()


def main() -> None:
    caller_path = ROOT / ".github/workflows/builder.yaml"
    reusable_path = ROOT / ".github/workflows/build-app.yaml"
    release_workflow_path = ROOT / ".github/workflows/release.yaml"
    release_config_path = ROOT / "release-please-config.json"
    release_manifest_path = ROOT / ".release-please-manifest.json"
    justfile_path = ROOT / "justfile"
    if not caller_path.exists():
        fail("the repository needs a changed-App builder workflow")
    if not justfile_path.is_file():
        fail("the repository needs a justfile task surface")

    caller = caller_path.read_text()
    reusable = reusable_path.read_text()
    justfile = justfile_path.read_text()
    caller_config = yaml.safe_load(caller)
    jobs = caller_config["jobs"]
    check_image_calls(jobs, yaml.safe_load(reusable))
    check_publication_concurrency(caller_config)
    check_queued_publication_selection(caller_config)
    check_app_lint_results(jobs["quality"]["steps"])

    for release_file in (
        release_workflow_path,
        release_config_path,
        release_manifest_path,
    ):
        if not release_file.is_file():
            fail(f"release automation is missing {release_file.relative_to(ROOT)}")

    release_workflow = release_workflow_path.read_text()
    release_config = json.loads(release_config_path.read_text())
    release_manifest = json.loads(release_manifest_path.read_text())

    expected_versions = {
        app: str(yaml.safe_load((ROOT / app / "config.yaml").read_text())["version"])
        for app in (
            "alloy",
            "grafana_pdc",
            "grafana_sm",
            "grafana_sm_browser",
            "hwmon_drivers",
            "alloy_host",
            "smartctl_exporter",
        )
    }
    # Separate per-App release PRs modify .release-please-manifest.json
    # independently, so non-package +FILLER sentinel keys separate adjacent
    # real entries and prevent Git 3-way merge conflicts.
    manifest_keys = list(release_manifest.keys())
    real_manifest = {
        key: value for key, value in release_manifest.items() if not key.endswith("+FILLER")
    }
    filler_manifest = {
        key: value for key, value in release_manifest.items() if key.endswith("+FILLER")
    }
    if real_manifest != expected_versions:
        fail("Release Please manifest versions must match the published App metadata")
    if any(value != "0.0.0" for value in filler_manifest.values()):
        fail("manifest +FILLER sentinel entries must stay pinned to 0.0.0")
    for previous, current in itertools.pairwise(manifest_keys):
        if not previous.endswith("+FILLER") and not current.endswith("+FILLER"):
            fail(
                f"adjacent real Apps {previous!r} and {current!r} in .release-please-manifest.json "
                "must be separated by a +FILLER entry to avoid parallel release PR merge conflicts"
            )
    if release_config.get("include-component-in-tag") is not True:
        fail("per-App Git tags must include the component name")
    if release_config.get("include-v-in-tag") is not True:
        fail("per-App Git tags must retain the conventional v prefix")
    if release_config.get("separate-pull-requests") is not True:
        fail("each App must ship via its own independent release PR")
    if release_config.get("initial-version") != "0.1.0":
        fail("new Apps must default to initial-version 0.1.0 so 0.0.0 bootstraps cleanly")
    if "release-please--branches--main--components--hwmon-drivers" not in release_workflow:
        fail("the release workflow must auto-merge kernel-refresh-only hwmon_drivers releases")

    expected_components = {
        "alloy": "alloy",
        "alloy_host": "alloy-host",
        "grafana_pdc": "grafana-pdc",
        "grafana_sm": "grafana-sm",
        "grafana_sm_browser": "grafana-sm-browser",
        "hwmon_drivers": "hwmon-drivers",
        "smartctl_exporter": "smartctl-exporter",
    }
    expected_excluded_tests = {
        "alloy": ["alloy/tests"],
        "grafana_pdc": ["grafana_pdc/tests"],
        "hwmon_drivers": ["hwmon_drivers/tests"],
        "smartctl_exporter": ["smartctl_exporter/tests"],
    }
    packages = release_config.get("packages", {})
    if set(packages) != set(expected_components):
        fail("Release Please must manage exactly the current App directories")
    for app, component in expected_components.items():
        package = packages[app]
        if package.get("component") != component:
            fail(f"{app} must use release component {component}")
        if package.get("release-type") != "simple":
            fail(f"{app} must use the simple semantic release strategy")
        expected_extra_file = (
            {"type": "generic", "path": "config.yaml"}
            if app in {"alloy_host", "grafana_sm", "grafana_sm_browser"}
            else {"type": "yaml", "path": "config.yaml", "jsonpath": "$.version"}
        )
        if package.get("extra-files") != [expected_extra_file]:
            fail(f"{app} release must update its config.yaml root version")
        if package.get("exclude-paths") != expected_excluded_tests.get(app):
            fail(
                f"{app} exclude-paths must be {expected_excluded_tests.get(app)!r}, "
                f"got {package.get('exclude-paths')!r}"
            )

    for app in ("alloy_host", "grafana_sm", "grafana_sm_browser"):
        config_text = (ROOT / app / "config.yaml").read_text()
        if not re.search(
            r"^version:\s+\S+\s+# x-release-please-version$",
            config_text,
            re.MULTILINE,
        ):
            fail(f"{app} version must use the formatting-preserving release annotation")

    hwmon_workflow = (ROOT / ".github/workflows/hwmon-kernels.yaml").read_text()
    release_config_yaml = yaml.safe_load(release_workflow)
    hwmon_config_yaml = yaml.safe_load(hwmon_workflow)
    release_job = release_config_yaml["jobs"]["release"]
    release_steps = release_job["steps"]
    pinned_action(release_steps, "googleapis/release-please-action", "release")
    pinned_action(release_steps, "rknightion/.github/.github/actions/setup-uv", "release")
    for wf_label, job_cfg in (
        ("release", release_job),
        ("hwmon-kernels", hwmon_config_yaml["jobs"]["refresh"]),
    ):
        app_step = pinned_action(job_cfg["steps"], "actions/create-github-app-token", wf_label)
        app_with = app_step.get("with") or {}
        if app_with.get("client-id") != "${{ vars.RELEASE_APP_CLIENT_ID }}":
            fail(f"{wf_label} must identify the release App via vars.RELEASE_APP_CLIENT_ID")
        if "private-key" in app_with:
            fail(f"{wf_label} must authenticate via OIDC workload federation, not private-key")
        if (
            app_with.get("permission-contents") != "write"
            or app_with.get("permission-pull-requests") != "write"
        ):
            fail(f"{wf_label} must explicitly scope App token to contents and pull-requests write")
        if (job_cfg.get("permissions") or {}).get("id-token") != "write":
            fail(f"{wf_label} must grant id-token: write for GitHub App OIDC exchange")
    expected_release_permissions = {
        "actions": "read",
        "contents": "read",
        "id-token": "write",
        "packages": "read",
        "pull-requests": "read",
    }
    if (release_job.get("permissions") or {}) != expected_release_permissions:
        fail("release job must grant only read-only gate permissions plus id-token: write")
    if release_job.get("if") != "github.ref == 'refs/heads/main'":
        fail("release job must refuse direct execution outside refs/heads/main")
    release_triggers = release_config_yaml.get(True) or {}
    for trigger in ("workflow_call", "schedule", "workflow_dispatch"):
        if trigger not in release_triggers:
            fail(f"release workflow must declare {trigger} trigger")
    if "push" in release_triggers:
        fail("release workflow must not declare a direct push trigger")
    for bad_event_check in (
        "github.event_name == 'workflow_call'",
        "github.event_name != 'workflow_call'",
    ):
        if bad_event_check in release_workflow:
            fail(
                "release workflow must detect reusable publish calls via inherited "
                f"`github.event_name == 'push'`, not `{bad_event_check}`"
            )
    release_concurrency = release_job.get("concurrency") or {}
    expected_release_group = (
        "${{ github.event_name == 'push' && "
        "format('release-please-publish-{0}', github.run_id) || 'release-please-refresh' }}"
    )
    if (
        release_concurrency.get("cancel-in-progress") is not False
        or release_concurrency.get("group") != expected_release_group
    ):
        fail(
            "release workflow concurrency must isolate push-triggered publish calls per run_id "
            "and serialize refresh runs without cancelling queued runs"
        )
    release_steps = release_job.get("steps") or []
    gate_step = next((step for step in release_steps if step.get("id") == "gate"), None)
    if (
        gate_step is None
        or (gate_step.get("env") or {}).get("MODE")
        != "${{ github.event_name == 'push' && 'publish' || 'refresh-prs' }}"
        or "scripts/check_pending_releases.py" not in str(gate_step.get("run", ""))
        or "--current-run-id" not in str(gate_step.get("run", ""))
    ):
        fail("release workflow gate step must select publish on inherited push and pass run_id")
    token_step = next((step for step in release_steps if step.get("id") == "app-token"), None)
    if (
        token_step is None
        or token_step.get("if") != "steps.gate.outputs.run_release_please == 'true'"
    ):
        fail(
            "release workflow must gate OIDC token minting on steps.gate.outputs.run_release_please"
        )
    rp_step = pinned_action(release_steps, "googleapis/release-please-action", "release.yaml")
    rp_with = rp_step.get("with") or {}
    if rp_step.get("if") != "steps.gate.outputs.run_release_please == 'true'":
        fail("release-please step must be gated on steps.gate.outputs.run_release_please")
    expected_rp_with = {
        "token": "${{ steps.app-token.outputs.token }}",
        "config-file": "release-please-config.json",
        "manifest-file": ".release-please-manifest.json",
        "target-branch": "main",
        "skip-github-release": "${{ github.event_name != 'push' }}",
        "skip-github-pull-request": "${{ github.event_name == 'push' }}",
    }
    for key, value in expected_rp_with.items():
        if rp_with.get(key) != value:
            fail(f"release-please step must set {key}: {value!r} (got {rp_with.get(key)!r})")
    hwmon_automerge_step = next(
        (step for step in release_steps if "Hardware Sensor Drivers" in str(step.get("name", ""))),
        None,
    )
    if (
        hwmon_automerge_step is None
        or hwmon_automerge_step.get("if")
        != "github.event_name != 'push' && steps.gate.outputs.run_release_please == 'true'"
    ):
        fail(
            "hwmon_drivers auto-merge step must run only on non-push refresh runs when gate passes"
        )

    if (
        "pull_request:" not in caller
        or "branches:" in caller.split("pull_request:", 1)[1].split("push:", 1)[0]
    ):
        fail("stacked pull requests must run the builder regardless of base branch")
    for app_file in ("config.yaml", "Dockerfile", "rootfs", "apparmor.txt"):
        if app_file not in caller:
            fail(f"changed-App detection must monitor {app_file}")
    test_lanes = {
        "quality",
        "pdc-test",
        "alloy-generator-test",
        "alloy-init-test",
        "synthetic-monitoring-test",
        "hwmon-test",
        "smartctl-test",
    }
    if "test" in jobs or not test_lanes.issubset(jobs):
        fail("independent repository and App tests must use seven parallel jobs")

    def job_text(job_name: str) -> str:
        return json.dumps(jobs[job_name], sort_keys=True)

    expected_recipes = {
        "quality": ("just check",),
        "pdc-test": (
            "just test-pdc-image",
            "just setup-apparmor-tests",
            "just test-pdc-apparmor",
        ),
        "alloy-generator-test": (
            "just test-alloy-image",
            "just setup-apparmor-tests",
            "just test-alloy-apparmor",
        ),
        "alloy-init-test": ("just test-alloy-init",),
        "synthetic-monitoring-test": ("just test-sm-image",),
        "hwmon-test": (
            "just test-hwmon-image",
            "just setup-apparmor-tests",
            "just test-hwmon-apparmor",
        ),
        "smartctl-test": (
            "just test-smartctl-image",
            "just setup-apparmor-tests",
            "just test-smartctl-apparmor",
        ),
    }
    for job_name, recipes in expected_recipes.items():
        lane = job_text(job_name)
        for recipe in recipes:
            if recipe not in lane:
                fail(f"{job_name} must run: {recipe}")
        for step in jobs[job_name].get("steps", []):
            run = step.get("run")
            if isinstance(run, str) and run.startswith("just ") and not run.endswith(" </dev/null"):
                fail(f"{job_name} must run just with stdin from /dev/null")

    for job_name, recipe in (
        ("alloy-generator-test", "test-alloy-apparmor"),
        ("pdc-test", "test-pdc-apparmor"),
        ("hwmon-test", "test-hwmon-apparmor"),
        ("smartctl-test", "test-smartctl-apparmor"),
    ):
        job = jobs[job_name]
        if job.get("continue-on-error") or "if" in job:
            fail(f"{job_name} confinement job must be unconditional and must propagate failures")
        step = next(step for step in job["steps"] if step.get("run") == f"just {recipe} </dev/null")
        if step.get("continue-on-error") or "if" in step:
            fail(f"{recipe} must be an unconditional, required runtime check")

    # Renovate owns the values; the contract owns pinning and consistency.
    just_pins = set()
    for lane in sorted(test_lanes):
        step = pinned_action(jobs[lane]["steps"], "extractions/setup-just", lane)
        just_pins.add((step["uses"], pinned_version(step, "just-version", lane)))
    if len(just_pins) != 1:
        fail("all lanes must use the same setup-just SHA and just-version")

    quality = jobs["quality"]
    if "if" in quality or quality.get("continue-on-error"):
        fail("repository quality must be an unconditional, required job")
    steps = quality["steps"]
    setup_uv = pinned_action(steps, "rknightion/.github/.github/actions/setup-uv", "quality")
    setup_index = steps.index(setup_uv)
    for command in ("uv sync --locked </dev/null", "just check </dev/null"):
        matches = [(i, step) for i, step in enumerate(steps) if step.get("run") == command]
        if len(matches) != 1:
            fail(f"quality must run {command} exactly once")
        index, step = matches[0]
        if index <= setup_index or "if" in step or step.get("continue-on-error"):
            fail(f"quality must run {command} in order, without skipping or tolerating failure")
        setup_index = index

    for recipe, required in (
        ("check", {"fmt-check", "lint", "typecheck", "vet", "gen-check", "test"}),
        ("test", {"test-repo", "test-pdc", "test-alloy", "test-sm", "test-hwmon", "test-smartctl"}),
    ):
        declaration = re.search(rf"^{recipe}: ([^\n]+)$", justfile, re.MULTILINE)
        if declaration is None or not required.issubset(declaration.group(1).split()):
            fail(f"just {recipe} must cover {', '.join(sorted(required))}")

    expected_justfile_commands = (
        "uv run --locked ruff format --check .",
        "uv run --locked ruff check .",
        "uv run --locked ty check .",
        "uv run --locked yamllint --strict .",
        "shellcheck -x --source-path=SCRIPTDIR",
        "bash tests/shared_validate_lib_test.sh",
        "(cd shared/reporter && go test ./...)",
        "uv run --locked python tests/app_metadata_contract_test.py",
        "uv run --locked python tests/app_contract_test.py",
        "uv run --locked python tests/app_version_changed_test.py",
        "uv run --locked python tests/check_pending_releases_test.py",
        "uv run --locked python tests/renovate_config_contract_test.py",
        "uv run --locked python tests/repository_workflow_contract_test.py",
        "uv run --locked python tests/synthetic_monitoring_variants_test.py",
        "uv run --locked python scripts/sync_shared_lib.py --check",
        "uv run --locked python scripts/sync_synthetic_monitoring_variants.py --check",
        "uv run --locked python scripts/sync_alloy_variants.py --check",
        "uv run --locked python grafana_pdc/tests/config-schema.test.py",
        "uv run --locked python grafana_pdc/tests/image-contract.test.py",
        "(cd grafana_pdc/ui && go test ./...)",
        "bash grafana_pdc/tests/service.test.sh",
        "just image grafana_pdc local/ha-grafana-pdc:smoke",
        "bash grafana_pdc/tests/image-smoke.test.sh local/ha-grafana-pdc:smoke",
        "uv run --locked python alloy/tests/config-schema.test.py",
        "uv run --locked python alloy/tests/image-contract.test.py",
        "(cd alloy/ui && go test ./...)",
        "node alloy/tests/ui-static.test.mjs",
        "bash alloy/tests/generate-config.test.sh",
        "just image alloy local/ha-alloy:smoke",
        "bash alloy/tests/image-smoke.test.sh local/ha-alloy:smoke",
        "just image alloy_host local/ha-alloy-host:smoke",
        "bash alloy/tests/host-pid.test.sh local/ha-alloy-host:smoke local/ha-alloy:smoke",
        "bash alloy/tests/init-alloy.test.sh",
        "(cd synthetic_monitoring_shared/launcher && go test ./...)",
        "(cd synthetic_monitoring_shared/ui && go test ./...)",
        "just image grafana_sm local/ha-grafana-sm:smoke",
        "just image grafana_sm_browser local/ha-grafana-sm-browser:smoke",
        "uv run --locked python tests/synthetic_monitoring_image_smoke_test.py local/ha-grafana-sm:smoke standard",
        "uv run --locked python tests/synthetic_monitoring_image_smoke_test.py local/ha-grafana-sm-browser:smoke browser",
        "bash hwmon_drivers/tests/loader.test.sh",
        "uv run --locked python hwmon_drivers/tests/check-config.test.py",
        "just image hwmon_drivers local/ha-hwmon-drivers:smoke",
        "bash hwmon_drivers/tests/image-smoke.test.sh local/ha-hwmon-drivers:smoke",
        "uv run --locked python smartctl_exporter/tests/config-schema.test.py",
        "uv run --locked python smartctl_exporter/tests/image-contract.test.py",
        "bash smartctl_exporter/tests/service.test.sh",
        "just image smartctl_exporter local/ha-smartctl-exporter:smoke",
        "bash smartctl_exporter/tests/image-smoke.test.sh local/ha-smartctl-exporter:smoke",
    )
    for command in expected_justfile_commands:
        if command not in justfile:
            fail(f"justfile must run: {command}")
    project = tomllib.loads((ROOT / "pyproject.toml").read_text())
    dev_deps = project.get("dependency-groups", {}).get("dev", [])
    for tool in ("yamllint", "ruff", "ty"):
        if not any(re.fullmatch(rf"{tool}==[0-9]+\.[0-9]+\.[0-9]+", dep) for dep in dev_deps):
            fail(f"pin {tool} to an exact version in the dev dependency group")
    check_python_invocation(justfile)
    check_python_ci(jobs)

    # Every image build routes through the `image` recipe, which is the only
    # place the layer cache is configured. Both halves of it are load-bearing.
    # The buildx half needs a docker-container builder and the two Actions cache
    # variables, none of which exist on a developer laptop; the `docker build`
    # half is what that laptop runs, and it must not acquire a buildx dependency.
    # Losing either one fails silently - an uncached CI build is still green, and
    # so is a laptop that happens to have buildx installed.
    for required in (
        'if [ -n "${ACTIONS_RUNTIME_TOKEN:-}" ] && [ -n "${ACTIONS_RESULTS_URL:-}" ]; then',
        "--cache-from 'type=gha,scope={{ app }}'",
        "--cache-to 'type=gha,mode=min,ignore-error=true,scope={{ app }}'",
        "docker buildx build --load",
        "docker build --tag '{{ tag }}' '{{ app }}'",
    ):
        if required not in justfile:
            fail(f"the cached `image` recipe must keep: {required}")
    # Line-anchored so a comment mentioning docker build cannot trip this.
    if len(re.findall(r"^\s+docker (?:buildx )?build ", justfile, re.MULTILINE)) != 2:
        fail("image builds must go through the `image` recipe, not a second docker build")

    # ACTIONS_RESULTS_URL and ACTIONS_RUNTIME_TOKEN reach `uses:` steps only, so
    # the action exporting them into GITHUB_ENV is what makes `type=gha`
    # reachable from a `run:` step at all, and the docker-container builder is
    # what makes the cache exportable. Both must sit in the lane that builds the
    # Alloy image, ahead of the build step, or the cache is silently skipped.
    cache_actions = (
        "crazy-max/ghaction-github-runtime",
        "docker/setup-buildx-action",
    )
    cache_pins = {action: set() for action in cache_actions}
    # Every lane that builds an image through the `image` recipe caches it. A
    # lane that loses either action still goes green, it just silently builds
    # uncached, so the pair is asserted per lane rather than once for the file.
    for job_id, build_command in (
        ("alloy-generator-test", "just test-alloy-image"),
        ("synthetic-monitoring-test", "just test-sm-image"),
        ("pdc-test", "just test-pdc-image"),
        ("hwmon-test", "just test-hwmon-image"),
        ("smartctl-test", "just test-smartctl-image"),
    ):
        lane_steps = jobs[job_id]["steps"]
        build_step = next(
            index
            for index, step in enumerate(lane_steps)
            if str(step.get("run", "")).startswith(build_command)
        )
        for action in cache_actions:
            step = pinned_action(lane_steps, action, job_id)
            cache_pins[action].add(step["uses"])
            if lane_steps.index(step) > build_step:
                fail(f"{action} must run before {build_command}, not after it")
    for action, pins in cache_pins.items():
        if len(pins) != 1:
            fail(f"all image lanes must use the same {action} SHA")

    for required in (
        "BASHIO_BIN=/usr/bin/bashio",
        "grafana_pdc/Dockerfile",
        r"ghcr.io\/home-assistant\/base:",
        '"$ha_base"',
    ):
        if required not in justfile:
            fail("PDC service tests must derive the pinned HA base from the App Dockerfile")
    for required in (
        "alloy/Dockerfile",
        r"ARG BUILD_FROM=ghcr.io\/home-assistant\/base-debian:",
        '"$alloy_base"',
    ):
        if required not in justfile:
            fail(
                "Alloy initialization tests must derive the pinned HA base from the App Dockerfile"
            )
    complete_test_gate = {"init", *test_lanes}
    if any(
        set(jobs[name].get("needs", [])) != complete_test_gate
        for name in ("build-app", "publish-app")
    ):
        fail("image builds must wait for all repository and App test lanes")
    blanket_publish_guard = "github.event_name == 'push' && github.ref == 'refs/heads/main'"
    if blanket_publish_guard in caller:
        fail("an ordinary main push must not overwrite an existing stable App version")
    for required in (
        "uv run --locked python scripts/app_version_changed.py",
        "BASE_SHA: ${{ github.event.before }}",
        "HEAD_SHA: ${{ github.sha }}",
        "TRIGGER_REF: ${{ github.ref }}",
        '"$TRIGGER_REF" == "refs/heads/main"',
        "uses: ./.github/workflows/release.yaml",
    ):
        if required not in caller:
            fail(f"builder is missing immutable-release contract: {required}")
    if "secrets: inherit" in caller or "secrets" in jobs["release"]:
        fail("the release workflow uses GitHub App OIDC and must receive no secrets")
    if (jobs["release"].get("permissions") or {}) != expected_release_permissions:
        fail("builder release caller permissions must match release.yaml exactly")
    # The release credential is minted per run via GitHub App workload federation
    # OIDC and scoped to this repository alone. Neither a static PAT nor the
    # retired Tailscale/OpenBao broker path may creep back in.
    for workflow_text, label in (
        (caller, "builder"),
        (release_workflow, "release"),
        (hwmon_workflow, "hwmon-kernels"),
    ):
        for forbidden in (
            "RELEASE_PLEASE_TOKEN",
            "TS_WIF_CLIENT_ID",
            "TS_WIF_AUDIENCE",
            "broker-token",
        ):
            if forbidden in workflow_text:
                fail(f"{label} workflow must use GitHub App OIDC, not {forbidden}")
    if "EVENT_NAME: ${{ github.event_name }}" not in caller:
        fail("changed-App selection must receive the triggering event name")
    if '"$EVENT_NAME" == "workflow_dispatch"' not in caller:
        fail("manual workflow runs must build every App")
    init_job = caller.split("\n  init:\n", 1)[1].split("\n  build-app:\n", 1)[0]
    if "fetch-depth: 0" not in init_job:
        fail("version comparison must fetch the base revision in the init job")

    security = (ROOT / ".github/workflows/security.yml").read_text()
    security_triggers = security.split("\npermissions:", 1)[0]
    for direct_trigger in ("\n  push:", "\n  pull_request:"):
        if direct_trigger in security_triggers:
            fail("security checks must run once through the required Build Apps gate")
    aggregate_gate = {
        "init",
        *test_lanes,
        "build-app",
        "publish-app",
        "security",
        "backlog-freeze",
    }
    if set(jobs["ci-success"].get("needs", [])) != aggregate_gate:
        fail("ci-success must aggregate every build, security, and test result")
    check_required_job_outcomes(jobs, aggregate_gate)
    # The acceptance-evidence and consolidated PR metadata checks live in their own workflow so a
    # body edit re-runs only those jobs, never the builds. Its gate is pr-metadata-success.
    if "edited" in caller_config[True]["pull_request"].get("types", []):
        fail("builder must not run on pull request body edits")
    metadata = yaml.safe_load((ROOT / ".github/workflows/pr-metadata.yml").read_text())
    if "edited" not in metadata[True]["pull_request"].get("types", []):
        fail("the PR metadata workflow must re-run the evidence check when the body changes")
    evidence = metadata["jobs"].get("ac-evidence") or {}
    if not re.fullmatch(
        r"rknightion/\.github/\.github/workflows/ac-evidence\.yml@[0-9a-f]{40}",
        evidence.get("uses", ""),
    ):
        fail("ac-evidence must call the acceptance-evidence reusable by full commit SHA")
    pr_meta = metadata["jobs"].get("pr-metadata") or {}
    if not re.fullmatch(
        r"rknightion/\.github/\.github/workflows/pr-metadata\.yml@[0-9a-f]{40}",
        pr_meta.get("uses", ""),
    ):
        fail("pr-metadata must call the consolidated PR metadata reusable by full commit SHA")
    pr_meta_with = pr_meta.get("with") or {}
    for flag in (
        "check-privacy",
        "check-actionlint",
        "check-zizmor",
        "check-dependency-review",
    ):
        if pr_meta_with.get(flag) is not True:
            fail(f"pr-metadata must enable {flag}")
    if metadata["jobs"].get("pr-metadata-success", {}).get("needs") != [
        "ac-evidence",
        "pr-metadata",
    ]:
        fail("pr-metadata-success must gate on ac-evidence and pr-metadata")
    if jobs["release"].get("needs") != ["init", "ci-success"]:
        fail("release automation must wait for init and the complete required gate")
    release_condition = jobs["release"].get("if", "")
    if not all(
        required in release_condition
        for required in (
            "always()",
            "github.event_name == 'push'",
            "github.ref == 'refs/heads/main'",
            "needs.ci-success.result == 'success'",
            "needs.init.outputs.published == 'true'",
        )
    ):
        fail("release automation must require a passing, version-publishing main-push gate")

    for required in (
        "workflow_call:",
        "uses: ./.github/workflows/security.yml",
        "name: ci-success",
    ):
        if required not in security + caller:
            fail(f"required CI gate is missing security contract: {required}")
    zizmor_job = yaml.safe_load(security)["jobs"]["zizmor"]
    if (
        zizmor_job.get("if") != "github.event_name != 'pull_request'"
        or zizmor_job.get("with") != {"enforce": True}
        or "runs-on" in zizmor_job
    ):
        fail(
            "zizmor must run off pull requests for SARIF uploads and keep the reusable's own runner"
        )
    trusted_pr_guard = (
        "github.event_name != 'pull_request' || "
        "github.event.pull_request.head.repo.full_name == github.repository"
    )
    if trusted_pr_guard not in security:
        fail("container security scans must run before merge on trusted pull requests")

    if "workflow_call:" not in reusable:
        fail("build-app.yaml must be a reusable per-App workflow")
    for input_name in ("app", "publish"):
        if re.search(rf"^\s{{6}}{input_name}:\s*$", reusable, re.MULTILINE) is None:
            fail(f"reusable build workflow must accept {input_name}")
    if 'context: "./${{ inputs.app }}"' not in reusable:
        fail("reusable build workflow must build its selected App directory")
    if "if: inputs.publish" not in reusable:
        fail("manifest publication must honor the caller's publish decision")

    for workflow in (caller, reusable, release_workflow):
        for action in re.findall(r"^\s*uses:\s+([^\s#]+)", workflow, re.MULTILINE):
            if action.startswith("./"):
                continue
            if re.search(r"@[0-9a-f]{40}$", action) is None:
                fail(f"GitHub Action must use an immutable commit SHA: {action}")

    # Ensure both files are valid YAML despite the special `on` key.
    yaml.safe_load(caller)
    yaml.safe_load(reusable)
    yaml.safe_load(release_workflow)

    trivy_config = yaml.safe_load((ROOT / "trivy.yaml").read_text())
    if trivy_config != {"ignorefile": ".trivyignore.yaml"}:
        fail("Trivy must load only the repository's scoped YAML ignore file")
    trivy_ignores = yaml.safe_load((ROOT / ".trivyignore.yaml").read_text())
    expected_root_paths = {
        "alloy/Dockerfile",
        "alloy_host/Dockerfile",
        "grafana_pdc/Dockerfile",
        "grafana_sm/Dockerfile",
        "grafana_sm_browser/Dockerfile",
        "hwmon_drivers/Dockerfile",
        "smartctl_exporter/Dockerfile",
    }
    if set(trivy_ignores) != {"misconfigurations"}:
        fail("Trivy ignores must not suppress vulnerabilities or secrets")
    root_ignores = trivy_ignores["misconfigurations"]
    if len(root_ignores) != 1 or root_ignores[0].get("id") != "AVD-DS-0002":
        fail("Trivy may ignore only the intentional S6 root-bootstrap finding")
    if set(root_ignores[0].get("paths", [])) != expected_root_paths:
        fail("the root-startup exception must be scoped to the current App Dockerfiles")
    if "expired_at" in root_ignores[0]:
        fail("the S6 root exception must remain permanent without expired_at")
    if not root_ignores[0].get("statement"):
        fail("the S6 root exception must record its rationale")

    readme = (ROOT / "README.md").read_text()
    for release_documentation in (
        "generated release PR",
        "alloy-vX.Y.Z",
        "grafana-pdc-vX.Y.Z",
        "grafana-sm-vX.Y.Z",
        "grafana-sm-browser-vX.Y.Z",
        "alloy-host-vX.Y.Z",
        "hwmon-drivers-vX.Y.Z",
        "smartctl-exporter-vX.Y.Z",
        "Conventional Commits",
        "Do not edit an App version manually",
    ):
        if release_documentation not in readme:
            fail(f"README is missing release guidance: {release_documentation}")

    for app in (
        "alloy",
        "grafana_pdc",
        "grafana_sm",
        "grafana_sm_browser",
        "hwmon_drivers",
        "alloy_host",
        "smartctl_exporter",
    ):
        app_dir = ROOT / app
        for filename in ("README.md", "DOCS.md", "CHANGELOG.md", "translations/en.yaml"):
            if not (app_dir / filename).is_file():
                fail(f"{app} is missing presentation file {filename}")
        for filename, expected in (("icon.png", (128, 128)), ("logo.png", (250, 100))):
            data = (app_dir / filename).read_bytes()
            if data[:8] != b"\x89PNG\r\n\x1a\n":
                fail(f"{app}/{filename} must be a PNG")
            dimensions = struct.unpack(">II", data[16:24])
            if dimensions != expected:
                fail(f"{app}/{filename} is {dimensions}, expected {expected}")

    check_generated_alloy_dockerfile_renovate()


def check_generated_alloy_dockerfile_renovate() -> None:
    """Renovate must edit both Alloy Dockerfiles together and no other generated file.

    alloy_host/ is generated from alloy/ by scripts/sync_alloy_variants.py, so
    gen-check rejects any Renovate PR that bumps alloy/Dockerfile alone. Both
    Dockerfiles carry the same pins, so Renovate updates them in one branch and
    the generated copy still matches. Every other generated file stays ignored,
    because a Renovate edit there is reverted by the next `just gen`.
    """
    from fnmatch import fnmatch

    config = json.loads((ROOT / "renovate.json").read_text())
    ignore = config.get("ignorePaths", [])

    def ignored(path: str) -> bool:
        return any(fnmatch(path, pattern) for pattern in ignore)

    if "dockerfile" not in config.get("enabledManagers", ["dockerfile"]):
        fail("Renovate must manage Dockerfile image references")
    for path in sorted((ROOT / "alloy_host").rglob("*")):
        relative = path.relative_to(ROOT).as_posix()
        if path.is_file() and path.parent != ROOT / "alloy_host" and not ignored(relative):
            fail(f"Renovate must ignore the generated file {relative}")
    for dockerfile in ("alloy/Dockerfile", "alloy_host/Dockerfile"):
        if ignored(dockerfile):
            fail(f"Renovate must manage {dockerfile}")
        content = (ROOT / dockerfile).read_text()
        stage = re.search(
            r"^FROM grafana/alloy:v\S+@sha256:[0-9a-f]{64} AS (\S+)$", content, re.MULTILINE
        )
        if not stage:
            fail(f"{dockerfile} must pin the Grafana Alloy image by tag and digest")
        if f"COPY --from={stage[1]} /bin/alloy /usr/bin/alloy" not in content.splitlines():
            fail(f"{dockerfile} must install Alloy from its image stage")


if __name__ == "__main__":
    main()
