# Members are organization users, referenced by their user UID.
resource "solidping_team" "platform" {
  name        = "Platform"
  slug        = "platform"
  description = "On-call platform engineers"

  members = [var.platform_lead_uid]

  links = [
    {
      entity_type = "check_group"
      entity_uid  = solidping_check_group.platform.id
      access      = "edit"
    },
  ]
}

resource "solidping_check_group" "platform" {
  name = "Platform services"
}
