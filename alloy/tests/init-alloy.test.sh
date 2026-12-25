#!/usr/bin/env bash
# Test harness for the init-alloy service script.
# Usage: alloy/tests/init-alloy.test.sh
#
# init-alloy/run is what turns ingress-managed settings into an Alloy config, and every
# way it can refuse to start is a message a user has to act on. Operational
# settings come from the v2 settings store; bashio contains recovery options only.
set -u

ADDON_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INIT="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/init-alloy/run"
RUN="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/alloy/run"
FINISH="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/alloy/finish"
REPORTER_RUN="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/alloy-reporter/run"
REPORTER_FINISH="${ADDON_ROOT}/rootfs/etc/s6-overlay/s6-rc.d/alloy-reporter/finish"
GENERATOR="${ADDON_ROOT}/rootfs/usr/share/alloy/generate-config.sh"
FAILS=0
TESTS=0

# bashio installs to /usr/lib/bashio in the add-on base image. Outside a
# container, point BASHIO_BIN at a checkout of hassio-addons/bashio.
BASHIO_BIN="${BASHIO_BIN:-/usr/lib/bashio/bashio}"
if [ ! -x "${BASHIO_BIN}" ]; then
  echo "SKIP: bashio not found at ${BASHIO_BIN}."
  echo "      Set BASHIO_BIN=/path/to/bashio/lib/bashio to run these tests."
  exit 0
fi

fail() { echo "  ✗ $1"; FAILS=$((FAILS + 1)); }
pass() { echo "  ✓ $1"; }
# Indent captured output so a failure's context is visually distinct from the
# check list. Parameter expansion rather than sed, per ShellCheck SC2001.
indent() { echo "      ${1//$'\n'/$'\n'      }"; }

# --- how the slow half of this suite is made parallel -------------------------
# Every check below needs the result of one init-alloy/run or alloy/finish
# invocation, and the checks themselves are string comparisons that cost
# nothing. A single init-alloy/run costs ~1.4s, effectively all of it process
# startup: it reads one settings key per `jq` and starts 46 of them. Seventy-odd
# invocations back to back is the whole runtime of this suite.
#
# So the suite body runs twice. The recording pass writes each invocation's
# input into a numbered slot instead of executing it; the recorded slots are
# then drained through a bounded pool of parallel workers; the reporting pass
# replays the same body and each run_init/run_finish reads back the result its
# slot already holds. Every check runs exactly once, in the same order, against
# the same bytes - the only difference is that the slow part already happened.
#
# A counter incremented inside a backgrounded subshell is lost at the subshell
# boundary, so a worker cannot touch TESTS or FAILS. It writes into its own slot
# directory and the reporting pass tallies in queue order, which is also what
# keeps the output ordered rather than interleaved. Same shape as
# generate-config.test.sh's Alloy validation queue.
#
# The body is re-entered by re-executing this file rather than by wrapping it in
# a function, so the checks below stay exactly where they were and a reviewer can
# see that none of them changed.
INIT_JOBS="${INIT_JOBS:-6}"
SUITE_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/${BASH_SOURCE[0]##*/}"
SLOT=0

# Both passes walk the slots in the same order. A slot that is missing, of the
# wrong kind, or was never executed means the two passes disagreed about the
# sequence of invocations, which would silently mis-attribute every later
# result. Fail loudly instead.
slot_ready() {
  if [ ! -f "${1}/rc" ] || [ "$(cat "${1}/kind")" != "${2}" ]; then
    echo "FATAL: queue slot ${1} is missing, empty or not a ${2} result." >&2
    exit 1
  fi
}

# Run init-alloy/run against a given settings.json.
# $1 = settings JSON. Sets RUN_RC, RUN_OUT, RUN_CONFIG and RUN_SETTINGS.
run_init() {
  local slot="${QUEUE}/${SLOT}"
  SLOT=$((SLOT + 1))
  if [ "${SUITE_PHASE}" = record ]; then
    mkdir -p "${slot}"
    printf 'init' >"${slot}/kind"
    printf '%s' "$1" >"${slot}/in.settings"
    # $2 is an optional SAFE_MODE_OVERRIDE. Safe mode has to keep working when
    # the settings file itself is what broke, so it needs to be reachable here
    # without a Supervisor options cache.
    printf '%s' "${2:-}" >"${slot}/in.safemode"
    # $3 is ALLOY_HOST_PROCESSES_VARIANT, which the variant image sets, and $4
    # the ALLOY_HOST_PID value its entrypoint exports in the host PID namespace.
    # Both default to unset, which is what the standard App always sees.
    printf '%s' "${3:-}" >"${slot}/in.variant"
    printf '%s' "${4:-}" >"${slot}/in.hostpid"
    printf '%s' "${5:-}" >"${slot}/in.marker"
    # Placeholders: the recording pass evaluates the checks too, and its verdicts
    # are discarded. They only have to be well-formed enough not to abort it.
    RUN_RC=0
    RUN_OUT=""
    RUN_CONFIG=""
    RUN_SETTINGS="{}"
    RUN_MARKER="false"
    RUN_REPORTER_MARKER="false"
    return 0
  fi
  slot_ready "${slot}" init
  RUN_RC="$(cat "${slot}/rc")"
  RUN_OUT="$(cat "${slot}/out")"
  RUN_CONFIG="$(cat "${slot}/config")"
  RUN_SETTINGS="$(cat "${slot}/settings")"
  RUN_MARKER="$(cat "${slot}/marker")"
  RUN_REPORTER_MARKER="$(cat "${slot}/reporter_marker")"
}

# Execute one recorded init-alloy/run. Runs backgrounded, so it reports through
# files in its own slot; it cannot reach TESTS/FAILS in the parent.
run_init_worker() {
  local slot="$1" tmp out rc
  tmp="$(mktemp -d)"
  # bashio reads its cached Supervisor response from $CACHE_DIR, and insists the
  # directory is owner-only.
  mkdir -p "${tmp}/cache" "${tmp}/etc" "${tmp}/data"
  chmod 0700 "${tmp}/cache"
  printf '%s' '{"safe_mode":false,"ui_log_level":"info"}' >"${tmp}/cache/addons.self.options.config.cache"
  printf '%s' '{"slug":"a141124a_alloy"}' >"${tmp}/cache/addons.self.info.cache"
  cp "${slot}/in.settings" "${tmp}/data/settings.json"
  local safe_mode variant host_pid preseed_marker
  safe_mode="$(cat "${slot}/in.safemode" 2>/dev/null || true)"
  variant="$(cat "${slot}/in.variant" 2>/dev/null || true)"
  host_pid="$(cat "${slot}/in.hostpid" 2>/dev/null || true)"
  preseed_marker="$(cat "${slot}/in.marker" 2>/dev/null || true)"
  if [ "${preseed_marker}" = true ]; then
    : >"${tmp}/restart-backoff"
    : >"${tmp}/reporter-restart-backoff"
  fi

  out="$(
    SAFE_MODE_OVERRIDE="${safe_mode}" \
    ALLOY_HOST_PROCESSES_VARIANT="${variant}" \
    ALLOY_HOST_PID="${host_pid}" \
    CACHE_DIR="${tmp}/cache" \
    CONFIG_DIR="${tmp}/etc" \
    DATA_DIR="${tmp}/data" \
    SETTINGS_FILE="${tmp}/data/settings.json" \
    LEGACY_OPTIONS_FILE="${tmp}/data/options.json" \
    GENERATOR="${GENERATOR}" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
    REPORTER_RESTART_BACKOFF_MARKER="${tmp}/reporter-restart-backoff" \
      "${BASHIO_BIN}" "${INIT}" 2>&1
  )"
  rc=$?
  printf '%s' "${out}" >"${slot}/out"
  : >"${slot}/config"
  [ -f "${tmp}/etc/config.alloy" ] && cat "${tmp}/etc/config.alloy" >"${slot}/config"
  cat "${tmp}/data/settings.json" >"${slot}/settings"
  if [ -e "${tmp}/restart-backoff" ]; then printf 'true' >"${slot}/marker"; else printf 'false' >"${slot}/marker"; fi
  if [ -e "${tmp}/reporter-restart-backoff" ]; then printf 'true' >"${slot}/reporter_marker"; else printf 'false' >"${slot}/reporter_marker"; fi
  rm -rf "${tmp}"
  # rc is written last: its presence is what marks the slot complete.
  printf '%s' "${rc}" >"${slot}/rc"
}

