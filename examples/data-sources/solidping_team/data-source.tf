data "solidping_team" "platform" {
  slug = "platform"
}

output "platform_members" {
  value = data.solidping_team.platform.members
}
