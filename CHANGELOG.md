# Changelog

## [1.7.5](https://github.com/developer-friendly/serversnag/compare/v1.7.4...v1.7.5) (2026-12-28)


### Bug Fixes

* **email:** retry a send the relay never answered, and count a delivered one as sent ([#60](https://github.com/developer-friendly/serversnag/issues/60)) ([b477fcd](https://github.com/developer-friendly/serversnag/commit/b477fcd5f2b0400e5cd53925f5559bbc3c5a0512))


### Build & Dependencies

* **deps:** pin docker/dockerfile docker tag to 572cebb ([#51](https://github.com/developer-friendly/serversnag/issues/51)) ([7682f96](https://github.com/developer-friendly/serversnag/commit/7682f96e0e10d3711cf8f90349fe87a9a94c90aa))
* **deps:** update github actions ([#63](https://github.com/developer-friendly/serversnag/issues/63)) ([8e1c12a](https://github.com/developer-friendly/serversnag/commit/8e1c12a9424ec5fc5417fa4a09187a66be3f32ef))
* **deps:** update non-major dependencies ([#64](https://github.com/developer-friendly/serversnag/issues/64)) ([abea41f](https://github.com/developer-friendly/serversnag/commit/abea41f630344772da1d3513367491f2a7c3853d))
* **deps:** update non-major dependencies ([#67](https://github.com/developer-friendly/serversnag/issues/67)) ([f98946e](https://github.com/developer-friendly/serversnag/commit/f98946ef986aba58a5deb7978b845814ace29b6e))


### CI

* pin build-docker to its current main ([#65](https://github.com/developer-friendly/serversnag/issues/65)) ([cdb2189](https://github.com/developer-friendly/serversnag/commit/cdb2189395e1223048a1fe3aab8a0160ab11036f))
* **renovate:** stop pinning our own image in the compose example ([#62](https://github.com/developer-friendly/serversnag/issues/62)) ([be754ea](https://github.com/developer-friendly/serversnag/commit/be754ea570908f1880ff1dbbac99d26d4dd05f02))

## [1.7.4](https://github.com/developer-friendly/serversnag/compare/v1.7.3...v1.7.4) (2026-12-14)


### Chores

* **ci:** publish the MCP registry entry on every release ([#58](https://github.com/developer-friendly/serversnag/issues/58)) ([fe91891](https://github.com/developer-friendly/serversnag/commit/fe918915dddf09ec5bd527247c976c3a3faaca1d))

## [1.7.3](https://github.com/developer-friendly/serversnag/compare/v1.7.2...v1.7.3) (2026-12-14)


### Features

* **web:** a share image, og tags, and `bun run store` for directory screenshots ([#50](https://github.com/developer-friendly/serversnag/issues/50)) ([853a2a1](https://github.com/developer-friendly/serversnag/commit/853a2a1d0ca9b5c0f8cfcb54e7f24c1dc62edacc))


### Bug Fixes

* **license:** declare AGPL-3.0-or-later instead of AGPL-3.0-only ([#56](https://github.com/developer-friendly/serversnag/issues/56)) ([c3638ac](https://github.com/developer-friendly/serversnag/commit/c3638ac77ec8a1945733457d447c90a922509b5b))


### Build & Dependencies

* **deps:** update github actions ([#54](https://github.com/developer-friendly/serversnag/issues/54)) ([e68736f](https://github.com/developer-friendly/serversnag/commit/e68736ff966d3a9a0b64cf800ad5c39708b48157))
* **deps:** update non-major dependencies ([#53](https://github.com/developer-friendly/serversnag/issues/53)) ([af2041c](https://github.com/developer-friendly/serversnag/commit/af2041c556872af498c1c3e18441e131ffdf70b3))


### Chores

* **deps:** lock file maintenance ([#52](https://github.com/developer-friendly/serversnag/issues/52)) ([2c3cb44](https://github.com/developer-friendly/serversnag/commit/2c3cb44c9e70d381b4aadfce0528545a102049e1))
* **docs:** the binary is in Homebrew and Nix ([#48](https://github.com/developer-friendly/serversnag/issues/48)) ([64e7fed](https://github.com/developer-friendly/serversnag/commit/64e7fedc72305cb5f68213e7e2040a12cd4ab3d7))


### CI

* open the release PR with a GitHub App token, so CI runs on it ([#55](https://github.com/developer-friendly/serversnag/issues/55)) ([1198a81](https://github.com/developer-friendly/serversnag/commit/1198a816a69b5fa952863517f0b9c1e42a3ea585))
* pin build-docker to the commit its main points at now ([#57](https://github.com/developer-friendly/serversnag/issues/57)) ([6dca676](https://github.com/developer-friendly/serversnag/commit/6dca676efe730063709f3cd5fd75ee341fcd79f5))

## [1.7.2](https://github.com/developer-friendly/serversnag/compare/v1.7.1...v1.7.2) (2026-12-12)


### Features

* a container image with the API and the site in it ([#45](https://github.com/developer-friendly/serversnag/issues/45)) ([a2fc383](https://github.com/developer-friendly/serversnag/commit/a2fc3835364ff1240f88f690af50f15fc5e4f761))


### Build & Dependencies

* **release:** ship archives, and a nix package and brew cask built on them ([#46](https://github.com/developer-friendly/serversnag/issues/46)) ([3844bda](https://github.com/developer-friendly/serversnag/commit/3844bdae5c7e39618a7285a021958e212d1f05d0))


### Chores

* prepare release 1.7.2 ([6c8dae0](https://github.com/developer-friendly/serversnag/commit/6c8dae0784f69760009345efb3e090bd40950967))

## [1.7.1](https://github.com/developer-friendly/serversnag/compare/v1.7.0...v1.7.1) (2026-12-11)


### Features

* **web:** a sponsor link in the footer ([#44](https://github.com/developer-friendly/serversnag/issues/44)) ([90e9606](https://github.com/developer-friendly/serversnag/commit/90e96069ed265fcd3bb3693405558747a18d39de))


### Bug Fixes

* **deps-security:** go 1.27.5 for the standard-library advisories govulncheck fails on ([#41](https://github.com/developer-friendly/serversnag/issues/41)) ([f3f5753](https://github.com/developer-friendly/serversnag/commit/f3f57531722808ace09655a8543b4ace40b2b22d))
* **deps-security:** update module github.com/go-chi/chi/v5 to v5.5.0 [security] ([#39](https://github.com/developer-friendly/serversnag/issues/39)) ([755dcdc](https://github.com/developer-friendly/serversnag/commit/755dcdcb32a15f1fc9b140d32c1b4cf57f91db5c))
* **deps-security:** update module golang.org/x/net to v0.64.0 [security] ([#40](https://github.com/developer-friendly/serversnag/issues/40)) ([7bad708](https://github.com/developer-friendly/serversnag/commit/7bad708a13a545b38ea1271611ad533be3965d8c))


### Chores

* prepare release 1.7.1 ([d620ff8](https://github.com/developer-friendly/serversnag/commit/d620ff8297786769ec0327e6c0cc57e8b3288c58))


### CI

* publish the MCP server to the official registry ([#43](https://github.com/developer-friendly/serversnag/issues/43)) ([6c619a5](https://github.com/developer-friendly/serversnag/commit/6c619a5d5f98f0830a1ea74030b660108139787b))

## [1.7.0](https://github.com/developer-friendly/serversnag/compare/v1.6.0...v1.7.0) (2026-12-11)


### Features

* every provider's prices read the same way (API, alerts, MCP) ([#36](https://github.com/developer-friendly/serversnag/issues/36)) ([ddbb93c](https://github.com/developer-friendly/serversnag/commit/ddbb93caf287b1465b73a4f52522e90236e0baa6))
* **site:** the order panel draws the API's price label ([#35](https://github.com/developer-friendly/serversnag/issues/35)) ([b7505a7](https://github.com/developer-friendly/serversnag/commit/b7505a79cfc205c96104460820f372187bf7b2f6))


### Bug Fixes

* **deps-security:** update module github.com/google/cel-go to v0.30.0 [security] ([#34](https://github.com/developer-friendly/serversnag/issues/34)) ([03a6dd9](https://github.com/developer-friendly/serversnag/commit/03a6dd9505623904c6b5341162f8e55d40d266d6))


### CI

* deploy the site only when a release is cut ([#38](https://github.com/developer-friendly/serversnag/issues/38)) ([8e359fb](https://github.com/developer-friendly/serversnag/commit/8e359fb73dce297db92783b5d350df0f1eaa1504))

## [1.6.0](https://github.com/developer-friendly/serversnag/compare/v1.5.0...v1.6.0) (2026-12-10)


### Features

* **mcp:** prepare_alert sets up alerts for any tracked provider ([#33](https://github.com/developer-friendly/serversnag/issues/33)) ([5993e84](https://github.com/developer-friendly/serversnag/commit/5993e843b095a21c2659373f730e97ef9b6b5fc7))
* OVHcloud on the site: live board, order panel and alerts at /ovh/ ([#30](https://github.com/developer-friendly/serversnag/issues/30)) ([2a11ab3](https://github.com/developer-friendly/serversnag/commit/2a11ab37f813b2cf27d5d9bf7301ae8eb0551c07))

## [1.5.0](https://github.com/developer-friendly/serversnag/compare/v1.4.0...v1.5.0) (2026-12-10)


### Features

* **api:** a board ready to draw, and OVHcloud named and filed the way people know it ([#29](https://github.com/developer-friendly/serversnag/issues/29)) ([0939049](https://github.com/developer-friendly/serversnag/commit/09390497a9c68ab3bb62666a6dff20f40007a392))
* navbar and MCP docs page ([#28](https://github.com/developer-friendly/serversnag/issues/28)) ([ec8a57a](https://github.com/developer-friendly/serversnag/commit/ec8a57add207bd0460b270b35f6c7d48ab77c861))
* set-up messages name the providers an alert watches ([#31](https://github.com/developer-friendly/serversnag/issues/31)) ([cea3aee](https://github.com/developer-friendly/serversnag/commit/cea3aee016e344e8bfc731bb40b1cbf33bff14f3))


### Build & Dependencies

* **release:** every platform the SQLite driver supports, a source SBOM and a brew cask ([#27](https://github.com/developer-friendly/serversnag/issues/27)) ([ddfbe32](https://github.com/developer-friendly/serversnag/commit/ddfbe325ce7956f160152fdf7ed533842263538c))


### Documentation

* centred README header and badges, move local setup and OVHcloud out ([#25](https://github.com/developer-friendly/serversnag/issues/25)) ([5117db3](https://github.com/developer-friendly/serversnag/commit/5117db3762313f48875e1bd4de4296f7903ed0eb))

## [1.4.0](https://github.com/developer-friendly/serversnag/compare/v1.3.0...v1.4.0) (2026-12-07)


### Features

* terms page, linked from the footer and the alert form ([#23](https://github.com/developer-friendly/serversnag/issues/23)) ([1cd53e3](https://github.com/developer-friendly/serversnag/commit/1cd53e3c5675d60a15f608b710a6409ae4b2b50e))

## [1.3.0](https://github.com/developer-friendly/serversnag/compare/v1.2.0...v1.3.0) (2026-12-07)


### Features

* say availability is unknown when a provider stops answering ([#22](https://github.com/developer-friendly/serversnag/issues/22)) ([09e62a9](https://github.com/developer-friendly/serversnag/commit/09e62a975aec16edabb05dcf17cc8df3683e2ef3))


### Chores

* do not track envrc ([1709f10](https://github.com/developer-friendly/serversnag/commit/1709f10e3324ba2c8a2ea46404349a87420c2b1f))
* ignore envrc ([42bdc15](https://github.com/developer-friendly/serversnag/commit/42bdc150d89756362cdd6a9d0d9f32543d182668))


### Refactoring

* read NO_COLOR and HCLOUD_TOKEN through config and flags ([#21](https://github.com/developer-friendly/serversnag/issues/21)) ([c5730fe](https://github.com/developer-friendly/serversnag/commit/c5730fe8cd47feca0501e2fd1a418df9ef3fd57c))

## [1.2.0](https://github.com/developer-friendly/serversnag/compare/v1.1.1...v1.2.0) (2026-12-05)


### Features

* agent discovery files, WebMCP tools and a read limit ([#14](https://github.com/developer-friendly/serversnag/issues/14)) ([c632f6d](https://github.com/developer-friendly/serversnag/commit/c632f6d57f12d69dbeeb4a654b0690eea8003b31))
* anonymous MCP server and alert pre-fill links for agents ([#17](https://github.com/developer-friendly/serversnag/issues/17)) ([4935c0c](https://github.com/developer-friendly/serversnag/commit/4935c0cffac062ea8f3f9a8870d37b9416907f0d))


### Chores

* **main:** release 1.1.1 ([#15](https://github.com/developer-friendly/serversnag/issues/15)) ([300d1d6](https://github.com/developer-friendly/serversnag/commit/300d1d65db5d63f1906d94ab90d0a7e83bd2caad))
* release 1.2.0 ([#19](https://github.com/developer-friendly/serversnag/issues/19)) ([b3a287e](https://github.com/developer-friendly/serversnag/commit/b3a287eec50286091fe1edd4f63f1398b34287ca))
* release v1.1.1 ([#16](https://github.com/developer-friendly/serversnag/issues/16)) ([50ffc10](https://github.com/developer-friendly/serversnag/commit/50ffc102d2c4cda3eed9f24ebf078e4afd39f407))

## [1.1.1](https://github.com/developer-friendly/serversnag/compare/v1.1.1...v1.1.1) (2026-12-05)


### Features

* agent discovery files, WebMCP tools and a read limit ([#14](https://github.com/developer-friendly/serversnag/issues/14)) ([c632f6d](https://github.com/developer-friendly/serversnag/commit/c632f6d57f12d69dbeeb4a654b0690eea8003b31))


### Chores

* release v1.1.1 ([#16](https://github.com/developer-friendly/serversnag/issues/16)) ([50ffc10](https://github.com/developer-friendly/serversnag/commit/50ffc102d2c4cda3eed9f24ebf078e4afd39f407))

## [1.1.1](https://github.com/developer-friendly/serversnag/compare/v1.1.0...v1.1.1) (2026-12-04)


### Features

* turn on site analytics ([#12](https://github.com/developer-friendly/serversnag/issues/12)) ([64cabe2](https://github.com/developer-friendly/serversnag/commit/64cabe24472b0e120e9ea9164a7acbd46b6fb782))

## [1.1.0](https://github.com/developer-friendly/serversnag/compare/v1.0.0...v1.1.0) (2026-12-03)


### Features

* keep a history of every change of an offer ([#11](https://github.com/developer-friendly/serversnag/issues/11)) ([d583c07](https://github.com/developer-friendly/serversnag/commit/d583c078f83eea3f17ac5ba816b853577984eeae))
* OVHcloud Eco adapter, off by default ([#9](https://github.com/developer-friendly/serversnag/issues/9)) ([e268f35](https://github.com/developer-friendly/serversnag/commit/e268f356cd1f92165537f28b2d5665d490a9c633))
* provider-neutral backend ([#8](https://github.com/developer-friendly/serversnag/issues/8)) ([6aa1cd1](https://github.com/developer-friendly/serversnag/commit/6aa1cd10a2db307b20450a8ebe299cd02dc31df2))


### Bug Fixes

* drop the Hetzner disclaimer ([#7](https://github.com/developer-friendly/serversnag/issues/7)) ([997309a](https://github.com/developer-friendly/serversnag/commit/997309a2f0352388bd9f767b14e9edb38eaaecdc))


### Chores

* **release:** follow semantic-release bumps ([d0cad9b](https://github.com/developer-friendly/serversnag/commit/d0cad9bd7da3496a061d2794facdbcf7b043186c))

## 1.0.0 (2026-12-02)


### Features

* open-source ServerSnag ([612c408](https://github.com/developer-friendly/serversnag/commit/612c408467ecdf44c978234fc03b76a3477b12b3))
