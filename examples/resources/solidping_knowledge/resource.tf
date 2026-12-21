# The context of the organization: one per scope, with typed fields.
resource "solidping_knowledge" "org_context" {
  scope_type = "org"
  kind       = "context"
  body       = "SolidPing runs at acme.com; the on-call rotation follows the platform team schedule."

  fields = {
    owner       = "platform@acme.com"
    access      = "SSH bastion.acme.com, console at admin.acme.com"
    logs        = "Loki, tenant acme"
    criticality = "critical"
  }
}

# A note about a check.
resource "solidping_check" "api" {
  type   = "http"
  name   = "api"
  config = jsonencode({ url = "https://api.acme.com/health" })
}

resource "solidping_knowledge" "api_note" {
  scope_type = "check"
  scope_uid  = solidping_check.api.id
  kind       = "note"
  title      = "Deploy window"
  body       = "Deploys happen on Tuesdays at 14:00 UTC; brief failures around that time are expected."
}

# A runbook, matched to incidents by its trigger, archived when obsolete.
resource "solidping_knowledge" "api_runbook" {
  scope_type = "check"
  scope_uid  = solidping_check.api.id
  kind       = "runbook"
  title      = "API 5xx spike"
  body       = "1. Check the latest deployment.\n2. Roll back if it is newer than an hour.\n3. Page the platform on-call."
  status     = "active"

  trigger = {
    on                     = "incident"
    check_types            = ["http"]
    failure_reason_contains = ["500", "internal"]
    labels                 = ["service:api"]
  }
}
