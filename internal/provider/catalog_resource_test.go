package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/fclairamb/terraform-provider-solidping/internal/client"
)

// testOrgMemberUID returns the user UID of the first organization member (the
// acceptance credentials' own user).
func testOrgMemberUID(t *testing.T) string {
	t.Helper()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: TF_ACC is not set")
	}

	testAccPreCheck(t)

	members, err := testAccClient().ListOrgMembers(context.Background())
	if err != nil {
		t.Fatalf("listing the organization members: %v", err)
	}

	if len(members) == 0 {
		t.Fatal("the test organization has no member")
	}

	return members[0].UserUID
}

func TestAccSeverityResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	first := "solidping_severity.first"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_severity", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetSeverity(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name        = "TF acc %[1]s"
  slug        = "tf-acc-%[1]s"
  description = "Created by the acceptance tests"

  channels = ["email", "webhook"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(first, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(first, "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(first, "slug", "tf-acc-"+suffix),
					resource.TestCheckResourceAttr(first, "is_default", "false"),
					resource.TestCheckResourceAttr(first, "channels.#", "2"),
				),
			},
			{
				ResourceName:      first,
				ImportState:       true,
				ImportStateIdFunc: importID(first),
				ImportStateVerify: true,
			},
			{
				// Rename, change the channels, clear the description with "".
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name        = "TF acc %[1]s renamed"
  slug        = "tf-acc-%[1]s"
  description = ""

  channels = ["email"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(first, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(first, "channels.#", "1"),
					func(s *terraform.State) error {
						sev, err := testAccClient().GetSeverity(context.Background(), s.RootModule().Resources[first].Primary.ID)
						if err != nil {
							return err
						}

						if sev.Description != nil && *sev.Description != "" {
							return fmt.Errorf("description not cleared on the server: %q", deref(sev.Description))
						}

						return nil
					},
				),
			},
			{
				// A second severity becomes the default: the first one is demoted.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name        = "TF acc %[1]s renamed"
  slug        = "tf-acc-%[1]s"
  description = ""

  channels = ["email"]
}

resource "solidping_severity" "second" {
  name       = "TF acc %[1]s default"
  slug       = "tf-acc-%[1]s-default"
  is_default = true
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("solidping_severity.second", "is_default", "true"),
					func(s *terraform.State) error {
						sev, err := testAccClient().GetSeverity(context.Background(), s.RootModule().Resources[first].Primary.ID)
						if err != nil {
							return err
						}

						if sev.IsDefault {
							return fmt.Errorf("the first severity was not demoted")
						}

						return nil
					},
				),
			},
			{
				// Give the default back to the first severity so the second can be
				// deleted.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name        = "TF acc %[1]s renamed"
  slug        = "tf-acc-%[1]s"
  description = ""

  channels   = ["email"]
  is_default = true
}

resource "solidping_severity" "second" {
  name       = "TF acc %[1]s default"
  slug       = "tf-acc-%[1]s-default"

  is_default = false
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(first, "is_default", "true"),
					resource.TestCheckResourceAttr("solidping_severity.second", "is_default", "false"),
				),
			},
			{
				// Remove the second severity (no longer the default) and drop the
				// default of the first one, so both destroys can go through.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name       = "TF acc %[1]s renamed"
  slug       = "tf-acc-%[1]s"
  is_default = false
}
`, suffix),
				Check: resource.TestCheckResourceAttr(first, "is_default", "false"),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "bad" {
  name = "TF acc %[1]s"
  slug = "Bad_Slug"
}
`, suffix),
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				// A last valid config: the post-test destroy runs on the final one.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "first" {
  name       = "TF acc %[1]s renamed"
  slug       = "tf-acc-%[1]s"
  is_default = false
}
`, suffix),
			},
		},
	})
}

func TestAccSeverityDataSource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_severity" "test" {
  name = "TF acc %[1]s"
  slug = "tf-acc-%[1]s"
}

data "solidping_severity" "by_slug" {
  slug = solidping_severity.test.slug
}

data "solidping_severity" "by_uid" {
  uid = solidping_severity.test.id
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("data.solidping_severity.by_slug", "id", "solidping_severity.test", "id"),
					resource.TestCheckResourceAttrPair("data.solidping_severity.by_uid", "slug", "solidping_severity.test", "slug"),
					resource.TestCheckResourceAttr("data.solidping_severity.by_uid", "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr("data.solidping_severity.by_uid", "is_default", "false"),
				),
			},
		},
	})
}

func TestAccTeamResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_team.test"
	memberUID := testOrgMemberUID(t)

	// groupAndMember is the check group the team links to.
	group := func() string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_group" "linked" {
  name = "TF acc %[1]s group"
  slug = "tf-acc-%[1]s-group"
}
`, suffix)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_team", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetTeam(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: group() + fmt.Sprintf(`
resource "solidping_team" "test" {
  name        = "TF acc %[1]s"
  description = "Created by the acceptance tests"

  members = ["%[2]s"]

  links = [
    {
      entity_type = "check_group"
      entity_uid  = solidping_check_group.linked.id
      access      = "view"
    },
  ]
}

