#!/usr/bin/env bash
# Smoke-test the compiled ingress service from a complete Alloy image.
set -euo pipefail

IMAGE="${1:?usage: image-smoke.test.sh IMAGE}"
APPARMOR_PROFILE="${ALLOY_SMOKE_APPARMOR_PROFILE:-}"
CONTAINER="ha-alloy-ui-smoke-$$"
tmp="$(mktemp -d)"
cleanup() {
    docker rm -f "${CONTAINER}" >/dev/null 2>&1 || true
    rm -rf "${tmp}"
}
trap cleanup EXIT

mkdir -p "${tmp}/data"
chmod 0700 "${tmp}/data"
# bashio::config reads Native App options through the Supervisor cache. The
# standalone container has no Supervisor; seed the same cache as the init tests.
mkdir -p "${tmp}/cache"
chmod 0700 "${tmp}/cache"
printf '%s' '{"alloy_stability_level":"generally-available"}' \
    >"${tmp}/cache/addons.self.options.config.cache"
printf '%s' '{"schema_version":2,"gcloud_rw_api_key":"stored-secret","alloy_additional_args":"--disable-reporting\n--server.http.memory-addr=alloy.test:12345"}' \
    >"${tmp}/data/settings.json"
# The generated helper expands these variables inside the container.
# shellcheck disable=SC2016
printf '%s\n' \
    '#!/bin/sh' \
    '[ -z "${FLEET_PASSWORD:-}" ] || exit 41' \
    '[ "${GCLOUD_RW_API_KEY:-}" = stored-secret ] || exit 42' \
    'case " $* " in *" --disable-reporting --server.http.memory-addr=alloy.test:12345 "*) ;; *) exit 43;; esac' \
    >"${tmp}/fake-alloy"
chmod +x "${tmp}/fake-alloy"
docker run --rm \
    --entrypoint /usr/lib/bashio/bashio \
    -e SETTINGS_FILE=/tmp/settings.json \
    -e CACHE_DIR=/tmp/bashio-cache \
    -v "${tmp}/cache:/tmp/bashio-cache" \
    -v "${tmp}/data/settings.json:/tmp/settings.json:ro" \
    -v "${tmp}/fake-alloy:/usr/bin/alloy:ro" \
    "${IMAGE}" \
    /etc/s6-overlay/s6-rc.d/alloy/run

printf '%s\n' 'logging {}' >"${tmp}/config.alloy"
docker run -d --name "${CONTAINER}" \
    --entrypoint bash \
    -e SUPERVISOR_TOKEN=smoke \
    -e INGRESS_SOURCE_IP=127.0.0.1 \
    -e SETTINGS_FILE=/data/settings.json \
    -v "${tmp}/data:/data" \
    -v "${tmp}/config.alloy:/tmp/config.alloy:ro" \
    "${IMAGE}" -c '
        /usr/bin/alloy run \
            --server.http.listen-addr=127.0.0.1:12345 \
            --server.http.ui-path-prefix=/alloy \
            --storage.path=/tmp/alloy \
            /tmp/config.alloy >/tmp/alloy.log 2>&1 &
        printf "%s" "$!" >/tmp/alloy.pid
        exec /usr/bin/alloy-ui
    ' >/dev/null

for _ in {1..10}; do
    if docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/ >"${tmp}/index.html"; then
        break
    fi
    sleep 1
done
grep -qF 'Grafana Alloy configuration' "${tmp}/index.html"

http_code=000
for _ in {1..15}; do
    http_code="$(docker exec "${CONTAINER}" curl -sS -o /tmp/alloy-ui.html -w '%{http_code}' \
        http://127.0.0.1:8099/alloy/)"
    test "${http_code}" = 200 && break
    sleep 1
done
docker cp "${CONTAINER}:/tmp/alloy-ui.html" "${tmp}/alloy.html"
test "${http_code}" = 200
grep -qF '<base href="./" />' "${tmp}/alloy.html"
if grep -qF '<base href="/alloy/" />' "${tmp}/alloy.html"; then
    echo "FAIL: Alloy HTML escaped the Home Assistant ingress base" >&2
    exit 1
fi

