package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// importID builds the `org/uid` import address of a resource in the state.
func importID(name string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return "", fmt.Errorf("resource %s not in state", name)
		}

		return os.Getenv(envOrg) + "/" + rs.Primary.ID, nil
	}
}

// checkDestroyed fails when a resource of the given type still exists.
func checkDestroyed(typeName string, get func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		api := testAccClient()

		for name, rs := range s.RootModule().Resources {
			if rs.Type != typeName {
				continue
			}

			err := get(context.Background(), api, rs)
			if err == nil {
				return fmt.Errorf("%s still exists", name)
			}

			if !client.IsNotFound(err) {
				return fmt.Errorf("%s: %w", name, err)
			}
		}

		return nil
	}
}

func TestAccCheckResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name        = "TF acc %[1]s"
  slug        = "tf-acc-%[1]s"
  description = "Created by the acceptance tests"
  type        = "http"
  period      = "00:05:00"

  config = jsonencode({
    url     = "https://acme.com/%[1]s"
    headers = { "X-Probe" = "terraform" }
  })

  config_sensitive = jsonencode({
    basicAuth = "alice:s3cret-%[1]s"
  })

  labels = {
    env  = "test"
    team = "platform"
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "slug", "tf-acc-"+suffix),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttr(name, "period", "00:05:00"),
					resource.TestCheckResourceAttr(name, "labels.env", "test"),
					resource.TestCheckResourceAttrSet(name, "placement"),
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
				// Rename, disable, drop the description, the labels and the secrets.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  name    = "TF acc %[1]s renamed"
  slug    = "tf-acc-%[1]s"
  type    = "http"
  period  = "00:10:00"
  enabled = false

  config = jsonencode({
    url = "https://acme.com/%[1]s/v2"
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "enabled", "false"),
					resource.TestCheckResourceAttr(name, "period", "00:10:00"),
					resource.TestCheckNoResourceAttr(name, "description"),
					resource.TestCheckNoResourceAttr(name, "labels.%"),
					func(s *terraform.State) error {
						check, err := testAccClient().GetCheck(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(check.Labels) != 0 || check.Description != nil && *check.Description != "" {
							return fmt.Errorf("labels/description not cleared on the server: %+v", check)
						}

						if len(check.ConfigPrivateKeys) != 0 {
							return fmt.Errorf("secrets not cleared on the server: %v", check.ConfigPrivateKeys)
						}

						if _, ok := check.Config["headers"]; ok {
							return fmt.Errorf("headers not removed from the server config: %v", check.Config)
						}

						return nil
					},
				),
			},
			{
				// Minimal check: the server names it.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "minimal" {
  type   = "tcp"
  config = jsonencode({ host = "%[1]s.acme.com", port = 443 })
}

data "solidping_check" "by_slug" {
  slug = solidping_check.minimal.slug
}

data "solidping_check" "by_uid" {
  uid = solidping_check.minimal.id
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("solidping_check.minimal", "name"),
					resource.TestCheckResourceAttrSet("solidping_check.minimal", "slug"),
					resource.TestCheckResourceAttrPair("data.solidping_check.by_slug", "id", "solidping_check.minimal", "id"),
					resource.TestCheckResourceAttrPair("data.solidping_check.by_uid", "slug", "solidping_check.minimal", "slug"),
					resource.TestCheckResourceAttr("data.solidping_check.by_uid", "type", "tcp"),
				),
			},
		},
	})
}

func TestAccCheckResource_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + `
resource "solidping_check" "test" {
  type   = "http"
  period = "60s"
  config = jsonencode({ url = "https://acme.com" })
}
`,
				ExpectError: regexp.MustCompile(`HH:MM:SS`),
			},
			{
				// The API error shape reaches the diagnostics.
				Config: testAccProviderConfig + `
resource "solidping_check" "test" {
  type   = "http"
  config = jsonencode({})
}
`,
				ExpectError: regexp.MustCompile(`(?s)VALIDATION_ERROR|url`),
			},
		},
	})
}

func TestAccCheckGroupResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check_group.test"
	var createdUID string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check_group", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheckGroup(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "test" {
  name        = "TF acc %[1]s"
  slug        = "tf-acc-%[1]s"
  description = "Created by the acceptance tests"
  sort_order  = 5
}

data "solidping_check_group" "by_slug" {
  slug = solidping_check_group.test.slug
}

