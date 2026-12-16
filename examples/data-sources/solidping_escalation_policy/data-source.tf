data "solidping_escalation_policy" "critical" {
  uid = solidping_escalation_policy.critical.id
}

output "critical_steps" {
  value = data.solidping_escalation_policy.critical.step_count
}
