# An HTTP check, every minute, with basic authentication.
resource "solidping_check" "website" {
  name   = "Website"
  type   = "http"
  period = "00:01:00"

  config = jsonencode({
    url     = "https://www.acme.com/health"
    headers = { "Accept" = "application/json" }
  })

  # Secrets are stored encrypted by SolidPing and never read back.
  config_sensitive = jsonencode({
    basicAuth = "monitor:${var.monitor_password}"
  })

  labels = {
    env  = "prod"
    team = "web"
  }
}

# A TCP check pinned to two regions (the region slugs are those of your SolidPing server).
resource "solidping_check" "database" {
  name    = "Database port"
  type    = "tcp"
  regions = ["eu-west", "us-east"]

  config = jsonencode({
    host = "db.acme.com"
    port = 5432
  })
}

# Dependencies: while the database check has an open incident, the API check's own incident
# is paging-suppressed and rolls up into the database check (kind = "hard"; "soft" would be
# informational correlation only, with the API check still paging).
#
# Omit `dependencies` entirely to leave existing dependencies unmanaged; set it — even to
# [] — to reconcile them exactly (missing edges created, changed `kind`/`description`
# updated, extra edges deleted). Omitting a `description` (or setting "") clears it on
# the server.
#
# The parent must already exist in the same organization: reference it by
# `solidping_check.<name>.slug` so Terraform orders the creation.
resource "solidping_check" "api" {
  name   = "API"
  type   = "http"
  period = "00:01:00"

  dependencies = [
    {
      parent_slug = solidping_check.database.slug
      kind        = "hard"
      description = "downstream of the database"
    },
  ]

  config = jsonencode({
    url     = "https://api.acme.com/health"
    headers = { "Accept" = "application/json" }
  })

  labels = {
    env  = "prod"
    team = "web"
  }
}

variable "monitor_password" {
  type      = string
  sensitive = true
}