data "solidping_check_group" "by_uid" {
  uid = solidping_check_group.test.id
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "slug", "tf-acc-"+suffix),
					resource.TestCheckResourceAttr(name, "sort_order", "5"),
					resource.TestCheckResourceAttr(name, "description", "Created by the acceptance tests"),
					resource.TestCheckResourceAttrPair("data.solidping_check_group.by_slug", "id", name, "id"),
					resource.TestCheckResourceAttrPair("data.solidping_check_group.by_uid", "slug", name, "slug"),
					resource.TestCheckResourceAttr("data.solidping_check_group.by_uid", "status", "created"),
					resource.TestCheckResourceAttr("data.solidping_check_group.by_uid", "check_count", "0"),
					resource.TestCheckNoResourceAttr("data.solidping_check_group.by_uid", "member_status_counts"),
					func(s *terraform.State) error {
						createdUID = s.RootModule().Resources[name].Primary.ID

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
				// Rename in place: no description clears it on the server, while the
				// omitted sort_order stays at 5 (Optional+Computed+UseStateForUnknown),
				// so the group keeps its UID. escalation_policy_uid set/clear is not
				// covered here because no solidping_escalation_policy resource exists
				// to mint a real policy UID.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "test" {
  name = "TF acc %[1]s renamed"
  slug = "tf-acc-%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "sort_order", "5"),
					func(_ *terraform.State) error {
						group, err := testAccClient().GetCheckGroup(context.Background(), createdUID)
						if err != nil {
							return err
						}

						if group.Description != nil && *group.Description != "" {
							return fmt.Errorf("description not cleared on the server")
						}

						if group.SortOrder != 5 {
							return fmt.Errorf("sort_order changed on the server")
						}

						return nil
					},
				),
			},
			{
				// Rename again, and change the sort order: the API cannot patch it, so
				// the group is replaced (deleted and re-created with a new UID).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "test" {
  name       = "TF acc %[1]s renamed"
  slug       = "tf-acc-%[1]s"
  sort_order = 2
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "sort_order", "2"),
					resource.TestCheckNoResourceAttr(name, "description"),
					func(s *terraform.State) error {
						if s.RootModule().Resources[name].Primary.ID == createdUID {
							return fmt.Errorf("sort_order change did not replace the group (UID unchanged)")
						}

						group, err := testAccClient().GetCheckGroup(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if (group.Description != nil && *group.Description != "") || group.EscalationPolicyUID != nil || group.SortOrder != 2 {
							return fmt.Errorf("fields not updated/cleared on the server: %+v", group)
						}

						return nil
					},
				),
			},
			{
				// Minimal group: the server derives the slug and the sort order.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "minimal" {
  name = "TF acc %[1]s minimal"
}

data "solidping_check_group" "by_slug" {
  slug = solidping_check_group.minimal.slug
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("solidping_check_group.minimal", "slug"),
					resource.TestCheckResourceAttr("solidping_check_group.minimal", "sort_order", "0"),
					resource.TestCheckResourceAttrPair("data.solidping_check_group.by_slug", "id", "solidping_check_group.minimal", "id"),
				),
			},
		},
	})
}

// Deleting a populated group succeeds. Before SolidPing 0.70 it leaves member
// checks pointing at the deleted UID (probed on 0.60.0 and 0.61.0); from 0.70
// the server expels them from the group.
// The group is deleted through the raw API: removing it via Terraform would
// instead update the member check, whose payload clears the reference.
func TestAccCheckGroupResource_danglingMemberCheck(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	group := "solidping_check_group.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "test" {
  name = "TF acc %[1]s"
  slug = "tf-acc-%[1]s"
}