asset_path="$(sed -n 's|.*src="\./\([^"]*\)".*|\1|p' "${tmp}/alloy.html" | head -n 1)"
test -n "${asset_path}"
docker exec "${CONTAINER}" curl -fsS \
    "http://127.0.0.1:8099/alloy/${asset_path}" >/dev/null

valid_status="$(docker exec "${CONTAINER}" curl -sS -o /tmp/save-valid.json -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    --data '{"options":{"manual_config_enabled":true,"manual_config":"logging { level = \"info\" }"},"secrets":{}}' \
    http://127.0.0.1:8099/api/config)"
test "${valid_status}" = 200

invalid_status="$(docker exec "${CONTAINER}" curl -sS -o /tmp/save-invalid.json -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    --data '{"options":{"manual_config_enabled":true,"manual_config":"not valid alloy syntax"},"secrets":{}}' \
    http://127.0.0.1:8099/api/config)"
test "${invalid_status}" = 400
docker exec "${CONTAINER}" grep -qF 'logging { level = \"info\" }' /data/settings.json

attributes_status="$(docker exec "${CONTAINER}" curl -sS -o /tmp/save-attributes.json -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    --data '{"options":{"manual_config_enabled":false,"operation_mode":"fleet","fleet_url":"https://fleet.example","fleet_username":"123","fleet_attributes":"foo"},"secrets":{}}' \
    http://127.0.0.1:8099/api/config)"
test "${attributes_status}" = 400
docker exec "${CONTAINER}" grep -qF 'key=value' /tmp/save-attributes.json

arguments_status="$(docker exec "${CONTAINER}" curl -sS -o /tmp/save-arguments.json -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    --data '{"options":{"manual_config_enabled":true,"manual_config":"logging {}","alloy_additional_args":"--bogus"},"secrets":{}}' \
    http://127.0.0.1:8099/api/config)"
test "${arguments_status}" = 400
docker exec "${CONTAINER}" grep -qF 'unknown flag' /tmp/save-arguments.json

endpoint_status="$(docker exec "${CONTAINER}" curl -sS -o /tmp/save-endpoint.json -w '%{http_code}' \
    -H 'Content-Type: application/json' \
    --data '{"options":{"manual_config_enabled":false,"operation_mode":"local","loki_url":"https://éxample.com/push"},"secrets":{}}' \
    http://127.0.0.1:8099/api/config)"
test "${endpoint_status}" = 400
docker exec "${CONTAINER}" grep -qF 'valid HTTP(S) URL' /tmp/save-endpoint.json

docker exec "${CONTAINER}" sh -c 'kill "$(cat /tmp/alloy.pid)"'
for _ in {1..10}; do
    if docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/healthz >/dev/null; then
        break
    fi
    sleep 1
done
docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/healthz >/dev/null
docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/ >/dev/null
proxy_status="$(docker exec "${CONTAINER}" curl -sS -o /dev/null -w '%{http_code}' \
    http://127.0.0.1:8099/alloy/)"
test "${proxy_status}" = 502

echo "PASS: compiled ingress validates candidates and remains available when Alloy stops"

# Exercise /init as well as the binaries above. AppArmor keeps the s6 source
# tree read-only on HAOS; a read-only mount reproduces that constraint without
# requiring AppArmor on the Docker host. Preserve the base image's own bundles.
startup_args=()
if [ -n "${APPARMOR_PROFILE}" ]; then
    # The real-policy leg must leave /etc writable at the filesystem layer:
    # otherwise a read-only mount could hide a missing AppArmor restriction.
    startup_args+=(--security-opt "apparmor=${APPARMOR_PROFILE}")
else
    docker cp "${CONTAINER}:/etc/s6-overlay" "${tmp}/s6-overlay"
    startup_args+=(-v "${tmp}/s6-overlay:/etc/s6-overlay:ro")
fi
docker rm -f "${CONTAINER}" >/dev/null
printf '%s' '{"safe_mode":true,"ui_log_level":"info","alloy_stability_level":"generally-available"}' \
    >"${tmp}/cache/addons.self.options.config.cache"
# Keep s6/Alloy's root-owned state in the container so an unprivileged Linux
# runner can remove its host fixtures after the test.
docker run -d --name "${CONTAINER}" \
    --entrypoint /init \
    -e SUPERVISOR_TOKEN=smoke \
    -e CACHE_DIR=/tmp/bashio-cache \
    -v "${tmp}/cache:/tmp/bashio-cache" \
    --tmpfs /data \
    "${startup_args[@]}" \
    "${IMAGE}" >/dev/null

started=false
for _ in {1..30}; do
    docker logs "${CONTAINER}" >"${tmp}/boot.log" 2>&1
    if grep -qF 'service init-alloy successfully started' "${tmp}/boot.log" \
        && grep -qF 'service alloy successfully started' "${tmp}/boot.log" \
        && grep -qF 'service alloy-ui successfully started' "${tmp}/boot.log" \
        && grep -qF 'service alloy-reporter successfully started' "${tmp}/boot.log" \
        && docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/healthz >/dev/null \
        && docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:12345/-/ready >/dev/null \
        && docker exec "${CONTAINER}" sh -c '
            for service in alloy alloy-ui alloy-reporter; do
                [ "$(/command/s6-svstat -o up "/run/service/${service}")" = true ] || exit 1
            done
        '; then
        started=true
        break
    fi
    if [ "$(docker inspect --format '{{.State.Running}}' "${CONTAINER}")" != true ]; then
        break
    fi
    sleep 1
done
if [ "${started}" != true ] || grep -qF 'defining user bundles in /etc/s6-overlay/s6-rc.d is deprecated' "${tmp}/boot.log"; then
    cat "${tmp}/boot.log" >&2
    echo "FAIL: s6 must start all Alloy services under the selected confinement" >&2
    exit 1
fi
if [ -n "${APPARMOR_PROFILE}" ]; then
    actual_profile="$(docker exec "${CONTAINER}" cat /proc/1/attr/current)"
    if [ "${actual_profile}" != "${APPARMOR_PROFILE} (enforce)" ]; then
        echo "FAIL: init is not running under the expected enforcing profile: ${actual_profile}" >&2
        exit 1
    fi
    if sudo -n dmesg | grep -F "${APPARMOR_PROFILE}" | grep -F 'apparmor="DENIED"'; then
        echo "FAIL: unexpected AppArmor denial during startup" >&2
        exit 1
    fi
    # Paired controls distinguish policy denial from an unwritable filesystem
    # or a broken probe. Both containers run as root with the same image.
    docker run --rm --entrypoint sh --security-opt apparmor=unconfined "${IMAGE}" \
        -c 'touch /etc/s6-overlay/ci-denied-write'
    docker exec "${CONTAINER}" touch /data/ci-allowed-write
    if docker exec "${CONTAINER}" sh -c 'touch /etc/s6-overlay/ci-denied-write' >"${tmp}/denied.log" 2>&1; then
        echo "FAIL: AppArmor allowed a write to the s6 definitions" >&2
        exit 1
    fi
    grep -qF 'Permission denied' "${tmp}/denied.log"
    docker exec "${CONTAINER}" test ! -e /etc/s6-overlay/ci-denied-write
    echo "PASS: real AppArmor permits Alloy startup and state writes, and denies s6 definition writes"
else
    echo "PASS: s6 starts every Alloy service with read-only service definitions"
fi

docker rm -f "${CONTAINER}" >/dev/null
printf '%s' '{"safe_mode":false,"ui_log_level":"info","alloy_stability_level":"generally-available"}' \
    >"${tmp}/cache/addons.self.options.config.cache"
if [ -n "${APPARMOR_PROFILE}" ]; then
    echo "== apply live debugging through the confined ingress service =="
    # Normal startup needs both Supervisor's cached options and the native
    # options file. Keep self-monitoring traffic on the container loopback.
    mkdir "${tmp}/reload-data"
    cp "${tmp}/cache/addons.self.options.config.cache" "${tmp}/reload-data/options.json"
    printf '%s' '{"schema_version":2,"operation_mode":"local","prometheus_url":"http://127.0.0.1:1/write","host_metrics":false,"alloy_metrics":true,"live_debugging":false}' \
        >"${tmp}/reload-data/settings.json"
    docker create --name "${CONTAINER}" --entrypoint /init \
        -e SUPERVISOR_TOKEN=smoke -e CACHE_DIR=/tmp/bashio-cache -e INGRESS_SOURCE_IP=127.0.0.1 \
        -v "${tmp}/cache:/tmp/bashio-cache" "${startup_args[@]}" "${IMAGE}" >/dev/null
    docker cp "${tmp}/reload-data" "${CONTAINER}:/data"
    docker start "${CONTAINER}" >/dev/null
    docker exec "${CONTAINER}" curl -fsS --retry 15 --retry-connrefused --retry-delay 1 \
        http://127.0.0.1:8099/api/config | jq -e '.options.live_debugging == false' >/dev/null
    docker exec "${CONTAINER}" curl -fsS --retry 15 --retry-connrefused --retry-delay 1 \
        http://127.0.0.1:12345/-/ready >/dev/null
    alloy_pid="$(docker exec "${CONTAINER}" /command/s6-svstat -o pid /run/service/alloy)"
    test "${alloy_pid}" -gt 0
    docker exec "${CONTAINER}" curl -fsS -H 'Content-Type: application/json' \
        --data '{"options":{"operation_mode":"local","live_debugging":true}}' \
        http://127.0.0.1:8099/api/config | jq -e '.ok' >/dev/null
    apply_status="$(docker exec "${CONTAINER}" curl -fsS -o /dev/null -w '%{http_code}' \
        -X POST http://127.0.0.1:8099/api/apply)"
    test "${apply_status}" = 200
    docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/api/config \
        | jq -e '.options.live_debugging == true and .restart_required == false' >/dev/null
    docker exec "${CONTAINER}" grep -A1 -F 'livedebugging {' /etc/alloy/config.alloy | grep -F 'enabled = true' >/dev/null
    docker logs "${CONTAINER}" >"${tmp}/reload.log" 2>&1
    grep -qF 'msg="config reloaded"' "${tmp}/reload.log"
    docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:12345/-/ready >/dev/null
    test "$(docker exec "${CONTAINER}" /command/s6-svstat -o pid /run/service/alloy)" = "${alloy_pid}"
    echo "PASS: confined ingress enabled live debugging without replacing Alloy"
    docker rm -f "${CONTAINER}" >/dev/null
fi

echo "== crash-loop backoff and prompt stop in a real s6 container =="
mkdir -p "${tmp}/crash-data"
chmod 0700 "${tmp}/crash-data"
printf '%s' '{"schema_version":2,"manual_config_enabled":true,"manual_config":"not valid alloy syntax"}' \
    >"${tmp}/crash-data/settings.json"
chmod 0644 "${tmp}/crash-data/settings.json"

crash_boot=${SECONDS}
docker create --name "${CONTAINER}" \
    --entrypoint /init \
    -e SUPERVISOR_TOKEN=smoke \
    -e CACHE_DIR=/tmp/bashio-cache \
    -e INGRESS_SOURCE_IP=127.0.0.1 \
    -v "${tmp}/cache:/tmp/bashio-cache" \
    "${startup_args[@]}" \
    "${IMAGE}" >/dev/null
docker cp "${tmp}/crash-data" "${CONTAINER}:/data"
docker start "${CONTAINER}" >/dev/null

first_crash_at=""
for _ in {1..20}; do
    docker logs "${CONTAINER}" >"${tmp}/crash.log" 2>&1
    if grep -qF 'service init-alloy successfully started' "${tmp}/crash.log" \
        && grep -qF 'service alloy-ui successfully started' "${tmp}/crash.log" \
        && grep -qF 'Alloy exited with code' "${tmp}/crash.log" \
        && grep -qF 'waiting 30s before restarting' "${tmp}/crash.log" \
        && docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/healthz >/dev/null 2>&1; then
        first_crash_at=${SECONDS}
        break
    fi
    if [ "$(docker inspect --format '{{.State.Running}}' "${CONTAINER}")" != true ]; then
        break
    fi
    sleep 1
done
if [ -z "${first_crash_at}" ]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: crashing Alloy did not report the 30s backoff while UI stayed ready" >&2
    exit 1
fi
if [ $((first_crash_at - crash_boot)) -ge 20 ]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: first start was unexpectedly delayed ($((first_crash_at - crash_boot))s)" >&2
    exit 1
fi

# During the 30s backoff, the UI and /healthz must stay up and Alloy must not restart.
sleep 5
docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/healthz >/dev/null
docker exec "${CONTAINER}" curl -fsS http://127.0.0.1:8099/ >/dev/null
docker logs "${CONTAINER}" >"${tmp}/crash.log" 2>&1
crash_count="$(grep -cF 'Alloy exited with code' "${tmp}/crash.log" || true)"
if [ "${crash_count}" -ne 1 ]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: expected 1 crash during backoff window, saw ${crash_count}" >&2
    exit 1
fi

# Wait for the second crash after the 30s backoff completes, then stop during the next backoff.
second_crash_at=""
for _ in {1..35}; do
    docker logs "${CONTAINER}" >"${tmp}/crash.log" 2>&1
    crash_count="$(grep -cF 'Alloy exited with code' "${tmp}/crash.log" || true)"
    backoff_count="$(grep -cF 'Waiting 30s before restarting Alloy' "${tmp}/crash.log" || true)"
    if [ "${crash_count}" -ge 2 ] && [ "${backoff_count}" -ge 2 ]; then
        second_crash_at=${SECONDS}
        break
    fi
    sleep 1
done
if [ -z "${second_crash_at}" ]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: crashing Alloy did not restart after the 30s backoff" >&2
    exit 1
fi
restart_gap=$((second_crash_at - first_crash_at))
if [ "${restart_gap}" -lt 25 ]; then
    cat "${tmp}/crash.log" >&2
    echo "FAIL: Alloy restarted after ${restart_gap}s instead of ~30s" >&2
    exit 1
fi

stop_started=${SECONDS}
docker stop -t 15 "${CONTAINER}" >/dev/null
stop_seconds=$((SECONDS - stop_started))
stop_exit_code="$(docker inspect --format '{{.State.ExitCode}}' "${CONTAINER}")"
docker logs "${CONTAINER}" >"${tmp}/crash-stop.log" 2>&1
if [ "${stop_seconds}" -ge 10 ] || [ "${stop_exit_code}" != 0 ]; then
    cat "${tmp}/crash-stop.log" >&2
    echo "FAIL: stop during backoff took ${stop_seconds}s with exit ${stop_exit_code}" >&2
    exit 1
fi
grep -qF 'Alloy stopped.' "${tmp}/crash-stop.log"
echo "PASS: crash-loop waited ${restart_gap}s between starts with UI up and stopped during backoff in ${stop_seconds}s"
