# Changelog

## [1.5.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.5.0...grafana-pdc-v1.5.1) (2026-12-30)


### Bug Fixes

* **deps:** update ghcr.io/home-assistant/base docker tag to v3.25 ([#592](https://github.com/BroTEK-Solutions/ha-addons/issues/592)) ([aed7c02](https://github.com/BroTEK-Solutions/ha-addons/commit/aed7c02fe60dfeaab0a126471d21ff8684ca700b))

## [1.5.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.4.1...grafana-pdc-v1.5.0) (2026-12-27)


### Features

* report hardware sensor driver problems over optional MQTT ([#545](https://github.com/BroTEK-Solutions/ha-addons/issues/545)) ([270da07](https://github.com/BroTEK-Solutions/ha-addons/commit/270da0740669c79ddf9d349e17de057fa9fcf9c6))
* show separate connection checks on the PDC status page ([#558](https://github.com/BroTEK-Solutions/ha-addons/issues/558)) ([a8f04e2](https://github.com/BroTEK-Solutions/ha-addons/commit/a8f04e24fd5b0732c2bb00ced68ec797dbab31c3))

## [1.4.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.4.0...grafana-pdc-v1.4.1) (2026-12-25)


### Bug Fixes

* preserve 30s s6 restart backoff across companion services ([#493](https://github.com/BroTEK-Solutions/ha-addons/issues/493)) ([b4cf7e9](https://github.com/BroTEK-Solutions/ha-addons/commit/b4cf7e9cfe1da3a46e7e27fca23672a93028b0e9))
* **ui:** add document language, table header scope, and status live regions ([#495](https://github.com/BroTEK-Solutions/ha-addons/issues/495)) ([9540748](https://github.com/BroTEK-Solutions/ha-addons/commit/9540748f13d9d712a92ae653c6ed17502424d8e8))

## [1.4.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.3.2...grafana-pdc-v1.4.0) (2026-12-20)


### Features

* **smartctl_exporter:** add S.M.A.R.T. disk health exporter App ([#426](https://github.com/BroTEK-Solutions/ha-addons/issues/426)) ([d24d34b](https://github.com/BroTEK-Solutions/ha-addons/commit/d24d34b7cbfbcdc1fe2d74eb5b8c8d004c628260))


### Bug Fixes

* **deps:** bump golang.org/x/net to v0.65.0 in shared/reporter ([#417](https://github.com/BroTEK-Solutions/ha-addons/issues/417)) ([4f493cd](https://github.com/BroTEK-Solutions/ha-addons/commit/4f493cd43f890f9072341db3eef70dd4d9b2a258))
* **reporter:** publish retained offline before disconnecting on orderly shutdown ([#424](https://github.com/BroTEK-Solutions/ha-addons/issues/424)) ([79817f2](https://github.com/BroTEK-Solutions/ha-addons/commit/79817f2c0104147a1e96a53fcba33b57c6cfda17))

## [1.3.2](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.3.1...grafana-pdc-v1.3.2) (2026-12-15)


### Bug Fixes

* **deps:** build with Go 1.27.5 for GO-2026-7052/7051/7038 ([#379](https://github.com/BroTEK-Solutions/ha-addons/issues/379)) ([b575a30](https://github.com/BroTEK-Solutions/ha-addons/commit/b575a30fbe80ac9d5b4ae80dc484be2adc903c60))
* **deps:** update grafana/pdc-agent docker tag to v0.0.70 ([#367](https://github.com/BroTEK-Solutions/ha-addons/issues/367)) ([3ffa5c3](https://github.com/BroTEK-Solutions/ha-addons/commit/3ffa5c3b80f7c7e8dd2c4d706e9d868d7f0a1a40))
* **deps:** update grafana/pdc-agent docker tag to v0.0.72 ([#377](https://github.com/BroTEK-Solutions/ha-addons/issues/377)) ([cd3da05](https://github.com/BroTEK-Solutions/ha-addons/commit/cd3da058e80eafc0c531b3a04dcaf8030520fed0))

## [1.3.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.3.0...grafana-pdc-v1.3.1) (2026-12-09)


### Bug Fixes

* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 5021aac ([#285](https://github.com/BroTEK-Solutions/ha-addons/issues/285)) ([16d3476](https://github.com/BroTEK-Solutions/ha-addons/commit/16d347661e13ff15e97a387bcebfb6c29124db53))
* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 5842248 ([#230](https://github.com/BroTEK-Solutions/ha-addons/issues/230)) ([f053761](https://github.com/BroTEK-Solutions/ha-addons/commit/f05376133c2b3cb52bfb53c28b50b31a48afae5a))
* **deps:** update grafana/pdc-agent docker tag to v0.0.69 ([#234](https://github.com/BroTEK-Solutions/ha-addons/issues/234)) ([c426269](https://github.com/BroTEK-Solutions/ha-addons/commit/c4262690c019828f520044d41100efc423e520c0))
* **deps:** update module github.com/eclipse/paho.golang to v0.24.0 ([#343](https://github.com/BroTEK-Solutions/ha-addons/issues/343)) ([3e6abe1](https://github.com/BroTEK-Solutions/ha-addons/commit/3e6abe1ca78a40a6d88d24f57c47e5e67083072e))

## [1.3.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.2.3...grafana-pdc-v1.3.0) (2026-11-06)


### Features

* make MQTT health reporting configurable and correct sensor states ([#169](https://github.com/BroTEK-Solutions/ha-addons/issues/169)) ([22adf83](https://github.com/BroTEK-Solutions/ha-addons/commit/22adf8387d3b45718f97210c5a92b8f45511b470))


### Bug Fixes

* confine PDC and make companion diagnostics reliable ([#172](https://github.com/BroTEK-Solutions/ha-addons/issues/172)) ([502c230](https://github.com/BroTEK-Solutions/ha-addons/commit/502c2305dba78e4a2539530c4cc2b2e720c1afe0))
* recover MQTT health reporting and reject overflowing ports ([#173](https://github.com/BroTEK-Solutions/ha-addons/issues/173)) ([2b201d7](https://github.com/BroTEK-Solutions/ha-addons/commit/2b201d72eddad998d56557b9c9926b765013fb5b))

## [1.2.3](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.2.2...grafana-pdc-v1.2.3) (2026-11-01)


### Bug Fixes

* **alloy:** repair s6 startup and migrate PDC user bundle ([#163](https://github.com/BroTEK-Solutions/ha-addons/issues/163)) ([b5fe628](https://github.com/BroTEK-Solutions/ha-addons/commit/b5fe628baf5da748bc288a1239f95dc5853d5389))

## [1.2.2](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.2.1...grafana-pdc-v1.2.2) (2026-11-01)


### Bug Fixes

* **deps:** build every App with Go 1.27.3 ([#150](https://github.com/BroTEK-Solutions/ha-addons/issues/150)) ([418bc28](https://github.com/BroTEK-Solutions/ha-addons/commit/418bc28e10882cdd59cea375b86383d28e713f04))
* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 8800161 ([#155](https://github.com/BroTEK-Solutions/ha-addons/issues/155)) ([84d5710](https://github.com/BroTEK-Solutions/ha-addons/commit/84d57101d6c942daa4fea4c999d72e553a0801b3))
* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 89f3a85 ([#153](https://github.com/BroTEK-Solutions/ha-addons/issues/153)) ([41386e8](https://github.com/BroTEK-Solutions/ha-addons/commit/41386e8bfdb390c34515378a766171ae7f39de70))
* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 8fde417 ([#131](https://github.com/BroTEK-Solutions/ha-addons/issues/131)) ([b85f6d1](https://github.com/BroTEK-Solutions/ha-addons/commit/b85f6d11da8187c9a28a3a9b0d1fc38b78644a5d))
* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 992dc6a ([#147](https://github.com/BroTEK-Solutions/ha-addons/issues/147)) ([475d855](https://github.com/BroTEK-Solutions/ha-addons/commit/475d85560d3a6e49df4e60a8285db095d6e2965f))
* **deps:** update grafana/pdc-agent docker tag to v0.0.64 ([#112](https://github.com/BroTEK-Solutions/ha-addons/issues/112)) ([f211d83](https://github.com/BroTEK-Solutions/ha-addons/commit/f211d838c3baf403bff3a7add44fb7ce68cb0838))
* **deps:** update grafana/pdc-agent docker tag to v0.0.65 ([#118](https://github.com/BroTEK-Solutions/ha-addons/issues/118)) ([151386c](https://github.com/BroTEK-Solutions/ha-addons/commit/151386c8cbef88834202df8e5b854bad8f633ae3))
* **deps:** update grafana/pdc-agent docker tag to v0.0.66 ([#125](https://github.com/BroTEK-Solutions/ha-addons/issues/125)) ([b33ce40](https://github.com/BroTEK-Solutions/ha-addons/commit/b33ce40df4b6c4d6f6ac023289ee6fa23b82cb98))
* **deps:** update grafana/pdc-agent docker tag to v0.0.67 ([#141](https://github.com/BroTEK-Solutions/ha-addons/issues/141)) ([2e99714](https://github.com/BroTEK-Solutions/ha-addons/commit/2e997146f6a68aaa54f0213d87207dc600231104))

## [1.2.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.2.0...grafana-pdc-v1.2.1) (2026-08-30)


### Performance Improvements

* **ci:** cut the two slowest lanes and cache Go builds ([#104](https://github.com/BroTEK-Solutions/ha-addons/issues/104)) ([b47dad4](https://github.com/BroTEK-Solutions/ha-addons/commit/b47dad433df20a77b0ad8d072a856cd88f3cd583))

## [1.2.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.1.1...grafana-pdc-v1.2.0) (2026-08-20)


### Features

* publish App health over MQTT and add ingress status pages ([999b229](https://github.com/BroTEK-Solutions/ha-addons/commit/999b229f7d8d1e323a3272c426ec22d0dcec2c49))


### Bug Fixes

* **deps:** update ghcr.io/home-assistant/base:3.24 docker digest to 93ef607 ([#67](https://github.com/BroTEK-Solutions/ha-addons/issues/67)) ([966280c](https://github.com/BroTEK-Solutions/ha-addons/commit/966280c44631bd087923ca0bb1b3b5d37f35d7fb))

## [1.1.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.1.0...grafana-pdc-v1.1.1) (2026-08-01)


### Bug Fixes

* load PDC configuration translations ([f179a6c](https://github.com/BroTEK-Solutions/ha-addons/commit/f179a6c4e1328b353bd7e4f896b6d52ac32aa69b))
* load PDC configuration translations ([f44b776](https://github.com/BroTEK-Solutions/ha-addons/commit/f44b776f9f69f3d2b9379a040ac274293282b36f))

## [1.1.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.0.4...grafana-pdc-v1.1.0) (2026-08-01)


### Features

* improve Alloy and PDC configuration UX ([c210c9c](https://github.com/BroTEK-Solutions/ha-addons/commit/c210c9c25de7551d02e55a38685f1b9bfc932eea))
* improve Alloy and PDC configuration UX ([2890008](https://github.com/BroTEK-Solutions/ha-addons/commit/289000840ad756e7a1e60f0bc5a89873bef3fc4f))

## [1.0.4](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.0.3...grafana-pdc-v1.0.4) (2026-08-01)


### Bug Fixes

* **grafana_pdc:** allow clean process lifecycle ([c5081d8](https://github.com/BroTEK-Solutions/ha-addons/commit/c5081d8768fca70cc624c5931a5aa38625535ede))

## [1.0.3](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.0.2...grafana-pdc-v1.0.3) (2026-08-01)


### Bug Fixes

* **grafana_pdc:** permit read-only process metrics ([c2874d6](https://github.com/BroTEK-Solutions/ha-addons/commit/c2874d62c044226c9b3de56b802f22459f88ab65))

## [1.0.2](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.0.1...grafana-pdc-v1.0.2) (2026-08-01)


### Bug Fixes

* **deps:** update ghcr.io/home-assistant/base docker tag to v3.24 ([#10](https://github.com/BroTEK-Solutions/ha-addons/issues/10)) ([eae17c8](https://github.com/BroTEK-Solutions/ha-addons/commit/eae17c8fccfd0025fdc3bd9290a7aa86c1c1c88b))
* **grafana_pdc:** allow executable memory mappings ([15a7570](https://github.com/BroTEK-Solutions/ha-addons/commit/15a75706a83bdc055a5b8438e5debf6fb2baa068))

## [1.0.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-pdc-v1.0.0...grafana-pdc-v1.0.1) (2026-08-01)


### Bug Fixes

* **deps:** update grafana/pdc-agent docker tag to v0.0.63 ([#6](https://github.com/BroTEK-Solutions/ha-addons/issues/6)) ([2554b1c](https://github.com/BroTEK-Solutions/ha-addons/commit/2554b1c55f41da3355870b54824b309db7ec8887))
* **grafana_pdc:** initialise SSH permissions without fowner ([d975ec8](https://github.com/BroTEK-Solutions/ha-addons/commit/d975ec8964da9e38db6d19ce7e0ad3f0c6152860))
* unblock automated dependency releases ([11d0ed1](https://github.com/BroTEK-Solutions/ha-addons/commit/11d0ed16c265b0dbec902de90178e0dd435924a0))

## 1.0.0

Initial release of the Grafana Private Data Source Connect Home Assistant App.

- Runs the Grafana PDC agent as an outbound reverse tunnel to Grafana Cloud.
- Supports optional destination restrictions, persistent SSH identity material, and Prometheus
  metrics on the internal App network.
- Documents Home Assistant networking, PDC endpoint configuration, operational recovery, and
  security boundaries.
- Stops the App after an unexpected terminating signal instead of treating every signal as an
  intentional shutdown and silently restarting the PDC agent. SIGTERM remains a clean stop.
- Permits the outer AppArmor profile to make the IPv4 loopback connection used by the container
  health check; the PDC service continues to run under its separate constrained profile.
