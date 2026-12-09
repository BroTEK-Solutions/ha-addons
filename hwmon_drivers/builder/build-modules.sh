#!/usr/bin/env bash
# Build the hwmon driver modules for every HAOS kernel listed in kernels.json.
#
# Runs in the image's builder stage. For each listed bundle it recovers the
# exact kernel config upstream shipped (kernel.img is squashfs; the config is
# embedded with IKCONFIG), rebuilds that kernel's source tree with HAOS's own
# kernel patches, adds the driver options as modules and refuses to continue
# unless the only config differences are those modules and the compiler's
# version text. The output directory is keyed by the sha256 of the config,
# which is what the loader reads back from /proc/config.gz at run time.
set -euo pipefail

src="${1:?usage: build-modules.sh KERNELS_JSON DRIVERS OUT}"
drivers="${2:?}"
out="${3:?}"
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
mkdir -p "$out"

cc=x86_64-linux-gnu-gcc-13
make_args=(ARCH=x86_64 CROSS_COMPILE=x86_64-linux-gnu- "CC=$cc" HOSTCC=gcc-13 -s)
jobs="$(nproc)"

# Compiler identity differs from upstream's Buildroot toolchain by design.
compiler_symbols='CC_CAN_LINK|CC_CAN_LINK_STATIC|CC_VERSION_TEXT|GCC_VERSION|AS_VERSION|LD_VERSION|CC_HAS_MARCH_NATIVE|GCC_PLUGINS|X86_NATIVE_CPU'
compiler_lines="(# )?CONFIG_(${compiler_symbols})[= ]"

fetch() { curl -fsSL --retry 3 --retry-all-errors --connect-timeout 30 --max-time 1800 -o "$2" "$1"; }
check_sha() { echo "$2  $1" | sha256sum -c --quiet -; }

