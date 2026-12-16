# A service incident update, scoped to a section and a check, with a link to
# the postmortem.
resource "solidping_status_update" "incident" {
  status_page_uid = solidping_status_page.public.id
  section_uid     = solidping_status_page_section.core.id
  check_uid       = solidping_check.database.id

  kind          = "investigating"
  title         = "Investigating elevated error rates"
  body_markdown = "We are investigating elevated error rates on the API."
  link_url      = "https://status.acme.com/blog/postmortem-draft"
}

# The same update with per-language translations.
resource "solidping_status_update" "translated" {
  status_page_uid = solidping_status_page.public.id
  section_uid     = solidping_status_page_section.core.id

  kind          = "maintenance"
  title         = "Scheduled maintenance"
  body_markdown = "The API is read-only during the window."

  translations = jsonencode({
    fr = {
      title = "Maintenance planifiée"
      body  = "L'API est en lecture seule pendant l'intervention."
    }
    de = {
      title = "Geplante Wartung"
      body  = "Die API ist während des Wartungsfensters schreibgeschützt."
    }
  })
}
