#!/usr/bin/env bash
# Linux-only: boot the image under the shipped AppArmor profile, then prove the
# profile passes CAP_SYS_MODULE through. The probe module is not an ELF file,
# so the runner's kernel rejects it as malformed; nothing is ever loaded.
set -euo pipefail
IMAGE="${1:?usage: apparmor.test.sh IMAGE (build with just test-hwmon-image first)}"
APP_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
if [[ "$(uname -s)" != Linux || "$(cat /sys/module/apparmor/parameters/enabled 2>/dev/null)" != Y ]]; then
    echo 'FAIL: Linux Docker host with AppArmor enabled required' >&2
    exit 1
fi
[[ "$(uname -m)" == x86_64 ]] || { echo 'FAIL: an x86_64 host is required to run the amd64 image' >&2; exit 1; }
command -v apparmor_parser >/dev/null
sudo -n true
tmp="$(mktemp -d)"
profile="ha-hwmon-$(basename "$tmp")_hwmon_drivers"
container="ha-hwmon-apparmor-$$"
loaded=false
cleanup() {
    local rc=$?
    trap - EXIT
    if [[ "$rc" != 0 ]]; then docker logs "$container" >&2 2>/dev/null || true; fi
    docker rm -f "$container" >/dev/null 2>&1 || true
    if [[ "$loaded" == true ]]; then sudo -n apparmor_parser -R "$tmp/profile" || rc=1; fi
    rm -rf "$tmp"
    exit "$rc"
}
trap cleanup EXIT
sed "s/^profile hwmon_drivers /profile ${profile} /" "$APP_ROOT/apparmor.txt" >"$tmp/profile"
sudo -n apparmor_parser -a -W "$tmp/profile"
loaded=true

# What the Supervisor gives the App: SYS_MODULE and the host's modules read-only.
docker run -d --name "$container" --network none --cap-add SYS_MODULE \
    --security-opt "apparmor=$profile" \
    --mount type=bind,source=/lib/modules,target=/lib/modules,readonly "$IMAGE" >/dev/null
status=""
for _ in $(seq 1 150); do
    status="$(docker exec "$container" cat /run/hwmon-drivers/status 2>/dev/null || true)"
    [[ -n "$status" ]] && break
    sleep 0.2
done
[[ "$status" == unsupported:* ]] || { echo "FAIL: the runner kernel must be unsupported, status: $status" >&2; exit 1; }
[[ "$(docker exec "$container" cat /proc/1/attr/current)" == "$profile (enforce)" ]]

# Point the loader at a probe set keyed by a fake config, inside the profile.
docker exec "$container" sh -c '
    mkdir -p /tmp/probe/sets/x && printf "CONFIG_PROBE=y\n" | gzip >/tmp/probe/config.gz
    sha="$({ zcat /tmp/probe/config.gz; uname -v; } | sha256sum | cut -d" " -f1)"
    mv /tmp/probe/sets/x "/tmp/probe/sets/$sha"
    printf "not an ELF module\n" >"/tmp/probe/sets/$sha/probe.ko"
    echo probe >"/tmp/probe/sets/$sha/load-order"'
output="$(docker exec -e HWMON_DRIVERS_SETS=/tmp/probe/sets -e HWMON_DRIVERS_CONFIG=/tmp/probe/config.gz \
    -e HWMON_DRIVERS_STATE=/tmp/probe/state "$container" /usr/bin/hwmon-drivers)"
grep -qF 'probe failed:' <<<"$output" || { echo "FAIL: the probe module was not attempted: $output" >&2; exit 1; }
if grep -qiE 'not permitted|permission denied' <<<"$output"; then
    echo "FAIL: the profile or runtime refused module loading: $output" >&2
    exit 1
fi
if sudo -n dmesg | grep -F "$profile" | grep -F 'apparmor="DENIED"'; then
    echo 'FAIL: unexpected AppArmor denial' >&2
    exit 1
fi
if docker exec "$container" touch /usr/lib/hwmon-drivers/ci-denied-write 2>/dev/null; then
    echo 'FAIL: policy allowed a write outside /run and /tmp' >&2
    exit 1
fi
echo "PASS: confined boot, status written, CAP_SYS_MODULE reaches the kernel ($(grep -F 'probe failed:' <<<"$output"))"
echo 'Scope: Ubuntu runner kernel; loading real drivers into Home Assistant OS needs separate proof'
