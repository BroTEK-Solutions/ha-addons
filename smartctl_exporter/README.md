# S.M.A.R.T. Disk Health Exporter

Export S.M.A.R.T. disk health metrics to Prometheus from Home Assistant OS for the storage devices
you pick. This Home Assistant App wraps the Prometheus community `smartctl_exporter` with an
enforcing AppArmor profile and explicit device selection - it never scans the host for drives.

## Install

1. Add this repository from **Settings > Apps > App store** if it is not already installed.
2. Open **S.M.A.R.T. Disk Health Exporter** and select **Install**.
3. Open the **Configuration** tab, add one or more storage devices under **Storage devices**
   (`devices`), and save.
4. Start the App.

With no devices selected, the App starts cleanly and idles without restarting until you pick a
drive and restart it.

See [DOCS.md](DOCS.md) for picking NVMe, SATA and USB drives, required capabilities and security
boundaries, metrics exposure, MQTT health reporting, and troubleshooting.

## License

MIT, see [LICENSE](../LICENSE).
