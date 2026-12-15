resource "solidping_private_region" "dc1" {
  slug = "paris-dc1"
  name = "Paris datacenter"
  emoji = "🇫🇷"
}

# Agents enroll into it, then checks reference `solidping_private_region.dc1.region`
# (the `@paris-dc1` form) in their `regions`.
output "region_ref" {
  value = solidping_private_region.dc1.region
}
