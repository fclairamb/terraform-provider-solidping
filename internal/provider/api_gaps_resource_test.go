package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// TestAccCheckGroupResource_parent covers nested check groups: create under a parent, import,
// move to the top level.
func TestAccCheckGroupResource_parent(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	child := "solidping_check_group.child"

	config := func(parent string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "parent" {
  name = "TF acc parent %[1]s"
}

resource "solidping_check_group" "child" {
  name = "TF acc child %[1]s"
  %[2]s
}
`, suffix, parent)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`parent_uid = solidping_check_group.parent.id`),
				Check: resource.TestCheckResourceAttrPair(child, "parent_uid",
					"solidping_check_group.parent", "id"),
			},
			{
				ResourceName:      child,
				ImportState:       true,
				ImportStateIdFunc: importID(child),
				ImportStateVerify: true,
			},
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr(child, "parent_uid"),
			},
		},
	})
}

// TestAccMaintenanceWindowResource_statusPages publishes a window on a status page, then makes it
// internal again.
func TestAccMaintenanceWindowResource_statusPages(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_maintenance_window.test"

	config := func(extra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc mw %[1]s"
  slug = "tf-acc-mw-%[1]s"
}

resource "solidping_maintenance_window" "test" {
  title    = "TF acc %[1]s"
  start_at = "2099-01-01T00:00:00Z"
  end_at   = "2099-01-01T02:00:00Z"
  %[2]s
}
`, suffix, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "status_page_uids.#"),
					resource.TestCheckResourceAttr(name, "notify_subscribers", "false"),
				),
			},
			{
				Config: config(`
  status_page_uids   = [solidping_status_page.test.id]
  notify_subscribers = true
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "status_page_uids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(name, "status_page_uids.*", "solidping_status_page.test", "id"),
					resource.TestCheckResourceAttr(name, "notify_subscribers", "true"),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"start_at", "end_at"},
			},
			{
				Config: config(`notify_subscribers = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "status_page_uids.#"),
					resource.TestCheckResourceAttr(name, "notify_subscribers", "false"),
				),
			},
		},
	})
}

// TestAccStatusPageResource_display covers the maintenance days, availability thresholds, theme,
// the display settings of a section and the auto-publish override of a component.
func TestAccStatusPageResource_display(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	page := "solidping_status_page.test"
	section := "solidping_status_page_section.test"

	config := func(pageExtra, sectionExtra, resourceExtra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc display %[1]s"
  slug   = "tf-acc-display-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/%[1]s" })
}

resource "solidping_status_page" "test" {
  name               = "TF acc display %[1]s"
  slug               = "tf-acc-display-%[1]s"
  show_subscriptions = false
  %[2]s
}

resource "solidping_status_page_section" "test" {
  status_page_uid = solidping_status_page.test.id
  name            = "Components"
  %[3]s

  resources = [
    { check_uid = solidping_check.test.id %[4]s },
  ]
}
`, suffix, pageExtra, sectionExtra, resourceExtra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "maintenance_past_days", "7"),
					resource.TestCheckResourceAttr(page, "maintenance_upcoming_days", "7"),
					resource.TestCheckNoResourceAttr(page, "availability.%"),
					resource.TestCheckNoResourceAttr(page, "theme"),
					resource.TestCheckResourceAttr(section, "columns", "1"),
					resource.TestCheckResourceAttr(section, "collapsed_by_default", "false"),
					resource.TestCheckNoResourceAttr(section, "resources.0.auto_publish"),
				),
			},
			{
				Config: config(`
  maintenance_past_days     = 3
  maintenance_upcoming_days = 14
  availability = {
    threshold_up       = 99.5
    threshold_degraded = 98
  }
  theme = jsonencode({ radius = 4 })
`, `
  columns              = 2
  collapsed_by_default = true
`, `, auto_publish = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "maintenance_past_days", "3"),
					resource.TestCheckResourceAttr(page, "maintenance_upcoming_days", "14"),
					resource.TestCheckResourceAttr(page, "availability.threshold_up", "99.5"),
					resource.TestCheckResourceAttr(page, "availability.threshold_degraded", "98"),
					resource.TestCheckNoResourceAttr(page, "availability.exclude_maintenance"),
					resource.TestCheckResourceAttr(page, "theme", `{"radius":4}`),
					resource.TestCheckResourceAttr(page, "show_subscriptions", "false"),
					resource.TestCheckResourceAttr(section, "columns", "2"),
					resource.TestCheckResourceAttr(section, "collapsed_by_default", "true"),
					resource.TestCheckResourceAttr(section, "resources.0.auto_publish", "false"),
				),
			},
			{
				ResourceName:            page,
				ImportState:             true,
				ImportStateIdFunc:       importID(page),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName: section,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[section]

					return os.Getenv(envOrg) + "/" + rs.Primary.Attributes["status_page_uid"] + "/" + rs.Primary.ID, nil
				},
				ImportStateVerify: true,
			},
			{
				// Dropped: the availability thresholds and the theme go back to the defaults, the
				// component back to the page setting.
				Config: config(`maintenance_past_days = 0`, `columns = 3`, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "maintenance_past_days", "0"),
					resource.TestCheckNoResourceAttr(page, "availability.%"),
					resource.TestCheckNoResourceAttr(page, "theme"),
					resource.TestCheckResourceAttr(page, "show_subscriptions", "false"),
					resource.TestCheckResourceAttr(section, "columns", "3"),
					resource.TestCheckNoResourceAttr(section, "resources.0.auto_publish"),
				),
			},
		},
	})
}
