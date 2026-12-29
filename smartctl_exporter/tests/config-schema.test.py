"""Contract test for the S.M.A.R.T. Disk Health Exporter App schema and security boundary."""

from __future__ import annotations

import re
import sys
from pathlib import Path

import voluptuous as vol
import yaml

RE_SCHEMA_ELEMENT = re.compile(
    r"^(?:"
    r"|bool"
    r"|email"
    r"|url"
    r"|port"
    r"|device(?:\((?P<filter>subsystem=[a-z]+)\))?"
    r"|str(?:\((?P<s_min>\d+)?,(?P<s_max>\d+)?\))?"
    r"|password(?:\((?P<p_min>\d+)?,(?P<p_max>\d+)?\))?"
    r"|int(?:\((?P<i_min>-?\d+)?,(?P<i_max>-?\d+)?\))?"
    r"|float(?:\((?P<f_min>-?\d*\.?\d+)?,(?P<f_max>-?\d*\.?\d+)?\))?"
    r"|match\((?P<match>.*)\)"
    r"|list\((?P<list>.+)\)"
    r")\??$"
)

ADDON = Path(__file__).resolve().parents[1]
CONFIG = ADDON / "config.yaml"
TRANSLATIONS = ADDON / "translations" / "en.yaml"

EXPECTED_OPTIONS: dict[str, object] = {
    "devices": [],
    "device_types": [],
    "powermode_check": "standby",
    "log_level": "info",
    "mqtt_enabled": True,
}
EXPECTED_SCHEMA: dict[str, object] = {
    "devices": ["device"],
    "device_types": ["str?"],
    "powermode_check": "list(never|sleep|standby|idle)",
    "log_level": "list(debug|info|warn|error)",
    "mqtt_enabled": "bool",
}

failures: list[str] = []


def check(label: str, ok: bool, detail: str = "") -> None:
    print(f"  {'✓' if ok else '✗'} {label}{'  ' + detail if detail else ''}")
    if not ok:
        failures.append(label)


def validate(typ: object, value: object) -> object:
    """Mirror Supervisor's relevant AppOptions validation behaviour."""
    if isinstance(typ, list):
        if not isinstance(value, list):
            raise vol.Invalid("expected a list")
        return [validate(typ[0], item) for item in value]
    if not isinstance(typ, str):
        raise AssertionError(f"unsupported schema type: {typ!r}")  # noqa: TRY004
    if value is None:
        raise vol.Invalid("missing required option")
    match = RE_SCHEMA_ELEMENT.match(typ)
    if match is None:
        raise AssertionError(f"not a valid schema element: {typ}")
    if choices := match.group("list"):
        return vol.In(choices.split("|"))(str(value))
    if typ == "bool":
        return vol.Boolean()(value)
    if typ == "str?":
        return vol.Schema(str)(value)
    if typ.startswith("device"):
        if not isinstance(value, str) or not value.startswith("/dev/") or len(value) <= 5:
            raise vol.Invalid("expected a /dev/ device path")
        return value
    raise AssertionError(f"test does not know how to validate {typ}")


def valid_schema(typ: object) -> bool:
    return (isinstance(typ, list) and len(typ) == 1 and valid_schema(typ[0])) or (
        isinstance(typ, str) and RE_SCHEMA_ELEMENT.match(typ) is not None
    )


def main() -> int:
    config = yaml.safe_load(CONFIG.read_text())
    schema: dict[str, object] = config.get("schema", {})
    options: dict[str, object] = config.get("options", {})

    print("== immutable App metadata and least-privilege boundary (AC3) ==")
    expected = {
        "name": "S.M.A.R.T. Disk Health Exporter",
        "slug": "smartctl_exporter",
        "image": "ghcr.io/brotek-solutions/app-smartctl-exporter",
        "url": "https://github.com/BroTEK-Solutions/ha-addons/tree/main/smartctl_exporter",
        "arch": ["aarch64", "amd64"],
        "startup": "services",
        "init": False,
        "services": ["mqtt:want"],
        "privileged": ["SYS_ADMIN", "SYS_RAWIO"],
        "ports": {"9633/tcp": None},
    }
    for key, value in expected.items():
        check(f"{key} matches contract", config.get(key) == value)

    check(
        "version is a stable semantic release",
        re.fullmatch(
            r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)",
            str(config.get("version", "")),
        )
        is not None,
    )

    # AppArmor defaults to true in Supervisor; frenck/action-addon-linter rejects
    # explicitly restating the default, so it must stay absent (effective true).
    check("AppArmor stays enabled by default", config.get("apparmor", True) is True)
    check("apparmor key is not redundantly set to its default", "apparmor" not in config)

    # AC3: no full_access, udev, host_network or other unrequested privileges.
    for key in (
        "full_access",
        "udev",
        "host_network",
        "host_pid",
        "host_ipc",
        "host_dbus",
        "host_uts",
        "host_user",
        "homeassistant_api",
        "hassio_api",
        "auth_api",
        "docker_api",
        "kernel_modules",
        "devices",
        "map",
        "uart",
        "usb",
        "video",
        "audio",
        "gpio",
        "ingress",
        "roles",
        "hassio_role",
        "advanced",
        "boot",
        "watchdog",
    ):
        check(f"{key} is absent", key not in config)

    print("\n== options and Supervisor schema ==")
    check("schema keys and types match contract", schema == EXPECTED_SCHEMA)
    check("default options match contract", options == EXPECTED_OPTIONS)
    for key, typ in schema.items():
        check(f"{key}: {typ!r} is a valid schema element", valid_schema(typ))
    for key, value in EXPECTED_OPTIONS.items():
        try:
            validate(schema[key], value)
            check(f"default {key}={value!r} validates", True)
        except vol.Invalid as err:
            check(f"default {key}={value!r} validates", False, str(err))

    for key, value, expected_valid in (
        ("devices", [], True),
        ("devices", ["/dev/nvme0"], True),
        ("devices", ["/dev/nvme0", "/dev/sda"], True),
        ("devices", ["/dev/"], False),
        ("devices", ["sda"], False),
        ("devices", "/dev/nvme0", False),
        ("device_types", ["/dev/synthetic-usb;sat,12"], True),
        ("device_types", "/dev/synthetic-usb;sat,12", False),
        ("mqtt_enabled", True, True),
        ("mqtt_enabled", False, True),
    ):
        try:
            validate(schema[key], value)
            accepted = True
        except vol.Invalid:
            accepted = False
        check(
            f"{key}={value!r} is {'accepted' if accepted else 'rejected'}",
            accepted == expected_valid,
        )

    print("\n== English translations cover configuration and network port ==")
    translations = yaml.safe_load(TRANSLATIONS.read_text())
    documented = translations.get("configuration", {})
    for key in schema:
        entry = documented.get(key)
        check(
            f"{key} has a name and description",
            isinstance(entry, dict) and bool(entry.get("name")) and bool(entry.get("description")),
        )
    check("translations have no unknown configuration options", set(documented) == set(schema))
    network_description = translations.get("network", {}).get("9633/tcp")
    check(
        "9633/tcp has a Supervisor-compatible network description",
        isinstance(network_description, str) and bool(network_description.strip()),
    )

    if failures:
        print(f"\n== {len(failures)} FAILED ==")
        for failure in failures:
            print(f"  {failure}")
        return 1
    print("\n== all smartctl_exporter schema checks passed ==")
    return 0


if __name__ == "__main__":
    sys.exit(main())
