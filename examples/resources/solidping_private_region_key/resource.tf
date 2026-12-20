resource "solidping_private_region" "dc1" {
  slug  = "paris-dc1"
  name  = "Paris datacenter"
  emoji = "🇫🇷"
}

# Shared region key: one hybrid post-quantum age keypair (ML-KEM-768 + X25519)
# for every agent of the region. Only the public recipient is sent to
# SolidPing; give `identity` to the agents via SP_AGENT_REGION_KEYS (or
# SP_AGENT_REGION_KEYS_FILE). The identity is sensitive and stored in the state.
# Set force = true when active agents of the region do not advertise the new
# key yet (their checks fail until they receive it and restart).
resource "solidping_private_region_key" "dc1" {
  region_slug = solidping_private_region.dc1.id
}
