resource "solidping_check_group" "api" {
  name        = "Acme API"
  slug        = "acme-api"
  description = "Checks backing the Acme public API"
  sort_order  = 1
}

resource "solidping_check" "status" {
  check_group_uid = solidping_check_group.api.id
  type            = "http"
  config = jsonencode({
    url = "https://acme.com/health"
  })
}
