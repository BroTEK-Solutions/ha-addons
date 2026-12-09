#!/usr/bin/env bash
# Exercise the loader against fake kernels: a known config, an unknown one, a
# driver without hardware, a stock dependency and a real load failure.
set -euo pipefail
LOADER="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/rootfs/usr/bin/hwmon-drivers"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT

printf 'CONFIG_A=y\n' | gzip >"$tmp/config.gz"
build='#1 SMP PREEMPT_DYNAMIC Tue Dec  1 00:00:00 UTC 2026'
sha="$({ gzip -dc "$tmp/config.gz"; echo "$build"; } | sha256sum | cut -d' ' -f1)"
mkdir -p "$tmp/sets/$sha" "$tmp/sets/other" "$tmp/hwmon/hwmon0"
printf 'regmap-i2c\nhwmon-vid\nnct6775\nit87\nbroken\npresent\n' >"$tmp/sets/$sha/load-order"
for m in hwmon-vid nct6775 it87 broken present; do : >"$tmp/sets/$sha/$m.ko"; done
printf '{"board":"generic-x86-64","haos_version":"18.4","kernel_release":"6.18.58-haos","config_sha256":"x"}\n' >"$tmp/sets/other/set.json"
printf 'present_x 1 0 - Live 0\npresent 1 0 - Live 0\n' >"$tmp/modules"
printf 'nct6775\n' >"$tmp/hwmon/hwmon0/name"
cat >"$tmp/insmod" <<'EOF'
#!/bin/sh
case "$1" in
    */it87.ko) echo "insmod: ERROR: could not insert module: No such device" >&2; exit 1 ;;
    */broken.ko) echo "insmod: ERROR: could not insert module: Invalid module format" >&2; exit 1 ;;
esac
echo "$1" >>"${CALLS:?}"
EOF
cat >"$tmp/modprobe" <<'EOF'
#!/bin/sh
echo "modprobe $1" >>"${CALLS:?}"
EOF
chmod +x "$tmp/insmod" "$tmp/modprobe"

run() {
    CALLS="$tmp/calls" HWMON_DRIVERS_SETS="$tmp/sets" HWMON_DRIVERS_CONFIG="$1" \
        HWMON_DRIVERS_PROC_MODULES="$tmp/modules" HWMON_DRIVERS_HWMON="$tmp/hwmon" \
        HWMON_DRIVERS_STATE="$tmp/state" HWMON_DRIVERS_INSMOD="$tmp/insmod" \
        HWMON_DRIVERS_MODPROBE="$tmp/modprobe" HWMON_DRIVERS_BUILD="${2:-$build}" sh "$LOADER"
}
fail() { echo "FAIL: $1" >&2; exit 1; }

: >"$tmp/calls"
out="$(run "$tmp/config.gz")" || fail "loader exited non-zero on a known kernel"
status="$(cat "$tmp/state/status")"
[[ "$status" == "degraded: loaded regmap-i2c hwmon-vid nct6775 present; failed broken" ]] || fail "status was: $status"
grep -qx 'modprobe regmap-i2c' "$tmp/calls" || fail "a stock dependency must come from modprobe"
grep -q '/hwmon-vid.ko$' "$tmp/calls" || fail "hwmon-vid was not inserted"
[[ "$(grep -n 'hwmon-vid' "$tmp/calls" | cut -d: -f1)" -lt "$(grep -n 'nct6775' "$tmp/calls" | cut -d: -f1)" ]] || fail "load order not kept"
grep -q 'present.ko' "$tmp/calls" && fail "an already loaded module was inserted again"
grep -qF 'it87 found no hardware' <<<"$out" || fail "absent hardware was not reported as such"
grep -qF 'hwmon0 is nct6775' <<<"$out" || fail "hwmon devices were not listed"

rm "$tmp/sets/$sha/broken.ko"
sed -i.bak '/^broken$/d' "$tmp/sets/$sha/load-order"
run "$tmp/config.gz" >/dev/null || fail "loader exited non-zero"
[[ "$(cat "$tmp/state/status")" == "ready: loaded regmap-i2c hwmon-vid nct6775 present; no hardware for it87" ]] || fail "status was: $(cat "$tmp/state/status")"

# Same config, different build: the set must not load.
: >"$tmp/calls"
run "$tmp/config.gz" '#2 SMP PREEMPT_DYNAMIC Wed Dec  2 00:00:00 UTC 2026' >/dev/null || fail "another build must not fail the App"
[[ "$(cat "$tmp/state/status")" == unsupported:* ]] || fail "a set loaded into a different build of the same config"
[[ ! -s "$tmp/calls" ]] || fail "nothing may load into a different build"

printf 'CONFIG_B=y\n' | gzip >"$tmp/unknown.gz"
: >"$tmp/calls"
out="$(run "$tmp/unknown.gz")" || fail "an unknown kernel must not fail the App"
[[ "$(cat "$tmp/state/status")" == "unsupported: no drivers built for kernel "*"this release supports 18.4 generic-x86-64 (6.18.58-haos)" ]] || fail "status was: $(cat "$tmp/state/status")"
[[ ! -s "$tmp/calls" ]] || fail "nothing may load on an unknown kernel"

run "$tmp/missing.gz" >/dev/null || fail "a kernel without IKCONFIG must not fail the App"
[[ "$(cat "$tmp/state/status")" == "unsupported: the kernel exposes no "* ]] || fail "status was: $(cat "$tmp/state/status")"
echo "hwmon_drivers loader: all cases passed"
