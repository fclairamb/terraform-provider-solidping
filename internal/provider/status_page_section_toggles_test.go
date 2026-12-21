package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccStatusPageResource_sectionToggles covers the "Recent updates" and "Past incidents"
// section toggles of the public page (SolidPing 0.73 and later): default (shown), hidden, import,
// shown again.
func TestAccStatusPageResource_sectionToggles(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	page := "solidping_status_page.test"

	config := func(toggles string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc toggles %[1]s"
  slug = "tf-acc-toggles-%[1]s"
  %[2]s
}
`, suffix, toggles)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)

			// `recentUpdates` and `pastIncidents` settings ship in v0.73.0.
			if !serverAtLeast(73) {
				t.Skip("show_recent_updates and show_past_incidents require SolidPing 0.73 or later")
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Omitted: the server shows both sections by default.
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "show_subscriptions", "true"),
					resource.TestCheckResourceAttr(page, "show_recent_updates", "true"),
					resource.TestCheckResourceAttr(page, "show_past_incidents", "true"),
				),
			},
			{
				Config: config("show_recent_updates = false\n  show_past_incidents = false"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "show_subscriptions", "true"),
					resource.TestCheckResourceAttr(page, "show_recent_updates", "false"),
					resource.TestCheckResourceAttr(page, "show_past_incidents", "false"),
				),
			},
			{
				ResourceName:      page,
				ImportState:       true,
				ImportStateIdFunc: importID(page),
				ImportStateVerify: true,
			},
			{
				Config: config("show_recent_updates = true\n  show_past_incidents = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "show_recent_updates", "true"),
					resource.TestCheckResourceAttr(page, "show_past_incidents", "true"),
				),
			},
		},
	})
}
