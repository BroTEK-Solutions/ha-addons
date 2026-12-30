# Changelog

## [0.3.0](https://github.com/BroTEK-Solutions/ha-addons/compare/smartctl-exporter-v0.2.0...smartctl-exporter-v0.3.0) (2026-12-30)


### Features

* configure SMART power checks and exporter logging ([#596](https://github.com/BroTEK-Solutions/ha-addons/issues/596)) ([723572c](https://github.com/BroTEK-Solutions/ha-addons/commit/723572c7f07eedc175b160a08eb1f6156135a875))


### Bug Fixes

* **deps:** update ghcr.io/home-assistant/base docker tag to v3.25 ([#592](https://github.com/BroTEK-Solutions/ha-addons/issues/592)) ([aed7c02](https://github.com/BroTEK-Solutions/ha-addons/commit/aed7c02fe60dfeaab0a126471d21ff8684ca700b))
* **smartctl:** reject false instead of treating it as an empty device list ([#606](https://github.com/BroTEK-Solutions/ha-addons/issues/606)) ([78525e2](https://github.com/BroTEK-Solutions/ha-addons/commit/78525e24793de9a44c0a0c2a47b9b78e9bba6a44))

## [0.2.0](https://github.com/BroTEK-Solutions/ha-addons/compare/smartctl-exporter-v0.1.1...smartctl-exporter-v0.2.0) (2026-12-27)


### Features

* allow an explicit type for selected SMART devices ([#556](https://github.com/BroTEK-Solutions/ha-addons/issues/556)) ([98df927](https://github.com/BroTEK-Solutions/ha-addons/commit/98df9270be48c0fae8ffa8bb438a92f4f6ce976d))
* report hardware sensor driver problems over optional MQTT ([#545](https://github.com/BroTEK-Solutions/ha-addons/issues/545)) ([270da07](https://github.com/BroTEK-Solutions/ha-addons/commit/270da0740669c79ddf9d349e17de057fa9fcf9c6))

## [0.1.1](https://github.com/BroTEK-Solutions/ha-addons/compare/smartctl-exporter-v0.1.0...smartctl-exporter-v0.1.1) (2026-12-25)


### Bug Fixes

* preserve 30s s6 restart backoff across companion services ([#493](https://github.com/BroTEK-Solutions/ha-addons/issues/493)) ([b4cf7e9](https://github.com/BroTEK-Solutions/ha-addons/commit/b4cf7e9cfe1da3a46e7e27fca23672a93028b0e9))

## 0.1.0 (2026-12-19)


### Features

* **smartctl_exporter:** add S.M.A.R.T. disk health exporter App ([#426](https://github.com/BroTEK-Solutions/ha-addons/issues/426)) ([d24d34b](https://github.com/BroTEK-Solutions/ha-addons/commit/d24d34b7cbfbcdc1fe2d74eb5b8c8d004c628260))