# Run alloy/finish with s6's two arguments and an optional preseeded marker.
# Sets FINISH_RC, FINISH_OUT, FINISH_HALTED, FINISH_EXIT_CODE and FINISH_MARKER.
run_finish() {
  local slot="${QUEUE}/${SLOT}"
  SLOT=$((SLOT + 1))
  if [ "${SUITE_PHASE}" = record ]; then
    mkdir -p "${slot}"
    printf 'finish' >"${slot}/kind"
    printf '%s' "$1" >"${slot}/in.exit"
    printf '%s' "$2" >"${slot}/in.signal"
    printf '%s' "${3:-}" >"${slot}/in.marker"
    FINISH_RC=0
    FINISH_OUT=""
    FINISH_HALTED=false
    FINISH_EXIT_CODE=""
    FINISH_MARKER="false"
    return 0
  fi
  slot_ready "${slot}" finish
  FINISH_RC="$(cat "${slot}/rc")"
  FINISH_OUT="$(cat "${slot}/out")"
  FINISH_HALTED="$(cat "${slot}/halted")"
  FINISH_EXIT_CODE="$(cat "${slot}/exitcode")"
  FINISH_MARKER="$(cat "${slot}/marker")"
}

# Execute one recorded alloy/finish. Backgrounded, same slot contract as above.
run_finish_worker() {
  local slot="$1" tmp out rc preseed_marker
  tmp="$(mktemp -d)"
  mkdir -p "${tmp}/results"
  preseed_marker="$(cat "${slot}/in.marker" 2>/dev/null || true)"
  [ "${preseed_marker}" = true ] && : >"${tmp}/restart-backoff"
  # The generated helper expands ALLOY_TEST_HALT when it runs, not here.
  # shellcheck disable=SC2016
  printf '#!/usr/bin/env bash\nprintf halted >"${ALLOY_TEST_HALT}"\n' >"${tmp}/halt"
  chmod +x "${tmp}/halt"
  out="$(
    ALLOY_TEST_HALT="${tmp}/halted" \
    S6_RESULTS_DIR="${tmp}/results" \
    S6_HALT="${tmp}/halt" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
      "${BASHIO_BIN}" "${FINISH}" "$(cat "${slot}/in.exit")" "$(cat "${slot}/in.signal")" 2>&1
  )"
  rc=$?
  printf '%s' "${out}" >"${slot}/out"
  if [ -e "${tmp}/halted" ]; then printf 'true' >"${slot}/halted"; else printf 'false' >"${slot}/halted"; fi
  if [ -e "${tmp}/restart-backoff" ]; then printf 'true' >"${slot}/marker"; else printf 'false' >"${slot}/marker"; fi
  cat "${tmp}/results/exitcode" >"${slot}/exitcode" 2>/dev/null || : >"${slot}/exitcode"
  rm -rf "${tmp}"
  printf '%s' "${rc}" >"${slot}/rc"
}

# Run alloy/run against a fake Alloy binary.
# $1 = settings JSON, $2 = safe_mode (true/false), $3 = preseed marker (true/false),
# $4 = backoff_seconds, $5 = send SIGTERM during backoff (true/false).
# Sets ALLOY_RC, ALLOY_OUT, ALLOY_STARTED, ALLOY_MARKER and ALLOY_ELAPSED.
run_alloy() {
  local slot="${QUEUE}/${SLOT}"
  SLOT=$((SLOT + 1))
  if [ "${SUITE_PHASE}" = record ]; then
    mkdir -p "${slot}"
    printf 'alloy' >"${slot}/kind"
    printf '%s' "$1" >"${slot}/in.settings"
    printf '%s' "${2:-false}" >"${slot}/in.safemode"
    printf '%s' "${3:-false}" >"${slot}/in.marker"
    printf '%s' "${4:-30}" >"${slot}/in.backoff"
    printf '%s' "${5:-false}" >"${slot}/in.sigterm"
    ALLOY_RC=0
    ALLOY_OUT=""
    ALLOY_STARTED=false
    ALLOY_MARKER=false
    ALLOY_ELAPSED=0
    return 0
  fi
  slot_ready "${slot}" alloy
  ALLOY_RC="$(cat "${slot}/rc")"
  ALLOY_OUT="$(cat "${slot}/out")"
  ALLOY_STARTED="$(cat "${slot}/started")"
  ALLOY_MARKER="$(cat "${slot}/marker")"
  ALLOY_ELAPSED="$(cat "${slot}/elapsed")"
}

# Execute one recorded alloy/run. Backgrounded, same slot contract as above.
run_alloy_worker() {
  local slot="$1" tmp safe_mode preseed_marker backoff_seconds send_sigterm
  local rc=0 elapsed=0 started_at pid
  tmp="$(mktemp -d)"
  mkdir -p "${tmp}/cache" "${tmp}/data"
  chmod 0700 "${tmp}/cache"
  safe_mode="$(cat "${slot}/in.safemode" 2>/dev/null || echo false)"
  preseed_marker="$(cat "${slot}/in.marker" 2>/dev/null || echo false)"
  backoff_seconds="$(cat "${slot}/in.backoff" 2>/dev/null || echo 30)"
  send_sigterm="$(cat "${slot}/in.sigterm" 2>/dev/null || echo false)"

  printf '{"safe_mode":%s,"alloy_stability_level":"generally-available"}' "${safe_mode}" \
    >"${tmp}/cache/addons.self.options.config.cache"
  cp "${slot}/in.settings" "${tmp}/data/settings.json"
  [ "${preseed_marker}" = true ] && : >"${tmp}/restart-backoff"

  # The generated helper expands ALLOY_STARTED_FILE when it runs, not here.
  # shellcheck disable=SC2016
  printf '#!/usr/bin/env bash\n: >"${ALLOY_STARTED_FILE}"\nexit 0\n' >"${tmp}/fake-alloy"
  chmod +x "${tmp}/fake-alloy"

  started_at="${SECONDS}"
  if [ "${send_sigterm}" = true ]; then
    CACHE_DIR="${tmp}/cache" \
    SETTINGS_FILE="${tmp}/data/settings.json" \
    ALLOY_BIN="${tmp}/fake-alloy" \
    ALLOY_STARTED_FILE="${tmp}/started" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
    RESTART_BACKOFF_SECONDS="${backoff_seconds}" \
      "${BASHIO_BIN}" "${RUN}" >"${tmp}/out" 2>&1 &
    pid=$!
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
      grep -qF 'Waiting ' "${tmp}/out" 2>/dev/null && break
      kill -0 "${pid}" 2>/dev/null || break
      sleep 0.1
    done
    local term_at="${SECONDS}"
    kill -TERM "${pid}" 2>/dev/null || true
    wait "${pid}"
    rc=$?
    elapsed=$((SECONDS - term_at))
  else
    CACHE_DIR="${tmp}/cache" \
    SETTINGS_FILE="${tmp}/data/settings.json" \
    ALLOY_BIN="${tmp}/fake-alloy" \
    ALLOY_STARTED_FILE="${tmp}/started" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
    RESTART_BACKOFF_SECONDS="${backoff_seconds}" \
      "${BASHIO_BIN}" "${RUN}" >"${tmp}/out" 2>&1
    rc=$?
    elapsed=$((SECONDS - started_at))
  fi
  cat "${tmp}/out" >"${slot}/out"
  if [ -e "${tmp}/started" ]; then printf 'true' >"${slot}/started"; else printf 'false' >"${slot}/started"; fi
  if [ -e "${tmp}/restart-backoff" ]; then printf 'true' >"${slot}/marker"; else printf 'false' >"${slot}/marker"; fi
  printf '%s' "${elapsed}" >"${slot}/elapsed"
  rm -rf "${tmp}"
  printf '%s' "${rc}" >"${slot}/rc"
}

execute_slot() {
  case "$(cat "${1}/kind")" in
    init) run_init_worker "${1}" ;;
    finish) run_finish_worker "${1}" ;;
    alloy) run_alloy_worker "${1}" ;;
    reporter_finish) run_reporter_finish_worker "${1}" ;;
    reporter) run_reporter_worker "${1}" ;;
    *)
      echo "FATAL: queue slot ${1} has no recognised kind." >&2
      exit 1
      ;;
  esac
}

# Run alloy-reporter/finish with s6's two arguments and an optional preseeded marker.
run_reporter_finish() {
  local slot="${QUEUE}/${SLOT}"
  SLOT=$((SLOT + 1))
  if [ "${SUITE_PHASE}" = record ]; then
    mkdir -p "${slot}"
    printf 'reporter_finish' >"${slot}/kind"
    printf '%s' "$1" >"${slot}/in.exit"
    printf '%s' "$2" >"${slot}/in.signal"
    printf '%s' "${3:-}" >"${slot}/in.marker"
    FINISH_RC=0
    FINISH_OUT=""
    FINISH_MARKER="false"
    return 0
  fi
  slot_ready "${slot}" reporter_finish
  FINISH_RC="$(cat "${slot}/rc")"
  FINISH_OUT="$(cat "${slot}/out")"
  FINISH_MARKER="$(cat "${slot}/marker")"
}

