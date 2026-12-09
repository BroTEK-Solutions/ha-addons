# Hardware Sensor Drivers

Home Assistant OS builds only a few hardware-monitoring drivers. On most PCs and mini PCs the
motherboard's fan, voltage and temperature chip, the memory temperature sensors and the drive
temperatures therefore never appear, even though the hardware has them. This Home Assistant App
loads those drivers into the running Home Assistant OS kernel at boot.

The App does not show the readings itself. Once a driver is loaded, the sensors appear under
`/sys/class/hwmon` like any built-in sensor, for whatever already reads them: the Grafana Alloy
App's host metrics, the System Monitor integration, or another monitoring tool.

## Install

1. Add this repository from **Settings > Apps > App store** if it is not already installed.
2. Open **Hardware Sensor Drivers**, select **Install**, then **Start**.
3. Open the **Log** tab. The last line says which drivers loaded and which found no hardware.

The App runs on `amd64` Home Assistant OS only, and only on the Home Assistant OS releases its
release lists. On any other kernel it loads nothing and says so in its log.

See [DOCS.md](DOCS.md) for the drivers it carries, how it matches the kernel, the security
trade-off and troubleshooting.

## License

MIT, see [LICENSE](../LICENSE).
