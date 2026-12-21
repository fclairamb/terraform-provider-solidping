package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// --- Unit tests (validators) ---

func TestHandoffTimeValidator(t *testing.T) {
	t.Parallel()

	req := validator.StringRequest{Path: path.Root("handoff_time")}

	validate := func(value string) []string {
		req.ConfigValue = types.StringValue(value)
		resp := validator.StringResponse{}

		handoffTimeValidator{}.ValidateString(context.Background(), req, &resp)

		out := make([]string, 0, len(resp.Diagnostics))
		for _, d := range resp.Diagnostics {
			out = append(out, d.Summary())
		}

		return out
	}

	for _, s := range []string{"00:00", "09:30", "23:59"} {
		if errs := validate(s); len(errs) != 0 {
			t.Errorf("`%s` should be valid, got %v", s, errs)
		}
	}

	for _, s := range []string{"9:30", "24:00", "12:60", "0900", "12:5", ""} {
		if errs := validate(s); len(errs) == 0 {
			t.Errorf("`%s` should be invalid", s)
		}
	}
}

func TestOverrideWindowValidator(t *testing.T) {
	t.Parallel()

	start := timetypes.NewRFC3339ValueMust("2027-02-10T00:00:00Z")

	if overrideWindowInvalid(start, timetypes.NewRFC3339ValueMust("2027-02-11T00:00:00Z")) {
		t.Error("end after start should be valid")
	}

	for _, end := range []timetypes.RFC3339{
		timetypes.NewRFC3339ValueMust("2027-02-10T00:00:00Z"),
		timetypes.NewRFC3339ValueMust("2027-02-09T00:00:00Z"),
	} {
		if !overrideWindowInvalid(start, end) {
			t.Errorf("end_at %s should be flagged", end)
		}
	}
}

// --- Acceptance tests ---

// testAccUserUID returns the uid of the test organization's admin member (the
// schedules and overrides need a real org member).
func testAccUserUID(t *testing.T) string {
	t.Helper()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests are skipped unless TF_ACC is set")
	}

	testAccPreCheck(t)

	members, err := testAccClient().ListOrgMembers(context.Background())
	if err != nil {
		t.Fatalf("list org members: %v", err)
	}

	for i := range members {
		if members[i].UserUID != "" {
			return members[i].UserUID
		}
	}

	t.Fatal("no member in the test organization")

	return ""
}

func TestAccEscalationPolicyResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_escalation_policy.test"
	userUID := testAccUserUID(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_escalation_policy", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetEscalationPolicy(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_escalation_policy" "test" {
  name                 = "TF acc %[1]s"
  description          = "Created by the acceptance tests"
  repeat_max           = 2
  repeat_after_seconds = 600

  step = [
    {
      delay_seconds = 0
      target        = [{ type = "all_admins" }]
    },
    {
      delay_seconds = 900
      target        = [{ type = "user", target_uid = "%[2]s" }]
    },
  ]
}

data "solidping_escalation_policy" "by_uid" {
  uid = solidping_escalation_policy.test.id
}
`, suffix, userUID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "repeat_max", "2"),
					resource.TestCheckResourceAttr(name, "repeat_after_seconds", "600"),
					resource.TestCheckResourceAttr(name, "step.#", "2"),
					resource.TestCheckResourceAttr(name, "step.0.target.0.type", "all_admins"),
					resource.TestCheckResourceAttr(name, "step.1.target.0.type", "user"),
					resource.TestCheckResourceAttr(name, "step.1.target.0.target_uid", userUID),
					resource.TestCheckResourceAttr("data.solidping_escalation_policy.by_uid", "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr("data.solidping_escalation_policy.by_uid", "step_count", "2"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				// Update: reorder the steps (full replace, new delay), drop the
				// description, stop repeating.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_escalation_policy" "test" {
  name       = "TF acc %[1]s updated"
  repeat_max = 0

  step = [
    {
      delay_seconds = 300
      target        = [{ type = "user", target_uid = "%[2]s" }]
    },
    {
      delay_seconds = 0
      target        = [{ type = "all_admins" }]
    },
    {
      delay_seconds = 60
      target        = [{ type = "schedule", target_uid = solidping_on_call_schedule.help.id }]
    },
  ]
}

resource "solidping_on_call_schedule" "help" {
  name          = "TF acc %[1]s helper"
  timezone      = "UTC"
  rotation_type = "daily"
  handoff_time  = "09:00"
  start_at      = "2027-01-04T09:00:00Z"
}
`, suffix, userUID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" updated"),
					resource.TestCheckResourceAttr(name, "repeat_max", "0"),
					resource.TestCheckResourceAttr(name, "repeat_after_seconds", "600"),
					resource.TestCheckResourceAttr(name, "step.#", "3"),
					resource.TestCheckResourceAttr(name, "step.0.delay_seconds", "300"),
					resource.TestCheckResourceAttr(name, "step.2.target.0.type", "schedule"),
					func(s *terraform.State) error {
						policy, err := testAccClient().GetEscalationPolicy(
							context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if policy.Description != nil && *policy.Description != "" {
							return fmt.Errorf("description should be cleared, got %q", *policy.Description)
						}

						if len(policy.Steps) != 3 {
							return fmt.Errorf("expected 3 steps, got %d", len(policy.Steps))
						}

						return nil
					},
				),
			},
			{
				// A 0-step policy is a silent policy: `steps = []` must round-trip.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_escalation_policy" "test" {
  name  = "TF acc %[1]s silent"
  step  = []
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" silent"),
					resource.TestCheckResourceAttr(name, "step.#", "0"),
					func(s *terraform.State) error {
						policy, err := testAccClient().GetEscalationPolicy(
							context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(policy.Steps) != 0 {
							return fmt.Errorf("expected a silent policy, got %+v", policy.Steps)
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccOnCallScheduleResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_on_call_schedule.test"
	userUID := testAccUserUID(t)

	var uidBefore string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_on_call_schedule", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetOnCallSchedule(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name            = "TF acc %[1]s"
  description     = "Weekly rotation"
  timezone        = "Europe/Paris"
  rotation_type   = "weekly"
  handoff_time    = "09:30"
  handoff_weekday = 0
  start_at        = "2027-01-04T09:30:00Z"

  user_uids = ["%[2]s"]
}

data "solidping_on_call_schedule" "by_uid" {
  uid = solidping_on_call_schedule.test.id
}
`, suffix, userUID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "rotation_type", "weekly"),
					resource.TestCheckResourceAttr(name, "handoff_time", "09:30"),
					resource.TestCheckResourceAttr(name, "handoff_weekday", "0"),
					resource.TestCheckResourceAttr(name, "timezone", "Europe/Paris"),
					resource.TestCheckResourceAttr(name, "user_uids.#", "1"),
					resource.TestCheckResourceAttr(name, "user_uids.0", userUID),
					resource.TestCheckResourceAttr(name, "ical_enabled", "false"),
					resource.TestCheckResourceAttrPair("data.solidping_on_call_schedule.by_uid", "id", name, "id"),
					resource.TestCheckResourceAttr("data.solidping_on_call_schedule.by_uid", "rotation_type", "weekly"),
					func(s *terraform.State) error {
						uidBefore = s.RootModule().Resources[name].Primary.ID

						return nil
					},
				),
			},
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"start_at"},
			},
			{
				// Rename and clear the roster (`[]` is the clear mechanism).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name            = "TF acc %[1]s renamed"
  timezone        = "Europe/Paris"
  rotation_type   = "weekly"
  handoff_time    = "09:30"
  handoff_weekday = 0
  start_at        = "2027-01-04T09:30:00Z"
  user_uids       = []
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "user_uids.#", "0"),
					func(s *terraform.State) error {
						schedule, err := testAccClient().GetOnCallSchedule(
							context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(schedule.UserUIDs) != 0 {
							return fmt.Errorf("roster should be empty, got %v", schedule.UserUIDs)
						}

						return nil
					},
				),
			},
			{
				// Omitting handoff_weekday on a weekly schedule keeps the server
				// value (the API cannot clear it) and does not replace or drift.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name          = "TF acc %[1]s renamed"
  timezone      = "Europe/Paris"
  rotation_type = "weekly"
  handoff_time  = "09:30"
  start_at      = "2027-01-04T09:30:00Z"
  user_uids     = []
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "handoff_weekday", "0"),
					func(s *terraform.State) error {
						if s.RootModule().Resources[name].Primary.ID != uidBefore {
							return fmt.Errorf("omitting handoff_weekday should not replace the schedule")
						}
						return nil
					},
				),
			},
			{
				// A daily↔weekly switch cannot be patched (the server cannot
				// clear handoffWeekday): the schedule is replaced, new uid.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name          = "TF acc %[1]s renamed"
  timezone      = "Europe/Paris"
  rotation_type = "daily"
  handoff_time  = "09:30"
  start_at      = "2027-01-04T09:30:00Z"

  user_uids = ["%[2]s"]
}
`, suffix, userUID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "rotation_type", "daily"),
					func(s *terraform.State) error {
						uid := s.RootModule().Resources[name].Primary.ID
						if uid == uidBefore {
							return fmt.Errorf("the schedule should have been replaced, uid still %s", uid)
						}

						return nil
					},
				),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "bad" {
  name          = "TF acc %[1]s bad"
  timezone      = "UTC"
  rotation_type = "daily"
  handoff_time  = "9:30"
  start_at      = "2027-01-04T09:00:00Z"
}
`, suffix),
				ExpectError: regexp.MustCompile(`must be a 24h`),
			},
			{
				// The last step must be valid: the destroy plan replays it.
				Config: testAccProviderConfig,
			},
		},
	})
}

func TestAccOnCallScheduleOverrideResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_on_call_schedule_override.test"
	schedule := "solidping_on_call_schedule.test"
	userUID := testAccUserUID(t)

	var overrideUIDBefore string

	config := func(start string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name          = "TF acc %[1]s"
  timezone      = "UTC"
  rotation_type = "daily"
  handoff_time  = "09:00"
  start_at      = "2027-01-04T09:00:00Z"
}

resource "solidping_on_call_schedule_override" "test" {
  schedule_uid = solidping_on_call_schedule.test.id
  user_uid     = "%[2]s"
  start_at     = "%[3]s"
  end_at       = "2027-02-11T00:00:00Z"
  reason       = "Covering for the primary"
}
`, suffix, userUID, start)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_on_call_schedule_override", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			overrides, err := api.ListOnCallOverrides(ctx, rs.Primary.Attributes["schedule_uid"])
			if err != nil {
				return err
			}

			for i := range overrides {
				if overrides[i].UID == rs.Primary.ID {
					return fmt.Errorf("override %s still exists", rs.Primary.ID)
				}
			}

			return nil
		}),
		Steps: []resource.TestStep{
			{
				Config: config("2027-02-10T00:00:00Z"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "reason", "Covering for the primary"),
					resource.TestCheckResourceAttrSet(name, "created_by_uid"),
					resource.TestCheckResourceAttrPair(name, "schedule_uid", schedule, "id"),
					func(s *terraform.State) error {
						overrideUIDBefore = s.RootModule().Resources[name].Primary.ID

						// The wire format is PascalCase: a plain JSON decode
						// into the client type proves it round-trips.
						overrides, err := testAccClient().ListOnCallOverrides(
							context.Background(), s.RootModule().Resources[schedule].Primary.ID)
						if err != nil {
							return err
						}

						if len(overrides) != 1 || overrides[0].UID != overrideUIDBefore ||
							overrides[0].UserUID != userUID {
							return fmt.Errorf("unexpected overrides: %+v", overrides)
						}

						return nil
					},
				),
			},
			{
				ResourceName: name,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[name]

					return os.Getenv(envOrg) + "/" + rs.Primary.Attributes["schedule_uid"] + "/" + rs.Primary.ID, nil
				},
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"start_at", "end_at"},
			},
			{
				// Changing start_at replaces the override (the API has no
				// update): a new uid is minted.
				Config: config("2027-02-10T08:00:00Z"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "start_at", "2027-02-10T08:00:00Z"),
					func(s *terraform.State) error {
						uid := s.RootModule().Resources[name].Primary.ID
						if uid == overrideUIDBefore {
							return fmt.Errorf("the override should have been replaced, uid still %s", uid)
						}

						return nil
					},
				),
			},
			{
				Config: testAccProviderConfig + `
resource "solidping_on_call_schedule_override" "bad" {
  schedule_uid = "00000000-0000-0000-0000-000000000000"
  user_uid     = "00000000-0000-0000-0000-000000000000"
  start_at     = "2027-02-10T00:00:00Z"
  end_at       = "2027-02-10T00:00:00Z"
}
`,
				ExpectError: regexp.MustCompile(`end_at. must be after .start_at`),
			},
			{
				// The last step must be valid: the destroy plan replays it.
				Config: testAccProviderConfig,
			},
		},
	})
}