resource "solidping_check" "member" {
  name            = "TF acc %[1]s member"
  type            = "http"
  period          = "00:05:00"
  check_group_uid = solidping_check_group.test.id

  config = jsonencode({ url = "https://acme.com/%[1]s" })
}
`, suffix),
				// The group is deleted out-of-band, so the refresh plan is not empty.
				ExpectNonEmptyPlan: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						groupUID := s.RootModule().Resources[group].Primary.ID

						if err := testAccClient().DeleteCheckGroup(context.Background(), groupUID); err != nil {
							return err
						}

						check, err := testAccClient().GetCheck(context.Background(), s.RootModule().Resources["solidping_check.member"].Primary.ID)
						if err != nil {
							return err
						}

						// SolidPing 0.70 expels the checks of a deleted group (solidping#1521).
						if serverAtLeast(0, 70) {
							if check.CheckGroupUID != nil && *check.CheckGroupUID != "" {
								return fmt.Errorf("member check still references the deleted group %s", *check.CheckGroupUID)
							}

							return nil
						}

						if check.CheckGroupUID == nil || *check.CheckGroupUID != groupUID {
							return fmt.Errorf("member check's group reference was detached, expected dangling UID")
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccChannelResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_channel.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_channel", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetChannel(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "test" {
  type = "webhook"
  name = "TF acc %[1]s"

  settings = jsonencode({
    url     = "https://acme.com/hooks/%[1]s"
    headers = { "X-Source" = "solidping" }
  })
}

data "solidping_channel" "by_name" {
  name = solidping_channel.test.name
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "enabled", "true"),
					resource.TestCheckResourceAttr(name, "is_default", "false"),
					resource.TestCheckResourceAttrPair("data.solidping_channel.by_name", "id", name, "id"),
					resource.TestCheckResourceAttr("data.solidping_channel.by_name", "type", "webhook"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "test" {
  type    = "webhook"
  name    = "TF acc %[1]s renamed"
  enabled = false

  settings = jsonencode({
    url = "https://acme.com/hooks/%[1]s/v2"
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "enabled", "false"),
					func(s *terraform.State) error {
						channel, err := testAccClient().GetChannel(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if _, ok := channel.Settings["headers"]; ok {
							return fmt.Errorf("headers not removed from the server settings: %v", channel.Settings)
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccChannelResource_auditStream covers the audit_stream block: enable
// with an explicit selection, update it, disable, import. The API disables
// asynchronously (the server drains the queued events first): the provider
// reads a draining stream as disabled, so the plan stays empty right away.
func TestAccChannelResource_auditStream(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_channel.audit"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_channel", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetChannel(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "audit" {
  type = "webhook"
  name = "TF acc audit %[1]s"

  settings = jsonencode({
    url = "https://acme.com/hooks/%[1]s"
  })

  audit_stream = {
    enabled    = true
    categories = ["check", "auth"]
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "audit_stream.enabled", "true"),
					checkAuditStream(name, true, []string{"auth", "check"}),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "audit" {
  type = "webhook"
  name = "TF acc audit %[1]s"

  settings = jsonencode({
    url = "https://acme.com/hooks/%[1]s"
  })

  audit_stream = {
    enabled    = true
    categories = ["incident", "auth", "auth", "config"]
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "audit_stream.enabled", "true"),
					checkAuditStream(name, true, []string{"auth", "config", "incident"}),
				),
			},
			{
				// Disabling keeps the selection server-side; the drain is
				// asynchronous and must not leave a diff in the meantime.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "audit" {
  type = "webhook"
  name = "TF acc audit %[1]s"

  settings = jsonencode({
    url = "https://acme.com/hooks/%[1]s"
  })

  audit_stream = {
    enabled = false
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "audit_stream.enabled", "false"),
					checkAuditStream(name, false, nil),
				),
			},
			{
				// Removing the block leaves the server value alone: the stream
				// stays disabled and the computed attribute keeps its value.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "audit" {
  type = "webhook"
  name = "TF acc audit %[1]s"

  settings = jsonencode({
    url = "https://acme.com/hooks/%[1]s"
  })
}
`, suffix),
				Check: resource.TestCheckResourceAttr(name, "audit_stream.enabled", "false"),
			},
			{
				// Only webhook, otlp-logs and syslog channels can stream audit
				// events: the config itself is refused.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "refused" {
  type = "email"
  name = "TF acc audit %[1]s"

  settings = jsonencode({
    emails = ["audit@acme.com"]
  })

  audit_stream = {
    enabled    = true
    categories = ["auth"]
  }
}
`, suffix),
				ExpectError: regexp.MustCompile(`cannot stream audit events`),
			},
			{
				// The refused config above never applied: drop it so the destroy
				// phase has nothing invalid to plan.
				Config: testAccProviderConfig,
			},
		},
	})
}

// checkAuditStream verifies the channel the state names carries the expected
// audit stream on the server. wantCategories is compared with the server's
// sorted selection; pass nil to skip it (a disabled stream may keep its
// selection or lose it with the channel).
// TestAccChannelResource_auditStreamDefaultCategories enables a stream without a selection: the
// server applies its default event families.
func TestAccChannelResource_auditStreamDefaultCategories(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_channel.audiodefault"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_channel", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetChannel(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "audiodefault" {
  type = "webhook"
  name = "TF acc audit default %[1]s"

  settings = jsonencode({
    url = "https://acme.com/hooks/default-%[1]s"
  })

  audit_stream = {
    enabled = true
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "audit_stream.enabled", "true"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]

						count := rs.Primary.Attributes["audit_stream.categories.#"]
						if count == "" || count == "0" {
							return fmt.Errorf("expected the server's default audit categories, got %q", count)
						}

						return nil
					},
				),
			},
		},
	})
}

func checkAuditStream(name string, enabled bool, wantCategories []string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		channel, err := testAccClient().GetChannel(context.Background(), s.RootModule().Resources[name].Primary.ID)
		if err != nil {
			return err
		}

		stream := channel.AuditStream
		if stream == nil {
			if enabled {
				return fmt.Errorf("channel has no audit stream, expected enabled")
			}

			return nil
		}

		if !enabled && stream.Status != nil && stream.Status.State == "stopping" &&
			stream.Status.StopReason == "disabled" {
			// The server drains asynchronously: still enabled until then.
			return nil
		}

		if stream.Enabled != enabled {
			return fmt.Errorf("audit stream enabled is %v, expected %v (status %v)",
				stream.Enabled, enabled, stream.Status)
		}

		if wantCategories != nil && !slices.Equal(stream.Categories, wantCategories) {
			return fmt.Errorf("audit stream categories are %v, expected %v", stream.Categories, wantCategories)
		}

		return nil
	}
}

func TestAccChannelResource_slackRefused(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + `
resource "solidping_channel" "slack" {
  type = "slack"
  name = "nope"
}
`,
				ExpectError: regexp.MustCompile(`slack`),
			},
		},
	})
}

func TestAccStatusPageResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	page := "solidping_status_page.test"
	section := "solidping_status_page_section.api"

	checks := fmt.Sprintf(`
