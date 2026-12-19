# shellcheck shell=bash
# Shared option parsing and runtime mode helpers for smartctl_exporter services.

# Populate the caller's DEVICES array from an options JSON file, validating
# every entry and deduplicating while preserving configured order.
read_configured_devices() {
    local options_file="$1"
    DEVICES=()

    if [[ ! -e "${options_file}" && ! -L "${options_file}" ]]; then
        return 0
    fi

    if ! jq -e 'type == "object" and ((.devices // []) | (type == "array" and all(.[]; type == "string")))' \
        "${options_file}" >/dev/null; then
        printf 'smartctl-exporter: options file %s must be a JSON object with a string list in "devices".\n' \
            "${options_file}" >&2
        return 1
    fi

    local dev existing duplicate
    while IFS= read -r dev; do
        if [[ ! "${dev}" =~ ^/dev/[A-Za-z0-9/_.:+@-]+$ ]] || [[ "/${dev}/" == */../* ]]; then
            printf 'smartctl-exporter: invalid device path %q in "devices" option; expected a path under /dev/.\n' \
                "${dev}" >&2
            return 1
        fi
        duplicate=false
        for existing in "${DEVICES[@]}"; do
            if [[ "${existing}" == "${dev}" ]]; then
                duplicate=true
                break
            fi
        done
        if [[ "${duplicate}" == false ]]; then
            DEVICES+=("${dev}")
        fi
    done < <(jq -r '(.devices // [])[]' "${options_file}")
}

write_exporter_mode() {
    local state_dir="$1"
    local mode="$2"
    mkdir -p "${state_dir}"
    local tmp_file="${state_dir}/.mode.tmp.$$"
    printf '%s\n' "${mode}" >"${tmp_file}"
    mv -f "${tmp_file}" "${state_dir}/mode"
}
