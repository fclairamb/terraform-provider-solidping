resource "solidping_check" "api" {
  name   = "Acme API"
  type   = "http"
  period = "00:01:00"

  config = jsonencode({
    url = "https://acme.com/health"
  })
}

resource "solidping_slo" "api" {
  name      = "Acme API availability"
  slug      = "acme-api-availability"
  check_uid = solidping_check.api.id
  target_pct = 99.9

  # Tune the built-in fast burn-rate policy. Omit the block entirely to leave
  # both policies unmanaged (they start disabled with SRE-workbook defaults).
  alert_policy = [{
    kind      = "fast"
    threshold = 14.4
  }]
}
