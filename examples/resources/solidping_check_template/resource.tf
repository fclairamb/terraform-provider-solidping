# A check template, from a definition: checks are created from it with the
# `template` attribute of `solidping_check`, and it can be shared by link.
resource "solidping_check_template" "keycloak_login" {
  name        = "Keycloak login"
  slug        = "keycloak-login"
  description = "Signs in on the Keycloak of acme.com and expects a redirect."
  type        = "http"
  period      = "00:05:00"

  config = jsonencode({
    url              = "https://sso.acme.com/realms/acme/protocol/openid-connect/auth"
    followRedirects  = true
    expected_strings = ["Sign in"]
  })
}

# A check made from the template: the type, the period and the config of the
# template are the base; only what differs is written here. Secrets go in
# `config_sensitive` — a template holds no secret.
resource "solidping_check" "staging_login" {
  name            = "Keycloak login (staging)"
  slug            = "keycloak-login-staging"
  template        = "${var.org}/${solidping_check_template.keycloak_login.slug}"
  template_linked = true

  config = jsonencode({
    url = "https://sso.staging.acme.com/realms/acme/protocol/openid-connect/auth"
  })

  config_sensitive = jsonencode({
    password = var.staging_password
  })
}

variable "org" {
  type = string
}

variable "staging_password" {
  type      = string
  sensitive = true
}
