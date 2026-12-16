resource "solidping_on_call_schedule_override" "vacation" {
  schedule_uid = solidping_on_call_schedule.core.id
  user_uid     = "0190f3a2-8d2e-7f4c-8b66-3a5a9b2c7d8e"
  start_at     = "2027-02-10T00:00:00Z"
  end_at       = "2027-02-17T00:00:00Z"
  reason       = "On vacation, covering for the primary"
}
