resource "solidping_severity" "critical" {
  name        = "Critical"
  slug        = "critical"
  description = "Customer-facing outage"

  channels = ["email", "slack"]
}

# Making this severity the default demotes the previous one on the server.
resource "solidping_severity" "minor" {
  name       = "Minor"
  slug       = "minor"
  is_default = true
}
