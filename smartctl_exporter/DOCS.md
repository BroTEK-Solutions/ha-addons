# S.M.A.R.T. Disk Health Exporter

This Home Assistant App runs the Prometheus community `smartctl_exporter` against the storage
devices you choose in Home Assistant. It never asks for full device access, `udev`, or host
networking, and it never scans the host for unconfigured disks.

## Configuration

| Option | Default | Meaning |
| --- | --- | --- |
| `devices` | `[]` | Storage device paths selected through Home Assistant's device picker. |
| `device_types` | `[]` | Optional `path;type` overrides for devices that need a specific `smartctl` type. |
| `powermode_check` | `standby` | When to skip S.M.A.R.T. reads in a low-power mode: `never`, `sleep`, `standby` or `idle`. |
| `log_level` | `info` | Exporter verbosity: `debug`, `info`, `warn` or `error`. |
| `mqtt_enabled` | `true` | Publishes App health entities through Home Assistant's MQTT broker. |

```yaml
devices:
  - /dev/nvme0
mqtt_enabled: true
```

When `devices` is empty, the exporter service does not start `smartctl_exporter`. It logs a
message naming the `devices` option and idles quietly so Home Assistant's health check stays
healthy and the service never enters a restart loop. After adding or removing disks, restart the
App for the change to take effect.

The default `standby` check skips S.M.A.R.T. reads on disks in standby or sleep. If a drive
cannot be read with the power-mode check, try `never` to disable it. **This can wake sleeping
disks.** Use `log_level: debug` to see the `smartctl` command arguments when troubleshooting.
Save and restart the App after changing either option.

If a previously picked device disappears at run time, the exporter stays up, continues serving HTTP
200 on `/metrics` with the configured device count in `smartctl_devices`, logs that the device was
not found, and omits series for the missing drive until it returns or you update `devices`.

## Picking disks

Home Assistant's **Storage devices** (`devices`) picker lists devices that the Supervisor allows an
App to map into its container and rejects paths that do not exist when you save.

- **NVMe drives (`/dev/nvme0`, `/dev/nvme1`)**: pick the NVMe **controller** character device
  (for example `/dev/nvme0`), not a namespace block device (`/dev/nvme0n1`) or partition
  (`/dev/nvme0n1p1`). `smartctl` reads NVMe S.M.A.R.T. health logs through the controller node.
- **SATA and SAS drives (`/dev/sda`, `/dev/sdb`)**: pick the whole disk device (for example
  `/dev/sda`), not a partition such as `/dev/sda1`.
- **Why a SATA system disk cannot be read while an NVMe system disk can**: Home Assistant
  Supervisor hides the host OS system block disk from the device picker so an App cannot mount the
  operating system's root block device. On a SATA boot drive, S.M.A.R.T. commands go to that same
  whole-disk block node (`/dev/sda`), so the Supervisor will not offer it. On an NVMe boot drive,
  the OS mounts partitions on the namespace block device (`/dev/nvme0n1`), while S.M.A.R.T. admin
  commands use the separate controller character device (`/dev/nvme0`, subsystem `nvme`). The
  picker therefore offers `/dev/nvme0`, letting `smartctl` read drive health without exposing the
  OS partitions.
- **USB-to-SATA and USB-to-NVMe bridges**: If auto-detection fails, try the type specified for your
  bridge. An override cannot make an enclosure that blocks S.M.A.R.T. pass-through expose it.

### Override detection for a device

Keep the device in `devices` and use its exact path in one `device_types` entry. For example, to
use 12-byte SAT commands for a USB-to-SATA bridge:

```yaml
devices:
  - /dev/sda
device_types:
  - /dev/sda;sat,12
```

Save and restart the App. Devices without an override still use auto-detection. An override does
not select or expose a new device, and the exporter still never scans for drives you did not pick.
Startup rejects unsupported types, paths not selected in `devices`, and repeated overrides for the
same path.

Supported types are `auto`, `ata`, `scsi`, `nvme` (optional hex namespace), `sat` (optional `,auto`
and `,12` or `,16`), `usbasm1352r,0`, `usbasm1352r,1`, `usbcypress`, `usbjmicron` (optional `,p`,
`,x` and port `,0` or `,1`), `usbprolific`, `usbsunplus`, `sntasmedia`, `sntjmicron` (optional hex
namespace), and `sntrealtek`. The `snt` types also accept the `/sat` fallback suffix. Use these
options only as documented for your bridge.

## Security and capabilities

This App keeps Home Assistant's protection mode on, runs under an enforcing AppArmor profile, and
requests **no** `full_access`, **no** `udev`, and **no** `host_network`. Home Assistant Supervisor
rates it **7 of 8**.

Only the devices you select in `devices` are mapped into the container. The exporter itself drops
Supervisor API tokens from its environment before starting; only the companion MQTT health reporter
retains Supervisor access.

Two Linux capabilities are requested in `privileged`:

