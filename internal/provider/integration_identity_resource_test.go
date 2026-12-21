package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// TestAccIntegrationIdentityResource covers the mapping of a member to their
// identity on an integration: create, import, update, destroy. Identities are
// only supported on Slack integrations (install-only, so unmanageable by
// Terraform) and Discord integrations in bot mode; the test creates a Discord
// bot-mode integration, which the API accepts with a `guild_id` and a
// `channel_id` in its settings.
func TestAccIntegrationIdentityResource(t *testing.T) {
	userUID := testAccUserUID(t)
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	channel := "solidping_channel.test"
	identity := "solidping_integration_identity.test"

	config := func(externalID, displayName string) string {
		display := ""
		if displayName != "" {
			display = fmt.Sprintf("\n  display_name = %q", displayName)
		}

		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "test" {
  type     = "discord"
  name     = "TF acc identity %[1]s"
  settings = jsonencode({ guild_id = "111111111111111111", channel_id = "222222222222222222" })
}

resource "solidping_integration_identity" "test" {
  integration_uid = solidping_channel.test.id
  user_uid        = "%[2]s"
  external_id     = "%[3]s"%[4]s
}
`, suffix, userUID, externalID, display)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckIntegrationIdentityGone(userUID),
		Steps: []resource.TestStep{
			{
				Config: config("U123ABC", "Alice Acme"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(identity, "integration_uid", channel, "id"),
					resource.TestCheckResourceAttr(identity, "user_uid", userUID),
					resource.TestCheckResourceAttr(identity, "external_id", "U123ABC"),
					resource.TestCheckResourceAttr(identity, "display_name", "Alice Acme"),
					resource.TestCheckResourceAttr(identity, "status", "matched"),
					resource.TestCheckResourceAttr(identity, "source", "manual"),
					resource.TestCheckResourceAttr(identity, "email", "test@test.com"),
					resource.TestCheckResourceAttr(identity, "id", userUID),
				),
			},
			{
				ResourceName:      identity,
				ImportState:       true,
				ImportStateIdFunc: integrationIdentityImportID(identity),
				ImportStateVerify: true,
			},
			{
				// Re-map to another workspace user and drop the display name.
				Config: config("U999XYZ", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(identity, "external_id", "U999XYZ"),
					resource.TestCheckNoResourceAttr(identity, "display_name"),
					resource.TestCheckResourceAttr(identity, "source", "manual"),
				),
			},
		},
	})
}

// integrationIdentityImportID builds the `org/integrationUid/userUid` import
// address of an identity resource in the state.
func integrationIdentityImportID(name string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return "", fmt.Errorf("resource %s not in state", name)
		}

		return fmt.Sprintf("%s/%s/%s",
			os.Getenv(envOrg), rs.Primary.Attributes["integration_uid"], rs.Primary.Attributes["user_uid"]), nil
	}
}

// testAccCheckIntegrationIdentityGone fails when the member still has a
// mapping on any integration of the type.
func testAccCheckIntegrationIdentityGone(userUID string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		api := testAccClient()

		for name, rs := range s.RootModule().Resources {
			if rs.Type != "solidping_integration_identity" {
				continue
			}

			identities, err := api.ListIntegrationIdentities(context.Background(), rs.Primary.Attributes["integration_uid"])
			if client.IsNotFound(err) {
				continue // the integration itself is gone.
			}

			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}

			for _, id := range identities {
				if strings.EqualFold(id.UserUID, userUID) && id.Status != "notFound" {
					return fmt.Errorf("%s: mapping to %s still exists", name, id.ExternalID)
				}
			}
		}

		return nil
	}
}
