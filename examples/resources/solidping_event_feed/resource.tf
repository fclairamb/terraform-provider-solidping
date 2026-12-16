# The feed URL embeds a secret shown once: it lives in the Terraform state
# (`terraform output` on the resource attribute, or the state itself).
resource "solidping_event_feed" "ops" {
  name        = "Ops feed"
  event_types = ["incident.*", "status_update.*"]
}

# To recover a lost URL (or to retire the old one), rotate:
#   rotate_secret = true  ->  apply  ->  set rotate_secret back to false.
resource "solidping_event_feed" "rotate_me" {
  name          = "Incident feed"
  rotate_secret = true
}
