# A webhook delivery for a status page. The URL and the signing secret are
# credentials: the API never returns them (responses carry a masked `endpoint`
# hint only), they live in the Terraform state.
resource "solidping_status_page_endpoint_subscriber" "ops" {
  status_page_uid = solidping_status_page.public.id
  channel         = "webhook"
  url             = "https://acme.com/hooks/solidping"
}

# Omit `signing_secret` and SolidPing generates one (shown once, at creation,
# then stored in the state). A Slack subscription must point at a Slack
# incoming-webhook URL (hooks.slack.com), kept in a variable:
resource "solidping_status_page_endpoint_subscriber" "slack" {
  status_page_uid = solidping_status_page.public.id
  channel         = "slack"
  url             = var.slack_webhook_url
}
