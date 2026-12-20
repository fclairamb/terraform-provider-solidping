# Mint a one-shot enrollment token for a private region. Ephemeral resources
# are opened during plan/apply and are not saved in the Terraform state or
# plan: pass `token` to a write-only attribute (or another ephemeral context)
# to store it where the agent can read it.
ephemeral "solidping_agent_enrollment_token" "agent" {
  region_slug = solidping_private_region.dc1.slug
  expires_in  = "1h"
}
