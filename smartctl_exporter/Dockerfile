FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS reporter-builder

WORKDIR /src
COPY reporter/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -buildid=" -o /out/ha-reporter .

FROM quay.io/prometheuscommunity/smartctl-exporter:v0.15.0@sha256:a76e08dbf5db4781fefd1ed81c65ad46ae8d2849dae6b6d3acebcde2fc4e59d6 AS exporter-source

FROM ghcr.io/home-assistant/base:3.24@sha256:5021aac8a4b7f2a1397e23a9749dfe9f736463ffa471df6b200216c68d530fe6

# The digest pins the HA base and Alpine release. Apply security updates from
# that release on every rebuild and install smartmontools for smartctl.
# tempio is inherited but unused by this App; remove it to avoid shipping its
# otherwise unreachable Go dependency surface.
# hadolint ignore=DL3017,DL3018
RUN apk upgrade --no-cache \
    && apk add --no-cache smartmontools \
    && rm -f /usr/bin/tempio

COPY --from=exporter-source /bin/smartctl_exporter /usr/bin/smartctl_exporter
COPY --from=reporter-builder /out/ha-reporter /usr/bin/ha-reporter
COPY rootfs /

# Liveness probe: passes while the supervised exporter service is intentionally
# idle (no disks configured), and checks HTTP 200 on local /metrics when active.
HEALTHCHECK --start-period=30s --interval=30s --timeout=5s --retries=3 \
    CMD ["/usr/bin/smartctl-exporter-healthcheck"]

EXPOSE 9633/tcp

LABEL \
    org.opencontainers.image.title="Home Assistant App: S.M.A.R.T. Disk Health Exporter" \
    org.opencontainers.image.description="Export S.M.A.R.T. disk health metrics to Prometheus for user-selected storage devices" \
    org.opencontainers.image.source="https://github.com/BroTEK-Solutions/ha-addons" \
    org.opencontainers.image.documentation="https://github.com/BroTEK-Solutions/ha-addons/blob/main/smartctl_exporter/DOCS.md" \
    org.opencontainers.image.licenses="MIT"
