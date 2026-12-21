# The cloud regions of the instance and what a check created without regions
# runs from. One per instance: declare it once. `managed_by_env` is true when
# the SP_REGIONS environment variable owns the list, and Terraform then
# refuses to write it.
resource "solidping_system_regions" "this" {
  regions = [
    {
      slug  = "default"
      name  = "Default"
      emoji = "📍"
    },
    {
      slug  = "eu-west"
      name  = "Europe (West)"
      emoji = "🇪🇺"
    },
  ]
  default_regions = ["eu-west"]
}
