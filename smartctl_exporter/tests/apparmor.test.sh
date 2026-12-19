#!/usr/bin/env bash
# Linux-only: boot the smartctl_exporter image under an enforcing copy of the
# shipped AppArmor profile in both idle and active modes, check zero denials,
# and prove paired allowed/denied filesystem writes.
set -euo pipefail

IMAGE="${1:?usage: apparmor.test.sh IMAGE (build with just test-smartctl-image first)}"
APP_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if [[ "$(uname -s)" != Linux || "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" != Y ]]; then
    echo 'FAIL: Linux Docker host with AppArmor enabled required' >&2
    exit 1
fi
command -v apparmor_parser >/dev/null
sudo -n true
security_options="$(docker info --format '{{json .SecurityOptions}}')"
grep -q 'name=apparmor' <<<"${security_options}"

tmp="$(mktemp -d)"
profile="ha-smartctl-$(basename "$tmp")_smartctl_exporter"
idle_container="ha-smartctl-apparmor-idle-$$"
active_container="ha-smartctl-apparmor-active-$$"
loaded=false

cleanup() {
    local rc=$?
    trap - EXIT
    if [[ "$rc" != 0 ]]; then
        docker logs "$idle_container" >&2 2>/dev/null || true
        docker logs "$active_container" >&2 2>/dev/null || true
    fi
    docker rm -f "$idle_container" "$active_container" >/dev/null 2>&1 || true
    if [[ "$loaded" == true ]]; then
        sudo -n apparmor_parser -R "$tmp/profile" || rc=1
    fi
    rm -rf -- "$tmp"
    exit "$rc"
}
trap cleanup EXIT

wait_healthy() {
    local container="$1" health=""
    for _ in $(seq 1 150); do
        health="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$container")"
        if [[ "$health" == healthy ]]; then
            return 0
        fi
        if [[ "$(docker inspect --format '{{.State.Running}}' "$container")" != true ]]; then
            echo "FAIL: ${container} exited before becoming healthy" >&2
            exit 1
        fi
        sleep 0.2
    done
    echo "FAIL: ${container} did not become healthy under AppArmor" >&2
    exit 1
}

sed "s/^profile smartctl_exporter /profile ${profile} /" "$APP_ROOT/apparmor.txt" >"$tmp/profile"
sudo -n apparmor_parser -a -W "$tmp/profile"
loaded=true

chmod 755 "$tmp"
printf '{"devices":[],"mqtt_enabled":true}\n' >"$tmp/options-idle.json"
printf '{"devices":["/dev/nvme9"],"mqtt_enabled":true}\n' >"$tmp/options-active.json"
chmod 644 "$tmp/options-idle.json" "$tmp/options-active.json"

# 1. Confined idle boot with Supervisor's exact capability pair.
docker run -d --name "$idle_container" --network none \
    --cap-add SYS_ADMIN --cap-add SYS_RAWIO \
    --security-opt "apparmor=$profile" \
    --health-start-period 10s --health-start-interval 250ms \
    --health-interval 1s --health-timeout 2s --health-retries 5 \
    -e SUPERVISOR_TOKEN=apparmor-test -e SUPERVISOR_URL=http://127.0.0.1:18080 \
    --mount "type=bind,source=$tmp/options-idle.json,target=/data/options.json,readonly" \
    "$IMAGE" >/dev/null

wait_healthy "$idle_container"
[[ "$(docker exec "$idle_container" cat /proc/1/attr/current)" == "$profile (enforce)" ]]
[[ "$(docker exec "$idle_container" cat /run/smartctl-exporter/mode)" == idle ]]
for service in smartctl-exporter smartctl-exporter-reporter; do
    [[ "$(docker exec "$idle_container" s6-svstat -o up "/run/service/$service")" == true ]]
    pid="$(docker exec "$idle_container" s6-svstat -o pid "/run/service/$service")"
    [[ "$(docker exec "$idle_container" cat "/proc/$pid/attr/current")" == "$profile (enforce)" ]]
done

# 2. Confined active boot running the real smartctl_exporter and smartctl binaries.
docker run -d --name "$active_container" --network none \
    --cap-add SYS_ADMIN --cap-add SYS_RAWIO \
    --security-opt "apparmor=$profile" \
    --health-start-period 10s --health-start-interval 250ms \
    --health-interval 1s --health-timeout 2s --health-retries 5 \
    -e SUPERVISOR_TOKEN=apparmor-test -e SUPERVISOR_URL=http://127.0.0.1:18080 \
    --mount "type=bind,source=$tmp/options-active.json,target=/data/options.json,readonly" \
    "$IMAGE" >/dev/null

wait_healthy "$active_container"
[[ "$(docker exec "$active_container" cat /proc/1/attr/current)" == "$profile (enforce)" ]]
[[ "$(docker exec "$active_container" cat /run/smartctl-exporter/mode)" == active ]]
for service in smartctl-exporter smartctl-exporter-reporter; do
    [[ "$(docker exec "$active_container" s6-svstat -o up "/run/service/$service")" == true ]]
    pid="$(docker exec "$active_container" s6-svstat -o pid "/run/service/$service")"
    [[ "$(docker exec "$active_container" cat "/proc/$pid/attr/current")" == "$profile (enforce)" ]]
done

metrics="$(docker exec "$active_container" curl -fsS http://127.0.0.1:9633/metrics)"
grep -qF 'smartctl_devices 1' <<<"$metrics"
grep -qF 'smartctl_exporter_build_info{' <<<"$metrics"
docker exec "$active_container" /usr/sbin/smartctl --version >/dev/null
docker exec "$active_container" touch /tmp/ci-allowed-write /run/ci-allowed-write

kernel_log="$(sudo -n dmesg)"
profile_log="$(grep -F "$profile" <<<"$kernel_log" || true)"
if grep -qF 'apparmor="DENIED"' <<<"$profile_log"; then
    printf '%s\n' "$profile_log" >&2
    echo 'FAIL: unexpected AppArmor denial during startup' >&2
    exit 1
fi

# Paired control proves filesystem ownership/mount flags do not cause the denial.
docker run --rm --network none --security-opt apparmor=unconfined --entrypoint /bin/sh "$IMAGE" \
    -c 'mkdir -p /data && touch /etc/s6-overlay/ci-denied-write /data/ci-denied-write'
for target in /etc/s6-overlay/ci-denied-write /data/ci-denied-write; do
    if docker exec "$active_container" touch "$target" >"$tmp/denial" 2>&1; then
        echo "FAIL: policy allowed write to $target" >&2
        exit 1
    fi
    grep -qF 'Permission denied' "$tmp/denial"
    docker exec "$active_container" test ! -e "$target"
done

echo 'PASS: smartctl_exporter runs confined in idle and active modes with zero denials and verified write boundaries'
echo 'Scope: Ubuntu/Linux AppArmor startup; real HAOS device queries were separately verified in AC0'
