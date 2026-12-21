# Changelog

## [0.3.0](https://github.com/solidping/terraform-provider-solidping/compare/v0.2.0...v0.3.0) (2026-12-21)


### Features

* add show_subscriptions to solidping_status_page ([#24](https://github.com/solidping/terraform-provider-solidping/issues/24)) ([42541e8](https://github.com/solidping/terraform-provider-solidping/commit/42541e86a94d5b02c28a2a84adaa80bd824ebe83))
* **catalog:** severities, teams, event feeds, organization parameters and private regions ([#43](https://github.com/solidping/terraform-provider-solidping/issues/43)) ([d8ae337](https://github.com/solidping/terraform-provider-solidping/commit/d8ae33760ed15084a4b18640a7c5293ffbc93a25))
* check API coverage against the OpenAPI spec and close the attribute gaps ([#44](https://github.com/solidping/terraform-provider-solidping/issues/44)) ([eccd3e3](https://github.com/solidping/terraform-provider-solidping/commit/eccd3e36d81e1c6f4b4e39b82c8078a80c9fc2dc))
* **check:** check-to-channel notification routing ([#39](https://github.com/solidping/terraform-provider-solidping/issues/39)) ([21cb96e](https://github.com/solidping/terraform-provider-solidping/commit/21cb96e5fabadc68ce1eb72c9a97e67ac5453e71))
* **oncall:** escalation policies, on-call schedules and overrides ([#42](https://github.com/solidping/terraform-provider-solidping/issues/42)) ([6d17921](https://github.com/solidping/terraform-provider-solidping/commit/6d17921d232341bd30419be63a2203323aa17f16))
* **slo:** SLO and report schedules ([#41](https://github.com/solidping/terraform-provider-solidping/issues/41)) ([4ec4360](https://github.com/solidping/terraform-provider-solidping/commit/4ec43602f3e40fddca7a7a2ed546d66d8af12be0))
* **status:** status update resource ([#40](https://github.com/solidping/terraform-provider-solidping/issues/40)) ([ae125a4](https://github.com/solidping/terraform-provider-solidping/commit/ae125a4eea377140c4cc2641252d4e5e1c47a6ad))


### Bug Fixes

* don't report unknown-only list elements as duplicate status page resources ([#23](https://github.com/solidping/terraform-provider-solidping/issues/23)) ([50c0767](https://github.com/solidping/terraform-provider-solidping/commit/50c07676dfc504c7580d00eb1e65e641daa6b532))
* **status-page:** add refresh_interval_seconds ([#36](https://github.com/solidping/terraform-provider-solidping/issues/36)) ([2fc952c](https://github.com/solidping/terraform-provider-solidping/commit/2fc952cfabd20178caedffe94221cbd82dac4151))

## [0.2.0](https://github.com/fclairamb/terraform-provider-solidping/compare/v0.1.0...v0.2.0) (2026-12-05)


### Features

* check groups (`solidping_check_group` resource and data source) ([#13](https://github.com/fclairamb/terraform-provider-solidping/issues/13)) ([5ac3730](https://github.com/fclairamb/terraform-provider-solidping/commit/5ac37306b3fa6724f89ae215a4e2186a6b121fde))
* check dependencies on solidping_check ([#14](https://github.com/fclairamb/terraform-provider-solidping/issues/14)) ([3182450](https://github.com/fclairamb/terraform-provider-solidping/commit/3182450b8a518dc9d3c0878f91162c093f710937))


### Bug Fixes

* **deps:** update module github.com/hashicorp/terraform-plugin-log to v0.11.0 ([#16](https://github.com/fclairamb/terraform-provider-solidping/issues/16)) ([9a38674](https://github.com/fclairamb/terraform-provider-solidping/commit/9a38674e8a56e8979228dcd186500654290c9667))

## 0.1.0 (2026-11-22)


### Features

First release of the Terraform / OpenTofu provider for SolidPing.

* Provider configuration `endpoint` / `org` / `token`, with the `SOLIDPING_ENDPOINT`, `SOLIDPING_ORG` and `SOLIDPING_TOKEN` environment fallbacks
* Resources: `solidping_check`, `solidping_channel` (every type except Slack), `solidping_status_page`, `solidping_status_page_section`, `solidping_maintenance_window`
* Data sources: `solidping_check`, `solidping_channel`, `solidping_status_page`
* `terraform import` with `org/uid` on every resource
* Secrets in `config_sensitive` / `settings_sensitive`, stored encrypted by SolidPing and never read back