data "solidping_team" "by_slug" {
  slug = solidping_team.test.slug
}

data "solidping_team" "by_uid" {
  uid = solidping_team.test.id
}
`, suffix, memberUID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "slug", "tf-acc-"+suffix),
					resource.TestCheckResourceAttr(name, "members.#", "1"),
					resource.TestCheckTypeSetElemAttr(name, "members.*", memberUID),
					resource.TestCheckResourceAttr(name, "links.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "links.*", map[string]string{
						"entity_type": "check_group",
						"access":      "view",
					}),
					resource.TestCheckResourceAttrPair("data.solidping_team.by_slug", "id", name, "id"),
					resource.TestCheckResourceAttrPair("data.solidping_team.by_uid", "slug", name, "slug"),
					resource.TestCheckResourceAttr("data.solidping_team.by_uid", "members.#", "1"),
					func(s *terraform.State) error {
						team, err := testAccClient().GetTeam(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(team.Members) != 1 || team.Members[0].UserUID != memberUID {
							return fmt.Errorf("unexpected members: %+v", team.Members)
						}

						if len(team.Links) != 1 || team.Links[0].EntityUID != s.RootModule().Resources["solidping_check_group.linked"].Primary.ID {
							return fmt.Errorf("unexpected links: %+v", team.Links)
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
				// Empty the membership, edit the link, clear the description with "".
				Config: group() + fmt.Sprintf(`
resource "solidping_team" "test" {
  name = "TF acc %[1]s renamed"

  members = []

  links = [
    {
      entity_type = "check_group"
      entity_uid  = solidping_check_group.linked.id
      access      = "edit"
    },
  ]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "members.#", "0"),
					resource.TestCheckResourceAttr(name, "links.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(name, "links.*", map[string]string{"access": "edit"}),
					func(s *terraform.State) error {
						team, err := testAccClient().GetTeam(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(team.Members) != 0 {
							return fmt.Errorf("members not removed on the server: %+v", team.Members)
						}

						if len(team.Links) != 1 || team.Links[0].Access != "edit" {
							return fmt.Errorf("link access not updated on the server: %+v", team.Links)
						}

						if team.Description != nil && *team.Description != "" {
							return fmt.Errorf("description not cleared on the server")
						}

						return nil
					},
				),
			},
		},
	})
}

func TestAccEventFeedResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_event_feed.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			feeds, err := testAccClient().ListEventFeeds(context.Background())
			if err != nil {
				return err
			}

			for i := range feeds {
				if feeds[i].UID == s.RootModule().Resources[name].Primary.ID {
					return fmt.Errorf("%s still exists", name)
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name        = "TF acc %[1]s"
  event_types = ["incident.*"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "event_types.#", "1"),
					resource.TestCheckTypeSetElemAttr(name, "event_types.*", "incident.*"),
					resource.TestMatchResourceAttr(name, "secret", regexp.MustCompile(`^spf_`)),
					resource.TestMatchResourceAttr(name, "url", regexp.MustCompile(`spf_`)),
				),
			},
			{
				// The API cannot return the secret and the URL again.
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"secret", "url"},
			},
			{
				// Re-planning after an import must be empty: the missing secret and
				// URL stay known-null instead of "known after apply".
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name        = "TF acc %[1]s"
  event_types = ["incident.*"]
}
`, suffix),
				Check: resource.TestCheckResourceAttr(name, "event_types.#", "1"),
			},
			{
				// Rotating rewrites both attributes in place.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name          = "TF acc %[1]s"
  event_types   = ["incident.*"]
  rotate_secret = true
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "rotate_secret", "true"),
					func(s *terraform.State) error {
						feeds, err := testAccClient().ListEventFeeds(context.Background())
						if err != nil {
							return err
						}

						for i := range feeds {
							if feeds[i].UID == s.RootModule().Resources[name].Primary.ID && feeds[i].RotatedAt == "" {
								return fmt.Errorf("the feed was not rotated on the server")
							}
						}

						return nil
					},
				),
			},
			{
				// Reset the flag, so a future true rotates again.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name          = "TF acc %[1]s"
  event_types   = ["incident.*"]
  rotate_secret = false
}
`, suffix),
				Check: resource.TestCheckResourceAttr(name, "rotate_secret", "false"),
			},
			{
				// Changing event_types replaces the feed (the API has no update endpoint).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name        = "TF acc %[1]s"
  event_types = ["check.created"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "event_types.#", "1"),
					resource.TestCheckTypeSetElemAttr(name, "event_types.*", "check.created"),
				),
			},
			{
				// Renaming replaces the feed (the API has no update endpoint).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_event_feed" "test" {
  name = "TF acc %[1]s renamed"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					func(s *terraform.State) error {
						feeds, err := testAccClient().ListEventFeeds(context.Background())
						if err != nil {
							return err
						}

						for i := range feeds {
							if feeds[i].UID == s.RootModule().Resources[name].Primary.ID {
								if feeds[i].Name != "TF acc "+suffix+" renamed" {
									return fmt.Errorf("unexpected feed name %q", feeds[i].Name)
								}

								// The default scope is applied when event_types is omitted.
								if len(feeds[i].EventTypes) != 4 {
									return fmt.Errorf("unexpected default event types: %v", feeds[i].EventTypes)
								}

								return nil
							}
						}

						return fmt.Errorf("replaced feed not found on the server")
					},
				),
			},
		},
	})
}

func TestAccOrgParameterResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	plain := "solidping_org_parameter.plain"
	secret := "solidping_org_parameter.secret"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_org_parameter", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetOrgParameter(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_parameter" "plain" {
  key    = "tf-acc-%[1]s-plain"
  value  = "first value"
  secret = false
}

resource "solidping_org_parameter" "secret" {
  key   = "tf-acc-%[1]s-secret"
  value = "s3cret-%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(plain, "id", "tf-acc-"+suffix+"-plain"),
					resource.TestCheckResourceAttr(plain, "secret", "false"),
					resource.TestCheckResourceAttr(secret, "secret", "true"),
				),
			},
			{
				ResourceName:      plain,
				ImportState:       true,
				ImportStateIdFunc: importID(plain),
				ImportStateVerify: true,
			},
			{
				// The secret parameter is imported too: the value is lost, as documented.
				ResourceName:            secret,
				ImportState:             true,
				ImportStateIdFunc:       importID(secret),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"value"},
			},
			{
				// Update both values: PUT rotates the parameter.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_parameter" "plain" {
  key    = "tf-acc-%[1]s-plain"
  value  = "second value"
  secret = false
}

resource "solidping_org_parameter" "secret" {
  key   = "tf-acc-%[1]s-secret"
  value = "s3cret-%[1]s-v2"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(plain, "value", "second value"),
					func(_ *terraform.State) error {
						param, err := testAccClient().GetOrgParameter(context.Background(), "tf-acc-"+suffix+"-plain")
						if err != nil {
							return err
						}

						if param.Value != "second value" {
							return fmt.Errorf("value not updated on the server: %q", param.Value)
						}

						sec, err := testAccClient().GetOrgParameter(context.Background(), "tf-acc-"+suffix+"-secret")
						if err != nil {
							return err
						}

						if sec.Value != "" {
							return fmt.Errorf("a secret value came back from the server: %q", sec.Value)
						}

						return nil
					},
				),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_parameter" "bad" {
  key   = "sp.reserved-%[1]s"
  value = "nope"
}
`, suffix),
				ExpectError: regexp.MustCompile(`Reserved parameter key`),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_parameter" "bad" {
  key   = "BadKey-%[1]s"
  value = "nope"
}
`, suffix),
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				// A last valid config: the post-test destroy runs on the final one.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_org_parameter" "plain" {
  key    = "tf-acc-%[1]s-plain"
  value  = "second value"
  secret = false
}
`, suffix),
			},
		},
	})
}

func TestAccPrivateRegionResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_private_region.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			regions, err := testAccClient().ListPrivateRegions(context.Background())
			if err != nil {
				return err
			}

			for i := range regions {
				if regions[i].Slug == s.RootModule().Resources[name].Primary.ID {
					return fmt.Errorf("%s still exists", name)
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_private_region" "test" {
  slug = "tf-acc-%[1]s"
  name = "TF acc %[1]s"
  emoji = "🛰️"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "tf-acc-"+suffix),
					resource.TestCheckResourceAttr(name, "region", "@tf-acc-"+suffix),
					resource.TestCheckResourceAttr(name, "state", "empty"),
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
resource "solidping_private_region" "test" {
  slug = "tf-acc-%[1]s"
  name = "TF acc %[1]s renamed"
  emoji = "🏠"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "emoji", "🏠"),
					resource.TestCheckResourceAttr(name, "agent_count", "0"),
				),
			},
			{
				Config: testAccProviderConfig + `
resource "solidping_private_region" "bad" {
  slug = "Bad_Slug"
}
`,
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				// A last valid config: the post-test destroy runs on the final one.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_private_region" "test" {
  slug = "tf-acc-%[1]s"
  name = "TF acc %[1]s renamed"
  emoji = "🏠"
}
`, suffix),
			},
		},
	})
}