resource "solidping_check" "a" {
  type   = "http"
  config = jsonencode({ url = "https://acme.com/a-%[1]s" })
}

resource "solidping_check" "b" {
  type   = "http"
  labels = { tier = "tf-%[1]s" }
  config = jsonencode({ url = "https://acme.com/b-%[1]s" })
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_status_page", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetStatusPage(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name        = "TF acc %[1]s"
  slug        = "tf-acc-%[1]s"
  description = "Acme services"
  visibility  = "password"
  password    = "open-sesame"
}

resource "solidping_status_page_section" "api" {
  status_page_uid = solidping_status_page.test.id
  name            = "API"

  resources = [
    { check_uid = solidping_check.a.id, public_name = "Public API" },
    { check_uid = solidping_check.b.id, explanation = "Background jobs" },
  ]
}

data "solidping_status_page" "by_slug" {
  slug = solidping_status_page.test.slug
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "enabled", "true"),
					resource.TestCheckResourceAttr(page, "visibility", "password"),
					resource.TestCheckResourceAttr(page, "show_subscriptions", "true"),
					resource.TestCheckResourceAttr(page, "history_period", "90d"),
					resource.TestCheckResourceAttr(section, "resources.#", "2"),
					resource.TestCheckResourceAttr(section, "resources.0.public_name", "Public API"),
					resource.TestCheckResourceAttrPair("data.solidping_status_page.by_slug", "id", page, "id"),
					func(s *terraform.State) error {
						// Only the declared section is left: the seeded one is gone.
						sections, err := testAccClient().ListStatusPageSections(
							context.Background(), s.RootModule().Resources[page].Primary.ID)
						if err != nil {
							return err
						}

						if len(sections) != 1 || sections[0].Name != "API" {
							return fmt.Errorf("unexpected sections: %+v", sections)
						}

						return nil
					},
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
				// Reorder the resources, rename one, drop the other's text; update the page.
				Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name                       = "TF acc %[1]s renamed"
  slug                       = "tf-acc-%[1]s"
  visibility                 = "public"
  enabled                    = false
  show_response_time         = false
  show_subscriptions         = false
  history_period             = "30d"
  auto_publish_delay_seconds = 120
  custom_css                 = ":root { --brand: #0055ff; }"
}

resource "solidping_status_page_section" "api" {
  status_page_uid = solidping_status_page.test.id
  name            = "API and jobs"

  resources = [
    { check_uid = solidping_check.b.id },
    { check_uid = solidping_check.a.id, public_name = "Public API v2" },
  ]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(page, "enabled", "false"),
					resource.TestCheckResourceAttr(page, "visibility", "public"),
					resource.TestCheckResourceAttr(page, "show_response_time", "false"),
					resource.TestCheckResourceAttr(page, "show_subscriptions", "false"),
					resource.TestCheckResourceAttr(page, "history_period", "30d"),
					resource.TestCheckNoResourceAttr(page, "description"),
					resource.TestCheckResourceAttr(section, "name", "API and jobs"),
					resource.TestCheckResourceAttrPair(section, "resources.0.check_uid", "solidping_check.b", "id"),
					resource.TestCheckResourceAttr(section, "resources.1.public_name", "Public API v2"),
				),
			},
			{
				// Switch the section to a selector, drop the stylesheet, add a second section.
				Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name               = "TF acc %[1]s renamed"
  slug               = "tf-acc-%[1]s"
  show_subscriptions = true
}

resource "solidping_status_page_section" "api" {
  status_page_uid = solidping_status_page.test.id
  name            = "API and jobs"

  selector = {
    labels = { tier = "tf-%[1]s" }
  }
}

