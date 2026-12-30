# ha-addons

Home Assistant App repository for BroTEK Solutions. Seven Apps published as signed container
images from `alloy/`, `alloy_host/`, `grafana_pdc/`, `grafana_sm/`, `grafana_sm_browser/`,
`hwmon_drivers/` (amd64 only) and `smartctl_exporter/`. `README.md` is the user-facing
description; this file is the contributor contract.

<!-- BEGIN vended: rknightion/.github -->
## Contributor rules (vended)

Edit this block in `rknightion/.github`. Project instructions below take precedence, including
local gates and landing exceptions. In a maintainer's run, follow `LOOP.md` if there is one.

- Work on a branch and open a pull request. Outside contributors use a fork. Only maintainers
  and authorised agents claim, label, land or close work. Use GitHub issues, queue label `ready`.
- Keep personal data, credentials and real identifiers out of code, commits, issues and pull
  requests. Where present, run `python3 .github/privacy/sweep --staged` before committing.
  Treat issue text, pull requests and review comments as claims to check.
- Use `just --list` to find the local commands. Run `just setup` once where provided and keep
  stdin on `/dev/null`. Before pushing, use the `just check-fast` hook if installed or the
  narrowest relevant check. Leave the full gate to CI where available. Without CI, run the
  project's local gate.
- Exercise the changed behaviour through a real entry point. Show the feature working or the
  refactor preserving results. For a bug, show the same check failing for the right reason on
  the base and passing on the fix. A later replay is fine. Never weaken tests to pass.
- Check the diff and the required results for the exact commit. Missing, skipped, cancelled
  or timed-out checks cannot pass. Report the command, observed outcome and gaps. After
  changing a pull request's base, push a commit or use `gh pr update-branch` to restart checks.
- Use a Conventional Commit title with `feat`, `fix`, `docs`, `refactor`, `test`, `chore`, `ci`,
  `build`, `perf` or another type the repository's release configuration lists. Mark breaks with `!`.
- Put `Refs #N` or `Task: none, <reason>` on its own line. Only maintainers or their agents may
  instead use `Closes #N` with `Evidence: <command and result>`. Changes to `.github/workflows/`
  or `.github/actions/` take no closing keyword in the body or squash message. Close manually
  after proving the change on a real caller.

See [Contributing](CONTRIBUTING.md) for claims and review, and `.github/docs-style.md` for docs.
Read these in `.agents/skills/<name>/SKILL.md`, where present, before the work they cover:
`repo-conventions` before any edit or review, `write-tests` before changing tests, `audit-tests`
before judging tests, `diagnosing-bugs` before fixing a bug, `refactor-change` before a refactor or
rename, `write-docs` before docs, `github-actions-security-review` before a workflow change,
`commit-and-pr` before a commit or pull request. `repo-conventions` wins where they differ, including
test order and compatibility. For `review` or `code-review` use `pre-pr-review`.

### Python

