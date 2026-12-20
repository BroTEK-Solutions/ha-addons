set shell := ["bash", "-euo", "pipefail", "-c"]

# Go modules this repository OWNS. Everything under alloy/reporter,
# grafana_pdc/reporter, smartctl_exporter/reporter, grafana_sm/ and
# grafana_sm_browser/ is a generated copy written by scripts/sync_shared_lib.py
# or scripts/sync_synthetic_monitoring_variants.py; formatting or linting those
# reports every finding twice and is reverted by the next `just gen`.
go_source_modules := "alloy/ui grafana_pdc/ui shared/reporter synthetic_monitoring_shared/launcher synthetic_monitoring_shared/ui"

# The project lock covers all Python utilities, including stdlib-only scripts.
# This keeps their interpreter and dependencies the same on laptops and in CI.

# Show the task surface.
default:
    @just --list

# Download Go module dependencies and verify the host toolchain is complete.
[script('bash')]
setup:
    set -euo pipefail
    for module in {{ go_source_modules }}; do
        (cd "$module" && go mod download)
    done
    missing=()
    for tool in node go gofmt uv shellcheck; do
        command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
    done
    if ((${#missing[@]})); then
        printf 'setup: missing from this machine: %s\n' "${missing[*]}" >&2
        printf 'setup: cloud agents run `bash scripts/cloud-environment-setup.sh` instead\n' >&2
        exit 1
    fi
    uv sync --locked
    command -v docker >/dev/null 2>&1 || printf 'setup: docker absent - the image lanes in `just ci` will fail\n' >&2

# Prepare the locked source toolchain for Cursor without running the test suites.
[script('bash')]
cloud-bootstrap: setup
    set -euo pipefail
    scratch="$(mktemp -d)"
    trap 'rm -rf -- "$scratch"' EXIT
    for module in {{ go_source_modules }}; do
        output="$scratch/$module"
        mkdir -p "$output"
        (cd "$module" && go test -c -o "$output/" ./...)
    done
    uv run --locked yamllint --version

# Format Python, Go and this justfile in place, then refresh generated copies.
[group('check')]
fmt: && gen
    uv run --locked ruff format .
    gofmt -w {{ go_source_modules }} grafana_pdc/tests/fixtures
    just --fmt

# Verify formatting without mutating files.
[group('check')]
[no-exit-message]
fmt-check:
    uv run --locked ruff format --check .
    just --fmt --check
    unformatted="$(gofmt -l {{ go_source_modules }} grafana_pdc/tests/fixtures)"; if [ -n "$unformatted" ]; then printf 'unformatted Go sources:\n%s\n' "$unformatted" >&2; exit 1; fi

# Run all standard Go vet checks once per source module, excluding generated copies.
[group('check')]
[no-exit-message]
vet:
    for module in {{ go_source_modules }}; do (cd "$module" && go vet ./...); done

# Lint Python, repository YAML and tracked shell scripts, including the s6 services.
[group('check')]
[no-exit-message]
lint:
    uv run --locked ruff check .
    uv run --locked yamllint --strict .
    shellcheck -x --source-path=SCRIPTDIR \
        shared/lib/ha-validate.sh \
        tests/shared_validate_lib_test.sh \
        alloy/rootfs/usr/share/alloy/generate-config.sh \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/init-alloy/run \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/alloy/run \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/alloy/finish \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/alloy-reporter/run \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/alloy-reporter/finish \
        alloy/rootfs/etc/s6-overlay/s6-rc.d/alloy-ui/run \
        alloy_host_overlay/rootfs/usr/bin/alloy-init \
        alloy/tests/generate-config.test.sh \
        alloy/tests/init-alloy.test.sh \
        alloy/tests/image-smoke.test.sh \
        alloy/tests/apparmor.test.sh \
        alloy/tests/host-pid.test.sh \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/init-grafana-pdc/run \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc/run \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc/finish \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc-reporter/run \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc-reporter/finish \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc-ui/run \
        grafana_pdc/rootfs/etc/s6-overlay/s6-rc.d/grafana-pdc-ui/finish \
        grafana_pdc/tests/service.test.sh \
        grafana_pdc/tests/image-smoke.test.sh \
        grafana_pdc/tests/apparmor.test.sh \
        grafana_pdc/tests/fixtures/bashio \
        grafana_pdc/tests/fixtures/fake-pdc \
        hwmon_drivers/rootfs/usr/bin/hwmon-drivers \
        hwmon_drivers/builder/build-modules.sh \
        hwmon_drivers/tests/loader.test.sh \
        hwmon_drivers/tests/image-smoke.test.sh \
        hwmon_drivers/tests/apparmor.test.sh \
        smartctl_exporter/rootfs/usr/share/smartctl-exporter/options.sh \
        smartctl_exporter/rootfs/usr/bin/smartctl-exporter-healthcheck \
        smartctl_exporter/rootfs/etc/s6-overlay/s6-rc.d/init-smartctl-exporter/run \
        smartctl_exporter/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter/run \
        smartctl_exporter/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter/finish \
        smartctl_exporter/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter-reporter/run \
        smartctl_exporter/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter-reporter/finish \
        smartctl_exporter/tests/service.test.sh \
        smartctl_exporter/tests/image-smoke.test.sh \
        smartctl_exporter/tests/apparmor.test.sh

# Type-check project-owned Python.
[group('check')]
[no-exit-message]
typecheck:
    uv run --locked ty check .

# Rewrite every generated copy from its source tree.
[group('gen')]
gen:
    uv run --locked python scripts/sync_shared_lib.py
    uv run --locked python scripts/sync_synthetic_monitoring_variants.py
    uv run --locked python scripts/sync_alloy_variants.py

# Re-resolve the project lock after dependency changes.
[group('gen')]
lock:
    uv lock

# Fail when a generated copy has drifted from its source.
[group('gen')]
[no-exit-message]
gen-check:
    uv run --locked python scripts/sync_shared_lib.py --check
    uv run --locked python scripts/sync_synthetic_monitoring_variants.py --check
    uv run --locked python scripts/sync_alloy_variants.py --check

# Run every test that needs only the language toolchain.
[group('check')]
test: test-repo test-pdc test-alloy test-sm test-hwmon test-smartctl

# Every leg is timed because this recipe measures ~3s locally and ~21s in CI,
# and the recipe is one workflow step so GitHub reports no breakdown inside it.
# The timings go to stderr, one line per leg plus a total, so a leg that starts
# costing real time is visible without anyone having to go looking.
#
# `date +%s%N` is GNU-only; BSD date leaves the literal N, which is what the
# case below detects so this reports whole seconds on macOS rather than garbage.

# Run repository contract tests, the shared validator library, and the MQTT reporter.
[group('check')]
[no-exit-message]
[script('bash')]
test-repo:
    set -euo pipefail
    now_ms() {
        local t
        t="$(date +%s%N 2>/dev/null || true)"
        case "${t}" in
            ''|*N) echo $(( $(date +%s) * 1000 )) ;;
            *) echo $(( t / 1000000 )) ;;
        esac
    }
    started="$(now_ms)"
    step() {
        local begin label
        label="$1"
        shift
        begin="$(now_ms)"
        "$@"
        printf 'timing %6sms  %s\n' "$(( $(now_ms) - begin ))" "${label}" >&2
    }
    step 'shared validator library' bash tests/shared_validate_lib_test.sh
    step 'go test shared/reporter' bash -c '(cd shared/reporter && go test ./...)'
    step 'app_metadata_contract' uv run --locked python tests/app_metadata_contract_test.py
    step 'alloy_variant_sync' uv run --locked python tests/alloy_variant_sync_test.py
    step 'app_contract' uv run --locked python tests/app_contract_test.py
    step 'app_version_changed' uv run --locked python tests/app_version_changed_test.py
    step 'check_pending_releases' uv run --locked python tests/check_pending_releases_test.py
    step 'refresh_hwmon_kernels' uv run --locked python tests/refresh_hwmon_kernels_test.py
    step 'renovate_config_contract' uv run --locked python tests/renovate_config_contract_test.py
    step 'repository_workflow_contract' just test-workflows
    step 'synthetic_monitoring_variants' uv run --locked python tests/synthetic_monitoring_variants_test.py
    printf 'timing %6sms  TOTAL test-repo\n' "$(( $(now_ms) - started ))" >&2

# Validate workflow behavior, including publication queues unsupported by the pinned linter.
[group('check')]
[no-exit-message]
test-workflows:
    uv run --locked python tests/repository_workflow_contract_test.py

# Run Grafana PDC's schema, image-contract, and status-page tests.
[group('check')]
[no-exit-message]
test-pdc:
    uv run --locked python grafana_pdc/tests/config-schema.test.py
    uv run --locked python grafana_pdc/tests/image-contract.test.py
    (cd grafana_pdc/ui && go test ./...)

# Run Grafana PDC's Docker-backed service and complete-image tests.
[group('check')]
[no-exit-message]
test-pdc-image:
    ha_base="$(awk '/^FROM ghcr.io\/home-assistant\/base:/ { print $2; exit }' grafana_pdc/Dockerfile)"; \
        test -n "$ha_base"; \
        docker run --rm -e BASHIO_BIN=/usr/bin/bashio -v "${PWD}:/w" -w /w \
        "$ha_base" bash grafana_pdc/tests/service.test.sh
    just image grafana_pdc local/ha-grafana-pdc:smoke
    bash grafana_pdc/tests/image-smoke.test.sh local/ha-grafana-pdc:smoke

# Require enforcing AppArmor and boot the real PDC agent and companions.
[group('check')]
[no-exit-message]
test-pdc-apparmor:
    bash grafana_pdc/tests/apparmor.test.sh local/ha-grafana-pdc:smoke

# Run Alloy's schema, image-contract, UI, browser-state, and generator tests.
[group('check')]
[no-exit-message]
test-alloy:
    uv run --locked python alloy/tests/config-schema.test.py
    uv run --locked python alloy/tests/image-contract.test.py
    (cd alloy/ui && go test ./...)
    node alloy/tests/ui-static.test.mjs
    bash alloy/tests/generate-config.test.sh

# Run Alloy's Docker-backed complete-image smoke test.
[group('check')]
[no-exit-message]
test-alloy-image:
    just image alloy local/ha-alloy:smoke
    bash alloy/tests/image-smoke.test.sh local/ha-alloy:smoke
    just image alloy_host local/ha-alloy-host:smoke
    bash alloy/tests/host-pid.test.sh local/ha-alloy-host:smoke local/ha-alloy:smoke

# Install the parser on a disposable Ubuntu AppArmor test runner (requires sudo).
[group('dev')]
setup-apparmor-tests:
    sudo -n apt-get update
    sudo -n apt-get install -y --no-install-recommends apparmor

# Exercise the shipped profile on a Linux Docker host; build with test-alloy-image first.
[group('check')]
[no-exit-message]
test-alloy-apparmor:
    bash alloy/tests/apparmor.test.sh local/ha-alloy:smoke local/ha-alloy-host:smoke

# Run Alloy's initialization-service test inside its pinned base image.
[group('check')]
[no-exit-message]
test-alloy-init:
    alloy_base="$(awk -F= '/^ARG BUILD_FROM=ghcr.io\/home-assistant\/base-debian:/ { print $2; exit }' alloy/Dockerfile)"; \
        test -n "$alloy_base"; \
        docker run --rm -v "${PWD}:/w" -w /w \
        "$alloy_base" bash alloy/tests/init-alloy.test.sh

# Run the shared Synthetic Monitoring launcher and status-page tests.
[group('check')]
[no-exit-message]
test-sm:
    (cd synthetic_monitoring_shared/launcher && go test ./...)
    (cd synthetic_monitoring_shared/ui && go test ./...)

# Build and smoke-test both Docker-backed Synthetic Monitoring images.
[group('check')]
[no-exit-message]
test-sm-image:
    just image grafana_sm local/ha-grafana-sm:smoke
    just image grafana_sm_browser local/ha-grafana-sm-browser:smoke
    uv run --locked python tests/synthetic_monitoring_image_smoke_test.py local/ha-grafana-sm:smoke standard
    uv run --locked python tests/synthetic_monitoring_image_smoke_test.py local/ha-grafana-sm-browser:smoke browser

# Run the hardware sensor driver loader against fake kernels and test the config guard.
[group('check')]
[no-exit-message]
test-hwmon:
    bash hwmon_drivers/tests/loader.test.sh
    uv run --locked python hwmon_drivers/tests/check-config.test.py

# Build the hardware sensor driver image (compiles every pinned kernel) and smoke-test it.
[group('check')]
[no-exit-message]
test-hwmon-image:
    just image hwmon_drivers local/ha-hwmon-drivers:smoke
    bash hwmon_drivers/tests/image-smoke.test.sh local/ha-hwmon-drivers:smoke

# Boot the image under its shipped profile on a Linux AppArmor host; build with test-hwmon-image first.
[group('check')]
[no-exit-message]
test-hwmon-apparmor:
    bash hwmon_drivers/tests/apparmor.test.sh local/ha-hwmon-drivers:smoke

# Run the S.M.A.R.T. exporter's schema, image-contract, and service unit tests.
[group('check')]
[no-exit-message]
test-smartctl:
    uv run --locked python smartctl_exporter/tests/config-schema.test.py
    uv run --locked python smartctl_exporter/tests/image-contract.test.py
    bash smartctl_exporter/tests/service.test.sh

# Build and smoke-test the S.M.A.R.T. exporter complete image in idle and active modes.
[group('check')]
[no-exit-message]
test-smartctl-image:
    just image smartctl_exporter local/ha-smartctl-exporter:smoke
    bash smartctl_exporter/tests/image-smoke.test.sh local/ha-smartctl-exporter:smoke

# Boot the S.M.A.R.T. exporter image under its shipped profile on a Linux AppArmor host.
[group('check')]
[no-exit-message]
test-smartctl-apparmor:
    bash smartctl_exporter/tests/apparmor.test.sh local/ha-smartctl-exporter:smoke

# Re-pin hwmon_drivers/kernels.json to the HAOS releases Home Assistant publishes.
[group('gen')]
hwmon-kernels:
    uv run --locked python scripts/refresh_hwmon_kernels.py

# Fail when kernels.json lacks the stable Home Assistant OS release of a supported board.
[group('check')]
[no-exit-message]
hwmon-kernels-check:
    uv run --locked python scripts/refresh_hwmon_kernels.py --check

# Run the toolchain-only pre-commit gate.
[group('check')]
check: fmt-check lint typecheck vet gen-check test

# Docker daemon required by test-pdc-image, test-alloy-image, test-alloy-init, test-sm-image, test-hwmon-image and test-smartctl-image.
# Run the CI-equivalent gate (Linux with AppArmor and passwordless sudo required).
[group('check')]
ci: check test-pdc-image test-pdc-apparmor test-alloy-image test-alloy-apparmor test-alloy-init test-sm-image test-hwmon-image test-hwmon-apparmor test-smartctl-image test-smartctl-apparmor

# GitHub issues and the BroTEK-Solutions Project; maintainers only (needs the tracker tools and credentials)
[group('tracker')]
[positional-arguments]
tracker *args:
    #!/usr/bin/env bash
    set -euo pipefail
    export TRACKER_REPO=BroTEK-Solutions/ha-addons TRACKER_PROJECT_OWNER=BroTEK-Solutions TRACKER_PROJECT=1
    export TRACKER_ISSUE_IDENTITY=app TRACKER_PROJECT_IDENTITY=user
    exec tracker-with-token "$@"

# print the issue a legacy board id (HAB-0001) became
[group('tracker')]
issue id:
    TRACKER_REPO=BroTEK-Solutions/ha-addons tracker legacy {{ quote(id) }}

# Compile every source Go module without keeping artifacts.
[group('build')]
build:
    for module in {{ go_source_modules }}; do (cd "$module" && go build ./...); done

# Every image build in this file goes through the recipe below, so the layer
# cache is configured in exactly one place.
#
# BuildKit's `type=gha` cache backend reads the Actions cache service endpoint
# and credentials out of ACTIONS_RESULTS_URL and ACTIONS_RUNTIME_TOKEN. GitHub
# injects those into `uses:` steps only, never into a `run:` step, so
# .github/workflows/builder.yaml exports them with crazy-max/ghaction-github-runtime
# and supplies a docker-container builder with docker/setup-buildx-action, because
# the default `docker` driver does not support every cache export backend.
# Neither variable exists on a developer laptop, so when either one is missing
# this runs the same plain `docker build` it always has. Do not collapse the two
# branches into one buildx call: the fallback must not depend on the buildx
# plugin being installed.
#
# `--load` is what puts the result in the daemon's image store. Without it a
# docker-container build exports to the cache only and every smoke test that
# follows fails on a missing image.
#
# `ignore-error=true` keeps a cache-export failure from failing a build that
# otherwise succeeded. The Actions cache is a shared 10GB budget evicted LRU, so
# a write can fail for reasons that have nothing to do with this image.
#
# `mode=min` rather than `mode=max`: max also caches every intermediate stage,
# which for the Synthetic Monitoring images produced a 487MB cache blob that
# took 26.8s to download on a run where every layer was already CACHED. The
# download is paid on every run; the extra reuse max buys only pays off on a
# partial rebuild.
#
# `just --list` shows only the last line of a comment block, so the recipe's own
# description has to be the line directly above it.

# Build one App's complete image locally, through the CI cache when CI offers one.
[group('build')]
[script('bash')]
image app tag="local/ha-dev:smoke":
    set -euo pipefail
    if [ -n "${ACTIONS_RUNTIME_TOKEN:-}" ] && [ -n "${ACTIONS_RESULTS_URL:-}" ]; then
        docker buildx build --load \
            --cache-from 'type=gha,scope={{ app }}' \
            --cache-to 'type=gha,mode=min,ignore-error=true,scope={{ app }}' \
            --tag '{{ tag }}' '{{ app }}'
    else
        docker build --tag '{{ tag }}' '{{ app }}'
    fi

# Delete the local `go build` outputs listed in .gitignore.
[group('dev')]
clean:
    rm -f alloy/ui/alloy-ui grafana_pdc/ui/grafana-pdc-ui shared/reporter/ha-reporter synthetic_monitoring_shared/launcher/synthetic-monitoring-launcher