// TestAccOnCallScheduleResource_icalFeed enables the iCal feed, rotates it and turns it off.
func TestAccOnCallScheduleResource_icalFeed(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_on_call_schedule.test"
	// The server answers 500 for the feed of an empty roster: give it one user.
	userUID := testAccUserUID(t)

	var firstURL string

	config := func(feed string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_on_call_schedule" "test" {
  name          = "TF acc ical %[1]s"
  timezone      = "UTC"
  rotation_type = "daily"
  handoff_time  = "09:00"
  start_at      = "2027-01-04T09:00:00Z"
  user_uids     = ["%[3]s"]
  %[2]s
}
`, suffix, feed, userUID)
	}

	// feedServes checks whether the current URL (or the first one) answers 200.
	feedServes := func(first, served bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			url := s.RootModule().Resources[name].Primary.Attributes["ical_feed_url"]
			if first {
				url = firstURL
			}

			resp, err := http.Get(url) //nolint:gosec,noctx // URL of the test server
			if err != nil {
				return err
			}

			_ = resp.Body.Close()

			if (resp.StatusCode == http.StatusOK) != served {
				return fmt.Errorf("GET %s: status %d, served should be %v", url, resp.StatusCode, served)
			}

			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ical_enabled", "false"),
					resource.TestCheckNoResourceAttr(name, "ical_feed_url"),
				),
			},
			{
				Config: config(`ical_enabled = true`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ical_enabled", "true"),
					resource.TestMatchResourceAttr(name, "ical_feed_url", regexp.MustCompile(`/feed\.ics$`)),
					feedServes(false, true),
					func(s *terraform.State) error {
						firstURL = s.RootModule().Resources[name].Primary.Attributes["ical_feed_url"]

						return nil
					},
				),
			},
			{
				Config: config("ical_enabled = true\n  ical_rotation = \"1\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						if s.RootModule().Resources[name].Primary.Attributes["ical_feed_url"] == firstURL {
							return fmt.Errorf("rotating should change the feed URL")
						}

						return nil
					},
					feedServes(false, true),
					feedServes(true, false),
				),
			},
			{
				Config: config(`ical_enabled = false`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "ical_enabled", "false"),
					resource.TestCheckNoResourceAttr(name, "ical_feed_url"),
				),
			},
		},
	})
}
