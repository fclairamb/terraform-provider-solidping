package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

func TestAccSLOResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_slo.test"
	sloName := "TF acc slo " + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_slo", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetSLO(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				// Check-scoped, with an explicit fast alert policy.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc slo check %[1]s"
  slug   = "tf-acc-slo-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/slo-%[1]s" })
}

resource "solidping_slo" "test" {
  name       = "%[2]s"
  slug       = "tf-acc-slo-%[1]s"
  check_uid  = solidping_check.test.id
  target_pct = 99.5
  timezone   = "Europe/Paris"

  alert_policy = [{
    kind      = "fast"
    threshold = 20
  }]
}
`, suffix, sloName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", sloName),
					resource.TestCheckResourceAttr(name, "slug", "tf-acc-slo-"+suffix),
					resource.TestCheckResourceAttr(name, "target_pct", "99.5"),
					resource.TestCheckResourceAttr(name, "timezone", "Europe/Paris"),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttr(name, "exclude_maintenance", "true"),
					resource.TestCheckResourceAttr(name, "alert_policy.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "alert_policy.*", map[string]string{
						"kind":        "fast",
						"threshold":   "20",
						"enabled":     "false",
						"severity":    "critical",
						"min_samples": "3",
					}),
					func(s *terraform.State) error {
						api := testAccClient()

						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("slo not in state")
						}

						policies, err := api.ListSLOAlertPolicies(context.Background(), rs.Primary.ID)
						if err != nil {
							return err
						}

						for _, p := range policies {
							if p.Kind == "fast" && p.Threshold != 20 {
								return fmt.Errorf("fast policy threshold = %v, want 20", p.Threshold)
							}
						}

						return nil
					},
				),
			},
			{
				// Import: the alert_policy block stays unmanaged until written.
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"alert_policy"},
			},
			{
				// Switch the scope to a check group and retune the policy.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc slo check %[1]s"
  slug   = "tf-acc-slo-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/slo-%[1]s" })
}

resource "solidping_check_group" "test" {
  name = "TF acc slo group %[1]s"
}

resource "solidping_slo" "test" {
  name            = "%[2]s renamed"
  slug            = "tf-acc-slo-%[1]s"
  check_group_uid = solidping_check_group.test.id
  target_pct      = 99.9
  timezone        = "UTC"

  alert_policy = [{
    kind        = "fast"
    threshold   = 20
    min_samples = 5
  }]
}
`, suffix, sloName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", sloName+" renamed"),
					resource.TestCheckResourceAttr(name, "target_pct", "99.9"),
					resource.TestCheckResourceAttr(name, "timezone", "UTC"),
					resource.TestCheckResourceAttrPair(name, "check_group_uid", "solidping_check_group.test", "id"),
					resource.TestCheckNoResourceAttr(name, "check_uid"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "alert_policy.*", map[string]string{
						"kind":        "fast",
						"threshold":   "20",
						"min_samples": "5",
					}),
					func(s *terraform.State) error {
						api := testAccClient()

						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("slo not in state")
						}

						slo, err := api.GetSLO(context.Background(), rs.Primary.ID)
						if err != nil {
							return err
						}

						if slo.CheckUID != nil {
							return fmt.Errorf("checkUid should have been cleared by the scope switch, got %q", *slo.CheckUID)
						}

						if slo.CheckGroupUID == nil {
							return fmt.Errorf("checkGroupUid should be set after the scope switch")
						}

						policies, err := api.ListSLOAlertPolicies(context.Background(), rs.Primary.ID)
						if err != nil {
							return err
						}

						for _, p := range policies {
							if p.Kind == "fast" && p.MinSamples != 5 {
								return fmt.Errorf("fast policy min_samples = %d, want 5", p.MinSamples)
							}

							if p.Kind == "fast" && p.Threshold != 20 {
								return fmt.Errorf("fast policy threshold = %v, want 20", p.Threshold)
							}
						}

						return nil
					},
				),
			},
			{
				// Omitting alert_policy leaves the policies unmanaged: no drift.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc slo check %[1]s"
  slug   = "tf-acc-slo-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/slo-%[1]s" })
}

resource "solidping_check_group" "test" {
  name = "TF acc slo group %[1]s"
}

resource "solidping_slo" "test" {
  name            = "%[2]s renamed"
  slug            = "tf-acc-slo-%[1]s"
  check_group_uid = solidping_check_group.test.id
  target_pct      = 99.9
  timezone        = "UTC"
}
`, suffix, sloName),
			},
			{
				// Both scopes at once is rejected at plan time.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc slo check %[1]s"
  slug   = "tf-acc-slo-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/slo-%[1]s" })
}

resource "solidping_check_group" "test" {
  name = "TF acc slo group %[1]s"
}

resource "solidping_slo" "test" {
  name            = "TF acc slo both %[1]s"
  check_uid       = solidping_check.test.id
  check_group_uid = solidping_check_group.test.id
}
`, suffix),
				ExpectError: regexp.MustCompile(`one \(and only one\)`),
			},
		},
	})
}

func TestAccReportScheduleResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_report_schedule.test"
	rsName := "TF acc report " + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_report_schedule", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetReportSchedule(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc report check %[1]s"
  slug   = "tf-acc-report-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/report-%[1]s" })
}

resource "solidping_check_group" "test" {
  name = "TF acc report group %[1]s"
}

resource "solidping_report_schedule" "test" {
  name      = "%[2]s"
  frequency = "weekly"
  timezone  = "Europe/Paris"

  recipients = [
    "tf-acc-%[1]s@example.com",
    "tf-acc-backup-%[1]s@example.com",
  ]

  check_uids       = [solidping_check.test.id]
  check_group_uids = [solidping_check_group.test.id]
}
`, suffix, rsName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", rsName),
					resource.TestCheckResourceAttr(name, "frequency", "weekly"),
					resource.TestCheckResourceAttr(name, "timezone", "Europe/Paris"),
					resource.TestCheckResourceAttr(name, "recipients.#", "2"),
					resource.TestCheckResourceAttr(name, "check_uids.#", "1"),
					resource.TestCheckResourceAttr(name, "check_group_uids.#", "1"),
					resource.TestCheckResourceAttr(name, "include_slos", "true"),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
				),
			},
			{
				// The server dedupes case-insensitively and trims the addresses
				// but keeps their casing: unique addresses round-trip verbatim.
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				// Clear the recipients and change the frequency.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc report check %[1]s"
  slug   = "tf-acc-report-check-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/report-%[1]s" })
}

resource "solidping_check_group" "test" {
  name = "TF acc report group %[1]s"
}

resource "solidping_report_schedule" "test" {
  name           = "%[2]s"
  frequency      = "monthly"
  recipients     = []
  check_uids     = [solidping_check.test.id]
  check_group_uids = [solidping_check_group.test.id]
}
`, suffix, rsName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "frequency", "monthly"),
					resource.TestCheckResourceAttr(name, "recipients.#", "0"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("report schedule not in state")
						}

						report, err := testAccClient().GetReportSchedule(context.Background(), rs.Primary.ID)
						if err != nil {
							return err
						}

						if len(report.Recipients) != 0 {
							return fmt.Errorf("recipients not cleared on the server: %v", report.Recipients)
						}

						return nil
					},
				),
			},
		},
	})
}