run_reporter_finish_worker() {
  local slot="$1" tmp out rc preseed_marker
  tmp="$(mktemp -d)"
  preseed_marker="$(cat "${slot}/in.marker" 2>/dev/null || true)"
  [ "${preseed_marker}" = true ] && : >"${tmp}/restart-backoff"
  out="$(
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
      timeout 5 "${BASHIO_BIN}" "${REPORTER_FINISH}" "$(cat "${slot}/in.exit")" "$(cat "${slot}/in.signal")" 2>&1
  )"
  rc=$?
  printf '%s' "${out}" >"${slot}/out"
  if [ -e "${tmp}/restart-backoff" ]; then printf 'true' >"${slot}/marker"; else printf 'false' >"${slot}/marker"; fi
  rm -rf "${tmp}"
  printf '%s' "${rc}" >"${slot}/rc"
}

# Run alloy-reporter/run against a fake ha-reporter binary.
# $1 = preseed marker (true/false), $2 = backoff_seconds, $3 = send SIGTERM during backoff (true/false).
run_reporter() {
  local slot="${QUEUE}/${SLOT}"
  SLOT=$((SLOT + 1))
  if [ "${SUITE_PHASE}" = record ]; then
    mkdir -p "${slot}"
    printf 'reporter' >"${slot}/kind"
    printf '%s' "${1:-false}" >"${slot}/in.marker"
    printf '%s' "${2:-30}" >"${slot}/in.backoff"
    printf '%s' "${3:-false}" >"${slot}/in.sigterm"
    REPORTER_RC=0
    REPORTER_OUT=""
    REPORTER_STARTED=false
    REPORTER_MARKER=false
    REPORTER_ELAPSED=0
    return 0
  fi
  slot_ready "${slot}" reporter
  REPORTER_RC="$(cat "${slot}/rc")"
  REPORTER_OUT="$(cat "${slot}/out")"
  REPORTER_STARTED="$(cat "${slot}/started")"
  REPORTER_MARKER="$(cat "${slot}/marker")"
  REPORTER_ELAPSED="$(cat "${slot}/elapsed")"
}

run_reporter_worker() {
  local slot="$1" tmp preseed_marker backoff_seconds send_sigterm
  local rc=0 elapsed=0 started_at pid
  tmp="$(mktemp -d)"
  mkdir -p "${tmp}/data"
  printf '{"mqtt_enabled":false}\n' >"${tmp}/data/options.json"
  preseed_marker="$(cat "${slot}/in.marker" 2>/dev/null || echo false)"
  backoff_seconds="$(cat "${slot}/in.backoff" 2>/dev/null || echo 30)"
  send_sigterm="$(cat "${slot}/in.sigterm" 2>/dev/null || echo false)"
  [ "${preseed_marker}" = true ] && : >"${tmp}/restart-backoff"

  # The generated helper expands REPORTER_STARTED_FILE when it runs, not here.
  # shellcheck disable=SC2016
  printf '#!/usr/bin/env bash\n: >"${REPORTER_STARTED_FILE}"\nexit 0\n' >"${tmp}/fake-reporter"
  chmod +x "${tmp}/fake-reporter"

  started_at="${SECONDS}"
  if [ "${send_sigterm}" = true ]; then
    OPTIONS_FILE="${tmp}/data/options.json" \
    REPORTER_BIN="${tmp}/fake-reporter" \
    REPORTER_STARTED_FILE="${tmp}/started" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
    RESTART_BACKOFF_SECONDS="${backoff_seconds}" \
      "${BASHIO_BIN}" "${REPORTER_RUN}" >"${tmp}/out" 2>&1 &
    pid=$!
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
      grep -qF 'Waiting ' "${tmp}/out" 2>/dev/null && break
      kill -0 "${pid}" 2>/dev/null || break
      sleep 0.1
    done
    local term_at="${SECONDS}"
    kill -TERM "${pid}" 2>/dev/null || true
    wait "${pid}"
    rc=$?
    elapsed=$((SECONDS - term_at))
  else
    OPTIONS_FILE="${tmp}/data/options.json" \
    REPORTER_BIN="${tmp}/fake-reporter" \
    REPORTER_STARTED_FILE="${tmp}/started" \
    RESTART_BACKOFF_MARKER="${tmp}/restart-backoff" \
    RESTART_BACKOFF_SECONDS="${backoff_seconds}" \
      "${BASHIO_BIN}" "${REPORTER_RUN}" >"${tmp}/out" 2>&1
    rc=$?
    elapsed=$((SECONDS - started_at))
  fi
  cat "${tmp}/out" >"${slot}/out"
  if [ -e "${tmp}/started" ]; then printf 'true' >"${slot}/started"; else printf 'false' >"${slot}/started"; fi
  if [ -e "${tmp}/restart-backoff" ]; then printf 'true' >"${slot}/marker"; else printf 'false' >"${slot}/marker"; fi
  printf '%s' "${elapsed}" >"${slot}/elapsed"
  rm -rf "${tmp}"
  printf '%s' "${rc}" >"${slot}/rc"
}

# Drain the recorded queue INIT_JOBS at a time. Batch-and-wait rather than
# `wait -n`, which macOS's bash 3.2 does not have.
drain_queue() {
  local i=0 running=0
  while [ "${i}" -lt "${SLOT}" ]; do
    execute_slot "${QUEUE}/${i}" &
    running=$((running + 1))
    i=$((i + 1))
    if [ "${running}" -ge "${INIT_JOBS}" ]; then wait; running=0; fi
  done
  wait
}

# SUITE_PHASE is set only on the two child passes, so the outermost invocation is
# the one that orchestrates them.
if [ -z "${SUITE_PHASE:-}" ]; then
  QUEUE="$(mktemp -d)"
  export QUEUE
  trap 'rm -rf "${QUEUE}"' EXIT
  # The recording pass prints its placeholder verdicts; they are discarded. Only
  # the queue it leaves behind is used, and a non-zero exit from it means nothing.
  SUITE_PHASE=record bash "${SUITE_SELF}" >/dev/null 2>&1
  while [ -d "${QUEUE}/${SLOT}" ]; do SLOT=$((SLOT + 1)); done
  if [ "${SLOT}" -eq 0 ]; then
    echo "FATAL: the recording pass queued no invocations." >&2
    exit 1
  fi
  drain_queue
  SUITE_PHASE=report bash "${SUITE_SELF}"
  exit $?
fi

# $1 = description, $2 = options JSON, $3 = expected substring of the output.
expect_fatal() {
  TESTS=$((TESTS + 1))
  run_init "$2"
  if [ "${RUN_RC}" -eq 0 ]; then
    fail "$1: expected a non-zero exit, got 0"
  elif ! grep -qF -- "$3" <<<"${RUN_OUT}"; then
    fail "$1: exit ${RUN_RC} but output did not mention '$3'"
    indent "${RUN_OUT}"
  else
    pass "$1"
  fi
}

# $1 = description, $2 = options JSON, $3.. = substrings expected in the config.
expect_ok() {
  local desc="$1" opts="$2"
  shift 2
  TESTS=$((TESTS + 1))
  run_init "${opts}"
  if [ "${RUN_RC}" -ne 0 ]; then
    fail "${desc}: exited ${RUN_RC}"
    indent "${RUN_OUT}"
    return
  fi
  local want
  for want in "$@"; do
    TESTS=$((TESTS + 1))
    if grep -qF -- "${want}" <<<"${RUN_CONFIG}"; then
      pass "${desc}: config contains ${want}"
    else
      fail "${desc}: config missing ${want}"
    fi
  done
  pass "${desc}: started"
}

LOKI='"loki_url":"http://loki:3100/loki/api/v1/push"'
PROM='"prometheus_url":"http://prom:9090/api/v1/write"'
FLEET='"fleet_url":"https://fleet.example.net"'

echo "== unconfigured startup and destination selection =="
expect_ok "fresh install starts for ingress configuration" \
  '{"instance_name":"hass","log_level":"info"}' \
  "logging {"
expect_ok "blank optional destinations still allow ingress configuration" \
  '{"loki_url":"","prometheus_url":"","fleet_url":"","instance_name":"hass"}' \
  "logging {"
expect_fatal "explicit Local mode still requires a destination" \
  '{"operation_mode":"local"}' \
  "Local mode requires at least one local destination"

echo
echo "== each destination works on its own =="
expect_ok "logs only" "{${LOKI},\"instance_name\":\"hass\"}" \
  "loki.write" "loki.source.journal"
expect_ok "metrics only" "{${PROM},\"instance_name\":\"hass\"}" \
  "prometheus.remote_write" "prometheus.exporter.unix"
