# BroTEK Home Assistant Apps

[![Build Apps](https://github.com/BroTEK-Solutions/ha-addons/actions/workflows/builder.yaml/badge.svg)](https://github.com/BroTEK-Solutions/ha-addons/actions/workflows/builder.yaml)
[![License: MIT](https://img.shields.io/github/license/BroTEK-Solutions/ha-addons)](LICENSE)
![Architectures: amd64 | aarch64](https://img.shields.io/badge/architectures-amd64%20%7C%20aarch64-0e7490)

Install Grafana Alloy, monitoring probes and hardware telemetry on Home Assistant OS with
BroTEK's Home Assistant Apps (formerly add-ons). Use Alloy to send telemetry to Grafana Cloud
or your own observability stack. The Private Data Source Connect and Synthetic Monitoring Apps
require Grafana Cloud. The hardware sensor drivers and S.M.A.R.T. disk exporter can run locally.

[![Add repository to Home Assistant](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2FBroTEK-Solutions%2Fha-addons)

## Included Apps

| Home Assistant App | Architectures | Purpose | Docs |
| --- | --- | --- | --- |
| [Grafana Alloy](alloy/) | `amd64`, `aarch64` | Managed Grafana Alloy collector with ingress UI: local HAOS/Core/App logs to Loki, host and HA metrics to Prometheus, OTLP traces, self-profiling, or Grafana Fleet Management pipelines. | [Docs](alloy/DOCS.md) / [Changelog](alloy/CHANGELOG.md) |
| [Grafana Alloy with Host Processes](alloy_host/) | `amd64`, `aarch64` | Host-PID variant of Grafana Alloy for per-process host metrics once protection mode is disabled; runs alongside the standard App. | [Docs](alloy_host/DOCS.md) / [Changelog](alloy_host/CHANGELOG.md) |
| [Grafana Private Data Source Connect](grafana_pdc/) | `amd64`, `aarch64` | Outbound reverse SSH tunnel to Grafana Cloud Private Data Source Connect (PDC) with optional endpoint allowlisting and no inbound port forwarding. | [Docs](grafana_pdc/DOCS.md) / [Changelog](grafana_pdc/CHANGELOG.md) |
| [Grafana Synthetic Monitoring Probe](grafana_sm/) | `amd64`, `aarch64` | Private Grafana Cloud Synthetic Monitoring probe for HTTP, TCP, DNS, ping and k6 checks without the Chromium runtime. | [Docs](grafana_sm/DOCS.md) / [Changelog](grafana_sm/CHANGELOG.md) |
| [Grafana Synthetic Monitoring Probe with Browser Checks](grafana_sm_browser/) | `amd64`, `aarch64` | Browser-capable Grafana Cloud Synthetic Monitoring private probe supporting every check type including browser checks. | [Docs](grafana_sm_browser/DOCS.md) / [Changelog](grafana_sm_browser/CHANGELOG.md) |
| [Hardware Sensor Drivers](hwmon_drivers/) | `amd64` | Loads motherboard, memory and drive `hwmon` kernel modules missing from Home Assistant OS for matching HAOS releases. | [Docs](hwmon_drivers/DOCS.md) / [Changelog](hwmon_drivers/CHANGELOG.md) |
| [S.M.A.R.T. Disk Health Exporter](smartctl_exporter/) | `amd64`, `aarch64` | Exports Prometheus S.M.A.R.T. disk health metrics for explicitly selected NVMe, SATA and USB drives under enforcing AppArmor confinement without host scanning. | [Docs](smartctl_exporter/DOCS.md) / [Changelog](smartctl_exporter/CHANGELOG.md) |

## How the Apps work together

```mermaid
flowchart LR
  subgraph HAOS["Home Assistant OS"]
    HW["Hardware Sensor Drivers (hwmon)"] --> SYS["/sys/class/hwmon"]
    SMART["S.M.A.R.T. Disk Health Exporter"] -->|"/metrics (Supervisor DNS)"| ALLOY["Grafana Alloy / Alloy Host"]
    SYS --> ALLOY
    LOGS["HAOS / Core / App Logs & Metrics"] --> ALLOY
    PDC["Grafana PDC Tunnel"]
    SM["Grafana SM Probe / Browser Probe"]
    MQTT["Optional MQTT Health Sensors"] --> HA["Home Assistant Entities"]
  end

  ALLOY -->|"Loki / Prometheus / OTLP"| OSS["Self-hosted stack"]
  ALLOY -->|"Loki / Prometheus / OTLP / Fleet"| GC["Grafana Cloud"]
  PDC -->|"Outbound SSH Tunnel"| GC
  SM -->|"Private Synthetic Checks"| GC
  ALLOY -.-> MQTT
  PDC -.-> MQTT
  SM -.-> MQTT
  SMART -.-> MQTT
```

## Key design properties

- **Signed images:** Each App publishes to GHCR and verifies manifests before tagging a release. Check the table for supported architectures.
- **Least privilege and AppArmor:** Apps ship with enforcing AppArmor profiles, keep OTLP and status UIs off external interfaces unless explicitly enabled, and never require scanning the host for storage devices.
- **Ingress-first UX:** Alloy, PDC and Synthetic Monitoring expose status and configuration interfaces through Home Assistant ingress without opening extra host ports.
- **Optional MQTT health reporting:** Reporter-bearing Apps publish availability and diagnostic entities to Home Assistant via MQTT discovery (enabled by default, cleanly withdrawable via `mqtt_enabled`).
- **Independent versioning:** Each App has its own version stream, changelog and Git tag prefix so updates stay isolated.

## Install this repository

Use the one-click button above to add the repository to Home Assistant OS, or follow these steps.

1. In Home Assistant, open **Settings > Apps > App store**.
2. Open the menu in the top right, choose **Repositories**, and add:
   `https://github.com/BroTEK-Solutions/ha-addons`
3. Close the repository dialog, select an App above, then choose **Install**.

Each App has its own configuration reference, security boundaries and troubleshooting guide in its directory's `DOCS.md`.

## Releases

Apps are versioned and shipped independently through Release Please. Each App gets its own
generated release PR (`chore(main): release <component> <version>`) with its own version bump and
changelog. Release PRs are opened and refreshed on a 4-hourly schedule (`47 */4 * * *`) or on
demand via manual dispatch of **Release Apps** (`gh workflow run release.yaml`), rather than on
every `main` push. Merging a release PR publishes the new signed multi-architecture images first,
verifies every pending release's GHCR manifest and declared architectures, and then creates the
corresponding Git tag and GitHub Release:

- Alloy: `alloy-vX.Y.Z`
- Alloy with host processes: `alloy-host-vX.Y.Z`
- Grafana PDC: `grafana-pdc-vX.Y.Z`
- Grafana Synthetic Monitoring: `grafana-sm-vX.Y.Z`
- Grafana Synthetic Monitoring with browser checks: `grafana-sm-browser-vX.Y.Z`
- Hardware Sensor Drivers: `hwmon-drivers-vX.Y.Z`
- S.M.A.R.T. Disk Health Exporter: `smartctl-exporter-vX.Y.Z`

The two Synthetic Monitoring Apps are generated from `synthetic_monitoring_shared/`. Run `just gen`
after changing their shared launcher,
configuration, user documentation, translations or branding. CI runs the same command in check
mode and rejects drift. Dockerfiles remain variant-owned so Renovate can update Grafana's standard
and `-browser` images independently; a contract test requires every other Dockerfile line to stay
equivalent. Changelogs are also variant-owned because Release Please updates each package directly.

The Alloy with host processes App (`alloy_host/`) is generated from `alloy/` and
`alloy_host_overlay/` by `scripts/sync_alloy_variants.py`, Dockerfile included, so the two Alloy
images cannot drift apart. Edit those sources, never `alloy_host/` (its `CHANGELOG.md` excepted),
then run `just gen`; `just gen-check` rejects drift.

Use Conventional Commits for App changes. `feat` selects a minor release, fixes and other
non-breaking changes select a patch release, and a `!` or `BREAKING CHANGE` footer selects a major
release. When a pull request will be squash-merged, its title must carry the Conventional Commit
prefix because it becomes the commit subject on `main`. Commits that touch only an App's `tests/`
directory are excluded from Release Please attribution.

Do not edit an App version manually. The generated release PR updates both `config.yaml` and
`.release-please-manifest.json`; bypassing it can publish an image without matching release state.
When onboarding a brand-new App, start `config.yaml` and `.release-please-manifest.json` at
`version: 0.0.0` with an empty (0-byte) `CHANGELOG.md` - `0.0.0` is never published to GHCR - then
immediately dispatch **Release Apps** (`gh workflow run release.yaml`) and merge the generated
`0.1.0` release PR so the initial image, Git tag, GitHub Release and changelog ship together.
Merging ordinary App code builds and tests the image but does not replace an existing stable tag.
Manual runs of the Builder workflow also build without publishing. To force an exact version, use a
`Release-As: X.Y.Z` footer on the relevant App commit and merge the resulting release PR normally.

Main runs share a publication queue that retains running and pending runs; a following tracker-only
push cannot cancel a version-changing build. PR checks still cancel superseded checks on the same PR.
GitHub's queue holds up to 100 pending runs; overflow, manual cancellation, or a failed build still
requires explicit recovery. If a release build fails before pushing to GHCR, scheduled PR refreshes
fail loudly rather than tagging an unpublished version or silently stalling.

To recover a missed version, find the original **Build Apps** push run for the merged release PR.
Confirm its commit is on `main` and its selected App versions are still the current intended versions
in `config.yaml`. Re-run **all jobs** of that original run (`gh run rerun <run-id>`), preserving its
version-changing before/after revisions. Re-running a later tracker push or starting a manual Builder
run will not publish that version. Wait for the full run to finish and check both architecture images,
the signed multi-architecture manifest, and the release job. If newer versions have already shipped,
do not rerun the older publication: it also writes `latest`. Release a new version normally instead.

## AI cloud environments

Codex and Claude Code cloud tasks can use the repository's shared setup script to install the same
Python and shell validation tools used by CI and download Go modules. Use this command as the manual setup script in either
provider's environment settings (and disable Codex automatic setup):

```bash
bash scripts/cloud-environment-setup.sh
```

The cloud image must supply `uv`, Node.js and Go. The setup script uses the repository lock to
prepare Python 3.15 and its tools instead of using the host Python. It supports both a non-root
and a root setup user and reports when Docker-backed tests cannot run.

## License

MIT, see [LICENSE](LICENSE).
