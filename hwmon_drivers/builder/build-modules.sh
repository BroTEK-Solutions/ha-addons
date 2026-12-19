#!/usr/bin/env bash
# Build the hwmon driver modules for every HAOS kernel listed in kernels.json.
#
# Runs in the image's builder stage. For each listed bundle it recovers the
# exact kernel config upstream shipped (kernel.img is squashfs; the config is
# embedded with IKCONFIG), rebuilds that kernel's source tree with HAOS's own
# kernel patches, adds the driver options as modules and refuses to continue
# unless the only config differences are those modules and the compiler's
# version text (builder/check-config.py). The output directory is keyed by the
# sha256 of the config followed by the kernel's build identity (uname -v),
# which is what the loader reads back from /proc/config.gz and uname at run
# time.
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

helpers="$(dirname "$(readlink -f "$0")")"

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

    bzimage="$(find "$work/k" -name bzImage -print -quit)"
    "$work/tree/scripts/extract-ikconfig" "$bzimage" >"$work/upstream.config"
    grep -q "^# Linux/x86_64 ${kernel} Kernel Configuration" "$work/upstream.config" || {
        echo "FAIL: ${board} ${version} kernel is not ${kernel}" >&2
        exit 1
    }
    config_sha="$(sha256sum "$work/upstream.config" | cut -d' ' -f1)"
    # The set is keyed by config and build identity together, so a later
    # build with the same config from different sources never matches it.
    build="$(python3 "$helpers/kernel-build.py" "$bzimage")"
    key="$({ cat "$work/upstream.config"; echo "$build"; } | sha256sum | cut -d' ' -f1)"

    fetch "https://codeload.github.com/home-assistant/operating-system/tar.gz/${ref}" "$work/haos.tar.gz"
    mkdir -p "$work/haos" && tar -C "$work/haos" --strip-components=1 -xzf "$work/haos.tar.gz" --wildcards '*/buildroot-external/patches/linux'
    # Buildroot's rule: a per-version patch directory replaces the generic one.
    patches="$work/haos/buildroot-external/patches/linux"
    [[ -d "$patches/$kernel" ]] && patches="$patches/$kernel"
    echo "   patches: ${patches#"$work/haos/"}"
    for patch in "$patches"/*.patch; do
        [[ -e "$patch" ]] || continue
        patch -p1 -s <"$patch"
    done
    rm -rf "$work/haos" "$work/haos.tar.gz"

    cp "$work/upstream.config" .config
    # Only the drivers themselves; the build selects their dependencies.
    driver_symbols="$(python3 "$helpers/check-config.py" --drivers "$drivers")"
    while read -r symbol; do
        [[ -n "$symbol" ]] || continue
        scripts/config --module "$symbol"
    done <<<"$driver_symbols"
    make "${make_args[@]}" olddefconfig

    python3 "$helpers/check-config.py" "$work/upstream.config" .config "$drivers" ||
        { echo "FAIL: ${board} ${version}" >&2; exit 1; }

    make "${make_args[@]}" -j"$jobs" modules_prepare
    extra=""
    for dir in drivers/base/regmap drivers/thermal/intel drivers/hwmon; do
        KBUILD_MODPOST_WARN=1 make "${make_args[@]}" -j"$jobs" M="$dir" KBUILD_EXTRA_SYMBOLS="$extra" modules 2>"$work/modpost.log" ||
            { cat "$work/modpost.log" >&2; exit 1; }
        [[ -f "$dir/Module.symvers" ]] && extra="$extra $PWD/$dir/Module.symvers"
    done

    set_dir="$out/$key"
    mkdir -p "$set_dir"
    # Only modules this build enabled: the stock kernel already has the rest.
    diff <(sort "$work/upstream.config") <(sort .config) | sed -n 's/^> CONFIG_\([A-Z0-9_]*\)=m$/\1/p' >"$work/new-symbols" || true
    python3 "$helpers/module-symbols.py" drivers/base/regmap drivers/thermal/intel drivers/hwmon >"$work/module-symbols"
    : >"$work/built-symbols"
    while read -r ko; do
        name="$(basename "$ko" .ko)"
        symbol="$(awk -v m="$name" '$1 == m { print $2; exit }' "$work/module-symbols")"
        if [[ -n "$symbol" ]] && grep -qx "$symbol" "$work/new-symbols"; then
            cp "$ko" "$set_dir/"
            echo "$symbol" >>"$work/built-symbols"
        fi
    done < <(find drivers/base/regmap drivers/thermal/intel drivers/hwmon -name '*.ko')
    # Every symbol this build turned into a module must have produced one.
    missing="$(sort -u "$work/built-symbols" | comm -23 <(sort -u "$work/new-symbols") - | tr '\n' ' ')"
    rm -f "$work/built-symbols"
    [[ -z "${missing// /}" ]] || { echo "FAIL: ${board} ${version}: no module built for ${missing}" >&2; exit 1; }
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
        --arg build "$build" --arg key "$key" \
        '{board: $board, haos_version: $version, kernel_release: $kernel, kernel_build: $build, config_sha256: $config, key: $key}' >"$set_dir/set.json"
    echo "   $key ($build): $(tr '\n' ' ' <"$set_dir/load-order")"
    cd /
done
