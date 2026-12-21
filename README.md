# Terraform / OpenTofu provider for SolidPing

Manage [SolidPing](https://www.solidping.io) monitoring as code: checks, notification channels,
status pages, maintenance windows, escalation policies and on-call schedules.

```hcl
terraform {
  required_providers {
    solidping = {
      source = "solidping/solidping"
    }
  }
}

provider "solidping" {
  endpoint = "https://solidping.acme.com" # or SOLIDPING_ENDPOINT
  org      = "acme"                       # or SOLIDPING_ORG
  token    = var.solidping_token          # or SOLIDPING_TOKEN
}

resource "solidping_check" "website" {
  name   = "Website"
  type   = "http"
  config = jsonencode({ url = "https://www.acme.com/health" })
}

resource "solidping_status_page" "public" {
  name = "Acme status"
}

resource "solidping_status_page_section" "core" {
  status_page_uid = solidping_status_page.public.id
  name            = "Core services"
  resources       = [{ check_uid = solidping_check.website.id }]
}
```

The token is an organization-scoped personal access token, created in the dashboard or with
`POST /api/v1/orgs/{org}/tokens`.

## Moving from fclairamb/solidping

Up to v0.2.0 the provider was published as `fclairamb/solidping`. Those versions stay
downloadable. To move to `solidping/solidping`, change `source` and run once:

```bash
terraform state replace-provider fclairamb/solidping solidping/solidping
```

With OpenTofu, run the same with `tofu`.

## What it manages

| Resource | Notes |
|---|---|
| `solidping_check` | Any check type. Type-specific settings in `config` (JSON), secrets in `config_sensitive`. Notification routing is declared with `channels`. Created from a check template with `template` (linked by default; `template_linked = false` detaches). |
| `solidping_check_template` | A reusable check definition (type, config, period) checks are created from, with a visibility (`private`, `link`, `listed`). From a definition or from an existing check (`source_check_uid`). |
| `solidping_channel` | Every channel type except Slack, which is created by installing the Slack app. |
| `solidping_status_page` | The page itself, including its public refresh interval. |
| `solidping_status_page_section` | A section and its components: a hand-curated list, or a selector. |
| `solidping_maintenance_window` | One-off or recurring, with its checks and check groups. |
| `solidping_status_update` | A post on a status page (optionally scoped to a section, check or incident, with translations). Removing `section_uid`, `check_uid`, `incident_uid`, `link_url` or `translations` from the config clears them on the server. |
| `solidping_slo` | Service level objective on a check or check group, with its built-in burn-rate alert policies. |
| `solidping_report_schedule` | Recurring availability report emailed to a list of recipients. |
| `solidping_escalation_policy` | The ordered steps a firing check walks through (users, schedules, connections, all admins). |
| `solidping_on_call_schedule` | A daily or weekly rotation over an ordered list of users, and its iCal feed. |
| `solidping_on_call_schedule_override` | A one-off override: one user takes the page for a fixed window. |
| `solidping_severity` | Severity of the incident lifecycle, with its notification channels and the default. |
| `solidping_team` | Organization members and their view/edit access to check groups. |
| `solidping_event_feed` | Atom feed of events; the secret and URL are shown once and live in the state. |
| `solidping_org_parameter` | `${param:KEY}` values; secret values are write-only. |
| `solidping_private_region` | Private location agents run checks from (`@slug`). |
| `solidping_org_settings` | Settings of the organization: two-factor requirement, session length, default escalation policy, reminders, status page embedding. |
| `solidping_org_default_regions` | Regions a check created without `regions` runs from. |

Data sources `solidping_check`, `solidping_channel`, `solidping_status_page`, `solidping_severity`,
`solidping_team`, `solidping_escalation_policy` and `solidping_on_call_schedule` look up existing
objects (by UID, slug or name where the server has one — escalation policies and schedules have no
slug, so they are looked up by uid). Data sources `solidping_shared_check_templates` and
`solidping_shared_check_template` read the check templates shared on the instance (`link` or
`listed` visibility) — public data, no token needed; the document and hash of the latter feed the
`template_document` / `template_hash` attributes of `solidping_check` for a template served by
another instance.

Every resource is imported with `terraform import <address> <org>/<uid>` (a status page section with
`<org>/<statusPageUid>/<sectionUid>`, an on-call schedule override with `<org>/<scheduleUid>/<overrideUid>`, the organization settings and default regions with `<org>`).
Reference documentation: [`docs/`](docs/index.md).

### How secrets are handled

SolidPing stores secrets encrypted and never returns them: a read gives the public settings and
the *names* of the secret keys. The provider therefore splits a JSON object in two attributes:

- `config` / `settings`: public keys. Only the keys you wrote are compared with the server, so
  the defaults and generated values the server adds never show as drift.
- `config_sensitive` / `settings_sensitive`: secret keys, marked sensitive, kept in the state as
  written and never refreshed. Removing a key clears the secret on the server.

## Developing

Requirements: Go (version in `go.mod`), and a SolidPing server to run the acceptance tests against.

```bash
make build     # compile
make lint      # golangci-lint
make test      # unit tests
make docs      # regenerate docs/ from the schemas and examples/
```

Acceptance tests create and delete real objects. Run them against a throwaway server in test
mode, which has a fixed `test@test.com` account:

```bash
docker run --rm -d -p 4000:4000 -e SP_RUNMODE=test ghcr.io/fclairamb/solidping

export SOLIDPING_ENDPOINT=http://localhost:4000 SOLIDPING_ORG=test
export SOLIDPING_ACC_EMAIL=test@test.com SOLIDPING_ACC_PASSWORD=test
make testacc
```

Set `SOLIDPING_TOKEN` instead of the two `SOLIDPING_ACC_*` variables to use an existing token.
The Terraform CLI is downloaded by the test framework when none is installed. To test with
OpenTofu:

```bash
export TF_ACC_TERRAFORM_PATH="$(which tofu)" TF_ACC_PROVIDER_NAMESPACE=hashicorp \
  TF_ACC_PROVIDER_HOST=registry.opentofu.org
```

To try a local build with real configuration, point the CLI at it with a
[dev override](https://developer.hashicorp.com/terraform/cli/config/config-file#development-overrides-for-provider-developers)
after `make install`.

## Releasing

Releases are cut by [release-please](https://github.com/googleapis/release-please)
(`.github/workflows/release-please.yml`). It keeps a `chore(release): vX.Y.Z` pull request up to
date with the changelog of what was merged since the last release. Merging that pull request tags
the version and creates the GitHub release; GoReleaser then builds every platform, signs
`SHA256SUMS` with GPG and attaches the artifacts in the layout both registries read.

Pull requests are squash-merged with their title as the commit subject, so the title must be a
conventional commit (`feat: ...`, `fix(check): ...`): `feat` and `fix` are what make a release.

Secrets and where they live (gopass paths, never the values):

| Repository secret | gopass | Purpose |
|---|---|---|
| `GPG_PRIVATE_KEY`, `PASSPHRASE` | `personal/solidping/terraform-provider/gpg-private-key`, `gpg-passphrase` | Sign `SHA256SUMS`. The public half (`gpg-public-key`) is registered on registry.terraform.io and in the OpenTofu registry. |
| `CI_PAT` | `github/terraform-provider-solidping/ci-pat` | Fine-grained token (contents and pull requests, read and write, this repository) release-please and the auto-merge workflow act with, so that what they push triggers CI. Without it they fall back to `GITHUB_TOKEN`: start the Tests workflow by hand on the release PR. |

## Automation

- A pull request labelled `automerge` merges on its own once CI is green
  (`.github/workflows/auto-merge.yml` enables auto-merge and keeps the branch up to date).
- Renovate groups non-major updates and auto-merges them (`.github/renovate.json`).
- The `autopilot`, `will-automerge` and `autorelease` labels and `specs/todos/` are the same
  conventions as in the SolidPing repository.

## License

[MPL-2.0](LICENSE).
