# An invitation for a SolidPing user that does not exist yet.
resource "solidping_invitation" "carol" {
  email      = "carol@acme.com"
  role       = "user"
  expires_in = "48h"
}

# The invite link carries a secret token: shown once, kept in the state.
output "carol_invite_url" {
  value     = solidping_invitation.carol.invite_url
  sensitive = true
}

# Once carol accepts, the invitation disappears from the server and the
# resource leaves the state on the next run; manage her membership with
# solidping_member then.
resource "solidping_member" "carol" {
  email = solidping_invitation.carol.email
  role  = solidping_invitation.carol.role
}
