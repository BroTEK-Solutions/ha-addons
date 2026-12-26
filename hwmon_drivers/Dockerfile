# The builder runs on the build host's own architecture and cross-compiles for
# x86_64, so an arm64 machine builds this amd64-only image without emulation.
FROM --platform=$BUILDPLATFORM ubuntu:26.04@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd AS module-builder

# gcc 13 matches the major version of the Buildroot toolchain HAOS builds its
# kernel with; build-modules.sh refuses any resulting config change anyway.
# hadolint ignore=DL3008
RUN set -eux; \
    case "$(dpkg --print-architecture)" in \
        amd64) cross=gcc-13 ;; \
        arm64) cross=gcc-13-x86-64-linux-gnu ;; \
        *) echo "unsupported build architecture"; exit 1 ;; \
    esac; \
    apt-get update; \
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        gcc-13 "$cross" make bc bison flex libelf-dev libssl-dev xz-utils kmod patch \
        squashfs-tools lz4 zstd curl ca-certificates jq python3 coreutils; \
    rm -rf /var/lib/apt/lists/*; \
    command -v x86_64-linux-gnu-gcc-13

COPY builder/ /src/
COPY kernels.json /src/kernels.json
RUN /src/build-modules.sh /src/kernels.json /src/drivers.txt /out

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS reporter-builder

ARG TARGETARCH
WORKDIR /src
COPY reporter/ ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" go build -trimpath -ldflags="-s -w -buildid=" -o /out/ha-reporter .

FROM ghcr.io/home-assistant/base:3.24@sha256:5021aac8a4b7f2a1397e23a9749dfe9f736463ffa471df6b200216c68d530fe6

COPY --from=module-builder /out /usr/lib/hwmon-drivers
COPY --from=reporter-builder /out/ha-reporter /usr/bin/ha-reporter
COPY rootfs /

HEALTHCHECK --start-period=60s --interval=60s --timeout=5s --retries=3 \
    CMD ["/bin/sh", "-c", "test -s /run/hwmon-drivers/status || exit 1"]

LABEL \
    org.opencontainers.image.title="Home Assistant App: Hardware Sensor Drivers" \
    org.opencontainers.image.description="Load the hardware-monitoring kernel drivers Home Assistant OS does not build" \
    org.opencontainers.image.source="https://github.com/BroTEK-Solutions/ha-addons" \
    org.opencontainers.image.documentation="https://github.com/BroTEK-Solutions/ha-addons/blob/main/hwmon_drivers/DOCS.md" \
    org.opencontainers.image.licenses="MIT"
