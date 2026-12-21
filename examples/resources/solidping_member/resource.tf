# Members are SolidPing users; the email must already have an account on the
# server (invite one with solidping_invitation first if it has not).
resource "solidping_member" "alice" {
  email = "alice@acme.com"
  role  = "admin"
}

resource "solidping_member" "bob" {
  email = "bob@acme.com"
  role  = "viewer"
}