# The regression that started all this: a Fleet-only install must be possible.
expect_ok "fleet only" "{${FLEET},\"instance_name\":\"hass\"}" \
  "remotecfg" 'url            = "https://fleet.example.net"' \
  '"haos" = "true"' '"journal_path" = "/run/log/journal"' \
  '"alloy_container_name" = "app_a141124a_alloy"' \
  '"alloy_legacy_container_name" = "addon_a141124a_alloy"' '"ha_addon_slug" = "a141124a_alloy"'
TESTS=$((TESTS + 1))
run_init "{${FLEET},\"fleet_default_attributes\":false}"
if [ "${RUN_RC}" -ne 0 ] || grep -qF '"haos" = "true"' <<<"${RUN_CONFIG}"; then
  fail "Fleet default attributes can be disabled"
else
  pass "Fleet default attributes can be disabled"
fi
TESTS=$((TESTS + 1))
run_init "{${FLEET},\"instance_name\":\"hass\",\"restart_required\":true}"
if [ "${RUN_RC}" -ne 0 ] || ! jq -e '.restart_required == false' <<<"${RUN_SETTINGS}" >/dev/null; then
  fail "successful initialization marks saved settings as applied"
else
  pass "successful initialization marks saved settings as applied"
fi

echo
echo "== a broken settings file fails loudly, and safe mode still recovers =="
# Reading every option in one batched pass means a single unparseable file now
# affects every option at once. Two properties keep that from being a footgun:
# it must fail loudly rather than silently defaulting, and safe mode - the one
# lever a user has when the settings store is what broke - must not depend on
# the file being readable at all.
run_init '{"instance_name": '
TESTS=$((TESTS + 1))
if [ "${RUN_RC}" -eq 0 ]; then
  fail "a truncated settings file must not start with silent defaults"
  indent "${RUN_OUT}"
elif grep -qF 'Could not parse' <<<"${RUN_OUT}"; then
  pass "a truncated settings file fails with a diagnostic naming the file"
else
  fail "a truncated settings file must say what went wrong, got: ${RUN_OUT}"
fi

# A zero-byte file gets past the type precheck - jq exits 0 on empty input - so
# this is what actually exercises the entry-count guard. Before the batch it was
# worse than a hard failure: every option read back as an empty string rather
# than its default.
run_init ''
TESTS=$((TESTS + 1))
if [ "${RUN_RC}" -eq 0 ]; then
  fail "an empty settings file must not start with every option blank"
  indent "${RUN_OUT}"
elif grep -qF 'were read' <<<"${RUN_OUT}"; then
  pass "an empty settings file trips the entry-count guard"
else
  fail "an empty settings file must trip the entry-count guard, got: ${RUN_OUT}"
fi

run_init '{"instance_name": ' true
TESTS=$((TESTS + 1))
if [ "${RUN_RC}" -eq 0 ] && grep -qF 'logging' <<<"${RUN_CONFIG}"; then
  pass "safe mode recovers from a settings file that cannot be parsed"
else
  fail "safe mode must not depend on the settings file being readable (rc=${RUN_RC})"
  indent "${RUN_OUT}"
fi

run_init '{"a": 1}' true
TESTS=$((TESTS + 1))
if [ "${RUN_RC}" -eq 0 ] && grep -qF 'logging' <<<"${RUN_CONFIG}"; then
  pass "safe mode ignores persisted settings"
else
  fail "safe mode must ignore persisted settings (rc=${RUN_RC})"
fi

echo "== hostile settings values cannot silently discard other options =="
# The batch is NUL-separated, and a JSON string may legally contain NUL. An odd
# number of them once shifted every later field by one while leaving the entry
# count intact, so the desync guard agreed and every destination was lost with
# exit 0. An unknown key reaches the file through the ingress save path, which
# copies submitted keys verbatim.
expect_ok "a NUL inside an unrelated key does not discard later settings" \
  '{"aaa":"x\u0000y","instance_name":"myhome","prometheus_url":"http://prom:9090/api/v1/write"}' \
  'replacement  = "myhome"' \
  'prometheus.remote_write "metrics"'
# An empty key is a bad array subscript in bash, which under set -e kills the
# script before any diagnostic can be printed.
expect_ok "an empty key does not abort the run" \
  '{"":"zzz","instance_name":"kept","prometheus_url":"http://prom:9090/api/v1/write"}' \
  'replacement  = "kept"'

echo "== absent, null and empty options all fall back to their default =="
# These three are the same case to config_or and must stay that way. Reading the
# options in one batched jq pass rather than two jq calls per option is where
# this can silently drift: a key dropped from the batch reads as its default,
# which is how an optional loki_url once became mandatory.
expect_ok "an explicitly null option falls back to its default" \
  '{"prometheus_url":"http://prom:9090/api/v1/write","instance_name":null}' \
  'replacement  = "homeassistant"'
expect_ok "an explicitly null optional destination stays optional" \
  '{"loki_url":null,"prometheus_url":"http://prom:9090/api/v1/write"}' \
  'prometheus.remote_write "metrics"'
# Asserted on the startup banner, not on the generated config: generate-config.sh
# independently re-applies ${VAR:-default} for every one of these options, so an
# empty value and an absent value render identically in the config and a config
# assertion here cannot fail. The banner prints what config_or actually returned.
run_init '{"prometheus_url":"http://prom:9090/api/v1/write","host_metrics":""}'
TESTS=$((TESTS + 1))
if grep -qF 'Metric sources: host=true' <<<"${RUN_OUT}"; then
  pass "an empty option falls back to its default"
else
  fail "an empty option must fall back to its default, not stay empty"
  indent "${RUN_OUT}"
fi
# A false boolean is a real value, not an absent one: it must beat a true
# default rather than falling through to it.
expect_ok "a false boolean overrides a defaulted-true option" \
  '{"prometheus_url":"http://prom:9090/api/v1/write","host_metrics":false}' \
  'prometheus.remote_write "metrics"'
run_init '{"prometheus_url":"http://prom:9090/api/v1/write","host_metrics":false}'
TESTS=$((TESTS + 1))
if grep -qF 'prometheus.exporter.unix' <<<"${RUN_CONFIG}"; then
  fail "host_metrics=false must switch the host exporter off"
else
  pass "host_metrics=false must switch the host exporter off"
fi
# Free text survives the batch intact. The dump is NUL-separated precisely
# because these two options can contain newlines.
run_init '{"prometheus_url":"http://prom:9090/api/v1/write","additional_config":"// first\n// second\n"}'
TESTS=$((TESTS + 1))
if grep -qF '// first' <<<"${RUN_CONFIG}" && grep -qF '// second' <<<"${RUN_CONFIG}"; then
  pass "a multi-line additional_config round-trips through the settings batch"
else
  fail "a multi-line additional_config round-trips through the settings batch"
  indent "${RUN_CONFIG}"
fi

echo "== defaults are applied when an option is absent =="
expect_ok "instance_name default" "{${PROM}}" 'replacement  = "homeassistant"'
expect_ok "poll frequency default" "{${FLEET}}" 'poll_frequency = "1m"'
expect_ok "scrape interval default" "{${PROM}}" 'scrape_interval = "60s"'

echo
echo "== basic auth needs both halves =="
expect_fatal "loki username without password" \
  "{${LOKI},\"loki_username\":\"123\"}" \
  "loki_username is set but loki_password is empty"
expect_fatal "loki password without username" \
  "{${LOKI},\"loki_password\":\"secret\"}" \
  "loki_password is set but loki_username is empty"
expect_fatal "prometheus username without password" \
  "{${PROM},\"prometheus_username\":\"123\"}" \
  "prometheus_username is set but prometheus_password is empty"
expect_fatal "fleet username without password" \
  "{${FLEET},\"fleet_username\":\"123\"}" \
  "fleet_username is set but gcloud_rw_api_key is empty"
expect_ok "Fleet shared write key" \
  "{${FLEET},\"fleet_username\":\"123\",\"gcloud_rw_api_key\":\"secret\"}" \
  'password = sys.env("GCLOUD_RW_API_KEY")'
expect_ok "both halves present" \
  "{${LOKI},\"loki_username\":\"123\",\"loki_password\":\"secret\"}" \
  'username = "123"'
expect_fatal "quoted Loki username cannot break River syntax" \
  '{"loki_url":"http://loki:3100/loki/api/v1/push","loki_username":"tenant\"name","loki_password":"secret","operation_mode":"local"}' \
  "loki_username contains a quote, backslash or control character"
expect_fatal "backslashed Prometheus username cannot break River syntax" \
  '{"prometheus_url":"http://prometheus:9090/api/v1/write","prometheus_username":"tenant\\name","prometheus_password":"secret","operation_mode":"local"}' \
  "prometheus_username contains a quote, backslash or control character"