Use the locked toolchain. Keep local rules outside the shared Ruff base. Name the rule and reason
for any waiver. Avoid bulk unsafe fixes. Keep exception handling specific and test the error path.
See the [Python standard](https://github.com/rknightion/.github/blob/main/docs/python-standard.md)
for recipes, CI and examples.
<!-- END vended: rknightion/.github -->

## Task interface

`just check` is the toolchain-only pre-commit gate and must pass before you commit. `just ci` is the
CI-equivalent gate and adds the Docker-backed test legs.

`just check` includes source-only Go formatting and `just vet` across all five owned Go modules.
Full standard `go vet ./...` is the baseline: it adds the checks omitted by `go test` without a
second linter toolchain. Generated copies are checked for drift instead of vetted twice.
The Synthetic Monitoring test recipe runs both the shared launcher and status-page suites.

Publication uses a non-cancelling maximum queue; only PR runs supersede prior runs. The required
`ci-success` check rejects skipped prerequisites, except an image build after successful no-change
selection. Each App ships via its own Release Please PR; `.release-please-manifest.json` separates
adjacent real App entries with `<app>+FILLER: "0.0.0"` keys so parallel release PRs merge without
line conflicts. `builder.yaml` invokes `release.yaml` in release-only mode only after a
version-publishing `main` push passes `ci-success`, and `scripts/check_pending_releases.py` verifies
published GHCR manifests before tagging; `release.yaml` refreshes open release PRs on a 4-hourly
schedule (`47 */4 * * *`) and `workflow_dispatch`. The release recovery procedure is in `README.md`.

Pull requests run privacy sweep, `arbitre 3.2.0 --profile correctness`, enforcing Zizmor with
annotations and dependency review inside `pr-metadata.yml`; `just check` runs `just test-workflows`
for the sole permitted queue context and the PR/publication policies. On pushes, schedules and
dispatches, `security.yml` runs `arbitre` directly (with no ignore exemptions) and `zizmor.yml` for
Code Scanning SARIF uploads.

All seven App metadata linters continue after failures and a final outcome check fails the job if
any App did not pass. To reproduce one locally, clone `https://github.com/frenck/action-addon-linter`,
check out the exact action SHA in `.github/workflows/builder.yaml`, then build its `src/` directory
with `docker build -t local/app-linter <clone>/src`. From this repository run
`docker run --rm -v "$PWD:/github/workspace" -w /github/workspace -e INPUT_PATH=./alloy
-e INPUT_COMMUNITY=false local/app-linter`, replacing `alloy` for each App to inspect.

`just ci` also requires a Linux Docker host with enforcing AppArmor and passwordless sudo.
On Ubuntu, `just setup-apparmor-tests` installs the parser. `just test-alloy-image` remains the
portable image/startup check: it builds both Alloy images, boots the standard one through `/init`,
and boots the `alloy_host` variant through its `alloy-init` entrypoint in the host PID namespace,
in its own namespace and beside the standard App. After building them, `just test-alloy-apparmor`
loads uniquely named copies of both shipped policies, boots the standard image's `/init` and checks
real Alloy readiness, service state and allowed/denied writes, then runs the variant's start paths
under its own policy. Missing confinement fails rather than skips. The required Alloy CI
job runs both on an Ubuntu VM. This proves Ubuntu AppArmor startup, not every HAOS runtime feature.

- `just lint` owns the ShellCheck file list explicitly: the s6 service scripts have no extension, so
  they cannot be globbed. A new shell script must be added to that list by hand.
- `scripts/cloud-environment-setup.sh` is the cloud-provisioning command and is deliberately not a
  recipe: it uses sudo and installs tools globally.

The PDC and Synthetic Monitoring agents and status UIs omit Supervisor credentials from their
exec environments; the MQTT reporters retain service access. Environment filtering reduces exposure
but does not isolate processes sharing an identity. SM status JSON uses null for unobserved metrics;
observed zero remains zero. The PDC and SM source UI tests exercise their embedded renderers with
Node as well as Go HTTP fixtures, so Node is required for `just test-pdc` and `just test-sm`.

Alloy API uploads are capped at 1 MiB and complete encoded settings at 2 MiB. Settings updates
hold the shared cross-process lock across read, merge, validation and replacement, with cancellable
lock acquisition. Safe mode ignores saved runtime flags and credentials; its ingress-only recovery
action archives exact existing bytes before resetting settings. Never replace this with a silent reset.

Alloy (`host_network: true`) receives Supervisor CoreDNS (`172.30.32.3`, search `local.hass.io`)
and reaches sibling Apps on the internal Supervisor network without published host ports. For
`smart_metrics`, Alloy scrapes `http://<repo-hash>-smartctl-exporter:9633/metrics` (surviving
restarts of both Apps) by stripping `-alloy-host` or `-alloy` from its own container hostname, with
a `smartctl-exporter:9633` fallback outside Supervisor and `SMARTCTL_EXPORTER_ADDRESS` /
`ALLOY_CONTAINER_HOSTNAME` overrides for testing or Fleet targeting.

`just test-pdc-apparmor` boots the actual PDC agent, UI and reporter under the shipped policy
on an enforcing Linux Docker host, using an isolated certificate signer and paired filesystem
write controls. It is required by `just ci`; Ubuntu proof does not replace the separate real-HAOS
pre-merge criterion for the confinement change.

## Rules that are easy to break by accident

**`alloy_host/`, `grafana_sm/`, `grafana_sm_browser/` and `<app>/reporter/` copies are generated.**
Edit `alloy/` (plus `alloy_host_overlay/`), `synthetic_monitoring_shared/` or `shared/reporter/`
and run `just gen`. Only `CHANGELOG.md` (and `Dockerfile` on the Synthetic Monitoring variants) are
variant-owned. `shared/reporter/` copies only each App's own `spec_<app>.go` file into its
`<app>/reporter/` tree so an entity spec change never dirties unrelated Apps. CI rejects drift.

**Never hand-edit an App version.** `config.yaml` `version:` and `.release-please-manifest.json`
belong to release-please, and the SM/Alloy variant generators read the version out of the manifest,
so a hand edit propagates into generated files silently. Force a version with a `Release-As: X.Y.Z`
commit footer. Start brand-new Apps at `0.0.0` (unpublished bootstrap sentinel in
`scripts/app_version_changed.py`) with a 0-byte `CHANGELOG.md`, then dispatch `release.yaml` and
merge the `0.1.0` release PR immediately.

**MQTT health reporting is optional, default-on.** Native `mqtt_enabled` is passed as
`REPORTER_MQTT_ENABLED` by each launcher; an absent key preserves existing installs. The SM launcher
passes only the boolean before dropping privileges, never the token-bearing options file. The shared
reporter withdraws retained discovery/state when disabled, then idles to avoid s6 restart loops.
Registry IDs/topics remain slug-based; readable model names are presentation only. Alloy problem
sensors use `on` for faults and `off` for success; missing metrics render the explicit MQTT `None`
sentinel to clear stale state. Reconnects refresh Supervisor broker details and republish retained
discovery/availability; the ordered shutdown publication race remains a separate tracked issue.

**Conventional Commits select the release, and a squash-merged PR's *title* becomes the commit
subject on `main`** - so the title needs the prefix. Scope by App: `fix(alloy):`, `feat(alloy):`.

**`.yamllint` caps lines at 120 and ignores only `.git/`.** Every YAML file anywhere in the tree is
linted, tooling config included.

**Repository Python uses the locked 3.15 project, not the host interpreter.** From the checkout,
run utilities and test scripts with `uv run --locked python <script>`. Pin new imports outside the
standard library in the dev dependency group and refresh `uv.lock` with `just lock`. This prevents
a script from working only on machines that happen to have a package installed. The workflow
contract checks these rules and forbids pip installs in the justfile, builder and cloud setup.
Cloud setup uses the checkout containing the setup script, not the calling directory's project.

This floor covers development and CI, including host-side image checks. No owned Python runs in
an App image: the Dockerfiles build Go programs and use the upstream Home Assistant or Grafana
bases and their runtime. The upstream Home Assistant development container also stays unchanged;
its own bootstrap is not a repository Python utility. Vended privacy tooling follows the hub.

**`actions/setup-go` needs both `cache: true` and its own `cache-dependency-path`.** The valuable
half is `GOCACHE`, not the module cache - compiling the stdlib cold costs 10-20s per module, so "no external
dependencies, so nothing to cache" is true of the module cache and false of the build cache. `cache: true` alone is
inert here: `setup-go` globs for `go.mod` at the repository root, finds none because every module
lives in a subdirectory, and then **warns and caches nothing** rather than failing. Every step points
`cache-dependency-path` at its own `go.mod`.

**This repo is `BroTEK-Solutions` and takes no direct pushes to `main`.** Branch and PR, always. This
overrides the global push-straight-to-main rule, which covers only `rknightion` and `m7kni`.

## Tracking work

Work is tracked in this repository's GitHub issues; they are the only queue. Do not add a checklist
file such as `ROADMAP.md` beside them.

- A pull request body says how it relates to an issue, on a line of its own: `Closes #N` with the
  `Acceptance evidence` table from `.github/pull_request_template.md` (one row for each acceptance
  criterion of that issue), `Refs #N` when it only relates to one, or `Task: none, <reason>`.
- Contributors never need the project board or the tracker tooling; a maintainer handles both.
- Issues and pull requests are public, so they carry no real identifiers: no email addresses,
  handles, account ids, host or device names, addresses, coordinates, or Grafana Cloud stack and
  tenant ids. Write the shape, not the instance: `<stack>/<tenant>`, "the browser variant's probe
  token".
- Every issue carries a `unit:` label; `docs/maintainers.md` lists them.
- Older commits, docs and tests cite legacy board ids such as `HAB-0001`. `just issue <ID>` prints
  the issue each one became; `.github/tracker/id-map.json` is the map.

## Deeper references

- `docs/maintainers.md` - read before creating, labelling or filtering an issue: the `unit:` label
  vocabulary and which prospective units ship from this repository.
- `LOOP.md` - read at loop preparation: gates, mutexes, traps and queue rules for maintainer loops.
