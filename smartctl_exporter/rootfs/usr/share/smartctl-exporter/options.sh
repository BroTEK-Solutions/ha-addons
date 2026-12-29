# shellcheck shell=bash
# Shared option parsing and runtime mode helpers for smartctl_exporter services.

# Read exporter options and populate DEVICES with device specs (path or
# path;type), deduplicating paths while preserving their configured order.
read_exporter_options() {
    local options_file="$1"
    DEVICES=()
    POWERMODE_CHECK=standby
    LOG_LEVEL=info

    if [[ ! -e "${options_file}" && ! -L "${options_file}" ]]; then
        return 0
    fi

    # Keep strings JSON-escaped so embedded newlines and NULs cannot split
    # records or be lost before the checks below. Valid paths/types need no escapes.
    local records
    if ! records="$(jq -rs '
        def string_list: type == "array" and all(.[]; type == "string");
        def enum_record($key; $allowed):
            if has($key) then
                .[$key] as $value |
                if any($allowed[]; . == $value) then "\($key) \($value | @json)"
                else error("\"\($key)\" must be one of: \($allowed | join(", "))")
                end
            else empty
            end;
        if length != 1 or (.[0] | type) != "object" then
            error("options must be a JSON object")
        else .[0] | (if .devices == null then [] else .devices end) as $devices |
            if ($devices | string_list | not) then
                error("\"devices\" must be a list of strings")
            elif has("device_types") and (.device_types | string_list | not) then
                error("\"device_types\" must be a list of <path>;<type> strings")
            else
                enum_record("powermode_check"; ["never", "sleep", "standby", "idle"]),
                enum_record("log_level"; ["debug", "info", "warn", "error"]),
                ($devices[] | "device " + @json),
                ((.device_types // [])[] | "type " + @json)
            end
        end
    ' "${options_file}")"; then
        printf 'smartctl-exporter: invalid options file %q.\n' "${options_file}" >&2
        return 1
    fi

    # Limit overrides to disk and USB bridge types, not arbitrary smartctl arguments.
    local nsid='(,0x[0-9a-fA-F]{1,8})?'
    local disk="auto|ata|scsi|nvme${nsid}|sat(,auto)?(,(12|16))?"
    local usb='usbasm1352r,[01]|usbcypress|usbjmicron(,p)?(,x)?(,[01])?|usbprolific|usbsunplus'
    local snt="(snt(asmedia|realtek)|sntjmicron${nsid})(/sat)?"
    local kind quoted entry dev device_type existing index
    while IFS=' ' read -r kind quoted; do
        [[ -n "${kind}" ]] || continue
        entry="${quoted#\"}"
        entry="${entry%\"}"
        # The exporter launcher reads these settings; init only validates them.
        # shellcheck disable=SC2034
        case "${kind}" in
            powermode_check) POWERMODE_CHECK="${entry}"; continue ;;
            log_level) LOG_LEVEL="${entry}"; continue ;;
        esac
        if [[ "${kind}" == device ]]; then
            if [[ ! "${entry}" =~ ^/dev/[A-Za-z0-9/_.:+@-]+$ ]] || [[ "/${entry}/" == */../* ]]; then
                printf 'smartctl-exporter: invalid device path %q in "devices" option; expected a path under /dev/.\n' \
                    "${entry}" >&2
                return 1
            fi
            for existing in "${DEVICES[@]}"; do
                [[ "${existing}" == "${entry}" ]] && continue 2
            done
            DEVICES+=("${entry}")
            continue
        fi

        dev="${entry%%;*}"
        device_type="${entry#*;}"
        if [[ "${entry}" != *';'* || ! "${device_type}" =~ ^(${disk}|${usb}|${snt})$ ]]; then
            printf 'smartctl-exporter: invalid smartctl type in "device_types" entry %q; use <path>;<supported smartctl type>.\n' \
                "${entry}" >&2
            return 1
        fi
        for index in "${!DEVICES[@]}"; do
            existing="${DEVICES[index]}"
            [[ "${existing%%;*}" == "${dev}" ]] || continue
            if [[ "${existing}" != "${dev}" ]]; then
                printf 'smartctl-exporter: duplicate "device_types" entry for %q.\n' "${dev}" >&2
                return 1
            fi
            DEVICES[index]="${entry}"
            continue 2
        done
        printf 'smartctl-exporter: "device_types" path %q is not selected in "devices".\n' "${dev}" >&2
        return 1
    done <<<"${records}"
}

write_exporter_mode() {
    local state_dir="$1"
    local mode="$2"
    mkdir -p "${state_dir}"
    local tmp_file="${state_dir}/.mode.tmp.$$"
    printf '%s\n' "${mode}" >"${tmp_file}"
    mv -f "${tmp_file}" "${state_dir}/mode"
}
