# The profile of the provider's organization: its display name and logo.
resource "solidping_org_profile" "this" {
  name = "Acme Corporation"

  # Either an external image...
  logo_url = "https://acme.com/brand/logo.png"

  # ... or an uploaded one (never both):
  # logo_file_base64       = filebase64("${path.module}/logo.png")
  # logo_file_content_type = "image/png"
}

# Removing the logo:
# resource "solidping_org_profile" "this" {
#   name     = "Acme Corporation"
#   logo_url = ""
# }