resource "solidping_status_page_section" "other" {
  status_page_uid = solidping_status_page.test.id
  name            = "Other"
  resources       = [{ check_uid = solidping_check.a.id }]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "enabled", "true"),
					resource.TestCheckResourceAttr(page, "show_subscriptions", "true"),
					resource.TestCheckNoResourceAttr(page, "custom_css"),
					resource.TestCheckResourceAttr(section, "selector.labels.tier", "tf-"+suffix),
					resource.TestCheckNoResourceAttr(section, "resources.#"),
					resource.TestCheckResourceAttr("solidping_status_page_section.other", "resources.#", "1"),
				),
			},
			{
				// Back to a hand-curated, empty section.
				Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc %[1]s renamed"
  slug = "tf-acc-%[1]s"
}

resource "solidping_status_page_section" "api" {
  status_page_uid = solidping_status_page.test.id
  name            = "API and jobs"
}
`, suffix),
				Check: resource.TestCheckNoResourceAttr(section, "selector.%"),
			},
		},
	})
}

func TestAccStatusPageResource_refreshInterval(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	page := "solidping_status_page.test"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)

			// `refreshIntervalSeconds` ships in v0.69.0.
			if !serverAtLeast(0, 69) {
				t.Skip("refresh_interval_seconds requires SolidPing 0.69 or later")
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_status_page", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetStatusPage(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				// `0` ("off") must be sent explicitly and round-trip, not be treated as unset.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name                     = "TF acc refresh %[1]s"
  slug                     = "tf-acc-refresh-%[1]s"
  refresh_interval_seconds = 0
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "refresh_interval_seconds", "0"),
					func(s *terraform.State) error {
						p, err := testAccClient().GetStatusPage(context.Background(), s.RootModule().Resources[page].Primary.ID)
						if err != nil {
							return err
						}

						if p.RefreshIntervalSeconds != 0 {
							return fmt.Errorf("server refresh interval: want 0, got %d", p.RefreshIntervalSeconds)
						}

						return nil
					},
				),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name                     = "TF acc refresh %[1]s"
  slug                     = "tf-acc-refresh-%[1]s"
  refresh_interval_seconds = 300
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(page, "refresh_interval_seconds", "300"),
					func(s *terraform.State) error {
						p, err := testAccClient().GetStatusPage(context.Background(), s.RootModule().Resources[page].Primary.ID)
						if err != nil {
							return err
						}

						if p.RefreshIntervalSeconds != 300 {
							return fmt.Errorf("server refresh interval: want 300, got %d", p.RefreshIntervalSeconds)
						}

						return nil
					},
				),
			},
			{
				ResourceName:      page,
				ImportState:       true,
				ImportStateIdFunc: importID(page),
				ImportStateVerify: true,
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name                     = "TF acc refresh %[1]s"
  slug                     = "tf-acc-refresh-%[1]s"
  refresh_interval_seconds = 45
}
`, suffix),
				ExpectError: regexp.MustCompile("must be one of"),
			},
			{
				// Valid final config: the destroy pass re-applies the last step.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name                     = "TF acc refresh %[1]s"
  slug                     = "tf-acc-refresh-%[1]s"
  refresh_interval_seconds = 300
}
`, suffix),
				Check: resource.TestCheckResourceAttr(page, "refresh_interval_seconds", "300"),
			},
		},
	})
}

func TestAccMaintenanceWindowResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_maintenance_window.test"

	checks := fmt.Sprintf(`
resource "solidping_check" "a" {
  type   = "http"
  config = jsonencode({ url = "https://acme.com/mw-a-%[1]s" })
}