expect_fatal "quoted Tempo username cannot break River syntax" \
  '{"tempo_url":"http://tempo:4318","tempo_username":"tenant\"name","tempo_password":"secret","operation_mode":"local"}' \
  "tempo_username contains a quote, backslash or control character"
expect_fatal "backslashed Pyroscope username cannot break River syntax" \
  '{"pyroscope_url":"http://pyroscope:4040","pyroscope_username":"tenant\\name","pyroscope_password":"secret","operation_mode":"local"}' \
  "pyroscope_username contains a quote, backslash or control character"
expect_fatal "quoted Fleet username cannot break River syntax" \
  '{"fleet_url":"https://fleet.example.net","fleet_username":"tenant\"name","gcloud_rw_api_key":"secret","operation_mode":"fleet"}' \
  "fleet_username contains a quote, backslash or control character"
expect_fatal "quoted instance name cannot break River syntax" \
  '{"loki_url":"http://loki:3100/loki/api/v1/push","instance_name":"home\"assistant","operation_mode":"local"}' \
  "instance_name contains a quote, backslash or control character"
expect_fatal "backslashed Fleet collector name cannot break River syntax" \
  '{"fleet_url":"https://fleet.example.net","fleet_username":"123","gcloud_rw_api_key":"secret","fleet_collector_name":"Home\\Assistant","operation_mode":"fleet"}' \
  "fleet_collector_name contains a quote, backslash or control character"

echo
echo "== operation modes are exclusive and upgrades preserve legacy hybrid =="
TESTS=$((TESTS + 1))
run_init "{${LOKI},${PROM},${FLEET},\"operation_mode\":\"fleet\",\"fleet_username\":\"123\",\"gcloud_rw_api_key\":\"secret\"}"
if ! grep -qF "remotecfg" <<<"${RUN_CONFIG}"; then
  fail "fleet mode did not emit remotecfg"
elif grep -qF "loki.write" <<<"${RUN_CONFIG}" || grep -qF "prometheus.remote_write" <<<"${RUN_CONFIG}"; then
  fail "fleet mode emitted a local pipeline"
else
  pass "fleet mode emits only remote configuration"
fi
TESTS=$((TESTS + 1))
run_init "{${LOKI},${FLEET},\"operation_mode\":\"local\"}"
if ! grep -qF "loki.write" <<<"${RUN_CONFIG}"; then
  fail "local mode did not emit the local log pipeline"
elif grep -qF "remotecfg" <<<"${RUN_CONFIG}"; then
  fail "local mode emitted remotecfg"
else
  pass "local mode emits no remote configuration"
fi
expect_ok "existing mixed install remains legacy hybrid" "{${LOKI},${FLEET}}" \
  "loki.write" "remotecfg"
expect_fatal "Fleet mode requires a Fleet endpoint" \
  "{${LOKI},\"operation_mode\":\"fleet\"}" \
  "Fleet mode requires fleet_url"
expect_fatal "Fleet mode requires its instance username" \
  "{${FLEET},\"operation_mode\":\"fleet\",\"gcloud_rw_api_key\":\"secret\"}" \
  "Fleet mode requires fleet_username"
expect_fatal "Fleet mode requires its shared write key" \
  "{${FLEET},\"operation_mode\":\"fleet\",\"fleet_username\":\"123\"}" \
  "Fleet mode requires gcloud_rw_api_key"
expect_ok "Local mode ignores a retained Fleet key" \
  "{${LOKI},\"operation_mode\":\"local\",\"gcloud_rw_api_key\":\"secret\"}" \
  "loki.write"
expect_fatal "Local mode requires a local destination" \
  "{${FLEET},\"operation_mode\":\"local\"}" \
  "Local mode requires at least one local destination"
expect_fatal "traces require a Tempo endpoint" \
  "{${LOKI},\"operation_mode\":\"local\",\"traces_enabled\":true}" \
  "traces_enabled is on but tempo_url is empty"
expect_fatal "profiling requires a Pyroscope endpoint" \
  "{${LOKI},\"operation_mode\":\"local\",\"alloy_profiling\":true}" \
  "alloy_profiling is on but pyroscope_url is empty"

echo
echo "== endpoints that would corrupt the generated config are refused =="
# The schema rejects these in the UI; options.json can still be hand-edited.
expect_fatal "quote in an endpoint" \
  '{"loki_url":"http://loki:3100/\""}' \
  "loki_url contains a quote, backslash or whitespace"
expect_fatal "whitespace in an endpoint" \
  '{"prometheus_url":"http://prom :9090/api/v1/write"}' \
  "prometheus_url contains a quote, backslash or whitespace"
expect_fatal "backslash in an endpoint" \
  '{"fleet_url":"https://fleet.example.net\\\\x"}' \
  "fleet_url contains a quote, backslash or whitespace"
expect_fatal "missing endpoint authority" \
  '{"loki_url":"http:///loki/api/v1/push"}' \
  "loki_url is not a valid HTTP(S) URL"
expect_fatal "non-numeric endpoint port" \
  '{"prometheus_url":"http://prom:abc/api/v1/write"}' \
  "prometheus_url is not a valid HTTP(S) URL"
expect_fatal "out-of-range endpoint port" \
  '{"fleet_url":"https://fleet.example.net:65536"}' \
  "fleet_url is not a valid HTTP(S) URL"
expect_fatal "invalid endpoint escape" \
  '{"loki_url":"http://loki:3100/%zz"}' \
  "loki_url is not a valid HTTP(S) URL"
expect_fatal "malformed bracketed IPv6 endpoint" \
  '{"loki_url":"http://[2001:db8:::1]/loki/api/v1/push"}' \
  "loki_url is not a valid HTTP(S) URL"
expect_ok "a clean endpoint still starts" "{${LOKI}}" "loki.write"
expect_ok "encoded path and query endpoint" \
  '{"loki_url":"http://loki:3100/a%20path?query=a=b"}' \
  'url = "http://loki:3100/a%20path?query=a=b"'
expect_ok "bracketed IPv6 endpoint" \
  '{"prometheus_url":"http://[2001:db8::1]:9090/api/v1/write"}' \
  'url = "http://[2001:db8::1]:9090/api/v1/write"'
expect_ok "IPv6 loopback endpoint" \
  '{"prometheus_url":"http://[::1]:9090/api/v1/write"}' \
  'url = "http://[::1]:9090/api/v1/write"'
expect_ok "scoped IPv6 endpoint" \
  '{"prometheus_url":"http://[fe80::1%25eth0]:9090/api/v1/write"}' \
  'url = "http://[fe80::1%25eth0]:9090/api/v1/write"'
expect_ok "IPv4-embedded IPv6 endpoint" \
  '{"prometheus_url":"http://[::ffff:192.0.2.1]:9090/api/v1/write"}' \
  'url = "http://[::ffff:192.0.2.1]:9090/api/v1/write"'
expect_ok "scoped IPv4-embedded IPv6 endpoint" \
  '{"prometheus_url":"http://[fe80::192.0.2.1%25eth0]:9090/api/v1/write"}' \
  'url = "http://[fe80::192.0.2.1%25eth0]:9090/api/v1/write"'
expect_fatal "unencoded IPv6 scope identifier" \
  '{"loki_url":"http://[fe80::1%eth0]/loki/api/v1/push"}' \
  "loki_url is not a valid HTTP(S) URL"
expect_fatal "empty IPv6 scope identifier" \
  '{"loki_url":"http://[fe80::1%25]/loki/api/v1/push"}' \
  "loki_url is not a valid HTTP(S) URL"
expect_fatal "out-of-range embedded IPv4 address" \
  '{"loki_url":"http://[::ffff:999.0.2.1]/loki/api/v1/push"}' \
  "loki_url is not a valid HTTP(S) URL"

echo
echo "== the full Go duration grammar reaches Alloy unchanged =="
expect_ok "compound duration" \
  "{${PROM},\"metrics_scrape_interval\":\"1m30s\"}" 'scrape_interval = "1m30s"'
expect_ok "fractional duration" \
  "{${PROM},\"metrics_scrape_interval\":\"1.5s\"}" 'scrape_interval = "1.5s"'
expect_ok "leading-plus duration" \
  "{${PROM},\"metrics_scrape_interval\":\"+15s\"}" 'scrape_interval = "+15s"'
expect_ok "leading-decimal duration" \
  "{${PROM},\"metrics_scrape_interval\":\".5s\"}" 'scrape_interval = ".5s"'
expect_ok "microsecond duration" \
  "{${PROM},\"metrics_scrape_interval\":\"100µs\"}" 'scrape_interval = "100µs"'

echo
echo "== fleet attributes are validated before Alloy sees them =="
expect_fatal "not key=value" \
  "{${FLEET},\"fleet_attributes\":\"env=home,role\"}" \
  "is not key=value"
