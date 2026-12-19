#!/usr/bin/env bash
# Unit and runtime contract tests for smartctl_exporter s6 services and healthcheck.
# Usage: bash smartctl_exporter/tests/service.test.sh
set -u

ADDON_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INIT="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/init-smartctl-exporter/run"
RUN="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter/run"
FINISH="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter/finish"
REPORTER_RUN="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter-reporter/run"
HEALTHCHECK="${ADDON_ROOT}/rootfs/usr/bin/smartctl-exporter-healthcheck"
USER_EXPORTER="${ADDON_ROOT}/rootfs/etc/s6-overlay/user-bundles.d/user/contents.d/smartctl-exporter"
USER_REPORTER="${ADDON_ROOT}/rootfs/etc/s6-overlay/user-bundles.d/user/contents.d/smartctl-exporter-reporter"
INIT_DEP_EXPORTER="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter/dependencies.d/init-smartctl-exporter"
INIT_DEP_REPORTER="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/smartctl-exporter-reporter/dependencies.d/init-smartctl-exporter"

FAILS=0
TESTS=0

fail() { echo "  x $1"; FAILS=$((FAILS + 1)); }
pass() { echo "  ok $1"; }
contains() { grep -qF -- "$2" "$1"; }

for script in "${INIT}" "${RUN}" "${FINISH}" "${REPORTER_RUN}" "${HEALTHCHECK}"; do
    if [[ ! -x "${script}" ]]; then
        echo "FAIL: required script is missing or not executable: ${script}" >&2
        exit 1
    fi
done
for decl in "${USER_EXPORTER}" "${USER_REPORTER}" "${INIT_DEP_EXPORTER}" "${INIT_DEP_REPORTER}"; do
    if [[ ! -f "${decl}" ]]; then
        echo "FAIL: required s6 declaration is missing: ${decl}" >&2
        exit 1
    fi
done

tmp=""
cleanup() { [[ -z "${tmp}" ]] || rm -rf -- "${tmp}"; }
trap cleanup EXIT

setup_case() {
    tmp="$(mktemp -d)"
    mkdir -p "${tmp}/bin" "${tmp}/state" "${tmp}/results" "${tmp}/service"
    cat >"${tmp}/bin/exporter" <<'EOF'
#!/usr/bin/env bash
printf '<%s>\n' "$@" >"${TEST_ARGV}"
env | sort >"${TEST_ENV}"
EOF
    cat >"${tmp}/bin/idle" <<'EOF'
#!/usr/bin/env bash
printf 'idled:%s\n' "$*" >"${TEST_IDLE}"
env | sort >"${TEST_ENV}"
EOF
    cat >"${tmp}/bin/reporter" <<'EOF'
#!/usr/bin/env bash
env | sort >"${TEST_ENV}"
EOF
    cat >"${tmp}/bin/halt" <<'EOF'
#!/usr/bin/env bash
printf 'halted\n' >"${TEST_HALT}"
EOF
    chmod +x "${tmp}/bin/exporter" "${tmp}/bin/idle" "${tmp}/bin/reporter" "${tmp}/bin/halt"
}

run_exporter() {
    local options_path="$1"
    RUN_OUT="$(
        OPTIONS_FILE="${options_path}" \
        STATE_DIR="${tmp}/state" \
        EXPORTER_BIN="${tmp}/bin/exporter" \
        SMARTCTL_BIN="/usr/sbin/smartctl" \
        IDLE_BIN="${tmp}/bin/idle" \
        IDLE_ARG="idle-sentinel" \
        SUPERVISOR_TOKEN="SUPERVISOR_SENTINEL" \
        HASSIO_TOKEN="HASSIO_SENTINEL" \
        TEST_ARGV="${tmp}/argv" \
        TEST_ENV="${tmp}/env" \
        TEST_IDLE="${tmp}/idle" \
        bash "${RUN}" 2>&1
    )"
    RUN_RC=$?
}

echo "== idle mode with empty devices or missing options (AC2) =="
setup_case
printf '{"devices":[],"mqtt_enabled":true}\n' >"${tmp}/options.json"
OPTIONS_FILE="${tmp}/options.json" STATE_DIR="${tmp}/state" bash "${INIT}"
INIT_RC=$?
TESTS=$((TESTS + 1))
if [[ "${INIT_RC}" -ne 0 ]] || [[ "$(cat "${tmp}/state/mode")" != idle ]]; then
    fail "init-smartctl-exporter did not write idle mode for empty devices"
else
    pass "init-smartctl-exporter writes idle mode before services start"
fi

run_exporter "${tmp}/options.json"
TESTS=$((TESTS + 1))
if [[ "${RUN_RC}" -ne 0 ]]; then
    fail "empty devices exited ${RUN_RC}: ${RUN_OUT}"
elif [[ -e "${tmp}/argv" ]]; then
    fail "empty devices started smartctl_exporter instead of idling"
elif ! contains "${tmp}/idle" 'idled:idle-sentinel'; then
    fail "empty devices did not invoke idle command"
