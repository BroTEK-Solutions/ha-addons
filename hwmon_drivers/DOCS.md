# Hardware Sensor Drivers

## What it does

At start the App loads, from its image, the hardware-monitoring kernel modules that Home Assistant
OS does not build, then stays idle. The drivers stay loaded until Home Assistant OS restarts; the
App starts with the system, so they come back after every boot.

| Driver | Hardware |
| --- | --- |
| `nct6775`, `nct6683` | Nuvoton Super I/O chips on most current Intel and AMD boards: fans, voltages, temperatures |
| `it87` | ITE Super I/O chips, common on Gigabyte and many small boards |
| `f71882fg` | Fintek Super I/O chips |
| `w83627ehf` | older Winbond and Nuvoton Super I/O chips |
| `asus_wmi_sensors`, `asus-ec-sensors` | ASUS boards that expose sensors through firmware |
| `drivetemp` | SATA drive temperatures |
| `jc42`, `spd5118` | DDR4 and DDR5 memory module temperatures |
| `acpi_power_meter` | ACPI power meters on servers |
| `intel_pch_thermal` | Intel chipset (PCH) temperature |

A driver whose chip is not present refuses to load. The log reports this as "found no hardware".
That is the expected result for most of the list on any one machine, not an error.

## MQTT problem sensor

If the Supervisor provides an MQTT broker, the App publishes a **Driver problem** binary sensor
through Home Assistant's MQTT integration. It turns on when the kernel is unsupported or a driver
fails, and turns off after a successful load. Drivers that find no hardware are not failures.
Check the App log for the cause. This sensor does not change the App's container health or how
the drivers load. Without a broker, driver loading and its logs stay the same.

| Setting | Default | Meaning |
| --- | --- | --- |
| `mqtt_enabled` | `true` | Publish the problem sensor. Turn it off and restart the App to remove the sensor when the broker is reachable. |

## Which Home Assistant OS releases it supports

A kernel module only works with the kernel it was built for. Each release of this App is built for
the Home Assistant OS releases in [kernels.json](kernels.json), for the `generic-x86-64` (bare
metal) and `ova` (virtual machine) boards: the stable, beta and development releases published
at the time, every release of the current and previous major version, and the last release of
the major before that. A scheduled job checks for new Home Assistant OS releases every 4 hours
and merges the updated list once it builds, so a new release, beta or release candidate is
normally supported in the next App release.

The image build downloads each listed Home Assistant OS update bundle and checks its pinned
checksum, then reads the kernel configuration embedded in that kernel. It rebuilds the kernel
source (checked against kernel.org's checksum) with the kernel patches of the Home Assistant OS
commit that built the release, and adds the drivers above as modules. It fails unless the only
configuration differences are those modules and the compiler's version text. So each module set is
built against exactly the configuration the real kernel runs with.

At start the App hashes the running kernel's configuration (`/proc/config.gz`) together with its
build identity (`uname -v`, which carries the build timestamp). It loads only the set built for
that exact kernel build. If none matches, it loads nothing: for example, straight after a Home
Assistant OS update this App release predates, or on a later development build with the same
configuration. The log then says:

```text
hwmon-drivers: unsupported: no drivers built for kernel 6.18.70-haos #1 SMP PREEMPT_DYNAMIC ...; this release supports ...
```

Update the App when a release adds your Home Assistant OS version.

## Security

The App holds one unusual privilege: `kernel_modules`, which lets it load kernel modules. A
kernel module runs with full control of the machine, so this App is as trusted as the kernel
itself. It inserts only the modules built into its own signed image, each compiled from the
upstream Linux source in this repository's public CI for the exact kernel build that is running.
When one of them needs a module Home Assistant OS already ships (`regmap-i2c` on some releases),
it loads that one from the operating system's own read-only module directory.

The App runs under its own AppArmor profile. It publishes no network ports and does not use the
host network. The reporter uses the Supervisor API to read the App's identity and MQTT broker
connection details, then connects to the broker to publish discovery and problem state. It does
not send kernel or driver details and does not need access to Home Assistant's data.

Loading a module that did not come with the kernel marks the kernel as tainted (`O`, out of
tree). This is informational: it changes nothing at run time.

## Troubleshooting

- **No new sensors and every driver "found no hardware".** The board's sensor chip is not one of
  the drivers above, or it is a virtual machine. Hypervisors do not pass the host's sensor chip
  through.
- **"unsupported" in the log.** This App release does not know your Home Assistant OS version.
  Update the App, or wait for a release that lists it.
- **A driver "failed".** The log line carries the kernel's reason. Report it with the log, your
  Home Assistant OS version and your board.
- **AppArmor.** A denial shows in the host's `dmesg` with `hwmon_drivers` in it. The profile is
  [apparmor.txt](apparmor.txt).

To stop the drivers loading, stop the App and turn off **Start on boot**. Drivers already loaded stay
loaded until the next restart.