resource "solidping_check" "b" {
  type   = "http"
  config = jsonencode({ url = "https://acme.com/mw-b-%[1]s" })
}
`, suffix)

	steps := []resource.TestStep{
		{
			// A timestamp with an offset: the server answers in UTC.
			Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_maintenance_window" "test" {
  title          = "TF acc %[1]s"
  description    = "Database upgrade"
  start_at       = "2031-03-01T22:00:00+02:00"
  end_at         = "2031-03-01T23:30:00+02:00"
  recurrence     = "weekly"
  recurrence_end = "2031-09-01T00:00:00Z"
  check_uids     = [solidping_check.a.id, solidping_check.b.id]
}
`, suffix),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
				resource.TestCheckResourceAttr(name, "start_at", "2031-03-01T22:00:00+02:00"),
				resource.TestCheckResourceAttr(name, "recurrence", "weekly"),
				resource.TestCheckResourceAttr(name, "check_uids.#", "2"),
			),
		},
		{
			ResourceName:      name,
			ImportState:       true,
			ImportStateIdFunc: importID(name),
			ImportStateVerify: true,
			// Same instants, written in UTC by the server.
			ImportStateVerifyIgnore: []string{"start_at", "end_at"},
		},
		{
			Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_maintenance_window" "test" {
  title          = "TF acc %[1]s moved"
  description    = "Database upgrade, second attempt"
  start_at       = "2031-03-02T22:00:00Z"
  end_at         = "2031-03-02T23:00:00Z"
  recurrence     = "monthly"
  recurrence_end = "2031-12-01T00:00:00Z"
  check_uids     = [solidping_check.b.id]
}
`, suffix),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(name, "title", "TF acc "+suffix+" moved"),
				resource.TestCheckResourceAttr(name, "recurrence", "monthly"),
				resource.TestCheckResourceAttr(name, "check_uids.#", "1"),
				resource.TestCheckTypeSetElemAttrPair(name, "check_uids.*", "solidping_check.b", "id"),
			),
		},
	}

	steps = append(steps, resource.TestStep{
		// Clearing description and recurrence_end needs a server that reads an explicit null.
		SkipFunc: func() (bool, error) { return !serverAtLeast(0, 53), nil },
		Config: testAccProviderConfig + checks + fmt.Sprintf(`
