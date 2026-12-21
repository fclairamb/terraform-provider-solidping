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

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// TestAccAgentTokenResource covers the solidping_agent_token resource: create,
// import, replace on name change (the API has no update) and destroy.
func TestAccAgentTokenResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_agent_token.test"
	tokenName := "tf-acc-agent-" + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			api := testAccClient()

			for _, rs := range s.RootModule().Resources {
				if rs.Type != "solidping_agent_token" {
					continue
				}

				channelUID := rs.Primary.Attributes["channel_uid"]

				list, err := api.ListAgentTokens(context.Background(), channelUID)
				if err != nil {
					if client.IsNotFound(err) {
						continue // the channel is gone too
					}

					return err
				}

				for _, token := range list.Data {
					if token.UID == rs.Primary.ID {
						return fmt.Errorf("agent token %s still exists", token.UID)
					}
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: testAccAgentTokenConfig(suffix, tokenName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrPair(name, "channel_uid", "solidping_channel.test", "id"),
					resource.TestCheckResourceAttr(name, "name", tokenName),
					resource.TestMatchResourceAttr(name, "token", regexp.MustCompile(`^pat_`)),
					resource.TestCheckResourceAttr(name, "scopes.#", "2"),
					resource.TestCheckTypeSetElemAttr(name, "scopes.*", "mcp:read"),
					resource.TestCheckTypeSetElemAttr(name, "scopes.*", "knowledge:write"),
					resource.TestMatchResourceAttr(name, "mcp_url", regexp.MustCompile(`^https?://`)),
					resource.TestMatchResourceAttr(name, "created_at",
						regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$`)),
					resource.TestCheckNoResourceAttr(name, "last_active_at"),
				),
			},
			{
				// Import: the secret and the scopes cannot be recovered.
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       agentTokenImportID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "scopes"},
			},
			{
				// A name change replaces the token: new uid, new secret, the
				// old token revoked, and exactly one token left.
				Config: testAccAgentTokenConfig(suffix, tokenName+"-renamed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						api := testAccClient()

						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("agent token not in state")
						}

						channelUID := rs.Primary.Attributes["channel_uid"]

						list, err := api.ListAgentTokens(context.Background(), channelUID)
						if err != nil {
							return err
						}

						if len(list.Data) != 1 {
							return fmt.Errorf("channel holds %d agent tokens, want 1", len(list.Data))
						}

						if list.Data[0].UID != rs.Primary.ID {
							return fmt.Errorf("token %s not among the tokens of the channel", rs.Primary.ID)
						}

						return nil
					},
				),
			},
		},
	})
}

func testAccAgentTokenConfig(suffix, tokenName string) string {
	return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_channel" "test" {
  name = "TF acc agent channel %[1]s"
  type = "a2a"
}

resource "solidping_agent_token" "test" {
  channel_uid = solidping_channel.test.id
  name        = %[2]q
}
`, suffix, tokenName)
}

// guard: the import ID helper builds `org/channelUid/tokenUid` from the state.
func agentTokenImportID(name string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return "", fmt.Errorf("resource %s not in state", name)
		}

		return os.Getenv(envOrg) + "/" + rs.Primary.Attributes["channel_uid"] + "/" + rs.Primary.ID, nil
	}
}