elif ! grep -qF "devices" <<<"${RUN_OUT}"; then
    fail "idle log line did not name the 'devices' option: ${RUN_OUT}"
elif [[ "$(cat "${tmp}/state/mode")" != idle ]]; then
    fail "mode file was not set to idle"
elif contains "${tmp}/env" SUPERVISOR_SENTINEL || contains "${tmp}/env" HASSIO_SENTINEL; then
    fail "idle service inherited Supervisor tokens"
else
    pass "empty devices idles cleanly, names 'devices' in log, and strips Supervisor tokens"
fi
cleanup; tmp=""

setup_case
run_exporter "${tmp}/does-not-exist.json"
TESTS=$((TESTS + 1))
if [[ "${RUN_RC}" -ne 0 ]] || [[ -e "${tmp}/argv" ]] || ! contains "${tmp}/idle" 'idled:idle-sentinel'; then
    fail "missing options file did not idle cleanly: rc=${RUN_RC} out=${RUN_OUT}"
else
    pass "missing options file defaults to idle mode"
fi
cleanup; tmp=""

echo "== active mode passes explicit devices, disables scan, deduplicates and strips tokens =="
setup_case
printf '{"devices":["/dev/nvme0","/dev/sda","/dev/nvme0"],"mqtt_enabled":true}\n' >"${tmp}/options.json"
OPTIONS_FILE="${tmp}/options.json" STATE_DIR="${tmp}/state" bash "${INIT}"
run_exporter "${tmp}/options.json"
TESTS=$((TESTS + 1))
if [[ "${RUN_RC}" -ne 0 ]]; then
    fail "configured devices exited ${RUN_RC}: ${RUN_OUT}"
elif [[ -e "${tmp}/idle" ]]; then
    fail "configured devices entered idle mode instead of launching exporter"
elif [[ "$(cat "${tmp}/state/mode")" != active ]]; then
    fail "mode file was not set to active"
elif ! contains "${tmp}/argv" '<--smartctl.path=/usr/sbin/smartctl>' \
    || ! contains "${tmp}/argv" '<--no-smartctl.scan>' \
    || ! contains "${tmp}/argv" '<--smartctl.device=/dev/nvme0>' \
    || ! contains "${tmp}/argv" '<--smartctl.device=/dev/sda>'; then
    fail "exporter did not receive expected flags: $(cat "${tmp}/argv")"
elif [[ "$(grep -cF -- '<--smartctl.device=' "${tmp}/argv")" -ne 2 ]]; then
    fail "duplicate device entry was not deduplicated: $(cat "${tmp}/argv")"
elif contains "${tmp}/env" SUPERVISOR_SENTINEL || contains "${tmp}/env" HASSIO_SENTINEL; then
    fail "exporter inherited Supervisor tokens"
else
    pass "active mode passes --no-smartctl.scan, deduplicated --smartctl.device flags and strips tokens"
fi
cleanup; tmp=""

echo "== invalid device configurations are rejected loudly =="
for bad_case in \
    'non-array devices|{"devices":"/dev/nvme0"}' \
    'relative device path|{"devices":["nvme0"]}' \
    'path traversal|{"devices":["/dev/../etc/passwd"]}' \
    'empty device entry|{"devices":[""]}' \
    'flag injection|{"devices":["--smartctl.scan"]}'; do
    label="${bad_case%%|*}"
    payload="${bad_case#*|}"
    setup_case
    printf '%s\n' "${payload}" >"${tmp}/options.json"
    run_exporter "${tmp}/options.json"
    TESTS=$((TESTS + 1))
    if [[ "${RUN_RC}" -eq 0 ]] || [[ -e "${tmp}/argv" ]]; then
        fail "${label}: expected rejection, got rc=${RUN_RC}"
    else
        pass "${label} is rejected"
    fi
    cleanup; tmp=""
done

echo "== healthcheck distinguishes healthy idle, dead idle, healthy active and broken active =="
setup_case
cat >"${tmp}/bin/svstat-up" <<'EOF'
#!/usr/bin/env bash
printf 'true\n'
EOF
cat >"${tmp}/bin/svstat-down" <<'EOF'
#!/usr/bin/env bash
printf 'false\n'
EOF
cat >"${tmp}/bin/curl-ok" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
cat >"${tmp}/bin/curl-fail" <<'EOF'
#!/usr/bin/env bash
exit 7
EOF
chmod +x "${tmp}/bin/svstat-up" "${tmp}/bin/svstat-down" "${tmp}/bin/curl-ok" "${tmp}/bin/curl-fail"

TESTS=$((TESTS + 1))
if STATE_DIR="${tmp}/state" SERVICE_DIR="${tmp}/service" SVSTAT_BIN="${tmp}/bin/svstat-up" \
    CURL_BIN="${tmp}/bin/curl-ok" bash "${HEALTHCHECK}" 2>/dev/null; then
    fail "healthcheck passed with no mode file"
else
    pass "healthcheck fails when mode file is missing"
fi

