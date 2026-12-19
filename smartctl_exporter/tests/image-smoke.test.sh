#!/usr/bin/env bash
# Boot the complete smartctl_exporter S6 image in both idle mode (AC2) and
# active mode, verifying healthchecks, s6 stability, /metrics and env isolation.
set -euo pipefail

IMAGE="${1:-local/ha-smartctl-exporter:smoke}"
IDLE_CONTAINER="ha-smartctl-smoke-idle-$$"
ACTIVE_CONTAINER="ha-smartctl-smoke-active-$$"
tmp="$(mktemp -d)"

cleanup() {
    docker rm -f "$IDLE_CONTAINER" "$ACTIVE_CONTAINER" >/dev/null 2>&1 || true
    rm -rf -- "$tmp"
}
trap cleanup EXIT

fail() {
    echo "FAIL: $1" >&2
    exit 1
}

wait_healthy() {
    local container="$1" health=""
    for _ in $(seq 1 150); do
        health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$container")"
        if [[ "$health" == healthy ]]; then
            return 0
        fi
        if [[ "$(docker inspect --format '{{.State.Running}}' "$container")" != true ]]; then
            docker logs "$container" >&2 || true
            fail "${container} exited before becoming healthy"
        fi
        sleep 0.2
    done
    docker inspect --format '{{json .State.Health}}' "$container" >&2 || true
    docker logs "$container" >&2 || true
    fail "${container} did not become healthy"
}

chmod 755 "$tmp"
printf '{"devices":[],"mqtt_enabled":true}\n' >"$tmp/options-idle.json"
printf '{"devices":["/dev/nonexistent-smoke-disk"],"mqtt_enabled":true}\n' >"$tmp/options-active.json"
chmod 644 "$tmp/options-idle.json" "$tmp/options-active.json"

# 1. Idle mode (AC2): no disks picked -> logs 'devices', healthy, no s6 restarts.
docker run -d --name "$IDLE_CONTAINER" \
    --health-start-period 10s --health-start-interval 250ms \
    --health-interval 1s --health-timeout 2s --health-retries 5 \
    -e SUPERVISOR_TOKEN=SMOKE_SUPERVISOR_SENTINEL \
    -e HASSIO_TOKEN=SMOKE_HASSIO_SENTINEL \
    -e SUPERVISOR_URL=http://127.0.0.1:18080 \
    --mount "type=bind,source=${tmp}/options-idle.json,target=/data/options.json,readonly" \
    "$IMAGE" >/dev/null

wait_healthy "$IDLE_CONTAINER"

[[ "$(docker exec "$IDLE_CONTAINER" cat /run/smartctl-exporter/mode)" == idle ]] ||
    fail "idle container mode is not idle"

idle_logs="$(docker logs "$IDLE_CONTAINER" 2>&1)"
grep -qF "devices" <<<"$idle_logs" || fail "idle log did not name 'devices' option"
grep -qF "idling" <<<"$idle_logs" || fail "idle log did not indicate idling"

[[ "$(docker exec "$IDLE_CONTAINER" s6-svstat -o up /run/service/smartctl-exporter)" == true ]] ||
    fail "idle smartctl-exporter service is not up"
[[ "$(docker exec "$IDLE_CONTAINER" s6-svstat -o up /run/service/smartctl-exporter-reporter)" == true ]] ||
    fail "idle reporter service is not up"

pid_before="$(docker exec "$IDLE_CONTAINER" s6-svstat -o pid /run/service/smartctl-exporter)"
sleep 2
pid_after="$(docker exec "$IDLE_CONTAINER" s6-svstat -o pid /run/service/smartctl-exporter)"
[[ "$pid_before" == "$pid_after" ]] ||
    fail "idle smartctl-exporter restarted (pid ${pid_before} -> ${pid_after})"

if docker exec "$IDLE_CONTAINER" sh -c 'command -v tempio >/dev/null'; then
    fail "unused inherited tempio binary is present"
