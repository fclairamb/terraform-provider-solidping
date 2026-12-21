# A template shared by another SolidPing instance: create the same check here,
# from the document and the hash of the remote template.
data "solidping_shared_check_template" "keycloak_login" {
  org  = "acme"
  slug = "keycloak-login"
}

resource "solidping_check" "login" {
  name              = "Keycloak login"
  slug              = "keycloak-login"
  template          = "https://solidping.acme.com/api/v1/orgs/acme/check-templates/keycloak-login"
  template_document = data.solidping_shared_check_template.keycloak_login.document
  template_hash     = data.solidping_shared_check_template.keycloak_login.hash

  config = jsonencode({
    url = "https://sso.acme.com/realms/acme/protocol/openid-connect/auth"
  })
}
