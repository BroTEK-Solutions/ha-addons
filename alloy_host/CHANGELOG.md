# Changelog

## [1.5.0](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.4.0...alloy-host-v1.5.0) (2026-12-30)


### Features

* offer a bounded Alloy support download through ingress ([#597](https://github.com/BroTEK-Solutions/ha-addons/issues/597)) ([0893bea](https://github.com/BroTEK-Solutions/ha-addons/commit/0893bea4c5f19d088a03aa6751b5cacbc89b4ee0))


### Bug Fixes

* **alloy:** keep recovery locked until the pending request finishes ([#607](https://github.com/BroTEK-Solutions/ha-addons/issues/607)) ([80684ee](https://github.com/BroTEK-Solutions/ha-addons/commit/80684ee5127b51739e35461aa3f459e451cb7ddd))
* **alloy:** refresh status after applying and preserve keyboard focus ([#594](https://github.com/BroTEK-Solutions/ha-addons/issues/594)) ([6800b5b](https://github.com/BroTEK-Solutions/ha-addons/commit/6800b5b69b896a7a1f10cb83b72b08fd1e3d9ce3))
* **deps:** update ghcr.io/home-assistant/base-debian:bookworm docker digest to d2470c1 ([#590](https://github.com/BroTEK-Solutions/ha-addons/issues/590)) ([daaf2be](https://github.com/BroTEK-Solutions/ha-addons/commit/daaf2be7c5b05d41ac250b225cba5353cd69e10d))

## [1.4.0](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.3.0...alloy-host-v1.4.0) (2026-12-27)


### Features

* **alloy:** preview configuration and reload compatible changes ([#539](https://github.com/BroTEK-Solutions/ha-addons/issues/539)) ([72ee347](https://github.com/BroTEK-Solutions/ha-addons/commit/72ee34770b621061b3adb03c016292f7a2c41a0f))
* **alloy:** show component health and check configured destinations ([#536](https://github.com/BroTEK-Solutions/ha-addons/issues/536)) ([9248840](https://github.com/BroTEK-Solutions/ha-addons/commit/9248840f5051b83ec3da8a3b6f66bf19bbb2912d))
* report hardware sensor driver problems over optional MQTT ([#545](https://github.com/BroTEK-Solutions/ha-addons/issues/545)) ([270da07](https://github.com/BroTEK-Solutions/ha-addons/commit/270da0740669c79ddf9d349e17de057fa9fcf9c6))


### Bug Fixes

* **alloy:** classify connection test timeouts distinctly and expand coverage ([#565](https://github.com/BroTEK-Solutions/ha-addons/issues/565)) ([adc8ea8](https://github.com/BroTEK-Solutions/ha-addons/commit/adc8ea8b5b59a752411554069fe49e15b02a7e7b))
* **alloy:** keep settings and restart navigation predictable ([#529](https://github.com/BroTEK-Solutions/ha-addons/issues/529)) ([b94b562](https://github.com/BroTEK-Solutions/ha-addons/commit/b94b562b5c9718d5cdcff8144e8df8d2691bc838))
* preserve Alloy streaming and navigation through ingress ([#548](https://github.com/BroTEK-Solutions/ha-addons/issues/548)) ([3946988](https://github.com/BroTEK-Solutions/ha-addons/commit/394698828d53691a04ac49ddf3a0e3c1178b0a89))

## [1.3.0](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.2.0...alloy-host-v1.3.0) (2026-12-25)


### Features

* **alloy:** add live debugging setting to generated Alloy configuration ([#504](https://github.com/BroTEK-Solutions/ha-addons/issues/504)) ([ca984ed](https://github.com/BroTEK-Solutions/ha-addons/commit/ca984edfb0e26d94ec2cea54a9b677da5c7bd196))
* **alloy:** add missing signal toggles and reopen button to Fleet starter wizard ([#503](https://github.com/BroTEK-Solutions/ha-addons/issues/503)) ([2f8870e](https://github.com/BroTEK-Solutions/ha-addons/commit/2f8870e257a2f91853172a3b760b1f2bc6edbc7b))


### Bug Fixes

* **alloy:** improve form semantics, WCAG AA contrast, and sticky bar focus clearance ([#505](https://github.com/BroTEK-Solutions/ha-addons/issues/505)) ([bdf4ebc](https://github.com/BroTEK-Solutions/ha-addons/commit/bdf4ebc835d9a5941ef822a192d4ed399448ca5d))
* **alloy:** migrate ingress reverse proxy from Director to Rewrite ([#498](https://github.com/BroTEK-Solutions/ha-addons/issues/498)) ([ed1b268](https://github.com/BroTEK-Solutions/ha-addons/commit/ed1b268dcfe9055b2b7211fb13b8fe8548c385b9))
* **alloy:** move keyboard focus to step heading on user-driven wizard transitions ([#502](https://github.com/BroTEK-Solutions/ha-addons/issues/502)) ([839eaa7](https://github.com/BroTEK-Solutions/ha-addons/commit/839eaa79205d7646826cada198cba5f66318ddd9))
* **alloy:** preserve save confirmation, restart pending notice, and reconnect polling in UI ([#500](https://github.com/BroTEK-Solutions/ha-addons/issues/500)) ([8317fc1](https://github.com/BroTEK-Solutions/ha-addons/commit/8317fc197a8be65bbe1b213cb136e3145629691e))
* **alloy:** reject Local mode saves that would send no telemetry ([#494](https://github.com/BroTEK-Solutions/ha-addons/issues/494)) ([d6da5e6](https://github.com/BroTEK-Solutions/ha-addons/commit/d6da5e6fc3a3c9b42efa25abdbf31610f5618c4f))
* **alloy:** scroll and focus validation errors and align error wording with form labels ([#501](https://github.com/BroTEK-Solutions/ha-addons/issues/501)) ([be7d1a4](https://github.com/BroTEK-Solutions/ha-addons/commit/be7d1a493d4757c2082b3b481a0ce836ac34eb5e))
* **alloy:** throttle crash-loop restarts with a 30s backoff ([#491](https://github.com/BroTEK-Solutions/ha-addons/issues/491)) ([85ce17a](https://github.com/BroTEK-Solutions/ha-addons/commit/85ce17a413270461ef8236d7a2aaa2ffe3a74bc9))
* preserve 30s s6 restart backoff across companion services ([#493](https://github.com/BroTEK-Solutions/ha-addons/issues/493)) ([b4cf7e9](https://github.com/BroTEK-Solutions/ha-addons/commit/b4cf7e9cfe1da3a46e7e27fca23672a93028b0e9))

## [1.2.0](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.1.1...alloy-host-v1.2.0) (2026-12-20)


### Features

* **alloy:** scrape smartctl_exporter App from local and Fleet pipelines ([#427](https://github.com/BroTEK-Solutions/ha-addons/issues/427)) ([b3a7b8c](https://github.com/BroTEK-Solutions/ha-addons/commit/b3a7b8cb84cd073428d3a37cb3ac38702efa21b0))
* **smartctl_exporter:** add S.M.A.R.T. disk health exporter App ([#426](https://github.com/BroTEK-Solutions/ha-addons/issues/426)) ([d24d34b](https://github.com/BroTEK-Solutions/ha-addons/commit/d24d34b7cbfbcdc1fe2d74eb5b8c8d004c628260))


### Bug Fixes

* **alloy:** disable unavailable rapl collector and document HAOS hardware sensors ([#419](https://github.com/BroTEK-Solutions/ha-addons/issues/419)) ([5a88a00](https://github.com/BroTEK-Solutions/ha-addons/commit/5a88a009218784d413a5a2cbebb2a02cbfdfcfba))
* **deps:** bump golang.org/x/net to v0.65.0 in shared/reporter ([#417](https://github.com/BroTEK-Solutions/ha-addons/issues/417)) ([4f493cd](https://github.com/BroTEK-Solutions/ha-addons/commit/4f493cd43f890f9072341db3eef70dd4d9b2a258))
* **reporter:** publish retained offline before disconnecting on orderly shutdown ([#424](https://github.com/BroTEK-Solutions/ha-addons/issues/424)) ([79817f2](https://github.com/BroTEK-Solutions/ha-addons/commit/79817f2c0104147a1e96a53fcba33b57c6cfda17))

## [1.1.1](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.1.0...alloy-host-v1.1.1) (2026-12-15)


### Bug Fixes

* **deps:** build with Go 1.27.5 for GO-2026-7052/7051/7038 ([#379](https://github.com/BroTEK-Solutions/ha-addons/issues/379)) ([b575a30](https://github.com/BroTEK-Solutions/ha-addons/commit/b575a30fbe80ac9d5b4ae80dc484be2adc903c60))
* **deps:** update dependency grafana/alloy to v1.22.1 ([#372](https://github.com/BroTEK-Solutions/ha-addons/issues/372)) ([882b3d7](https://github.com/BroTEK-Solutions/ha-addons/commit/882b3d794c25104becb04044e1d7a41caf32114c))
* **deps:** update dependency grafana/alloy to v1.23.0 ([#387](https://github.com/BroTEK-Solutions/ha-addons/issues/387)) ([673a48b](https://github.com/BroTEK-Solutions/ha-addons/commit/673a48b7d0cf4ac8e88cda1140fd2c4b735ba1fb))

## [1.1.0](https://github.com/BroTEK-Solutions/ha-addons/compare/alloy-host-v1.0.0...alloy-host-v1.1.0) (2026-12-09)


### Features

* **alloy-host:** add a Grafana Alloy App variant that can see host processes ([#218](https://github.com/BroTEK-Solutions/ha-addons/issues/218)) ([c130063](https://github.com/BroTEK-Solutions/ha-addons/commit/c130063347df5d129d55d4ae068c0cb7a1939a63))

## Changelog
