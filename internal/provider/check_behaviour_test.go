package provider

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

func TestFailQuorumString(t *testing.T) {
	t.Parallel()

	for raw, want := range map[string]string{
		`"majority"`: "majority",
		`2`:          "2",
		`null`:       "default",
		``:           "default",
	} {
		if got := failQuorumString([]byte(raw)); got != want {
			t.Errorf("failQuorumString(%s) = %q, want %q", raw, got, want)
		}
	}
}

// TestAccCheckResource_behaviour covers the incident behaviour attributes: server defaults on
// create, every attribute set, then the optional ones dropped (back to their defaults).
func TestAccCheckResource_behaviour(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check.test"

	region := testAccFirstRegion(t)

	base := func(extra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc behaviour %[1]s"
  slug   = "tf-acc-behaviour-%[1]s"
  type   = "http"
  period = "00:05:00"
  config = jsonencode({ url = "https://acme.com/%[1]s" })
%[2]s
}
`, suffix, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				// Nothing set: the server defaults are read back.
				Config: base(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "degraded_enabled", "true"),
					resource.TestCheckResourceAttrSet(name, "degraded_failures"),
					resource.TestCheckResourceAttrSet(name, "flapping_window_seconds"),
					resource.TestCheckResourceAttr(name, "fail_quorum", "default"),
					resource.TestCheckResourceAttr(name, "traceroute_on_failure", "inherit"),
					resource.TestCheckNoResourceAttr(name, "region_pool"),
					resource.TestCheckNoResourceAttr(name, "region_spread"),
					resource.TestCheckNoResourceAttr(name, "reminder_interval_seconds"),
				),
			},
			{
				Config: base(fmt.Sprintf(`
  degraded_enabled         = true
  degraded_failures        = 3
  degraded_failures_window = 10
  degraded_slow            = 2
  degraded_slow_window     = 4
  slow_threshold_ms        = 1500
  fail_quorum              = "1"
  flap_backoff_factor      = 3
  flapping_window_seconds  = 3600
  max_recovery_multiplier  = 4
  region_pool              = [%q]
  region_spread            = "00:00:20"
  reminder_interval_seconds = 900
  traceroute_on_failure    = "off"
`, region)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "degraded_failures", "3"),
					resource.TestCheckResourceAttr(name, "degraded_failures_window", "10"),
					resource.TestCheckResourceAttr(name, "degraded_slow", "2"),
					resource.TestCheckResourceAttr(name, "degraded_slow_window", "4"),
					resource.TestCheckResourceAttr(name, "slow_threshold_ms", "1500"),
					resource.TestCheckResourceAttr(name, "fail_quorum", "1"),
					resource.TestCheckResourceAttr(name, "flap_backoff_factor", "3"),
					resource.TestCheckResourceAttr(name, "flapping_window_seconds", "3600"),
					resource.TestCheckResourceAttr(name, "max_recovery_multiplier", "4"),
					resource.TestCheckResourceAttr(name, "region_pool.0", region),
					resource.TestCheckResourceAttr(name, "placement", "auto"),
					resource.TestCheckResourceAttr(name, "region_spread", "00:00:20"),
					resource.TestCheckResourceAttr(name, "reminder_interval_seconds", "900"),
					resource.TestCheckResourceAttr(name, "traceroute_on_failure", "off"),
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config_sensitive"},
			},
			{
				// Dropped from the configuration: the optional ones go back to their default, the
				// server-defaulted ones keep their value.
				Config: base(`
  degraded_enabled = false
  fail_quorum      = "majority"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "degraded_enabled", "false"),
					resource.TestCheckResourceAttr(name, "degraded_failures", "3"),
					resource.TestCheckResourceAttr(name, "fail_quorum", "majority"),
					resource.TestCheckResourceAttr(name, "traceroute_on_failure", "off"),
					resource.TestCheckNoResourceAttr(name, "region_pool"),
					resource.TestCheckNoResourceAttr(name, "region_spread"),
					resource.TestCheckNoResourceAttr(name, "reminder_interval_seconds"),
				),
			},
		},
	})
}

// TestAccCheckResource_inverted covers the inverted result: off by default, set, imported, kept when
// the configuration drops it, then turned off.
func TestAccCheckResource_inverted(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check.test"

	config := func(extra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name   = "TF acc inverted %[1]s"
  slug   = "tf-acc-inverted-%[1]s"
  type   = "tcp"
  period = "00:05:00"
  config = jsonencode({ host = "acme.com", port = 23 })
%[2]s
}
`, suffix, extra)
	}

	skip := func() (bool, error) { return !serverAtLeast(0, 76), nil }

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check:  resource.TestCheckResourceAttr(name, "inverted", "false"),
			},
			{
				SkipFunc: skip,
				Config:   config("  inverted = true"),
				Check:    resource.TestCheckResourceAttr(name, "inverted", "true"),
			},
			{
				SkipFunc:                skip,
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"config_sensitive"},
			},
			{
				SkipFunc: skip,
				Config:   config(""),
				Check:    resource.TestCheckResourceAttr(name, "inverted", "true"),
			},
			{
				SkipFunc: skip,
				Config:   config("  inverted = false"),
				Check:    resource.TestCheckResourceAttr(name, "inverted", "false"),
			},
		},
	})
}

// testAccFirstRegion returns the slug of a cloud region of the test server.
func testAccFirstRegion(t *testing.T) string {
	t.Helper()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: TF_ACC is not set")
	}

	testAccPreCheck(t)

	regions, err := testAccClient().ListRegions(context.Background())
	if err != nil {
		t.Fatalf("listing the regions: %v", err)
	}

	for _, r := range regions {
		if r.Slug != "" && r.Slug[0] != '@' {
			return r.Slug
		}
	}

	t.Skip("the test server has no cloud region")

	return ""
}