printf 'idle\n' >"${tmp}/state/mode"
TESTS=$((TESTS + 1))
if STATE_DIR="${tmp}/state" SERVICE_DIR="${tmp}/service" SVSTAT_BIN="${tmp}/bin/svstat-up" \
    CURL_BIN="${tmp}/bin/curl-fail" bash "${HEALTHCHECK}"; then
    pass "healthcheck passes in idle mode while service is up (without calling curl)"
else
    fail "healthcheck failed in healthy idle mode"
fi

TESTS=$((TESTS + 1))
if STATE_DIR="${tmp}/state" SERVICE_DIR="${tmp}/service" SVSTAT_BIN="${tmp}/bin/svstat-down" \
    CURL_BIN="${tmp}/bin/curl-ok" bash "${HEALTHCHECK}" 2>/dev/null; then
    fail "healthcheck false-passed when idle service was down"
else
    pass "healthcheck fails in idle mode when supervised service is down"
fi

printf 'active\n' >"${tmp}/state/mode"
TESTS=$((TESTS + 1))
if STATE_DIR="${tmp}/state" SERVICE_DIR="${tmp}/service" SVSTAT_BIN="${tmp}/bin/svstat-down" \
    CURL_BIN="${tmp}/bin/curl-ok" bash "${HEALTHCHECK}"; then
    pass "healthcheck passes in active mode when /metrics responds"
else
    fail "healthcheck failed in healthy active mode"
fi

TESTS=$((TESTS + 1))
if STATE_DIR="${tmp}/state" SERVICE_DIR="${tmp}/service" SVSTAT_BIN="${tmp}/bin/svstat-up" \
    CURL_BIN="${tmp}/bin/curl-fail" bash "${HEALTHCHECK}" 2>/dev/null; then
    fail "healthcheck false-passed in active mode when /metrics failed"
else
    pass "healthcheck fails in active mode when /metrics fails"
fi
cleanup; tmp=""

echo "== finish clears mode marker and halts only on unexpected exits =="
setup_case
printf 'idle\n' >"${tmp}/state/mode"
STATE_DIR="${tmp}/state" S6_RESULTS_DIR="${tmp}/results" S6_HALT="${tmp}/bin/halt" \
    TEST_HALT="${tmp}/halted" bash "${FINISH}" 256 15 >/dev/null
TESTS=$((TESTS + 1))
if [[ -e "${tmp}/state/mode" ]] || [[ -e "${tmp}/halted" ]]; then
    fail "SIGTERM finish did not clear mode marker or unexpectedly halted"
else
    pass "SIGTERM finish clears mode marker and exits cleanly without halting"
fi

printf 'active\n' >"${tmp}/state/mode"
STATE_DIR="${tmp}/state" S6_RESULTS_DIR="${tmp}/results" S6_HALT="${tmp}/bin/halt" \
    TEST_HALT="${tmp}/halted" bash "${FINISH}" 9 >/dev/null 2>&1
TESTS=$((TESTS + 1))
if [[ -e "${tmp}/state/mode" ]] || [[ ! -e "${tmp}/halted" ]] || [[ "$(cat "${tmp}/results/exitcode")" != 9 ]]; then
    fail "crash finish did not clear mode, preserve exitcode 9, and halt"
else
    pass "unexpected exit clears mode marker, preserves exit code, and halts"
fi
cleanup; tmp=""

echo "== reporter service preserves mqtt_enabled and Supervisor token =="
setup_case
printf '{"devices":[],"mqtt_enabled":false}\n' >"${tmp}/options.json"
OPTIONS_FILE="${tmp}/options.json" REPORTER_BIN="${tmp}/bin/reporter" \
    SUPERVISOR_TOKEN="SUPERVISOR_SENTINEL" TEST_ENV="${tmp}/env" bash "${REPORTER_RUN}"
TESTS=$((TESTS + 1))
if ! contains "${tmp}/env" 'REPORTER_APP=smartctl_exporter' \
    || ! contains "${tmp}/env" 'REPORTER_MQTT_ENABLED=false' \
    || ! contains "${tmp}/env" 'SUPERVISOR_TOKEN=SUPERVISOR_SENTINEL'; then
    fail "reporter did not preserve mqtt_enabled=false and SUPERVISOR_TOKEN"
else
    pass "reporter passes REPORTER_APP, REPORTER_MQTT_ENABLED=false and retains SUPERVISOR_TOKEN"
fi
cleanup; tmp=""

setup_case
printf '{"devices":[]}\n' >"${tmp}/options.json"
OPTIONS_FILE="${tmp}/options.json" REPORTER_BIN="${tmp}/bin/reporter" \
    TEST_ENV="${tmp}/env" bash "${REPORTER_RUN}"
TESTS=$((TESTS + 1))
if ! contains "${tmp}/env" 'REPORTER_MQTT_ENABLED=true'; then
    fail "reporter did not default absent mqtt_enabled to true"
else
    pass "reporter defaults absent mqtt_enabled to true"
fi
cleanup; tmp=""

echo
echo "== RESULTS: $((TESTS - FAILS))/${TESTS} checks passed =="
[[ "${FAILS}" -eq 0 ]] || exit 1
echo "ALL PASS"
