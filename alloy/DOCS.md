# Grafana Alloy for Home Assistant

This App runs [Grafana Alloy](https://grafana.com/docs/alloy/latest/) on Home
Assistant OS. It can either run pipelines supplied by Grafana Cloud Fleet
Management or build local pipelines for logs, metrics, traces and profiles.

Open **Web UI** to configure the App. The page shows only the controls relevant
to the selected operation mode, validates the complete candidate with Alloy,
and links to Alloy's component graph. Saving does not interrupt collection;
choose **Save & apply** when you are ready. Alloy reloads configuration changes
without stopping. Changes to credentials, startup flags, component stability or
the instance name need an App restart. The App also restarts in safe mode or
when the UI cannot reproduce the startup environment. If Alloy rejects a
reload, the UI restores the previous file. Correct the saved settings before
restarting, as the App reads them again at startup.

The Home Assistant **Configuration** tab contains startup and health-reporting
controls. All pipeline settings live in the Web UI, so the same option is never
presented in two places. The native App options are:

| Field | Option key | Default | Meaning |
| --- | --- | --- | --- |
| Start in recovery safe mode | `safe_mode` | `false` | Ignores the saved Web UI configuration and starts Alloy with logging only, so a configuration that prevents startup can be repaired. See [Troubleshooting](#troubleshooting). |
| Configuration UI log level | `ui_log_level` | `info` | Verbosity of the ingress configuration service itself. It does not change Alloy's log level or anything shipped to Loki. |
| Minimum component stability | `alloy_stability_level` | `generally-available` | Lowest component stability Alloy will load. See [Minimum component stability](#minimum-component-stability). |
| MQTT health reporting | `mqtt_enabled` | `true` | Publishes health entities through the Supervisor-provided MQTT broker. Restart after changing it. |

These controls stay on the Home Assistant Configuration tab so they remain
reachable even when Alloy or its Web UI will not start. Saving pipeline settings
in the Web UI does not change them.

## Test destination connections before saving

Use **Test connections** in Fleet or Local settings to check the configured
remote destinations without saving, restarting, registering a collector or
sending telemetry. A blank token field keeps the stored token for the test,
unless you clear it or the App is in Safe mode. The test sends credentials only
to the destination you entered, so check the URL before testing.

A rejected username or token, an unreachable or timed-out endpoint and an
inconclusive response are reported separately. Some services reject a request without
telemetry before checking credentials. A test does not guarantee that a
pipeline can send data. It does not inspect manual or Fleet-delivered
pipelines, or check local scrape targets.

## Choose one operation mode

### Fleet Management

Fleet mode registers Alloy with Grafana Cloud and runs the configuration
delivered by Fleet Management. Locally generated log, metric, trace and profile
pipelines are disabled in this mode, even if old local endpoint values remain
stored after an upgrade.

Copy all three required values from the **API** tab of Fleet Management:

- the complete regional Fleet Management URL;
- the numeric Fleet username/instance ID; and
- a Grafana Cloud read/write API key.

The key is used to authenticate remote configuration and is exported to remote
pipelines as `GCLOUD_RW_API_KEY`. A Fleet pipeline can therefore use the same
key for Loki, Prometheus/Mimir, Tempo or Pyroscope without embedding another
token in its configuration. Grant only the scopes those pipelines need.

The optional collector name and `key=value` attributes control how the collector
appears and which pipelines target it. By default, the App also publishes
`haos=true`, `journal_path`, `alloy_container_name`,
`alloy_legacy_container_name`, and `ha_addon_slug`, so one Fleet pipeline can
target portable HAOS settings rather than hard-coding an installation. The
current and legacy container-name attributes cover the `app_` and `addon_`
Supervisor naming schemes respectively. Disable **Expose Home Assistant Fleet
attributes** in the Fleet wizard if those built-in attributes are not wanted;
the App always retains its own `ha_addon_instance` targeting attribute. Alloy
checks for updates every **1m** by default; the minimum supported poll interval
is 10 seconds.

#### Optional Fleet starter pipeline

Fleet mode remains consume-only: the App never calls the Fleet write API. Once
Alloy is ready and healthy, the Web UI offers a separate starter-pipeline step.
Its telemetry destinations are used only to render one Fleet `Pipeline`
manifest; they do not configure local Alloy pipelines or persist as local
settings.

After **Save & apply** in the wizard, the UI opens the starter once the
saved Fleet configuration is applied and Alloy is ready and healthy. On an
ordinary visit, the UI stays on Fleet settings. Choose **Open Fleet starter
pipeline** there while the applied configuration is healthy and unedited.

**No telemetry destination has to be configured.** Select the signals you want
and choose **Generate Fleet pipeline manifest**. Every endpoint or tenant ID
left blank is written as a `REPLACE-ME` placeholder. Those placeholder hostnames
sit under the reserved `.invalid` domain, so a manifest published unedited fails
to resolve rather than shipping telemetry somewhere unintended.

The manifest appears in an editable box. Replace each placeholder with the
endpoint and numeric tenant ID from your Grafana Cloud stack, then choose
**Download manifest** - the download always carries what is in the box, not
what the App rendered. Edits there are not saved and do not change this App's
own configuration.

Install and authenticate `gcx`, then create the pipeline from the downloaded
file:

```sh
brew install grafana/grafana/gcx
gcx login home-assistant --server https://YOUR-STACK.grafana.net --oauth
gcx config check
gcx fleet pipelines create -f home-assistant-fleet-pipeline.yaml
```

The token in that local `gcx` context needs
permission to create Fleet Management pipelines. It is separate from the App's
stored shared key: the stored key authenticates Alloy's Fleet polling and the
generated telemetry writes, while `gcx` performs the one-time Fleet mutation.

The manifest contains backend URLs and numeric tenant IDs, but no credentials.
Backend authentication remains a runtime `sys.env("GCLOUD_RW_API_KEY")`
reference. It is returned through the same ingress-restricted API as every other
configuration call; nothing about the starter pipeline is reachable without Home
Assistant ingress.

The generated pipeline name starts with `home-assistant-<instance-name>` and
ends with a deterministic hash suffix so distinct installation names cannot
collide after Fleet-safe normalization. It targets the collector attribute
`ha_addon_instance=<instance-name>`, which the App adds automatically. Give
each installation a distinct **Instance name** when more than one reports to
the same Fleet stack.

`gcx fleet pipelines create` is deliberately create-only. Once created, the
pipeline belongs to the operator: edit, disable, update or remove it in Fleet
Management or with `gcx`. Re-saving, disabling or uninstalling the App does not
reconcile or delete it. Generate a new starter manifest only when you explicitly
want another initial configuration to apply.

### Local configuration

Local mode generates Alloy configuration from this App's options. Configure at
least one destination:

- a Loki push URL for logs;
- a Prometheus/Mimir remote-write URL for metrics;
- a Tempo OTLP/HTTP URL for traces; or
- a Pyroscope URL for continuous profiles.

Local saves also require at least one active signal for a configured
destination, or non-empty **Additional Alloy configuration**.

Self-hosted endpoints can omit credentials. Grafana Cloud endpoints normally
need the numeric tenant or instance ID as the username and an access-policy token
as the password. Set both halves of a credential pair or neither.

## Local logs

The App reads the HAOS systemd journal and can independently include:

- Home Assistant OS and Supervisor services;
- the Home Assistant Core container; and
- other Home Assistant App containers.

All three are enabled by default. **Excluded Apps** accepts comma-separated App
slugs such as `alloy,mqtt`; Alloy excludes its own container by default to avoid
feeding its logs back into itself. **Journal replay age** defaults to **24h** and
limits how far Alloy reads backwards when no saved journal position exists.

Logs retain useful journal labels including unit, transport and container name.
Home Assistant-formatted messages also receive a parsed `level` label. The
`hostname` and `instance` labels are overwritten - see
[Instance identity labels](#instance-identity-labels). An empty Loki URL disables
log shipping.

## Local metrics

All enabled metric sources share one Prometheus remote-write destination:

- **Host metrics** (on by default): CPU, memory, load, disk I/O and network data
  from Alloy's Unix exporter.
- **Home Assistant metrics** (off by default): entity and Core metrics from the
  Supervisor-authenticated Home Assistant Prometheus endpoint. Enable the
  [`prometheus` integration](https://www.home-assistant.io/integrations/prometheus/)
  in Home Assistant first.
- **Alloy self-monitoring metrics** (on by default): Alloy's own component and
  process metrics from the internal server on port 12345.
- **S.M.A.R.T. disk metrics** (off by default): NVMe, SATA and USB drive health
  metrics scraped from the companion `smartctl_exporter` App over the internal
  Supervisor network (`<repo-hash>-smartctl-exporter:9633/metrics`, job
  `integrations/smartctl`). Install and start `smartctl_exporter` first; no
  host port needs to be published.

The scrape interval defaults to **60s**. The instance label defaults to
`homeassistant`. Both controls are under **Advanced & optional configuration
options** because their defaults suit most installations.

HAOS does not expose its host root filesystem to Apps. Filesystem usage therefore
covers the mapped `share`, `media` and `backup` paths rather than a host-wide
`df`. Host CPU, memory, disk-I/O and network counters remain available.

CPU power (RAPL) metrics are unavailable in an App container because Docker
masks `/sys/devices/virtual/powercap` in non-privileged containers, so the
`rapl` collector is disabled.

On HAOS out of the box, host metrics can include CPU and board temperatures
supported by stock kernel drivers. Fans, board voltages, memory temperatures and
SATA drive temperatures need kernel drivers that HAOS does not build - they are
provided by the companion **Hardware Sensor Drivers** (`hwmon_drivers`) App in
this repository.

## Instance identity labels

Alloy runs as a container, so anything it reports about itself carries a
container hostname such as `a141124a-alloy`. Grafana's stock dashboards key their
**Instance** and **Hostname** controls off those labels, which makes one Home
Assistant install show up under a name nobody chose.

The generated configuration therefore pins identity to the **Instance name**
(default `homeassistant`) rather than to whatever the container is called:

- Every built-in metric scrape sets `instance` on its own targets.
- Host-exporter series additionally pass through a relabel step that rewrites
  `nodename` and `hostname` - but only where those labels already exist, so no
  series gains a label it did not carry. `node_uname_info`'s `nodename` is the
  one the Linux node dashboard renders as "Hostname".
- Logs get both `instance` and `hostname` set from the same value, replacing the
  journal's own hostname field.

The real kernel nodename is not preserved under another label. Give each install
a distinct **Instance name** when more than one reports to the same stack.

**Additional Alloy configuration is left alone.** The rewrite sits in the host
exporter's own pipeline, not on the shared remote-write endpoint, so extra
scrape targets you forward to `prometheus.remote_write.metrics.receiver` keep
their own `instance` labels. Set those labels yourself on any target you add.

This applies to metrics and logs. Traces carry OTLP resource attributes set by
the sending application, which the App does not rewrite.

## Local traces

Enable traces after entering a Tempo OTLP/HTTP destination. Alloy then accepts
OTLP on ports **4317** (gRPC) and **4318** (HTTP) and forwards spans to Tempo.
Both receivers are loopback-only by default. Enable **Allow OTLP clients on the
HAOS network** only when a trusted external client must send traces; that binds
both unauthenticated receivers to every HAOS interface, so restrict them with
your network firewall.

## Local profiles

Enter a Pyroscope destination and enable **Profile Alloy itself** to send CPU and
memory profiles for the Alloy process. This is self-profiling, not whole-host or
Home Assistant Core profiling.

## Advanced & optional configuration options

| Control | Default | Purpose |
| --- | --- | --- |
| Instance name | `homeassistant` | Metric instance label and Fleet collector identity. |
| Metrics scrape interval | `60s` | Frequency for local metric collection. |
| Fleet poll frequency | `1m` | Frequency for remote-configuration checks. |
| Enable live debugging | off | Adds `livedebugging { enabled = true }` to the generated root configuration (Fleet and Local modes) so Alloy's UI can stream component data. Shows raw telemetry; keep off unless debugging. |
| Disable Alloy usage reporting | on | Passes `--disable-reporting`; no anonymous usage report is sent. |
| Additional startup arguments | empty | Extra `--flag` or `--flag=value` Alloy CLI arguments, checked before saving. |
| Additional Alloy configuration | empty | River blocks appended to generated local configuration. |
| Full manual configuration override | off | Replaces every generated pipeline with the supplied complete Alloy configuration. |

The full manual override is the break-glass path for configurations the guided
form cannot express. Enable it under **Advanced & optional configuration
options** and paste the complete `config.alloy` contents. The Web UI runs the
same Alloy binary shipped in the App to validate the candidate before it writes
anything. Generated Fleet and Local pipeline settings are ignored while the
override is enabled. Your manual configuration can read stored credentials
with `sys.env()`: `LOKI_PASSWORD` for logs, `PROMETHEUS_PASSWORD` for metrics,
`TEMPO_PASSWORD` for traces, `PYROSCOPE_PASSWORD` for profiles and
`GCLOUD_RW_API_KEY` for the shared Grafana Cloud key.

Alloy's **startup flags still apply** under the override, because the App still
starts the collector - only the configuration comes from you. **Disable Alloy
usage reporting** and **Additional Alloy startup flags** therefore stay editable
while the override is on, and **Minimum component stability** stays on the Home
Assistant Configuration tab. The controls that are part of the *generated*
configuration do not apply: **Alloy log level** and **Enable live debugging**
become the `logging` and `livedebugging` blocks in your own configuration, and
**Additional Alloy configuration** has nothing to be appended to.

**Enable live debugging** turns on Alloy's live component debugging in Fleet,
Local and legacy-hybrid modes without needing a full manual override (and is
never emitted into Fleet starter pipeline manifests). When enabled, opening a
component in **Alloy status & component graph** can stream raw telemetry
flowing through that component, including log lines, metric labels or trace
payloads. Leave it off unless you are actively troubleshooting a pipeline.

## Secrets and upgrades

Passwords and tokens are referenced from Alloy with `sys.env()` and are never
written into `/etc/alloy/config.alloy` or returned to the browser. Operational
settings are stored atomically in `/data/settings.json` with mode `0600` and are
included in Home Assistant backups. The password control masks display, not
storage. Saves validate supported fields and their types before replacing the
file. The JSON request limit is 1 MiB; the complete saved document, including
retained inactive-mode settings and credentials, is limited to 2 MiB. An
oversized save leaves the previous settings unchanged. Concurrent saves are
serialized with initialization so an omitted token preserves the latest value.

On first version 2 startup, recognized settings are imported once from the old
Home Assistant App options. The former `fleet_password` value becomes the shared
`gcloud_rw_api_key`; unrelated or unknown keys are not imported. An old mixed
Fleet-and-local configuration is shown as **legacy hybrid** until Fleet or Local
is selected, and cannot be saved unchanged.

## Minimum component stability

Alloy refuses to load a component below its permitted stability level. **Minimum
component stability** on the Home Assistant **Configuration** tab raises that
limit to `public-preview` or `experimental`; restart the App to apply it. It is a
native option rather than a Web UI setting for two reasons: it has to apply to
pipelines delivered by Fleet Management and to the manual override, neither of
which is described by the Web UI form, and it has to stay reachable when the
component it permits is the reason Alloy will not start.

Candidate validation in the Web UI runs at the same level, so a preview component
is accepted only once the option permits it. Upgrading from version 2.2.0 or
earlier resets this to `generally-available`; set it again here if a pipeline
needs a preview component.

If Alloy cannot start, enable **Safe mode** in the Home Assistant Configuration
tab and restart the App. Safe mode starts Alloy with only logging configured,
while leaving the Web UI available so the stored operational configuration can
be repaired. Saved startup arguments and credentials are ignored in Safe mode.
Disable safe mode and restart after the candidate saves cleanly.

If the settings file itself cannot be read, the Web UI still shows **Recover saved
settings** in Safe mode. Confirm that you will configure Alloy again, then select
**Archive and reset saved settings**. The App first preserves the exact previous
file under `/data/backups/` with owner-only permissions, then creates an empty
configuration. Archives can contain credentials and remain in Home Assistant
backups. If archiving fails, the active settings are left untouched. Recovery
never deletes the previous file's contents.

Configuration requests allow up to 10 seconds to upload their JSON body and
30 seconds overall for API work, including Alloy validation. A validation timeout
returns an error without saving the candidate; retry after checking the App logs.
The proxied Alloy UI allows long-lived responses while data keeps flowing, but
closes an upstream connection or a blocked client write after 30 seconds without
progress. It waits up to 10 seconds for Alloy's response headers.

## Alloy component graph and network ports

Alloy's component graph is proxied through Home Assistant ingress at **Open Web
UI > Alloy status**. The internal Alloy server listens only on loopback port
**12345** for health checks and self-monitoring and is not exposed directly.
The configuration control plane accepts only Supervisor ingress traffic, with no
exceptions. Its separate health endpoint contains no configuration or restart
capability. Its `/api/status` endpoint always includes `host_processes`
(`{"variant":false,"active":false}` on the standard App, and `variant: true` on
the host-processes variant with `active` reflecting whether protection mode is
off). App health follows this recovery UI rather than Alloy readiness. If Alloy exits
unexpectedly, S6 waits 30 seconds before restarting it while the Web UI remains
available; **Alloy status & component graph** reports an upstream error until
Alloy is ready again.

### Support bundle

In **Open Web UI > Alloy status**, expand **Support bundle**, read and acknowledge
the warning, then choose **Download support bundle**. The ZIP contains Alloy
configuration, including hand-written additions, as well as logs, metrics and
profiles. Treat it as sensitive: review it and remove private data before sharing.

The download works only through Home Assistant ingress and requires a running
Alloy collector. It does not expose Alloy's other management endpoints. The App
allows 40 seconds for collection and transfer and caps the ZIP at 32 MiB. If the
browser reports an interrupted download, discard the partial file.

## Home Assistant entities over MQTT

**MQTT health reporting** (`mqtt_enabled`) on the Home Assistant **Configuration**
tab controls whether this App publishes health entities through MQTT discovery.
It defaults to `true` for new and existing installations, including saved options
that do not yet contain the key. No broker credentials need to be entered: the
reporter uses the MQTT broker supplied by the Supervisor, usually the Mosquitto
broker App. Without a broker, the reporter waits and retries while the App keeps
running normally.

To turn reporting off, set `mqtt_enabled` to `false`, save and restart the App.
The reporter removes its retained discovery and state messages when it can reach
the broker, then idles without polling health. If the broker is unavailable,
cleanup is retried and the old entities may remain until it succeeds. To restore
reporting, enable the option and restart; discovery is published again.

These entities let Home Assistant automations detect application failures, such
as Alloy failing to load its configuration while its container still runs. They depend
on Home Assistant and its MQTT broker being available. They cannot alert when the
whole Home Assistant host is down; use independent monitoring for that case.

| Entity | Type | Meaning |
| --- | --- | --- |
| Ready | binary sensor | Alloy's `/-/ready` endpoint answers, so the pipeline is running. |
| Healthy | problem binary sensor | `OK` (`off`) when Alloy's `/-/healthy` endpoint succeeds; `Problem` (`on`) when it fails. |
| Configuration loaded | problem binary sensor | `OK` (`off`) when Alloy's last configuration load succeeded; `Problem` (`on`) when it failed. A missing metric is `unknown`. |
| Alloy version | sensor | The running Alloy version, from its own build-info metric. |


The device model is **Grafana Alloy**. Device identifiers and entity unique IDs
stay unchanged across this update. The **Healthy** and **Configuration loaded**
problem sensors previously published success as `on`, which Home Assistant
interpreted as a problem. Their polarity is now corrected: update any automation
that used their raw `on`/`off` states so `on` means a fault and `off` means success.

Entities appear under a device named after the App. They report `unavailable`
when the App stops, through an MQTT last-will message, and an individual entity
reads `unknown` when its value cannot currently be observed. `unknown` means
this App could not measure the state - it is never a silent substitute for a
real "off".

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Fleet registration fails | Re-copy the regional URL, numeric username and shared write key from the Fleet API tab; check the token scopes. |
| Loki/Prometheus/Tempo/Pyroscope returns 401 | Confirm the numeric tenant ID and token are paired for that specific backend. |
| Home Assistant scrape returns 404 | Enable Home Assistant's `prometheus` integration. |
| No expected journal entries | Check the three log source switches, excluded App slugs and replay-age limit. |
| OTLP sender cannot connect | Enable traces and explicitly allow OTLP clients on the HAOS network. |
| Alloy will not start | Open the Web UI, correct the rejected setting or manual configuration, and use Safe mode from the Home Assistant Configuration tab if recovery is needed. |
| A component is rejected as below the permitted stability level | Raise **Minimum component stability** on the Home Assistant Configuration tab and restart the App. |
