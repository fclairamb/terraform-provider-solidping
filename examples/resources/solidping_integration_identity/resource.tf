resource "solidping_channel" "slack_ops" {
  # Slack integrations themselves are install-only; reference an existing one
  # (the SolidPing Slack app created it) with its uid or the data source.
  type = "discord"
  name = "acme Discord bot"

  settings = jsonencode({
    guild_id   = "111111111111111111"
    channel_id = "222222222222222222"
  })
}

resource "solidping_integration_identity" "alice" {
  integration_uid = solidping_channel.slack_ops.id
  user_uid        = "0190f3a2-8d2e-7f4c-8b66-3a5a9b2c7d8e"
  external_id     = "U123ABC"
  display_name    = "Alice"
}
