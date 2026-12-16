resource "solidping_check" "api" {
  name   = "Acme API"
  type   = "http"
  period = "00:01:00"

  config = jsonencode({
    url = "https://acme.com/health"
  })
}

resource "solidping_report_schedule" "weekly" {
  name      = "Acme API weekly report"
  frequency = "weekly"
  timezone  = "Europe/Paris"

  recipients = [
    "ops@acme.com",
    "management@acme.com",
  ]

  check_uids = [solidping_check.api.id]
}