resource "solidping_maintenance_window" "test" {
  title    = "TF acc %[1]s moved"
  start_at = "2031-03-02T22:00:00Z"
  end_at   = "2031-03-02T23:00:00Z"
}
`, suffix),
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(name, "recurrence", "none"),
			resource.TestCheckNoResourceAttr(name, "description"),
			resource.TestCheckNoResourceAttr(name, "recurrence_end"),
			resource.TestCheckNoResourceAttr(name, "check_uids.#"),
			func(s *terraform.State) error {
				uid := s.RootModule().Resources[name].Primary.ID

				window, err := testAccClient().GetMaintenanceWindow(context.Background(), uid)
				if err != nil {
					return err
				}

				links, err := testAccClient().ListMaintenanceWindowChecks(context.Background(), uid)
				if err != nil {
					return err
				}

				if window.Description != "" || window.RecurrenceEnd != "" || len(links) != 0 {
					return fmt.Errorf("fields not cleared on the server: %+v, %d checks", window, len(links))
				}

				return nil
			},
		),
	})

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_maintenance_window", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetMaintenanceWindow(ctx, rs.Primary.ID)

			return err
		}),
		Steps: steps,
	})
}

func TestAccResourceGoneIsRecreated(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	config := testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "test" {
  type   = "http"
  config = jsonencode({ url = "https://acme.com/gone-%[1]s" })
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					// Deleted behind Terraform's back: the next refresh drops it from the state.
					return testAccClient().DeleteCheck(context.Background(), s.RootModule().Resources["solidping_check.test"].Primary.ID)
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("solidping_check.test", "id"),
			},
		},
	})
}

func TestAccCheckResource_dependencies(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check.c"
	slugA := "tf-acc-dep-a-" + suffix
	slugB := "tf-acc-dep-b-" + suffix
	slugD := "tf-acc-dep-d-" + suffix

	// parents is the always-present block of parent checks a, b and d.
	parents := func() string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "a" {
  slug   = "tf-acc-dep-a-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/a-%[1]s" })
}

resource "solidping_check" "b" {
  slug   = "tf-acc-dep-b-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/b-%[1]s" })
}

# Parent for the out-of-band edge injection: the server cannot re-create an edge
# pair that was deleted (known 500 issue), so d must never have had a managed edge.
resource "solidping_check" "d" {
  slug   = "tf-acc-dep-d-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/d-%[1]s" })
}
`, suffix)
	}

	config := parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = [
    { parent_slug = "tf-acc-dep-a-%[1]s", kind = "hard", description = "backend" },
    { parent_slug = "tf-acc-dep-b-%[1]s", kind = "soft" },
  ]
}
`, suffix)

	// configWithReferenceSlugs keys two dependencies by attribute references
	// instead of literals: parent_slug is UNKNOWN during tofu validate, which
	// regressed the duplicate validator into false positives (see its unknown
	// skip), so this step pins reference-slug configs.
	configWithReferenceSlugs := parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = [
    { parent_slug = solidping_check.a.slug, kind = "hard" },
    { parent_slug = solidping_check.b.slug, kind = "soft" },
  ]
}
`, suffix)

	// childDependencies lists the child's outgoing edges from the server.
	childDependencies := func(s *terraform.State) ([]client.Dependency, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return nil, fmt.Errorf("resource %s not in state", name)
		}

		deps, _, err := testAccClient().ListCheckDependencies(context.Background(), rs.Primary.ID)

		return deps, err
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			// 1. Create with two dependencies.
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugA,
						"kind":        "hard",
						"description": "backend",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugB,
						"kind":        "soft",
					}),
					func(s *terraform.State) error {
						deps, err := childDependencies(s)
						if err != nil {
							return err
						}
						if len(deps) != 2 {
							return fmt.Errorf("expected 2 dependencies on the server, got %d", len(deps))
						}
						kinds := map[string]string{}
						for _, d := range deps {
							kinds[d.ParentCheck.Slug] = d.Kind
						}
						if kinds[slugA] != "hard" || kinds[slugB] != "soft" {
							return fmt.Errorf("unexpected server kinds: %v", kinds)
						}

						return nil
					},
				),
			},
			// 2. Same two edges, keyed by attribute references instead of literals:
			// parent_slug is UNKNOWN during tofu validate, which regressed the
			// duplicate validator into false positives (fixed by its unknown skip).
			{
				Config: configWithReferenceSlugs,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugA,
						"kind":        "hard",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugB,
						"kind":        "soft",
					}),
				),
			},
			// 3. Import: `dependencies` is left null by design (edges become managed on
			// the first apply that writes the block, which then adopts matching edges).
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"dependencies"},
			},
			// 3. Re-apply the same config: the reconcile must adopt the existing edges
			// (no 409) and produce no diff.
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "2"),
				),
			},
			// 4. Update: change kind + description, drop parent b.
			{
				Config: parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = [
    { parent_slug = "tf-acc-dep-a-%[1]s", kind = "soft", description = "backend v2" },
  ]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugA,
						"kind":        "soft",
						"description": "backend v2",
					}),
					func(s *terraform.State) error {
						deps, err := childDependencies(s)
						if err != nil {
							return err
						}
						if len(deps) != 1 {
							return fmt.Errorf("expected 1 dependency on the server, got %d", len(deps))
						}
						if deps[0].ParentCheck.Slug != slugA || deps[0].Kind != "soft" || deps[0].Description != "backend v2" {
							return fmt.Errorf("unexpected edge %+v", deps[0])
						}

						return nil
					},
				),
			},
			// 5. Removing `description` must CLEAR it on the server (empty plan: the
			// next apply reports no diff).
			{
				Config: parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = [
    { parent_slug = "tf-acc-dep-a-%[1]s", kind = "soft" },
  ]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "1"),
					func(s *terraform.State) error {
						deps, err := childDependencies(s)
						if err != nil {
							return err
						}
						if len(deps) != 1 {
							return fmt.Errorf("expected 1 dependency on the server, got %d", len(deps))
						}
						if deps[0].Description != "" {
							return fmt.Errorf("expected the server description to be cleared, got %q", deps[0].Description)
						}

						return nil
					},
				),
			},
			// 6. Empty set clears every edge.
			{
				Config: parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = []
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "0"),
					func(s *terraform.State) error {
						deps, err := childDependencies(s)
						if err != nil {
							return err
						}
						if len(deps) != 0 {
							return fmt.Errorf("expected 0 dependencies on the server, got %d", len(deps))
						}

						return nil
					},
				),
			},
			// 7. Unmanage: omit the block (transitions [] -> null), then inject an
			// out-of-band edge WITH a description behind Terraform's back.
			{
				Config: parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "dependencies.#"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("resource %s not in state", name)
						}

						_, err := testAccClient().CreateCheckDependency(context.Background(), rs.Primary.ID, client.Payload{
							"parentCheckUid": slugD,
							"kind":           "soft",
							"description":    "out-of-band note",
						})

						return err
					},
				),
			},
			// 8. Adopt the out-of-band edge while omitting the description: the apply
			// must converge (no inconsistent-result error) and CLEAR the server note.
			{
				Config: parents() + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-c-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/c-%[1]s" })

  dependencies = [
    { parent_slug = "tf-acc-dep-d-%[1]s", kind = "soft" },
  ]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "dependencies.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "dependencies.*", map[string]string{
						"parent_slug": slugD,
						"kind":        "soft",
					}),
					func(s *terraform.State) error {
						deps, err := childDependencies(s)
						if err != nil {
							return err
						}
						if len(deps) != 1 || deps[0].ParentCheck.Slug != slugD {
							return fmt.Errorf("expected the adopted edge to d, got %+v", deps)
						}
						if deps[0].Description != "" {
							return fmt.Errorf("expected the out-of-band description to be cleared, got %q", deps[0].Description)
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccCheckResource_dependencies_parentMissing(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// The check itself IS created before the dependency add fails: clean it up.
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-dep-orphan-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/orphan-%[1]s" })

  dependencies = [
    { parent_slug = "does-not-exist-%[1]s", kind = "hard" },
  ]
}
`, suffix),
				ExpectError: regexp.MustCompile(`(?s)parent check.*was not found or belongs to a different organization|DEPENDENCY_CROSS_ORG`),
			},
		},
	})
}

func TestAccCheckResource_channels(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check.c"

	// channelUIDs lists the raw server-side notification routing of the check.
	channelUIDs := func(s *terraform.State) ([]string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return nil, fmt.Errorf("resource %s not in state", name)
		}

		channels, err := testAccClient().ListCheckChannels(context.Background(), rs.Primary.ID)
		if err != nil {
			return nil, err
		}

		uids := make([]string, 0, len(channels))
		for _, cc := range channels {
			uids = append(uids, cc.UID)
		}

		return uids, nil
	}

	// base is the two webhook channels: `webhook` is managed by the check,
	// `other` is the out-of-band injection target.
	base := testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "webhook" {
  name     = "TF acc chan %[1]s"
  type     = "webhook"
  settings = jsonencode({ url = "https://acme.com/hook-%[1]s" })
}

resource "solidping_channel" "other" {
  name     = "TF acc chan other %[1]s"
  type     = "webhook"
  settings = jsonencode({ url = "https://acme.com/hook-other-%[1]s" })
}
`, suffix)

	configWithChannels := base + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-chan-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/chan-%[1]s" })

  channels = [solidping_channel.webhook.id]
}
`, suffix)

	configUnmanaged := base + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug   = "tf-acc-chan-%[1]s"
  type   = "http"
  config = jsonencode({ url = "https://acme.com/chan-%[1]s" })
}
`, suffix)

	configEmpty := base + fmt.Sprintf(`
resource "solidping_check" "c" {
  slug     = "tf-acc-chan-%[1]s"
  type     = "http"
  config   = jsonencode({ url = "https://acme.com/chan-%[1]s" })

  channels = []
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
				_, err := api.GetCheck(ctx, rs.Primary.ID)

				return err
			}),
			checkDestroyed("solidping_channel", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
				_, err := api.GetChannel(ctx, rs.Primary.ID)

				return err
			}),
		),
		Steps: []resource.TestStep{
			// 1. Create with one managed channel; assert the raw routing.
			{
				Config: configWithChannels,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "channels.#", "1"),
					func(s *terraform.State) error {
						uids, err := channelUIDs(s)
						if err != nil {
							return err
						}

						webhookID := s.RootModule().Resources["solidping_channel.webhook"].Primary.ID
						if len(uids) != 1 || uids[0] != webhookID {
							return fmt.Errorf("expected routing [%s], got %v", webhookID, uids)
						}

						return nil
					},
				),
			},
			// 2. Import: `channels` is left unmanaged by design (like dependencies).
			{
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"channels"},
			},
			// 3. Re-apply the same config: the PUT must adopt the existing routing
			// (no 409) and produce no diff.
			{
				Config: configWithChannels,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "channels.#", "1"),
				),
			},
			// 4. Empty set detaches every channel.
			{
				Config: configEmpty,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "channels.#", "0"),
					func(s *terraform.State) error {
						uids, err := channelUIDs(s)
						if err != nil {
							return err
						}
						if len(uids) != 0 {
							return fmt.Errorf("expected empty routing on the server, got %v", uids)
						}

						return nil
					},
				),
			},
			// 5. Unmanage: omit the attribute (transitions [] -> null), inject an
			// out-of-band channel behind Terraform's back, and verify the next apply
			// leaves it alone (plan-empty is asserted by the framework).
			{
				Config: configUnmanaged,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "channels.#"),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("resource %s not in state", name)
						}

						otherID := s.RootModule().Resources["solidping_channel.other"].Primary.ID

						return testAccClient().SetCheckChannels(context.Background(), rs.Primary.ID, []string{otherID})
					},
					func(s *terraform.State) error {
						otherID := s.RootModule().Resources["solidping_channel.other"].Primary.ID
						uids, err := channelUIDs(s)
						if err != nil {
							return err
						}
						if len(uids) != 1 || uids[0] != otherID {
							return fmt.Errorf("expected injected routing [%s], got %v", otherID, uids)
						}

						return nil
					},
				),
			},
			// 6. The unmanaged routing survived the apply untouched.
			{
				Config: configUnmanaged,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "channels.#"),
					func(s *terraform.State) error {
						otherID := s.RootModule().Resources["solidping_channel.other"].Primary.ID
						uids, err := channelUIDs(s)
						if err != nil {
							return err
						}
						if len(uids) != 1 || uids[0] != otherID {
							return fmt.Errorf("out-of-band routing was not preserved, got %v", uids)
						}

						return nil
					},
				),
			},
		},
	})
}
