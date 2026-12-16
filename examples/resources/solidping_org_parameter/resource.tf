# A secret parameter: the value is write-only, the API never returns it.
resource "solidping_org_parameter" "api_key" {
  key   = "vendor_api_key"
  value = var.vendor_api_key
}

# A plain parameter: the value is readable and refreshed like any attribute.
resource "solidping_org_parameter" "api_base" {
  key    = "vendor_api_base"
  value  = "https://api.vendor.example/v2"
  secret = false
}

# A check reads them as ${param:vendor_api_key} / ${param:vendor_api_base}.
variable "vendor_api_key" {
  type      = string
  sensitive = true
}
