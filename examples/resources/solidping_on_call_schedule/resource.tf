resource "solidping_on_call_schedule" "core" {
  name         = "Core rotation"
  timezone     = "Europe/Paris"
  rotation_type = "weekly"
  handoff_time = "09:30"
  handoff_weekday = 0 # Monday
  start_at     = "2027-01-04T09:30:00Z"

  user_uids = [
    "0190f3a2-8d2e-7f4c-8b66-3a5a9b2c7d8e", # alice
    "0190f3a2-9e3f-8a5d-9c77-4b6b0c3d8e9f", # bob
  ]

  # Publish the rotation as a calendar feed; change ical_rotation to revoke the URL.
  ical_enabled  = true
  ical_rotation = "2027-01"
}

output "core_rotation_calendar" {
  value     = solidping_on_call_schedule.core.ical_feed_url
  sensitive = true
}
