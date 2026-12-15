data "solidping_on_call_schedule" "core" {
  uid = solidping_on_call_schedule.core.id
}

output "core_rotation_users" {
  value = data.solidping_on_call_schedule.core.user_uids
}
