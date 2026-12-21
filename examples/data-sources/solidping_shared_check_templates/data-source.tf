# The templates shared with everyone on this SolidPing instance.
data "solidping_shared_check_templates" "http" {
  type = "http"
}

output "shared_login_templates" {
  value = [for t in data.solidping_shared_check_templates.http.templates : t.ref]
}
