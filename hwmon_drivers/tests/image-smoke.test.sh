#!/usr/bin/env bash
# Check the built image: one module set per pinned kernel, each built for that
# kernel, and an App that stays up and healthy on a kernel it does not know.
set -euo pipefail
IMAGE="${1:?usage: image-smoke.test.sh IMAGE (build with just test-hwmon-image)}"
APP_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
container="ha-hwmon-smoke-$$"
trap 'docker rm -f "$container" >/dev/null 2>&1 || true' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

expected="$(jq -r '.[] | "\(.version) \(.board) \(.kernel)-haos"' "$APP_ROOT/kernels.json" | sort)"
# Read the sets on the host so this half runs on any build machine.
extract="$(mktemp -d)"
trap 'docker rm -f "$container" >/dev/null 2>&1 || true; rm -rf -- "$extract"' EXIT
docker create --name "$container-files" --platform linux/amd64 "$IMAGE" >/dev/null
docker cp "$container-files:/usr/lib/hwmon-drivers" "$extract/sets"
docker rm "$container-files" >/dev/null
found=""
for set in "$extract"/sets/*/; do
    sha="$(basename "$set")"
    jq -e --arg sha "$sha" '.key == $sha and (.kernel_build | startswith("#"))' "$set/set.json" >/dev/null ||
        fail "$sha: set.json names another key or no build identity"
    release="$(jq -r .kernel_release "$set/set.json")"
    while read -r module; do
        [[ -f "$set/$module.ko" ]] || continue
        magic="$(strings "$set/$module.ko" | sed -n 's/^vermagic=//p')"
        [[ "$magic" == "$release "* ]] || fail "$sha: $module has vermagic $magic"
    done <"$set/load-order"
    for want in nct6775 it87 drivetemp; do [[ -f "$set/$want.ko" ]] || fail "$sha lacks $want"; done
    found+="$(jq -r '"\(.haos_version) \(.board) \(.kernel_release)"' "$set/set.json")"$'\n'
done
found="$(sort <<<"$found" | sed '/^$/d')"
[[ "$found" == "$expected" ]] || fail "image sets differ from kernels.json:
$found"

docker run --rm --platform linux/amd64 --entrypoint /bin/true "$IMAGE" ||
    fail "this host cannot run amd64 images, so the boot half did not run (CI runs it on amd64)"
docker run -d --name "$container" --platform linux/amd64 "$IMAGE" >/dev/null
for _ in $(seq 1 100); do
    status="$(docker exec "$container" cat /run/hwmon-drivers/status 2>/dev/null || true)"
    [[ -n "$status" ]] && break
    sleep 0.2
done
[[ "$status" == unsupported:* ]] || fail "a foreign kernel must leave the App idle, status: $status"
sleep 1
[[ "$(docker inspect -f '{{.State.Running}}' "$container")" == true ]] || fail "the App exited"
docker exec "$container" test -s /run/hwmon-drivers/status
echo "hwmon_drivers image: $(wc -l <<<"$found") module sets, idle on an unknown kernel"
