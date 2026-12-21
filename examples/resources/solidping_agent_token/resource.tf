# The MCP token of an AI agent (A2A) integration channel. It is shown once, at
# creation, and lives in the Terraform state (`terraform output` on the
# resource attribute, or the state itself).
resource "solidping_agent_token" "acme" {
  channel_uid = solidping_channel.agent.id
  name        = "acme investigator"
}

resource "solidping_channel" "agent" {
  name = "AI agent (A2A)"
  type = "a2a"
}
