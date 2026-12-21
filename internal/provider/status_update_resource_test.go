package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

func TestAccStatusUpdateResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_status_update.test"
	var createdUID string

	pageAndCheck := fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc %[1]s"
  slug = "tf-acc-%[1]s"
}

resource "solidping_check" "a" {
  type   = "http"
  config = jsonencode({ url = "https://acme.com/su-%[1]s" })
}

resource "solidping_status_page_section" "core" {
  status_page_uid = solidping_status_page.test.id
  name            = "Core"

  resources = [{ check_uid = solidping_check.a.id }]
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_status_update", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetStatusUpdate(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				// Create, scoped to a section and a check, with a link and translations.
				Config: testAccProviderConfig + pageAndCheck + fmt.Sprintf(`
resource "solidping_status_update" "test" {
  status_page_uid = solidping_status_page.test.id
  section_uid     = solidping_status_page_section.core.id
  check_uid       = solidping_check.a.id

  kind          = "investigating"
  title         = "TF acc %[1]s"
  body_markdown = "Something is wrong."
  link_url      = "https://acme.com/blog/%[1]s"

  translations = jsonencode({
    fr = {
      title = "TF acc %[1]s (FR)"
      body  = "Quelque chose ne va pas."
    }
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "kind", "investigating"),
					resource.TestCheckResourceAttr(name, "title", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "link_url", "https://acme.com/blog/"+suffix),
					resource.TestCheckResourceAttrPair(name, "section_uid", "solidping_status_page_section.core", "id"),
					resource.TestCheckResourceAttrPair(name, "check_uid", "solidping_check.a", "id"),
					resource.TestCheckResourceAttrSet(name, "published_at"),
					resource.TestCheckResourceAttrSet(name, "author_uid"),
					resource.TestCheckNoResourceAttr(name, "incident_publication_uid"),
					func(s *terraform.State) error {
						createdUID = s.RootModule().Resources[name].Primary.ID

						update, err := testAccClient().GetStatusUpdate(context.Background(), createdUID)
						if err != nil {
							return err
						}

						if update.SectionUID == nil || update.CheckUID == nil {
							return fmt.Errorf("section/check links missing on the server: %+v", update)
						}

						if len(update.Translations) != 1 {
							return fmt.Errorf("unexpected translations: %+v", update.Translations)
						}

						return nil
					},
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				// Change kind, title, body and the link.
				Config: testAccProviderConfig + pageAndCheck + fmt.Sprintf(`
resource "solidping_status_update" "test" {
  status_page_uid = solidping_status_page.test.id
  section_uid     = solidping_status_page_section.core.id
  check_uid       = solidping_check.a.id

  kind          = "identified"
  title         = "TF acc %[1]s identified"
  body_markdown = "The cause is found."
  link_url      = "https://acme.com/blog/%[1]s/v2"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "kind", "identified"),
					resource.TestCheckResourceAttr(name, "title", "TF acc "+suffix+" identified"),
					resource.TestCheckResourceAttr(name, "body_markdown", "The cause is found."),
					resource.TestCheckResourceAttr(name, "link_url", "https://acme.com/blog/"+suffix+"/v2"),
					resource.TestCheckNoResourceAttr(name, "translations"),
				),
			},
			{
				// Remove section_uid, check_uid, link_url and translations from the
				// configuration: the presence-aware PATCH sends nulls and clears them
				// on the server.
				Config: testAccProviderConfig + pageAndCheck + fmt.Sprintf(`
resource "solidping_status_update" "test" {
  status_page_uid = solidping_status_page.test.id

  kind          = "resolved"
  title         = "TF acc %[1]s resolved"
  body_markdown = "All clear."
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "kind", "resolved"),
					resource.TestCheckNoResourceAttr(name, "section_uid"),
					resource.TestCheckNoResourceAttr(name, "check_uid"),
					resource.TestCheckNoResourceAttr(name, "link_url"),
					resource.TestCheckNoResourceAttr(name, "translations"),
					func(_ *terraform.State) error {
						update, err := testAccClient().GetStatusUpdate(context.Background(), createdUID)
						if err != nil {
							return err
						}

						if update.SectionUID != nil || update.CheckUID != nil || update.IncidentUID != nil {
							return fmt.Errorf("UIDs not cleared on the server: %+v", update)
						}

						if update.LinkURL != nil {
							return fmt.Errorf("link_url not cleared on the server: %s", *update.LinkURL)
						}

						if len(update.Translations) != 0 {
							return fmt.Errorf("translations not cleared on the server: %+v", update.Translations)
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccStatusUpdateResource_validation(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	page := fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc %[1]s"
  slug = "tf-acc-%[1]s"
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// An empty UID string is refused at plan time (the API would answer a
				// validation error; null is the clear signal).
				Config: testAccProviderConfig + page + `
resource "solidping_status_update" "test" {
  status_page_uid = solidping_status_page.test.id
  section_uid     = ""

  kind          = "info"
  title         = "Empty section UID"
  body_markdown = "Refused."
}
`,
				ExpectError: regexp.MustCompile(`(?s)Empty UID|empty UID`),
			},
			{
				Config: testAccProviderConfig + page + fmt.Sprintf(`
resource "solidping_status_update" "test" {
  status_page_uid = solidping_status_page.test.id

  kind          = "info"
  title         = "Bad link"
  body_markdown = "Refused."
  link_url      = "ftp://%[1]s.acme.com/nope"
}
`, suffix),
				ExpectError: regexp.MustCompile(`Invalid link URL`),
			},
		},
	})
}
