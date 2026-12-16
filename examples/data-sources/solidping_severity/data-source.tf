data "solidping_severity" "default" {
  slug = "minor"
}

output "default_severity" {
  value = data.solidping_severity.default.name
}
