# A secret system parameter: the value is write-only, every read answers with
# the mask "******" and the state is the source of truth.
resource "solidping_system_parameter" "webhook_secret" {
  key    = "webhook.signing_secret"
  value  = var.webhook_secret
  secret = true
}

# A plain system parameter: the value is readable and refreshed like any
# attribute. The server validates known keys and their values.
resource "solidping_system_parameter" "site_name" {
  key   = "site.name"
  value = "acme monitoring"
}

# A check reads them as ${param:webhook.signing_secret} / ${param:site.name}.
variable "webhook_secret" {
  type      = string
  sensitive = true
}
