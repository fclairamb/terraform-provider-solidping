resource "solidping_escalation_policy" "critical" {
  name        = "Critical incidents"
  description = "Wakes everyone up, then escalates"
  repeat_max  = 2

  step = [
    {
      delay_seconds = 0
      target        = [{ type = "all_admins" }]
    },
    {
      delay_seconds = 900
      target        = [{ type = "schedule", target_uid = solidping_on_call_schedule.core.id }]
    },
  ]
}
