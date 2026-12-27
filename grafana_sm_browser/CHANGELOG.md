# Changelog

## [1.5.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.4.1...grafana-sm-browser-v1.5.0) (2026-12-27)


### Features

* report hardware sensor driver problems over optional MQTT ([#545](https://github.com/BroTEK-Solutions/ha-addons/issues/545)) ([270da07](https://github.com/BroTEK-Solutions/ha-addons/commit/270da0740669c79ddf9d349e17de057fa9fcf9c6))


### Bug Fixes

* distinguish the two Synthetic Monitoring probe variants ([#540](https://github.com/BroTEK-Solutions/ha-addons/issues/540)) ([4a51591](https://github.com/BroTEK-Solutions/ha-addons/commit/4a51591a622fd3fed8231963253944e0a07cc635))

## [1.4.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.4.0...grafana-sm-browser-v1.4.1) (2026-12-25)


### Bug Fixes

* **grafana-sm:** support tcp, scripted, and grpc check types on status page ([#490](https://github.com/BroTEK-Solutions/ha-addons/issues/490)) ([d82986f](https://github.com/BroTEK-Solutions/ha-addons/commit/d82986f9631cb178616295206f1caea1467f7025))
* **ui:** add document language, table header scope, and status live regions ([#495](https://github.com/BroTEK-Solutions/ha-addons/issues/495)) ([9540748](https://github.com/BroTEK-Solutions/ha-addons/commit/9540748f13d9d712a92ae653c6ed17502424d8e8))

## [1.4.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.3.2...grafana-sm-browser-v1.4.0) (2026-12-20)


### Features

* **smartctl_exporter:** add S.M.A.R.T. disk health exporter App ([#426](https://github.com/BroTEK-Solutions/ha-addons/issues/426)) ([d24d34b](https://github.com/BroTEK-Solutions/ha-addons/commit/d24d34b7cbfbcdc1fe2d74eb5b8c8d004c628260))


### Bug Fixes

* **deps:** bump golang.org/x/net to v0.65.0 in shared/reporter ([#417](https://github.com/BroTEK-Solutions/ha-addons/issues/417)) ([4f493cd](https://github.com/BroTEK-Solutions/ha-addons/commit/4f493cd43f890f9072341db3eef70dd4d9b2a258))
* **reporter:** publish retained offline before disconnecting on orderly shutdown ([#424](https://github.com/BroTEK-Solutions/ha-addons/issues/424)) ([79817f2](https://github.com/BroTEK-Solutions/ha-addons/commit/79817f2c0104147a1e96a53fcba33b57c6cfda17))

## [1.3.2](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.3.1...grafana-sm-browser-v1.3.2) (2026-12-15)


### Bug Fixes

* **deps:** build with Go 1.27.5 for GO-2026-7052/7051/7038 ([#379](https://github.com/BroTEK-Solutions/ha-addons/issues/379)) ([b575a30](https://github.com/BroTEK-Solutions/ha-addons/commit/b575a30fbe80ac9d5b4ae80dc484be2adc903c60))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.73.0 ([#388](https://github.com/BroTEK-Solutions/ha-addons/issues/388)) ([3e4ede4](https://github.com/BroTEK-Solutions/ha-addons/commit/3e4ede4b598725e34bf5c1c86c395c1f99467e9b))

## [1.3.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.3.0...grafana-sm-browser-v1.3.1) (2026-12-09)


### Bug Fixes

* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.71.0 ([#241](https://github.com/BroTEK-Solutions/ha-addons/issues/241)) ([9ea3a15](https://github.com/BroTEK-Solutions/ha-addons/commit/9ea3a1540b7c71c8e2e2af6207dc1bc2280887d2))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.71.1 ([#267](https://github.com/BroTEK-Solutions/ha-addons/issues/267)) ([031784c](https://github.com/BroTEK-Solutions/ha-addons/commit/031784c0cd95c132378e0da2eeb5a8b4d8f1d9eb))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.72.0 ([#307](https://github.com/BroTEK-Solutions/ha-addons/issues/307)) ([6a213bb](https://github.com/BroTEK-Solutions/ha-addons/commit/6a213bb7aefb7d9e746fc637a5f0d107b0fd64d8))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.72.1 ([#340](https://github.com/BroTEK-Solutions/ha-addons/issues/340)) ([b764afb](https://github.com/BroTEK-Solutions/ha-addons/commit/b764afbdd79b00752b5edbfb3343b3c349bf9008))
* **deps:** update module github.com/eclipse/paho.golang to v0.24.0 ([#343](https://github.com/BroTEK-Solutions/ha-addons/issues/343)) ([3e6abe1](https://github.com/BroTEK-Solutions/ha-addons/commit/3e6abe1ca78a40a6d88d24f57c47e5e67083072e))

## [1.3.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.2.2...grafana-sm-browser-v1.3.0) (2026-11-06)


### Features

* make MQTT health reporting configurable and correct sensor states ([#169](https://github.com/BroTEK-Solutions/ha-addons/issues/169)) ([22adf83](https://github.com/BroTEK-Solutions/ha-addons/commit/22adf8387d3b45718f97210c5a92b8f45511b470))


### Bug Fixes

* confine PDC and make companion diagnostics reliable ([#172](https://github.com/BroTEK-Solutions/ha-addons/issues/172)) ([502c230](https://github.com/BroTEK-Solutions/ha-addons/commit/502c2305dba78e4a2539530c4cc2b2e720c1afe0))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.69.0 ([#167](https://github.com/BroTEK-Solutions/ha-addons/issues/167)) ([ebe5de0](https://github.com/BroTEK-Solutions/ha-addons/commit/ebe5de0cb9d1e87e400d95357c486ff4ef4deb12))
* recover MQTT health reporting and reject overflowing ports ([#173](https://github.com/BroTEK-Solutions/ha-addons/issues/173)) ([2b201d7](https://github.com/BroTEK-Solutions/ha-addons/commit/2b201d72eddad998d56557b9c9926b765013fb5b))

## [1.2.2](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.2.1...grafana-sm-browser-v1.2.2) (2026-11-01)


### Bug Fixes

* **deps:** build every App with Go 1.27.3 ([#150](https://github.com/BroTEK-Solutions/ha-addons/issues/150)) ([418bc28](https://github.com/BroTEK-Solutions/ha-addons/commit/418bc28e10882cdd59cea375b86383d28e713f04))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.65.0 ([#114](https://github.com/BroTEK-Solutions/ha-addons/issues/114)) ([7118200](https://github.com/BroTEK-Solutions/ha-addons/commit/71182006f4a5326c0a9cef628d60c9e70fb4105f))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.66.0 ([#120](https://github.com/BroTEK-Solutions/ha-addons/issues/120)) ([0bc978a](https://github.com/BroTEK-Solutions/ha-addons/commit/0bc978a85a0ce8574e3b3011add595167267b18d))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.66.1 ([#129](https://github.com/BroTEK-Solutions/ha-addons/issues/129)) ([186d2a5](https://github.com/BroTEK-Solutions/ha-addons/commit/186d2a5ea1f7e5f81bd63490f258293eb906226a))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.67.0 ([#148](https://github.com/BroTEK-Solutions/ha-addons/issues/148)) ([f1743d2](https://github.com/BroTEK-Solutions/ha-addons/commit/f1743d27b502a2134168603a4195396f2cb9db6d))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.68.0 ([#151](https://github.com/BroTEK-Solutions/ha-addons/issues/151)) ([f6629d0](https://github.com/BroTEK-Solutions/ha-addons/commit/f6629d022a808fbd755d02dc2eddd1c139003e0a))

## [1.2.1](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.2.0...grafana-sm-browser-v1.2.1) (2026-08-29)


### Bug Fixes

* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.64.2 ([#82](https://github.com/BroTEK-Solutions/ha-addons/issues/82)) ([6a605d7](https://github.com/BroTEK-Solutions/ha-addons/commit/6a605d783e2da8cca3444e4fe7839fb20a140aca))

## [1.2.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.1.0...grafana-sm-browser-v1.2.0) (2026-08-20)


### Features

* publish App health over MQTT and add ingress status pages ([999b229](https://github.com/BroTEK-Solutions/ha-addons/commit/999b229f7d8d1e323a3272c426ec22d0dcec2c49))


### Bug Fixes

* **ci:** preserve generated config formatting in releases ([8336801](https://github.com/BroTEK-Solutions/ha-addons/commit/833680149f04767bfb1c781fbd90aaf29891c05f))
* **deps:** update grafana/synthetic-monitoring-agent docker tag to v0.63.0 ([#52](https://github.com/BroTEK-Solutions/ha-addons/issues/52)) ([a339e34](https://github.com/BroTEK-Solutions/ha-addons/commit/a339e34c6ff1f4dd7b5ab46c28ef3679bc8639f6))

## [1.1.0](https://github.com/BroTEK-Solutions/ha-addons/compare/grafana-sm-browser-v1.0.0...grafana-sm-browser-v1.1.0) (2026-08-01)


### Features

* add Grafana Synthetic Monitoring private probe Apps ([762fae2](https://github.com/BroTEK-Solutions/ha-addons/commit/762fae2e21088db989a5faf71c21003dfa95bb78))
* add Grafana Synthetic Monitoring probes ([5349452](https://github.com/BroTEK-Solutions/ha-addons/commit/53494527d519dbbc99dd17fa5bd525317b75e64d))


### Bug Fixes

* read Supervisor options before dropping Synthetic Monitoring privileges ([01fba9b](https://github.com/BroTEK-Solutions/ha-addons/commit/01fba9b2dbedd95d0dde5a464b6e3541fc1a0753))
* read Supervisor probe options before dropping privileges ([825e5c3](https://github.com/BroTEK-Solutions/ha-addons/commit/825e5c3c59576b2765c71327970c7d6c8cc94cbb))

## 1.0.0

Initial release of Grafana Synthetic Monitoring Probe with Browser Checks.

- Runs Grafana Synthetic Monitoring Agent as a non-root Home Assistant App.
- Keeps the probe token out of the process argument list.
- Supports private probe registration, ICMP, k6, ad hoc, and traceroute checks.
- Uses Grafana's pinned multi-architecture upstream image for `amd64` and `aarch64`.
