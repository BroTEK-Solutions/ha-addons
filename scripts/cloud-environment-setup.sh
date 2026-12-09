#!/usr/bin/env bash
# LOCAL AGENT WARNING: If you are not a Codex or Claude Code cloud agent, you MUST NOT
# execute this script. It changes the host toolchain and is only intended for cloud setup.
# Configure the environment's setup command as: bash scripts/cloud-environment-setup.sh

set -Eeuo pipefail

if ((EUID == 0)); then
  readonly NPM_PREFIX="/usr/local"
else
  readonly NPM_PREFIX="${HOME}/.local"
fi
readonly NPM_BIN="${NPM_PREFIX}/bin"

log() {
  printf 'cloud setup: %s\n' "$*"
}

persist_user_path() {
  mkdir -p "${NPM_BIN}"

  case ":${PATH}:" in
    *":${NPM_BIN}:"*) ;;
    *) export PATH="${NPM_BIN}:${PATH}" ;;
  esac

  # Codex setup and agent commands run in separate shells. Claude's cached
  # setup also retains files, not shell exports. Persist a user-local prefix;
  # /usr/local/bin is already on PATH when Claude runs this script as root.
  if [[ "${NPM_PREFIX}" == "${HOME}/.local" ]]; then
    local path_line="export PATH=\"\$HOME/.local/bin:\$PATH\""
    touch "${HOME}/.bashrc"
    grep -Fqx "${path_line}" "${HOME}/.bashrc" || printf '\n%s\n' "${path_line}" >> "${HOME}/.bashrc"
  fi
}

install_os_tools() {
  local -a missing=()
  command -v jq >/dev/null 2>&1 || missing+=(jq)
  command -v shellcheck >/dev/null 2>&1 || missing+=(shellcheck)

  ((${#missing[@]} == 0)) && return

  log "installing OS tools: ${missing[*]}"
  local -a privilege=()
  ((EUID == 0)) || privilege=(sudo)
  "${privilege[@]}" apt-get update
  "${privilege[@]}" env DEBIAN_FRONTEND=noninteractive \
    apt-get install --yes --no-install-recommends "${missing[@]}"
}

# A setup shell may start outside this checkout or have another venv active.
# Anchor to this checkout and use a uv-managed interpreter, not one on the
# caller's PATH. There is no host Python installation or PATH setup to do.
repo_uv() {
  env -u VIRTUAL_ENV -u CONDA_PREFIX -u UV_PROJECT_ENVIRONMENT \
    -u UV_PYTHON -u UV_NO_MANAGED_PYTHON UV_MANAGED_PYTHON=1 \
    uv --directory "${repo_root}" --project "${repo_root}" "$@"
}

# Warm the locked project environment while the network is known good.
verify_uv() {
  command -v uv >/dev/null 2>&1 || {
    log "uv is not installed; enable it in the cloud environment image"
    return 1
  }

  log "warming the uv cache for the gate's Python dependencies"
  repo_uv sync --locked
  repo_uv run --locked python tests/app_contract_test.py >/dev/null
  repo_uv run --locked python alloy/tests/config-schema.test.py >/dev/null
}

download_go_modules() {
  command -v go >/dev/null 2>&1 || {
    log "Go is not installed; enable it in the cloud environment"
    return 1
  }

  log "downloading Go module dependencies"
  while IFS= read -r -d '' module; do
    (cd "$(dirname "${module}")" && go mod download)
  done < <(find . -name go.mod -not -path './.git/*' -print0)
}

verify_tools() {
  log "verifying toolchain"
  uv --version
  repo_uv run --locked yamllint --version
  shellcheck --version | head -n 1
  node --version
  go version

  if command -v docker >/dev/null 2>&1; then
    docker info >/dev/null 2>&1 || {
      log "Docker CLI is installed but daemon is not accessible; image tests require a Docker-enabled cloud environment"
      return 0
    }
    docker --version
  else
    log "Docker is unavailable; image tests require a Docker-enabled cloud environment"
  fi
}

main() {
  local repo_root
  repo_root="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)"
  cd "${repo_root}"
  persist_user_path
  install_os_tools
  verify_uv
  download_go_modules
  verify_tools
  log "complete"
}

main "$@"