fi
if docker exec "$IDLE_CONTAINER" sh -c 'command -v python3 >/dev/null || command -v python >/dev/null'; then
    fail "Python must not be installed in the App image"
fi
docker exec "$IDLE_CONTAINER" test -x /usr/sbin/smartctl
docker exec "$IDLE_CONTAINER" test -x /usr/bin/smartctl_exporter
docker exec "$IDLE_CONTAINER" test -x /usr/bin/ha-reporter
if docker exec "$IDLE_CONTAINER" curl -fsS http://127.0.0.1:9633/metrics >/dev/null 2>&1; then
    fail "metrics endpoint must not listen while idle"
fi

# 2. Active mode: explicit device list, --no-smartctl.scan, /metrics HTTP 200, stripped tokens.
docker run -d --name "$ACTIVE_CONTAINER" \
    --health-start-period 10s --health-start-interval 250ms \
    --health-interval 1s --health-timeout 2s --health-retries 5 \
    -e SUPERVISOR_TOKEN=SMOKE_SUPERVISOR_SENTINEL \
    -e HASSIO_TOKEN=SMOKE_HASSIO_SENTINEL \
    -e SUPERVISOR_URL=http://127.0.0.1:18080 \
    --mount "type=bind,source=${tmp}/options-active.json,target=/data/options.json,readonly" \
    "$IMAGE" >/dev/null

wait_healthy "$ACTIVE_CONTAINER"

[[ "$(docker exec "$ACTIVE_CONTAINER" cat /run/smartctl-exporter/mode)" == active ]] ||
    fail "active container mode is not active"

metrics="$(docker exec "$ACTIVE_CONTAINER" curl -fsS http://127.0.0.1:9633/metrics)"
grep -qF 'smartctl_devices 1' <<<"$metrics" || fail "missing smartctl_devices 1 in /metrics"
grep -qF 'smartctl_exporter_build_info{' <<<"$metrics" || fail "missing smartctl_exporter_build_info in /metrics"

exporter_pid="$(docker exec "$ACTIVE_CONTAINER" s6-svstat -o pid /run/service/smartctl-exporter)"
cmdline="$(docker exec "$ACTIVE_CONTAINER" sh -c "tr '\0' '\n' < /proc/${exporter_pid}/cmdline")"
grep -qxF -- '--no-smartctl.scan' <<<"$cmdline" || fail "exporter missing --no-smartctl.scan"
grep -qxF -- '--smartctl.device=/dev/nonexistent-smoke-disk' <<<"$cmdline" ||
    fail "exporter missing --smartctl.device flag"

exporter_env="$(docker exec "$ACTIVE_CONTAINER" sh -c "tr '\0' '\n' < /proc/${exporter_pid}/environ")"
if grep -qF SMOKE_SUPERVISOR_SENTINEL <<<"$exporter_env" || grep -qF SMOKE_HASSIO_SENTINEL <<<"$exporter_env"; then
    fail "exporter process inherited Supervisor credentials"
fi

reporter_pid="$(docker exec "$ACTIVE_CONTAINER" s6-svstat -o pid /run/service/smartctl-exporter-reporter)"
reporter_env="$(docker exec "$ACTIVE_CONTAINER" sh -c "tr '\0' '\n' < /proc/${reporter_pid}/environ")"
grep -qF 'SUPERVISOR_TOKEN=SMOKE_SUPERVISOR_SENTINEL' <<<"$reporter_env" ||
    fail "reporter did not retain SUPERVISOR_TOKEN"

active_logs="$(docker logs "$ACTIVE_CONTAINER" 2>&1)"
if grep -qF SMOKE_SUPERVISOR_SENTINEL <<<"$active_logs" || grep -qF SMOKE_HASSIO_SENTINEL <<<"$active_logs"; then
    fail "Supervisor credentials leaked into App logs"
fi

echo "PASS: smartctl_exporter image is healthy in idle (no restarts) and active modes with token isolation"
