# A personal access token authenticates the SolidPing API like the password of
# its owner, minus the role. The value is shown once: it lives in the
# Terraform state (`terraform output` on the attribute, or the state itself).
resource "solidping_api_token" "ci" {
  name = "CI"
}

# A scoped token reaches only its scopes (`mcp`, `mcp:read`, `evidence:read`,
# `knowledge:write`); omitting `scopes` keeps the token full-access.
resource "solidping_api_token" "mcp" {
  name   = "AI agent (read-only MCP)"
  scopes = ["mcp:read", "knowledge:write"]
}

# Give it an expiry, e.g. for a one-off integration:
resource "solidping_api_token" "collector" {
  name       = "Evidence collector"
  scopes     = ["evidence:read"]
  expires_at = "2027-12-31T23:59:59Z"
}