expect_fatal "empty key" \
  "{${FLEET},\"fleet_attributes\":\"=home\"}" \
  "has an empty key"
TESTS=$((TESTS + 1))
run_init "{${FLEET},\"fleet_attributes\":\"env=home,ha_addon_instance=other,haos=false,journal_path=/old,alloy_container_name=old,alloy_legacy_container_name=old,ha_addon_slug=old,role=hass\"}"
if [ "${RUN_RC}" -ne 0 ]; then
  fail "reserved App targeting key is migrated: exited ${RUN_RC}"
  indent "${RUN_OUT}"
elif grep -qF '"ha_addon_instance" = "other"' <<<"${RUN_CONFIG}" \
  || grep -qF '"haos" = "false"' <<<"${RUN_CONFIG}" \
  || grep -qF '"journal_path" = "/old"' <<<"${RUN_CONFIG}" \
  || grep -qF '"alloy_container_name" = "old"' <<<"${RUN_CONFIG}" \
  || grep -qF '"alloy_legacy_container_name" = "old"' <<<"${RUN_CONFIG}" \
  || grep -qF '"ha_addon_slug" = "old"' <<<"${RUN_CONFIG}"; then
  fail "reserved App targeting key is migrated: retained the old value"
elif ! grep -qF '"ha_addon_instance" = "homeassistant"' <<<"${RUN_CONFIG}" \
  || ! grep -qF '"env" = "home"' <<<"${RUN_CONFIG}" \
  || ! grep -qF '"role" = "hass"' <<<"${RUN_CONFIG}"; then
  fail "reserved App targeting key is migrated: lost the App value or adjacent attributes"
else
  pass "reserved App targeting key is migrated"
fi
expect_fatal "embedded quote breaks River syntax" \
  "{${FLEET},\"fleet_attributes\":\"env=ho\\\"me\"}" \
  "contains a quote or backslash"
expect_ok "well-formed attributes" \
  "{${FLEET},\"fleet_attributes\":\"env=home,role=hass\"}" \
  '"env" = "home"' '"role" = "hass"'
expect_ok "equals signs in attribute values" \
  "{${FLEET},\"fleet_attributes\":\"query=a=b,token=YWJjZA==\"}" \
  '"query" = "a=b"' '"token" = "YWJjZA=="'

echo
echo "== metric sources are opt-in and need a Prometheus endpoint =="
expect_ok "host metrics on by default" "{${PROM}}" "prometheus.exporter.unix"
TESTS=$((TESTS + 1))
run_init "{${PROM},\"host_metrics\":false,\"alloy_metrics\":false}"
if grep -qF "prometheus.exporter.unix" <<<"${RUN_CONFIG}"; then
  fail "host_metrics=false still emitted the unix exporter"
elif ! grep -qF "prometheus.remote_write" <<<"${RUN_CONFIG}"; then
  fail "host_metrics=false dropped remote_write as well"
else
  pass "host_metrics=false removes the exporter but keeps remote_write"
fi
expect_ok "home assistant metrics" "{${PROM},\"homeassistant_metrics\":true}" \
  'prometheus.scrape "homeassistant"' \
  'metrics_path    = "/core/api/prometheus"' \
  'bearer_token    = sys.env("SUPERVISOR_TOKEN")'
TESTS=$((TESTS + 1))
run_init "{${PROM}}"
if grep -qF 'prometheus.scrape "homeassistant"' <<<"${RUN_CONFIG}"; then
  fail "home assistant metrics were emitted without being enabled"
else
  pass "home assistant metrics are off by default"
fi
expect_fatal "home assistant metrics without a Prometheus endpoint" \
  "{${LOKI},\"homeassistant_metrics\":true}" \
  "homeassistant_metrics is enabled but prometheus_url is empty"

expect_ok "smartctl metrics" "{${PROM},\"smart_metrics\":true}" \
  'prometheus.scrape "smartctl"' \
  'job_name        = "integrations/smartctl"'
TESTS=$((TESTS + 1))
run_init "{${PROM}}"
if grep -qF 'prometheus.scrape "smartctl"' <<<"${RUN_CONFIG}"; then
  fail "smartctl metrics were emitted without being enabled"
else
  pass "smartctl metrics are off by default"
fi
expect_fatal "smartctl metrics without a Prometheus endpoint" \
  "{${LOKI},\"smart_metrics\":true}" \
  "smart_metrics is enabled but prometheus_url is empty"
TESTS=$((TESTS + 1))
run_init "{${PROM},\"smart_metrics\":true,\"host_metrics\":false,\"alloy_metrics\":false}"
if [ "${RUN_RC}" -ne 0 ] || grep -qF "no metrics will be sent" <<<"${RUN_OUT}"; then
  fail "smart-only metrics must start without the no-metrics warning"
  indent "${RUN_OUT}"
else
  pass "smart-only metrics do not warn that no metrics will be sent"
fi


echo
echo "== host process metrics exist only in the variant with the host PID namespace =="
PROCESSES="{${PROM},\"process_metrics\":true}"
TESTS=$((TESTS + 1))
run_init "${PROCESSES}" "" true true
if [ "${RUN_RC}" -ne 0 ]; then
  fail "variant with host PID: exited ${RUN_RC}"
  indent "${RUN_OUT}"
elif ! grep -qF 'prometheus.exporter.process "processes"' <<<"${RUN_CONFIG}"; then
  fail "variant with host PID: the process exporter was not generated"
elif ! grep -qF "Host process visibility is active: protection mode is off" <<<"${RUN_OUT}" \
  || ! grep -qF "Fleet-delivered, additional" <<<"${RUN_OUT}"; then
  fail "variant with host PID: the log did not say every pipeline can see host processes"
  indent "${RUN_OUT}"
else
  pass "the variant with protection mode off generates host process metrics and says what is exposed"
fi

# Protection mode off decides visibility for every pipeline source: without the
# Local selection only the generated pipeline is left out, and the log says so.
TESTS=$((TESTS + 1))
run_init "{${PROM}}" "" true true
if [ "${RUN_RC}" -ne 0 ] || grep -qF 'prometheus.exporter.process' <<<"${RUN_CONFIG}"; then
  fail "variant with host PID but no selection must start without the generated pipeline"
  indent "${RUN_OUT}"
elif ! grep -qF "Host process visibility is active" <<<"${RUN_OUT}"; then
  fail "visibility was not reported when the generated pipeline is not selected"
else
  pass "visibility is reported whether or not the generated pipeline is selected"
fi

# AC3: the variant with protection mode still on.
TESTS=$((TESTS + 1))
run_init "${PROCESSES}" "" true ""
if [ "${RUN_RC}" -ne 0 ]; then
  fail "variant under protection mode: exited ${RUN_RC} instead of starting"
  indent "${RUN_OUT}"
elif grep -qF 'prometheus.exporter.process' <<<"${RUN_CONFIG}"; then
  fail "variant under protection mode: generated a process exporter that sees only the App"
elif ! grep -qF "prometheus.exporter.unix" <<<"${RUN_CONFIG}"; then
  fail "variant under protection mode: the existing pipelines were dropped"
elif ! grep -qF "Host process visibility is not active: protection mode is on" <<<"${RUN_OUT}"; then
  fail "variant under protection mode: the log did not say visibility is inactive and why"
  indent "${RUN_OUT}"
else
  pass "the variant under protection mode starts every other pipeline and explains why"
fi

# The standard App: never the variant, never the host namespace. A stale
# selection is ignored and nothing is logged.
TESTS=$((TESTS + 1))
run_init "${PROCESSES}"
if [ "${RUN_RC}" -ne 0 ] || grep -qF 'prometheus.exporter.process' <<<"${RUN_CONFIG}" \
  || grep -qiF "host process" <<<"${RUN_OUT}" || grep -qF "host PID" <<<"${RUN_OUT}"; then
  fail "the standard App must not mention or collect host processes"
  indent "${RUN_OUT}"
else
  pass "the standard App neither collects nor mentions host processes"
fi
TESTS=$((TESTS + 1))
run_init "{${LOKI},\"process_metrics\":true}"
if [ "${RUN_RC}" -ne 0 ]; then
  fail "a stale process_metrics without Prometheus must not stop the standard App"
  indent "${RUN_OUT}"
else
  pass "a stale process_metrics selection cannot stop the standard App"
fi

# Selected and visible but nowhere to send it fails loudly, as homeassistant_metrics does.
TESTS=$((TESTS + 1))
run_init "{${LOKI},\"process_metrics\":true}" "" true true
if [ "${RUN_RC}" -eq 0 ] \
  || ! grep -qF "process_metrics is enabled but prometheus_url is empty" <<<"${RUN_OUT}" \
  || ! grep -qF "safe_mode" <<<"${RUN_OUT}"; then
  fail "host process metrics without a Prometheus endpoint must be rejected and mention safe_mode"
  indent "${RUN_OUT}"
