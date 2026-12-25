#!/usr/bin/env bash
# Start the complete S6 image with a harmless PDC stand-in and prove the App's
# user, environment, argument, persistence and health wiring.
set -euo pipefail

APP_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
IMAGE="${1:-local/ha-grafana-pdc:smoke}"
CONTAINER="ha-pdc-smoke-$$"
CRASH_CONTAINER="ha-pdc-crash-smoke-$$"
tmp="$(mktemp -d)"

cleanup() {
    docker rm -f "$CONTAINER" "$CRASH_CONTAINER" >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap cleanup EXIT

# Match the Home Assistant AppArmor profile's least-privilege capability set.
#
# Docker's health monitor leaves roughly five seconds before its first probe no
# matter what --health-interval says; only --health-start-interval shortens that,
# and it applies solely inside --health-start-period. This image serves /metrics
# in well under a second, so the start interval is the whole of what this test
# waits for. Measured on CI: 6.0s to 1.5s for the same probe and the same checks.
docker run -d --name "$CONTAINER" \
    --cap-drop FOWNER \
    --health-start-period 10s --health-start-interval 250ms \
    --health-interval 1s --health-timeout 2s --health-retries 5 \
    --mount "type=bind,source=${APP_ROOT}/tests/fixtures/fake-pdc,target=/usr/bin/pdc,readonly" \
    --mount "type=bind,source=${APP_ROOT}/tests/fixtures/options.valid.json,target=/tmp/.bashio/addons.self.options.config.cache,readonly" \
    "$IMAGE" >/dev/null

# 150 polls at 0.2s keeps the same 30s ceiling the 30x1s loop had.
health=""
for _ in $(seq 1 150); do
    health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$CONTAINER")"
    if [[ "$health" == healthy ]]; then
        break
    fi
    if [[ "$(docker inspect --format '{{.State.Running}}' "$CONTAINER")" != true ]]; then
        docker logs "$CONTAINER" >&2
        echo "FAIL: smoke container exited before becoming healthy" >&2
        exit 1
    fi
    sleep 0.2
done

if [[ "$health" != healthy ]]; then
    docker inspect --format '{{json .State.Health}}' "$CONTAINER" >&2
    docker logs "$CONTAINER" >&2
    echo "FAIL: smoke container did not become healthy" >&2
    exit 1
fi

# Health only proves grafana-pdc is serving. The log assertion at the end of this
# file has to see every service's startup output, so wait for s6 to report all of
# them explicitly. The old probe stall used to supply that window by accident.
services_started() {
    local log service
    log="$(docker logs "$CONTAINER" 2>&1)"
    for service in init-grafana-pdc grafana-pdc grafana-pdc-ui grafana-pdc-reporter; do
        grep -qF "service ${service} successfully started" <<<"$log" || return 1
    done
}

for _ in $(seq 1 150); do
    if services_started; then
        break
    fi
    sleep 0.2
done

if ! services_started; then
    docker logs "$CONTAINER" >&2
    echo "FAIL: s6 did not report every Grafana PDC service started" >&2
    exit 1
fi

owner_mode="$(docker exec "$CONTAINER" stat -c '%u:%g %a' /data/ssh)"
[[ "$owner_mode" == "30000:30000 700" ]] || {
    echo "FAIL: /data/ssh is ${owner_mode}, expected 30000:30000 700" >&2
    exit 1
}

if docker exec "$CONTAINER" sh -c 'command -v tempio >/dev/null'; then
    echo "FAIL: unused inherited tempio binary is present" >&2
    exit 1
fi

docker exec "$CONTAINER" grep -qxF 123456789 /data/ssh/smoke-hosted-id
docker exec "$CONTAINER" grep -qxF example-cluster /data/ssh/smoke-cluster
docker exec "$CONTAINER" grep -qxF present /data/ssh/smoke-token-state
docker exec "$CONTAINER" grep -qxF -- '-ssh-key-file=/data/ssh/grafana_pdc' /data/ssh/smoke-argv
docker exec "$CONTAINER" grep -qxF -- '-ssh-flag=-o PermitRemoteOpen=homeassistant:8123' /data/ssh/smoke-argv

if docker exec "$CONTAINER" grep -qF SMOKE_TEST_TOKEN_NOT_REAL /data/ssh/smoke-argv; then
    echo "FAIL: signing token appeared in PDC argv" >&2
    exit 1
fi
if log="$(docker logs "$CONTAINER" 2>&1)" && grep -qF SMOKE_TEST_TOKEN_NOT_REAL <<<"$log"; then
    echo "FAIL: signing token appeared in App logs" >&2
    exit 1
fi

echo "PASS: complete S6 image is healthy with UID/GID 30000 and secret-safe PDC wiring"

echo "== companion services crash-loop backoff and prompt stop in a real s6 container =="
docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
cat >"${tmp}/fake-ui" <<'EOF'
#!/usr/bin/env sh
printf 'fake-ui-start\n' >&2
exit 1
EOF
cat >"${tmp}/fake-reporter" <<'EOF'
#!/usr/bin/env sh
printf 'fake-reporter-start\n' >&2
exit 1
EOF
chmod +x "${tmp}/fake-ui" "${tmp}/fake-reporter"

crash_boot=${SECONDS}
docker run -d --name "$CRASH_CONTAINER" \
    --cap-drop FOWNER \
    --mount "type=bind,source=${APP_ROOT}/tests/fixtures/fake-pdc,target=/usr/bin/pdc,readonly" \
    --mount "type=bind,source=${tmp}/fake-ui,target=/usr/bin/grafana-pdc-ui,readonly" \
    --mount "type=bind,source=${tmp}/fake-reporter,target=/usr/bin/ha-reporter,readonly" \
    --mount "type=bind,source=${APP_ROOT}/tests/fixtures/options.valid.json,target=/tmp/.bashio/addons.self.options.config.cache,readonly" \
    "$IMAGE" >/dev/null

first_crash_at=""
for _ in $(seq 1 20); do
    docker logs "$CRASH_CONTAINER" >"${tmp}/crash.log" 2>&1 || true
    if grep -qF 'fake-ui-start' "${tmp}/crash.log" \
        && grep -qF 'fake-reporter-start' "${tmp}/crash.log" \
        && grep -qF 'Status page exited (code 1)' "${tmp}/crash.log" \
        && grep -qF 'MQTT reporter exited (code 1)' "${tmp}/crash.log" \
        && docker exec "$CRASH_CONTAINER" curl -fsS http://127.0.0.1:8090/metrics >/dev/null 2>&1; then
        first_crash_at=${SECONDS}
        break
    fi
    if [[ "$(docker inspect --format '{{.State.Running}}' "$CRASH_CONTAINER")" != true ]]; then
        break
    fi
    sleep 1
done
if [[ -z "$first_crash_at" ]]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: crashing companion services did not log first crash while PDC tunnel stayed ready" >&2
    exit 1
fi
if ((first_crash_at - crash_boot >= 20)); then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: first start was unexpectedly delayed ($((first_crash_at - crash_boot))s)" >&2
    exit 1
fi

# On the unpatched base, finish sleeps 30s and s6 cuts it off at ~5s, so both
# services restart after ~6s. Sleep 7s to catch any premature restart while the
# PDC tunnel stays healthy.
sleep 7
docker exec "$CRASH_CONTAINER" curl -fsS http://127.0.0.1:8090/metrics >/dev/null
docker logs "$CRASH_CONTAINER" >"${tmp}/crash.log" 2>&1
ui_starts="$(grep -cF 'fake-ui-start' "${tmp}/crash.log" || true)"
reporter_starts="$(grep -cF 'fake-reporter-start' "${tmp}/crash.log" || true)"
if [[ "$ui_starts" -ne 1 ]]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: expected 1 grafana-pdc-ui start during backoff window, saw ${ui_starts}" >&2
    exit 1
fi
if [[ "$reporter_starts" -ne 1 ]]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: expected 1 grafana-pdc-reporter start during backoff window, saw ${reporter_starts}" >&2
    exit 1
fi

second_crash_at=""
for _ in $(seq 1 35); do
    docker logs "$CRASH_CONTAINER" >"${tmp}/crash.log" 2>&1
    ui_starts="$(grep -cF 'fake-ui-start' "${tmp}/crash.log" || true)"
    reporter_starts="$(grep -cF 'fake-reporter-start' "${tmp}/crash.log" || true)"
    ui_backoff="$(grep -cF 'Waiting 30s before restarting grafana-pdc-ui' "${tmp}/crash.log" || true)"
    reporter_backoff="$(grep -cF 'Waiting 30s before restarting grafana-pdc-reporter' "${tmp}/crash.log" || true)"
    if [[ "$ui_starts" -ge 2 && "$reporter_starts" -ge 2 && "$ui_backoff" -ge 2 && "$reporter_backoff" -ge 2 ]]; then
        second_crash_at=${SECONDS}
        break
    fi
    sleep 1
done
if [[ -z "$second_crash_at" ]]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: crashing companion services did not restart after the 30s backoff" >&2
    exit 1
fi
restart_gap=$((second_crash_at - first_crash_at))
if ((restart_gap < 25)); then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: companion services restarted after ${restart_gap}s instead of ~30s" >&2
    exit 1
fi

stop_started=${SECONDS}
docker stop -t 15 "$CRASH_CONTAINER" >/dev/null
stop_seconds=$((SECONDS - stop_started))
stop_exit_code="$(docker inspect --format '{{.State.ExitCode}}' "$CRASH_CONTAINER")"
docker logs "$CRASH_CONTAINER" >"${tmp}/crash-stop.log" 2>&1
if ((stop_seconds >= 10)) || [[ "$stop_exit_code" != 0 ]]; then
    cat "${tmp}/crash-stop.log" >&2
    echo "FAIL: stop during backoff took ${stop_seconds}s with exit ${stop_exit_code}" >&2
    exit 1
fi
grep -qF 'Grafana PDC stopped.' "${tmp}/crash-stop.log"
echo "PASS: companion services waited ${restart_gap}s between starts with PDC healthy and stopped during backoff in ${stop_seconds}s"
