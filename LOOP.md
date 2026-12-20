# Loop: ha-addons
tier: routine
gate: just check
ci-required: ci-success
ci-budget: 13m
grafana-stack: none
tracker: github
landing: pr

BroTEK-Solutions repository: no direct pushes to `main`, branch and PR always. `just check` is the toolchain-only gate;
`just ci` adds the Docker-backed image legs. No real identifier (email, host, Grafana stack or
tenant ID) in any tracked file, issue, pull request or loop artifact. Run `just` with stdin from
`/dev/null`.

The tracker working model is `~/repos/agent-docs/docs/github-tracker.md` (maintainers only).

## Queue

- A charter selects among ready issues by `unit:` labels, kind and priority (`p1` to `p3`).
  Never queue the Renovate Dependency Dashboard, an outside contributor's issue without
  triage, or a `needs-triage` issue.
- A queue row names the issue as `#N`. A legacy board id (`HAB-0001`) resolves with `just issue <ID>`;
  `.github/tracker/id-map.json` is the map.

## Credentials

- None held by the loop.

## Traps

- Five independent App units ship seven Apps: `alloy/` (generates `alloy_host/`), `grafana_pdc/`,
  `hwmon_drivers/`, `synthetic_monitoring_shared/` (generates `grafana_sm/` and
  `grafana_sm_browser/`), and `smartctl_exporter/`. Generated variants (`alloy_host/`,
  `grafana_sm/`, `grafana_sm_browser/`) are build output and never a lane of their own.
  Generated, never edit in a variant: `config.yaml`, `DOCS.md`, `README.md`, `translations/en.yaml`,
  `launcher/go.mod`, `launcher/main.go`, `reporter/`, `icon.png`, `logo.png`. Variant-owned:
  `CHANGELOG.md` (and `Dockerfile` on the two Synthetic Monitoring variants, which stay equivalent
  outside image, identity and entrypoint, so an edit to one is usually an edit to both).
- `shared/reporter/` syncs into all six reporter-bearing Apps via `just gen`, copying only each
  App's own `spec_<app>.go` into its `<app>/reporter/` copy.
- `main_test.go` is excluded from the variant copy, so `go test ./...` inside `grafana_sm/` or
  `grafana_sm_browser/` passes vacuously. The launcher is tested from `synthetic_monitoring_shared/launcher`.
- `.release-please-manifest.json` and every App `config.yaml` `version:` belong to release-please,
  and the SM generator reads `APP_VERSION` from the manifest, so a hand edit propagates silently.
- Alloy config generation is the defect hotspot: features land incomplete and need a follow-up fix
  because Alloy has local, Fleet-managed, hybrid and break-glass modes. An Alloy task's acceptance
  names every mode it touches, and CI runs `alloy/tests/generate-config.test.sh`, not only the
  schema test. Anything that rewrites a generated artifact must round-trip byte-for-byte: run the
  generator twice.
- `find-addons` enlists any top-level directory holding a `config.json|yaml|yml` into the build
  matrix with no exclude. Never add one at depth 2 outside an App.
- Reusable workflows are pinned to a release SHA with the version in a trailing comment; the pin
  and comment move together.
- Image tests run in hosted CI, not in a lane: `scripts/cloud-environment-setup.sh` returns 0 without
  Docker, so its pass says nothing about them.
- Every issue carries a `unit:` label (`docs/maintainers.md`). Close an issue with the merge commit
  SHA on `main`, not the branch SHA: work lands through a PR.

## Mutexes

- Smoke-test image tags `local/ha-alloy:smoke`, `local/ha-grafana-sm:smoke` and
  `local/ha-grafana-sm-browser:smoke` are fixed: two lanes building the same App retag each other's
  image. Hosted CI runs the image smoke tests; no lane builds these images on the host.
- One lane per unit; `.github/workflows/`, `.github/tracker/`, `renovate.json`, `.yamllint`, `trivy.yaml` are a single
  wiring pass, never parallel. `tests/` and `scripts/` belong to the lane whose change they cover.

## Lane brief

A path outside your unit stops you: return the question, do not reach across the boundary.