else
  pass "host process metrics without a Prometheus endpoint are rejected and mention safe_mode"
fi

# Process metrics alone do send metrics, so the empty-metrics warning is wrong.
TESTS=$((TESTS + 1))
run_init "{${PROM},\"process_metrics\":true,\"host_metrics\":false,\"alloy_metrics\":false}" "" true true
if [ "${RUN_RC}" -ne 0 ] || grep -qF "no metrics will be sent" <<<"${RUN_OUT}"; then
  fail "process-only metrics must start without the no-metrics warning"
  indent "${RUN_OUT}"
else
  pass "process-only metrics do not warn that no metrics will be sent"
fi

# Under protection mode the same selection collects nothing, so it still warns.
TESTS=$((TESTS + 1))
run_init "{${PROM},\"process_metrics\":true,\"host_metrics\":false,\"alloy_metrics\":false}" "" true ""
if [ "${RUN_RC}" -ne 0 ] || ! grep -qF "no metrics will be sent" <<<"${RUN_OUT}"; then
  fail "an inactive process selection must still warn that no metrics will be sent"
  indent "${RUN_OUT}"
else
  pass "an inactive process selection still warns that no metrics will be sent"
fi

# The manual override still reports the namespace state.
TESTS=$((TESTS + 1))
run_init '{"manual_config_enabled":true,"manual_config":"logging { level = \"info\" }"}' "" true ""
if [ "${RUN_RC}" -ne 0 ] || ! grep -qF "Host process visibility is not active" <<<"${RUN_OUT}"; then
  fail "the manual override did not report inactive host process visibility"
  indent "${RUN_OUT}"
else
  pass "the manual override reports inactive host process visibility too"
fi
echo
echo "== an ingress-managed manual config replaces the generated one =="
TESTS=$((TESTS + 1))
run_init '{"manual_config_enabled":true,"manual_config":"logging { level = \"debug\" }"}'
if [ "${RUN_RC}" -ne 0 ]; then
  fail "override run exited ${RUN_RC}"
  indent "${RUN_OUT}"
elif [ "${RUN_CONFIG}" != 'logging { level = "debug" }' ]; then
  fail "override was not used verbatim, got: ${RUN_CONFIG}"
else
  pass "the manual override is copied verbatim"
fi
TESTS=$((TESTS + 1))
if grep -qF "manual Alloy configuration override" <<<"${RUN_OUT}"; then
  pass "the override is announced in the log"
else
  fail "the override was silent"
fi
# With an override the options no longer describe what Alloy does, so the
# destination requirement must not be enforced.
TESTS=$((TESTS + 1))
run_init '{"manual_config_enabled":true,"manual_config":"logging { level = \"info\" }"}'
if [ "${RUN_RC}" -eq 0 ]; then
  pass "an override starts with no destination configured"
else
  fail "an override with no destination was rejected"
  indent "${RUN_OUT}"
fi

echo
echo "== live debugging (#465) =="
# Off by default in both Local and Fleet modes
TESTS=$((TESTS + 1))
run_init "{${PROM}}"
if grep -qF 'livedebugging' <<<"${RUN_CONFIG}"; then
  fail "livedebugging was emitted without being enabled (local)"
else
  pass "livedebugging is off by default (local)"
fi
TESTS=$((TESTS + 1))
run_init "{${FLEET}}"
if grep -qF 'livedebugging' <<<"${RUN_CONFIG}"; then
  fail "livedebugging was emitted without being enabled (fleet)"
else
  pass "livedebugging is off by default (fleet)"
fi
TESTS=$((TESTS + 1))
run_init "{${PROM},\"live_debugging\":false}"
if grep -qF 'livedebugging' <<<"${RUN_CONFIG}"; then
  fail "livedebugging was emitted when live_debugging=false"
else
  pass "live_debugging=false omits livedebugging"
fi

# Enabled in Local, Fleet, and legacy-hybrid modes
expect_ok "live_debugging=true in Local mode" \
  "{${PROM},\"operation_mode\":\"local\",\"live_debugging\":true}" \
  'livedebugging {' 'enabled = true'
expect_ok "live_debugging=true in Fleet mode" \
  "{${FLEET},\"operation_mode\":\"fleet\",\"fleet_username\":\"123\",\"gcloud_rw_api_key\":\"secret\",\"live_debugging\":true}" \
  'livedebugging {' 'enabled = true'
expect_ok "live_debugging=true in legacy-hybrid mode" \
  "{${LOKI},${FLEET},\"live_debugging\":true}" \
  'livedebugging {' 'enabled = true'

# Startup banner notes when live debugging is active
TESTS=$((TESTS + 1))
run_init "{${FLEET},\"operation_mode\":\"fleet\",\"fleet_username\":\"123\",\"gcloud_rw_api_key\":\"secret\",\"live_debugging\":true}"
if grep -qF 'Live debugging: enabled (raw telemetry visible in Alloy UI)' <<<"${RUN_OUT}"; then
  pass "startup banner announces live debugging when enabled"
else
  fail "startup banner did not announce live debugging"
  indent "${RUN_OUT}"
fi

# Safe mode ignores live_debugging
TESTS=$((TESTS + 1))
run_init "{${PROM},\"live_debugging\":true}" true
if [ "${RUN_RC}" -eq 0 ] && ! grep -qF 'livedebugging' <<<"${RUN_CONFIG}"; then
  pass "safe mode ignores live_debugging=true"
else
  fail "safe mode must ignore live_debugging=true (rc=${RUN_RC})"
  indent "${RUN_CONFIG}"
fi

# Manual override keeps manual_config verbatim without injecting livedebugging
TESTS=$((TESTS + 1))
run_init '{"manual_config_enabled":true,"manual_config":"logging { level = \"info\" }","live_debugging":true}'
if [ "${RUN_RC}" -eq 0 ] && [ "${RUN_CONFIG}" = 'logging { level = "info" }' ]; then
  pass "manual override does not inject livedebugging"
else
  fail "manual override altered config when live_debugging=true: ${RUN_CONFIG}"
fi

echo
echo "== secrets never reach the generated config =="
expect_ok "password is referenced by env var, not value" \
  "{${LOKI},\"loki_username\":\"123\",\"loki_password\":\"SENTINELSECRET\"}" \
  'sys.env("LOKI_PASSWORD")'
TESTS=$((TESTS + 1))
if grep -qF "SENTINELSECRET" <<<"${RUN_CONFIG}"; then
  fail "the password leaked into the config"
else
  pass "the password is absent from the config"
fi

echo
echo "== finish distinguishes shutdown signals from crashes =="
TESTS=$((TESTS + 1))
run_finish 256 15 true
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_HALTED}" = false ] && [ -z "${FINISH_EXIT_CODE}" ] \
  && [ "${FINISH_MARKER}" = false ]; then
  pass "SIGTERM is treated as an intentional shutdown and clears any backoff marker"
else
  fail "SIGTERM attempted to halt the App or left a backoff marker (marker=${FINISH_MARKER})"
fi

TESTS=$((TESTS + 1))
run_finish 0 0 true
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_HALTED}" = false ] && [ -z "${FINISH_EXIT_CODE}" ] \
  && [ "${FINISH_MARKER}" = false ]; then
  pass "exit 0 clears any backoff marker and leaves no restart delay"
else
  fail "exit 0 did not clear the backoff marker (rc=${FINISH_RC}, marker=${FINISH_MARKER})"
fi

TESTS=$((TESTS + 1))
run_finish 256 11
if [ "${FINISH_RC}" -ne 0 ]; then
  fail "SIGSEGV finish returned a failure instead of allowing supervision to restart Alloy"
elif [ "${FINISH_HALTED}" = true ] || [ -n "${FINISH_EXIT_CODE}" ]; then
  fail "SIGSEGV halted the App and took down the configuration UI"
elif ! grep -qF "signal 11" <<<"${FINISH_OUT}" || ! grep -qF "30s" <<<"${FINISH_OUT}"; then
  fail "SIGSEGV finish did not report signal 11 and the 30s delay"
  indent "${FINISH_OUT}"
elif [ "${FINISH_MARKER}" != true ]; then
  fail "SIGSEGV finish did not write the restart backoff marker"
else
  pass "SIGSEGV writes the backoff marker, logs the 30s delay and leaves the UI running"
fi

TESTS=$((TESTS + 1))
run_finish 1 0
if [ "${FINISH_RC}" -ne 0 ] || [ "${FINISH_HALTED}" = true ] || [ -n "${FINISH_EXIT_CODE}" ]; then
  fail "non-zero exit finish failed or halted the App"