| Capability | Why it is needed |
| --- | --- |
| `SYS_ADMIN` | Required by the Linux kernel for NVMe Admin ioctls (`NVME_IOCTL_ADMIN_CMD`) used by `smartctl` to query `/dev/nvme*` S.M.A.R.T. health logs. |
| `SYS_RAWIO` | Required by the Linux kernel for raw ATA and SCSI pass-through ioctls (`SG_IO`, `HDIO_DRIVE_CMD`) used by `smartctl` to query SATA, SAS and USB-SAT disks. |

Because Linux requires those capabilities on a root process when issuing S.M.A.R.T. ioctls to
`root:disk` device nodes, the exporter runs as root inside its AppArmor profile. The profile
restricts writes to s6 runtime state under `/run`, temporary files under `/tmp`, and legacy s6 hook
directories; `/data` and mapped storage devices are read-only.

## Metrics and network exposure

The exporter serves unauthenticated Prometheus metrics at `/metrics` on internal port **9633**
(`9633/tcp`). No host port is published by default.

Other Apps on the Home Assistant internal network can reach it over the App network without
publishing port 9633 to your LAN. Only add a host port mapping in the App's **Network** settings if
an external Prometheus server needs direct access, and restrict network access to that port
yourself.

### Scraping with Grafana Alloy

The **Grafana Alloy** and **Grafana Alloy with Host Processes** Apps in this repository include a
**S.M.A.R.T. disk metrics** (`smart_metrics`) toggle in their Web UI and Fleet starter
pipeline. When enabled, Alloy discovers this App automatically over the internal App network
(`<repo-hash>-smartctl-exporter:9633`, or `local-smartctl-exporter:9633` for local installs) and
labels scraped series with `job="integrations/smartctl"` without publishing port 9633 to the host.

### What the metrics expose

`/metrics` is unauthenticated and exposes hardware inventory and health details for every picked
drive, including:

- drive identity labels on `smartctl_device`: `model_family`, `model_name`, `serial_number`,
  `firmware_version`, `interface` and `protocol`;
- overall S.M.A.R.T. pass/fail state (`smartctl_device_smart_status`) and `smartctl` exit status;
- temperature, power-on hours, power cycles, capacity, NVMe wear (`percentage_used`,
  `available_spare`, `media_errors`, `critical_warning`), and ATA S.M.A.R.T. attributes.

Treat the metrics endpoint as sensitive hardware inventory if you map port 9633 onto a shared
network.

## Failure handling

If the exporter exits unexpectedly, or dies on any signal other than `SIGTERM`, this App stops the
container and preserves the exporter's exit code. That makes failures visible to Home Assistant and
lets the **Watchdog** toggle control restarts, rather than hiding a broken process in a silent
restart loop.

## Home Assistant entities over MQTT

**MQTT health reporting** (`mqtt_enabled`) on the **Configuration** tab controls whether this App
publishes health entities through MQTT discovery. It defaults to `true`. No broker credentials need
to be entered: the reporter uses the MQTT broker supplied by the Supervisor, usually the Mosquitto
broker App. Without a broker, the reporter waits quietly while the exporter runs normally.

To turn reporting off, set `mqtt_enabled` to `false`, save and restart the App. The reporter
removes its retained discovery and state messages when it can reach the broker, then idles without
polling. To restore reporting, enable the option and restart.

| Entity | Type | Meaning |
| --- | --- | --- |
| Exporter running | binary sensor (`running`) | `on` while `smartctl_exporter` answers HTTP 200 on `/metrics`; `off` when idle or stopped. |
| Healthy | binary sensor (`problem`, diagnostic) | `off` (OK) when active and serving `/metrics`, or when intentionally idle with no devices picked; `on` (Problem) when active and `/metrics` fails to answer. |
| Exporter version | sensor (diagnostic) | Upstream `smartctl_exporter` version reported by `smartctl_exporter_build_info`; `unknown` while idle. |

The device model is **S.M.A.R.T. Disk Health Exporter**. Entities report `unavailable` when the App
stops, through an MQTT last-will message, and `unknown` when a value cannot currently be observed.

## AppArmor confinement and recovery

All services run under the App's enforcing AppArmor profile ([apparmor.txt](apparmor.txt)). Reads
stay broad so `smartctl` can read `/usr/share/smartmontools/drivedb.h`, `/sys`, `/proc` and mapped
device nodes without silently dropping metrics, while writes are confined to `/run`, `/tmp` and
legacy s6 hook directories.

If a disk fails to query unexpectedly or startup fails, check the App log and the Home Assistant OS
host's `dmesg` for `apparmor="DENIED"` lines naming `smartctl_exporter`.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Log says exporter is idle | Pick one or more devices under **Storage devices** (`devices`), save, and restart the App. |
| SATA boot drive is missing from the picker | Expected on HAOS: Supervisor hides the OS system block device. Non-system SATA drives and NVMe controllers (`/dev/nvme0`) remain selectable. |
| Drive appears in `devices` but emits no metrics | Check the App log for `smartctl` errors (unsupported USB bridge, standby power mode, or a disconnected drive). |
| Cannot scrape port 9633 from outside HAOS | Port `9633/tcp` is unpublished by default; assign a host port in the App's **Network** tab only if an external scraper needs it. |
| AppArmor denial in host `dmesg` | Note the denied path and operation from `dmesg` and report it with your drive type and HAOS version. |
