# Changelog

## [0.5.1](https://github.com/TheGeeKing/FileGot/compare/v0.5.0...v0.5.1) (2026-12-14)


### Bug Fixes

* **matcher:** keep different shows in one folder apart ([337a4f0](https://github.com/TheGeeKing/FileGot/commit/337a4f08d2e17787a8d5b670c07f666eea9b2ac8))
* **media:** accept imdb ids that start with a zero ([a4698fd](https://github.com/TheGeeKing/FileGot/commit/a4698fd57477edd6b9d71953569740d88eaaa043))
* **media:** drop empty brackets when a year is missing ([1fb28ab](https://github.com/TheGeeKing/FileGot/commit/1fb28ab3370863958ee7c59ab36f81d2278bcfc5))
* **mediainfo:** read durations as seconds ([4580798](https://github.com/TheGeeKing/FileGot/commit/458079808af8cdc0406c75f96e35b6ce3e23fb3c))
* **media:** parse episode numbers with four digits ([568d005](https://github.com/TheGeeKing/FileGot/commit/568d00527b0ec005429909fb44dc2537684655c7))
* **media:** read years that belong to a title ([e18c58e](https://github.com/TheGeeKing/FileGot/commit/e18c58ecd408815ced06c89b88132daebc035482))
* **media:** recognize S01E01-02 as several episodes ([377277a](https://github.com/TheGeeKing/FileGot/commit/377277ae963c5b0fd3442cbfafaeed26019ea7e3))
* **metadata:** skip the season when series info is off ([ce41d1c](https://github.com/TheGeeKing/FileGot/commit/ce41d1c26d20dd5bfda11fd92aa4163175211ebb))
* **rename:** apply changes that only differ in case ([d26a15d](https://github.com/TheGeeKing/FileGot/commit/d26a15d26121050667935f7e1ab2783f74d51b05))
* **rename:** keep an interrupted rename recoverable ([763608d](https://github.com/TheGeeKing/FileGot/commit/763608d748b3737ed59b8d7a642c55928488c48d))
* **rename:** restore the right files when a rename shifts names ([92b140b](https://github.com/TheGeeKing/FileGot/commit/92b140bbbd2903823328b0097d8593b8bbf1bca2))
* **ui:** apply saved naming settings to every matched row ([d2038a2](https://github.com/TheGeeKing/FileGot/commit/d2038a21c3c0a68bc27c95ff693fe5fa42260f18))
* **ui:** keep files added while an operation runs ([b151d69](https://github.com/TheGeeKing/FileGot/commit/b151d6996fac9e802a25da925e6e9fce14153431))
* **ui:** keep rows visible when a scrolled list shrinks ([#52](https://github.com/TheGeeKing/FileGot/issues/52)) ([8913567](https://github.com/TheGeeKing/FileGot/commit/8913567dae86f168e6c4b51a1a9a8d07190697f8))
* **ui:** keep the metadata of imported episodes ([3170f68](https://github.com/TheGeeKing/FileGot/commit/3170f685e847c42d57e06cbfb59152a8d3e33239))
* **ui:** trust an explicit season and episode when pairing ([344069b](https://github.com/TheGeeKing/FileGot/commit/344069b13014d04903bc64be619aa17ec2987e6f))

## [0.5.0](https://github.com/TheGeeKing/FileGot/compare/v0.4.0...v0.5.0) (2026-12-12)


### Features

* in-app updates from signed GitHub releases ([#49](https://github.com/TheGeeKing/FileGot/issues/49)) ([9a380d9](https://github.com/TheGeeKing/FileGot/commit/9a380d9b4055ec8d44af9b89e6b6e42bad70d61a))


### Bug Fixes

* **rename:** avoid hidden attribute on SMB shares ([d1ea7a3](https://github.com/TheGeeKing/FileGot/commit/d1ea7a3e9801ffad4e22cadcf2a34744fd8ad06b))

## [0.4.0](https://github.com/TheGeeKing/FileGot/compare/v0.3.1...v0.4.0) (2026-10-25)


### Features

* **ui:** add bulk episode alignment ([af6adfe](https://github.com/TheGeeKing/FileGot/commit/af6adfe06a61d575adcfb52f6828253e496df723))


### Bug Fixes

* **media:** recognize vof as a language tag ([95761d8](https://github.com/TheGeeKing/FileGot/commit/95761d859ee84ce345878d8f869f3b634534c5cf))

## [0.3.1](https://github.com/TheGeeKing/FileGot/compare/v0.3.0...v0.3.1) (2026-09-23)


### Bug Fixes

* **ui:** make episode pairing fixtures portable ([9098d46](https://github.com/TheGeeKing/FileGot/commit/9098d46167f551130f469acfa0f01c9dd5c7d4e2))

## [0.3.0](https://github.com/TheGeeKing/FileGot/compare/v0.2.0...v0.3.0) (2026-09-23)


### Features

* **episodes:** map show-wide numbers to canonical placement ([fc7944f](https://github.com/TheGeeKing/FileGot/commit/fc7944f175124e34690bb1b7c0c688c8c5cfa85d)), closes [#42](https://github.com/TheGeeKing/FileGot/issues/42)
* **ui:** add conservative episode pairing fallbacks ([433f9e7](https://github.com/TheGeeKing/FileGot/commit/433f9e7c9b6d35993454b0813c7540fd85047b33)), closes [#39](https://github.com/TheGeeKing/FileGot/issues/39)
* **ui:** streamline show import workflow ([cd98765](https://github.com/TheGeeKing/FileGot/commit/cd98765b63d72761feee14af30421f070375a90f)), closes [#43](https://github.com/TheGeeKing/FileGot/issues/43)

## [0.2.0](https://github.com/TheGeeKing/FileGot/compare/v0.1.2...v0.2.0) (2026-08-02)


### Features

* **metadata:** opt-in embedded metadata writing ([#26](https://github.com/TheGeeKing/FileGot/issues/26)) ([70ffd83](https://github.com/TheGeeKing/FileGot/commit/70ffd83d28f49513033a787458601437d382473a))

## [0.1.2](https://github.com/TheGeeKing/FileGot/compare/v0.1.1...v0.1.2) (2026-08-01)


### Bug Fixes

* **build:** drop manual Windows icon resources ([711b33c](https://github.com/TheGeeKing/FileGot/commit/711b33c3aa2762ad1c1c96d39a53ceb674a4ffcd))
