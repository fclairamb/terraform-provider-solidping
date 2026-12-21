package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccOrgSettingsResource takes the settings over, imports them, changes them and sets them back
// to the defaults of a new organization (destroying the resource leaves them as they are).
func TestAccOrgSettingsResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_org_settings.test"

	config := func(settings string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_escalation_policy" "test" {
  name = "TF acc settings %[1]s"

  step = [
    {
      delay_seconds = 0
      target        = [{ type = "all_admins" }]
    },
  ]
}

resource "solidping_org_settings" "test" {
  %[2]s
}
`, suffix, settings)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`
  registration_email_pattern        = ".*@acme\\.com$"
  session_max_duration_seconds      = 86400
  default_escalation_policy_uid     = solidping_escalation_policy.test.id
  traceroute_on_failure             = false
  availability_exclude_maintenance  = false
  reminder_interval_seconds         = 3600
  audit_retention_days              = 730
  status_page_allowed_embed_origins = ["https://intranet.acme.com", "https://*.acme.com"]
  require_two_factor                = false
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", os.Getenv(envOrg)),
					resource.TestCheckResourceAttr(name, "registration_email_pattern", `.*@acme\.com$`),
					resource.TestCheckResourceAttr(name, "session_max_duration_seconds", "86400"),
					resource.TestCheckResourceAttrPair(name, "default_escalation_policy_uid",
						"solidping_escalation_policy.test", "id"),
					resource.TestCheckResourceAttr(name, "traceroute_on_failure", "false"),
					resource.TestCheckResourceAttr(name, "availability_exclude_maintenance", "false"),
					resource.TestCheckResourceAttr(name, "reminder_interval_seconds", "3600"),
					resource.TestCheckResourceAttr(name, "audit_retention_days", "730"),
					resource.TestCheckResourceAttr(name, "audit_retention_effective_days", "730"),
					resource.TestCheckResourceAttr(name, "audit_retention_source", "organization"),
					resource.TestCheckResourceAttrSet(name, "audit_retention_default_days"),
					resource.TestCheckResourceAttrSet(name, "audit_retention_max_days"),
					resource.TestCheckResourceAttr(name, "status_page_allowed_embed_origins.#", "2"),
					resource.TestCheckResourceAttr(name, "require_two_factor", "false"),
					resource.TestCheckResourceAttrSet(name, "inheriting_check_count"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     os.Getenv(envOrg),
				ImportStateVerify: true,
				// Counts move with the checks other tests create.
				ImportStateVerifyIgnore: []string{"inheriting_check_count", "members_without_two_factor"},
			},
			{
				// The defaults of a new organization; the session duration, the policy and the audit
				// retention are cleared by leaving them out.
				Config: config(`
  registration_email_pattern        = ""
  traceroute_on_failure             = true
  availability_exclude_maintenance  = true
  reminder_interval_seconds         = 0
  status_page_allowed_embed_origins = []
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "registration_email_pattern", ""),
					resource.TestCheckNoResourceAttr(name, "session_max_duration_seconds"),
					resource.TestCheckNoResourceAttr(name, "default_escalation_policy_uid"),
					resource.TestCheckNoResourceAttr(name, "audit_retention_days"),
					resource.TestCheckResourceAttr(name, "audit_retention_source", "server"),
					resource.TestCheckResourceAttrPair(name, "audit_retention_effective_days",
						name, "audit_retention_default_days"),
					resource.TestCheckResourceAttr(name, "traceroute_on_failure", "true"),
					resource.TestCheckResourceAttr(name, "reminder_interval_seconds", "0"),
					resource.TestCheckResourceAttr(name, "status_page_allowed_embed_origins.#", "0"),
				),
			},
		},
	})
}

// TestAccOrgDefaultRegionsResource sets the default regions, imports them and empties them.
func TestAccOrgDefaultRegionsResource(t *testing.T) {
	name := "solidping_org_default_regions.test"
	region := testAccFirstRegion(t)

	config := func(regions string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_default_regions" "test" {
  regions = %s
}
`, regions)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf("[%q]", region)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "regions.#", "1"),
					resource.TestCheckResourceAttr(name, "regions.0", region),
					resource.TestCheckResourceAttrSet(name, "inherited.#"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     os.Getenv(envOrg),
				ImportStateVerify: true,
			},
			{
				Config: config("[]"),
				Check:  resource.TestCheckResourceAttr(name, "regions.#", "0"),
			},
		},
	})
}
