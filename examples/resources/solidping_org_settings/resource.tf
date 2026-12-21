resource "solidping_escalation_policy" "default" {
  name = "Default escalation"

  step = [
    {
      delay_seconds = 0
      target        = [{ type = "all_admins" }]
    },
  ]
}

resource "solidping_org_settings" "this" {
  registration_email_pattern        = ".*@acme\\.com$"
  session_max_duration_seconds      = 604800
  default_escalation_policy_uid     = solidping_escalation_policy.default.id
  reminder_interval_seconds         = 3600
  audit_retention_days              = 730
  status_page_allowed_embed_origins = ["https://intranet.acme.com"]
  require_two_factor                = true
}