count="$(jq 'length' "$src")"
for ((i = 0; i < count; i++)); do
    entry="$(jq -c ".[$i]" "$src")"
    board="$(jq -r .board <<<"$entry")"
    version="$(jq -r .version <<<"$entry")"
    kernel="$(jq -r .kernel <<<"$entry")"
    ref="$(jq -r .haos_ref <<<"$entry")"
    echo "== ${board} ${version} (Linux ${kernel})"

    bundle="$work/${board}-${version}.raucb"
    fetch "https://os-artifacts.home-assistant.io/${version}/haos_${board}-${version}.raucb" "$bundle"
    check_sha "$bundle" "$(jq -r .bundle_sha256 <<<"$entry")"
    rm -rf "$work/b" "$work/k"
    unsquashfs -q -n -d "$work/b" "$bundle" kernel.img >/dev/null
    unsquashfs -q -n -d "$work/k" "$work/b/kernel.img" >/dev/null
    rm -f "$bundle"

    tree="$work/linux-${kernel}"
    if [[ ! -d "$tree" ]]; then
        major="${kernel%%.*}"
        fetch "https://cdn.kernel.org/pub/linux/kernel/v${major}.x/linux-${kernel}.tar.xz" "$work/linux.tar.xz"
        check_sha "$work/linux.tar.xz" "$(jq -r .kernel_sha256 <<<"$entry")"
        tar -C "$work" -xf "$work/linux.tar.xz"
        rm -f "$work/linux.tar.xz"
    fi
    # A fresh copy per entry: patches and configs differ between HAOS refs.
    rm -rf "$work/tree" && cp -a "$tree" "$work/tree"
    cd "$work/tree"

    "$work/tree/scripts/extract-ikconfig" "$(find "$work/k" -name bzImage -print -quit)" >"$work/upstream.config"
    grep -q "^# Linux/x86_64 ${kernel} Kernel Configuration" "$work/upstream.config" || {
        echo "FAIL: ${board} ${version} kernel is not ${kernel}" >&2
        exit 1
    }
    config_sha="$(sha256sum "$work/upstream.config" | cut -d' ' -f1)"

    fetch "https://codeload.github.com/home-assistant/operating-system/tar.gz/${ref}" "$work/haos.tar.gz"
    mkdir -p "$work/haos" && tar -C "$work/haos" --strip-components=1 -xzf "$work/haos.tar.gz" --wildcards '*/buildroot-external/patches/linux'
    for patch in "$work"/haos/buildroot-external/patches/linux/*.patch; do
        [[ -e "$patch" ]] || continue
        patch -p1 -s <"$patch"
    done
    rm -rf "$work/haos" "$work/haos.tar.gz"

    cp "$work/upstream.config" .config
    while read -r symbol; do
        [[ -z "$symbol" || "$symbol" == \#* ]] && continue
        scripts/config --module "$symbol"
    done <"$drivers"
    make "${make_args[@]}" olddefconfig

    # Every difference must be compiler identity, a symbol now built as a
    # module, or a new sub-option of one that defaults off. Anything else
    # would change the structures the running kernel was built with.
    unexpected="$(diff <(sort "$work/upstream.config") <(sort .config) | grep '^[<>]' | grep -Ev "^[<>] ${compiler_lines}" |
        grep -Ev '^> CONFIG_[A-Z0-9_]+=m$' | grep -Ev '^< # CONFIG_[A-Z0-9_]+ is not set$' | grep -Ev '^> # CONFIG_[A-Z0-9_]+ is not set$' || true)"
    removed_unset="$(diff <(sort "$work/upstream.config") <(sort .config) | sed -n 's/^< # CONFIG_\([A-Z0-9_]*\) is not set$/\1/p' | grep -Evx "${compiler_symbols}" || true)"
    for symbol in $removed_unset; do
        grep -q "^CONFIG_${symbol}=m$" .config || unexpected+=$'\n'"< # CONFIG_${symbol} is not set (not a module now)"
    done
    if [[ -n "${unexpected//[[:space:]]/}" ]]; then
        echo "FAIL: ${board} ${version}: config differs from upstream beyond the added modules:" >&2
        echo "$unexpected" >&2
        exit 1
    fi

    make "${make_args[@]}" -j"$jobs" modules_prepare
    extra=""
    for dir in drivers/base/regmap drivers/thermal/intel drivers/hwmon; do
        KBUILD_MODPOST_WARN=1 make "${make_args[@]}" -j"$jobs" M="$dir" KBUILD_EXTRA_SYMBOLS="$extra" modules 2>"$work/modpost.log" ||
            { cat "$work/modpost.log" >&2; exit 1; }
        [[ -f "$dir/Module.symvers" ]] && extra="$extra $PWD/$dir/Module.symvers"
    done

    set_dir="$out/$config_sha"
    mkdir -p "$set_dir"
    # Only modules this build enabled: the stock kernel already has the rest.
    diff <(sort "$work/upstream.config") <(sort .config) | sed -n 's/^> CONFIG_\([A-Z0-9_]*\)=m$/\1/p' >"$work/new-symbols" || true
    while read -r ko; do
        name="$(basename "$ko" .ko)"
        dir="$(dirname "$ko")"
        objects="$(sed -n "s/^obj-\$(CONFIG_\([A-Z0-9_]*\))[[:space:]]*+=[[:space:]]*${name}\.o.*/\1/p" "$dir/Makefile" | head -1)"
        grep -qx "$objects" "$work/new-symbols" && cp "$ko" "$set_dir/"
    done < <(find drivers/base/regmap drivers/thermal/intel drivers/hwmon -name '*.ko')
    vermagic="$(modinfo -F vermagic "$(find "$set_dir" -name '*.ko' -print -quit)")"
    [[ "$vermagic" == "${kernel}-haos "* ]] || { echo "FAIL: vermagic $vermagic" >&2; exit 1; }

    # Load order: dependencies first, from the modules' own depends fields. A
    # dependency not in the set (regmap-i2c on 18.4) is a stock module the
    # loader asks modprobe for, from the read-only /lib/modules HAOS mounts.
    (
        cd "$set_dir"
        for ko in *.ko; do
            name="${ko%.ko}"
            deps="$(modinfo -F depends "$ko")"
            if [[ -z "$deps" ]]; then echo "$name $name"; else for dep in ${deps//,/ }; do echo "$dep $name"; done; fi
        done | tsort >load-order
    )
    jq -n --arg board "$board" --arg version "$version" --arg kernel "${kernel}-haos" --arg config "$config_sha" \
        '{board: $board, haos_version: $version, kernel_release: $kernel, config_sha256: $config}' >"$set_dir/set.json"
    echo "   $config_sha: $(tr '\n' ' ' <"$set_dir/load-order")"
    cd /
done