elif ! grep -qF "code 1" <<<"${FINISH_OUT}" || ! grep -qF "30s" <<<"${FINISH_OUT}"; then
  fail "non-zero exit finish did not report code 1 and the 30s delay"
  indent "${FINISH_OUT}"
elif [ "${FINISH_MARKER}" != true ]; then
  fail "non-zero exit finish did not write the restart backoff marker"
else
  pass "non-zero exit writes the backoff marker and logs the 30s delay"
fi

echo
echo "== init-alloy clears stale backoff markers before starting Alloy =="
TESTS=$((TESTS + 1))
run_init "{${LOKI}}" "" "" "" true
if [ "${RUN_RC}" -eq 0 ] && [ "${RUN_MARKER}" = false ] && [ "${RUN_REPORTER_MARKER}" = false ]; then
  pass "init-alloy clears stale backoff markers on normal startup"
else
  fail "init-alloy left a stale backoff marker on normal startup (rc=${RUN_RC}, marker=${RUN_MARKER}, reporter=${RUN_REPORTER_MARKER})"
fi

TESTS=$((TESTS + 1))
run_init '{"broken":' true "" "" true
if [ "${RUN_RC}" -eq 0 ] && [ "${RUN_MARKER}" = false ] && [ "${RUN_REPORTER_MARKER}" = false ]; then
  pass "init-alloy clears stale backoff markers in safe mode even with broken settings"
else
  fail "init-alloy left a stale backoff marker in safe mode (rc=${RUN_RC}, marker=${RUN_MARKER}, reporter=${RUN_REPORTER_MARKER})"
fi

echo
echo "== alloy/run honours the backoff marker and interrupts sleep on SIGTERM =="
TESTS=$((TESTS + 1))
run_alloy '{"schema_version":2}' false false 30
if [ "${ALLOY_RC}" -eq 0 ] && [ "${ALLOY_STARTED}" = true ] && [ "${ALLOY_ELAPSED}" -lt 3 ] \
  && ! grep -qF "Waiting " <<<"${ALLOY_OUT}"; then
  pass "alloy/run starts immediately when no backoff marker is present"
else
  fail "alloy/run delayed or failed without a marker (rc=${ALLOY_RC}, started=${ALLOY_STARTED}, elapsed=${ALLOY_ELAPSED}s)"
  indent "${ALLOY_OUT}"
fi

TESTS=$((TESTS + 1))
run_alloy '{"schema_version":2}' false true 1
if [ "${ALLOY_RC}" -eq 0 ] && [ "${ALLOY_STARTED}" = true ] && [ "${ALLOY_MARKER}" = false ] \
  && grep -qF "Waiting 1s before restarting Alloy" <<<"${ALLOY_OUT}"; then
  pass "alloy/run waits and clears the marker before starting Alloy"
else
  fail "alloy/run did not wait and clear the marker (rc=${ALLOY_RC}, started=${ALLOY_STARTED}, marker=${ALLOY_MARKER})"
  indent "${ALLOY_OUT}"
fi

TESTS=$((TESTS + 1))
run_alloy '{"broken":' true true 1
if [ "${ALLOY_RC}" -eq 0 ] && [ "${ALLOY_STARTED}" = true ] && [ "${ALLOY_MARKER}" = false ] \
  && grep -qF "Waiting 1s before restarting Alloy" <<<"${ALLOY_OUT}"; then
  pass "alloy/run applies the restart backoff in safe mode too"
else
  fail "alloy/run skipped backoff in safe mode (rc=${ALLOY_RC}, started=${ALLOY_STARTED}, marker=${ALLOY_MARKER})"
  indent "${ALLOY_OUT}"
fi

TESTS=$((TESTS + 1))
run_alloy '{"schema_version":2}' false true 30 true
if [ "${ALLOY_RC}" -eq 0 ] && [ "${ALLOY_STARTED}" = false ] && [ "${ALLOY_MARKER}" = false ] \
  && [ "${ALLOY_ELAPSED}" -lt 5 ] && grep -qF "Waiting 30s before restarting Alloy" <<<"${ALLOY_OUT}"; then
  pass "SIGTERM during the 30s backoff exits immediately without starting Alloy"
else
  fail "SIGTERM during backoff did not stop promptly (rc=${ALLOY_RC}, started=${ALLOY_STARTED}, marker=${ALLOY_MARKER}, elapsed=${ALLOY_ELAPSED}s)"
  indent "${ALLOY_OUT}"
fi

echo
echo "== alloy-reporter finish marks crashes and run backs off interruptibly =="
TESTS=$((TESTS + 1))
run_reporter_finish 256 15 true
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_MARKER}" = false ]; then
  pass "alloy-reporter finish clears backoff marker on SIGTERM"
else
  fail "alloy-reporter finish failed or left backoff marker on SIGTERM (rc=${FINISH_RC}, marker=${FINISH_MARKER})"
fi

TESTS=$((TESTS + 1))
run_reporter_finish 0 0 true
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_MARKER}" = false ]; then
  pass "alloy-reporter finish clears backoff marker on exit 0"
else
  fail "alloy-reporter finish failed or left backoff marker on exit 0 (rc=${FINISH_RC}, marker=${FINISH_MARKER})"
fi

TESTS=$((TESTS + 1))
run_reporter_finish 256 11
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_MARKER}" = true ] \
  && grep -qF "signal 11" <<<"${FINISH_OUT}" && grep -qF "30s" <<<"${FINISH_OUT}"; then
  pass "alloy-reporter finish marks backoff on SIGSEGV and exits promptly"
else
  fail "alloy-reporter finish did not mark backoff on SIGSEGV (rc=${FINISH_RC}, marker=${FINISH_MARKER})"
  indent "${FINISH_OUT}"
fi

TESTS=$((TESTS + 1))
run_reporter_finish 1 0
if [ "${FINISH_RC}" -eq 0 ] && [ "${FINISH_MARKER}" = true ] \
  && grep -qF "code 1" <<<"${FINISH_OUT}" && grep -qF "30s" <<<"${FINISH_OUT}"; then
  pass "alloy-reporter finish marks backoff on non-zero exit and exits promptly"
else
  fail "alloy-reporter finish did not mark backoff on non-zero exit (rc=${FINISH_RC}, marker=${FINISH_MARKER})"
  indent "${FINISH_OUT}"
fi

TESTS=$((TESTS + 1))
run_reporter false 30 false
if [ "${REPORTER_RC}" -eq 0 ] && [ "${REPORTER_STARTED}" = true ] && [ "${REPORTER_ELAPSED}" -lt 3 ] \
  && ! grep -qF "Waiting " <<<"${REPORTER_OUT}"; then
  pass "alloy-reporter/run starts immediately when no backoff marker is present"
else
  fail "alloy-reporter/run delayed or failed without a marker (rc=${REPORTER_RC}, started=${REPORTER_STARTED}, elapsed=${REPORTER_ELAPSED}s)"
  indent "${REPORTER_OUT}"
fi

TESTS=$((TESTS + 1))
run_reporter true 1 false
if [ "${REPORTER_RC}" -eq 0 ] && [ "${REPORTER_STARTED}" = true ] && [ "${REPORTER_MARKER}" = false ] \
  && grep -qF "Waiting 1s before restarting alloy-reporter" <<<"${REPORTER_OUT}"; then
  pass "alloy-reporter/run waits and clears the marker before starting reporter"
else
  fail "alloy-reporter/run did not wait and clear the marker (rc=${REPORTER_RC}, started=${REPORTER_STARTED}, marker=${REPORTER_MARKER})"
  indent "${REPORTER_OUT}"
fi

TESTS=$((TESTS + 1))
run_reporter true 30 true
if [ "${REPORTER_RC}" -eq 0 ] && [ "${REPORTER_STARTED}" = false ] && [ "${REPORTER_MARKER}" = false ] \
  && [ "${REPORTER_ELAPSED}" -lt 5 ] && grep -qF "Waiting 30s before restarting alloy-reporter" <<<"${REPORTER_OUT}"; then
  pass "SIGTERM during alloy-reporter backoff exits immediately without starting reporter"
else
  fail "SIGTERM during alloy-reporter backoff did not stop promptly (rc=${REPORTER_RC}, started=${REPORTER_STARTED}, marker=${REPORTER_MARKER}, elapsed=${REPORTER_ELAPSED}s)"
  indent "${REPORTER_OUT}"
fi

echo
if [ "${FAILS}" -gt 0 ]; then
  echo "== RESULTS: ${FAILS} of ${TESTS} checks FAILED =="
  exit 1
fi
echo "== RESULTS: ${TESTS}/${TESTS} checks passed =="
echo "ALL PASS"
