"""Static contract checks for the S.M.A.R.T. Disk Health Exporter image and profile."""

from __future__ import annotations

import importlib.util
import re
import struct
import sys
from pathlib import Path
from typing import NoReturn

APP_DIR = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location(
    "apparmor_rules", APP_DIR.parent / "tests/apparmor_rules.py"
)
assert spec is not None and spec.loader is not None
rule_checks = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rule_checks)

DOCKERFILE = APP_DIR / "Dockerfile"
APPARMOR = APP_DIR / "apparmor.txt"
ICON = APP_DIR / "icon.png"
LOGO = APP_DIR / "logo.png"


def fail(message: str) -> NoReturn:
    print(f"FAIL: {message}", file=sys.stderr)
    raise SystemExit(1)


def require_file(path: Path) -> str:
    if not path.is_file():
        fail(f"missing required packaging file: {path.relative_to(APP_DIR)}")
    return path.read_text()


def require(text: str, needle: str, message: str) -> None:
    if needle not in text:
        fail(message)


def main() -> None:
    dockerfile = require_file(DOCKERFILE)
    apparmor = require_file(APPARMOR)

    overlay = APP_DIR / "rootfs/etc/s6-overlay"
    if (overlay / "s6-rc.d/user").exists():
        fail("legacy user bundles trigger writes under /etc during s6 boot")
    bundle = overlay / "user-bundles.d/user/contents.d"
    if not bundle.is_dir() or {path.name for path in bundle.iterdir()} != {
        "smartctl-exporter",
        "smartctl-exporter-reporter",
    }:
        fail(
            "all smartctl_exporter services must be activated through the current s6 bundle layout"
        )

    def png_size(path: Path) -> tuple[int, int]:
        data = path.read_bytes()
        if data[:8] != b"\x89PNG\r\n\x1a\n":
            fail(f"{path.name} must be a PNG")
        return struct.unpack(">II", data[16:24])

    if png_size(ICON) != (128, 128):
        fail("icon.png must be 128x128")
    if png_size(LOGO) != (250, 100):
        fail("logo.png must be 250x100")

    if not re.search(
        r"^FROM quay\.io/prometheuscommunity/smartctl-exporter:[^@\s]+@sha256:[0-9a-f]{64} AS exporter-source$",
        dockerfile,
        re.MULTILINE,
    ):
        fail("smartctl-exporter source image must use a tag and immutable digest")
    if not re.search(
        r"^FROM ghcr\.io/home-assistant/base:[^@\s]+@sha256:[0-9a-f]{64}$",
        dockerfile,
        re.MULTILINE,
    ):
        fail("HA Alpine runtime base must use a tag and immutable digest")

    require(
        dockerfile,
        "COPY --from=exporter-source /bin/smartctl_exporter /usr/bin/smartctl_exporter",
        "runtime must copy /bin/smartctl_exporter from the upstream image",
    )
    require(
        dockerfile,
        "COPY --from=reporter-builder /out/ha-reporter /usr/bin/ha-reporter",
        "runtime must install the compiled MQTT health reporter",
    )
    require(dockerfile, "smartmontools", "runtime must install smartmontools")
    require(
        dockerfile,
        "apk upgrade --no-cache",
        "runtime must apply Alpine security updates within the pinned release",
    )
    require(
        dockerfile,
        "rm -f /usr/bin/tempio",
        "runtime must remove the unused inherited tempio binary",
    )
    require(dockerfile, "COPY rootfs /", "runtime rootfs must be copied into the image")
    require(dockerfile, "EXPOSE 9633/tcp", "only port 9633/tcp may be exposed")

    if re.search(r"^\s*USER\s+", dockerfile, re.MULTILINE):
        fail("Dockerfile must not set USER; S6 must remain the container entrypoint user")
    if "io.hass.type" in dockerfile:
        fail("Dockerfile must not set Home Assistant app metadata labels")
    if re.search(r"\bpython3?\b", dockerfile, re.IGNORECASE):
        fail("App image must not install or run Python")
    build_setup = dockerfile.split("COPY --from=exporter-source", maxsplit=1)[0]
    if re.search(r"\b(curl|wget)\b[^\n]*(https?|ftp)://", build_setup, re.IGNORECASE):
        fail("runtime must not download binaries from the web")

    healthcheck = re.search(
        r"^HEALTHCHECK\b(?P<command>[\s\S]*?)(?=^\S|\Z)", dockerfile, re.MULTILINE
    )
    if not healthcheck:
        fail("Dockerfile must define a Docker HEALTHCHECK")
    require(
        healthcheck.group("command"),
        "/usr/bin/smartctl-exporter-healthcheck",
        "healthcheck must run /usr/bin/smartctl-exporter-healthcheck",
    )

    for label in (
        "org.opencontainers.image.title",
        "org.opencontainers.image.description",
        "org.opencontainers.image.source",
        "org.opencontainers.image.documentation",
        "org.opencontainers.image.licenses",
    ):
        require(dockerfile, label, f"Dockerfile must define OCI label {label}")

    require(apparmor, "#include <tunables/global>", "AppArmor must use HA's profile preamble")
    require(
        apparmor,
        "profile smartctl_exporter flags=(attach_disconnected,mediate_deleted)",
        "AppArmor must define the smartctl_exporter profile using HA's required flags",
    )

    rules = {
        line.strip()
        for line in apparmor.splitlines()
        if line.strip() and not line.lstrip().startswith("#")
    }
    if "file," in rules:
        fail("AppArmor profile must not grant unrestricted file access")
    require(apparmor, "/{,**} rm,", "AppArmor reads and memory maps must remain broad")

    writable_rules = {rule for rule in rules if rule_checks.is_writable_file_rule(rule)}
    expected_writable = {
        "/etc/services.d/** rwix,",
        "/etc/cont-init.d/** rwix,",
        "/etc/cont-finish.d/** rwix,",
        "/run/{,**} rwk,",
        "/tmp/** rwk,",
        "/dev/tty rw,",
        "/dev/null rw,",
    }
    if writable_rules != expected_writable:
        fail(
            "AppArmor writable paths must stay confined to runtime and temporary state: "
            f"{sorted(writable_rules)}"
        )

    for rule in (
        "/init ix,",
        "/usr/bin/** ix,",
        "/usr/sbin/** ix,",
        "/run/{s6,s6-rc*,service}/** ix,",
        "/data/options.json r,",
        "network inet stream,",
        "network inet6 stream,",
        "signal (receive) set=(kill,term,int,hup,cont) peer=unconfined,",
        "signal (receive) set=(kill,term,int,hup,cont) peer=runc,",
        "#include <abstractions/nameservice>",
    ):
        require(apparmor, rule, f"AppArmor must include required rule: {rule}")

    capabilities = set(re.findall(r"^\s*capability\s+([a-z0-9_]+),", apparmor, re.MULTILINE))
    if capabilities != {"chown", "kill", "setgid", "setuid", "sys_admin", "sys_rawio"}:
        fail(f"AppArmor capabilities drifted: {sorted(capabilities)}")

    for forbidden in ("/dev/**", "/proc/** rw", "/sys/** w", "/data/** w", "/data/** rwk"):
        if forbidden in apparmor:
            fail(f"AppArmor must not grant broad host or persistent write access: {forbidden}")

    print("All smartctl_exporter image and AppArmor contract checks passed")


if __name__ == "__main__":
    main()
