resource "solidping_status_page" "wallboard" {
  name       = "Acme wallboard"
  slug       = "acme-wallboard"
  visibility = "private"
}

resource "solidping_status_page_kiosk_token" "wallboard" {
  status_page_uid = solidping_status_page.wallboard.id
}

# Paste the token once into the TV's URL:
# https://acme.com/status/acme-wallboard?kiosk=<solidping_status_page_kiosk_token.wallboard.token>

# Rotate later (the old token stops working immediately):
#   rotate_token = true
