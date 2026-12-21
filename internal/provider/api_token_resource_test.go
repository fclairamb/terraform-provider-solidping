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

func TestAccAPITokenResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_api_token.test"

	var uidBefore, tokenBefore string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_api_token", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			// The token list carries the caller's sessions too; a uid match
			// means the token still exists.
			tokens, err := api.ListAPITokens(ctx)
			if err != nil {
				return err
			}

			for i := range tokens {
				if tokens[i].UID == rs.Primary.ID {
					return fmt.Errorf("token %s still listed", rs.Primary.ID)
				}
			}

			// checkDestroyed expects the not-found shape of the API errors.
			return &client.APIError{Status: 404, Title: "token not found"}
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_api_token" "test" {
  name       = "TF acc %[1]s"
  expires_at = "2027-06-01T00:00:00Z"
  scopes     = ["mcp:read"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "expires_at", "2027-06-01T00:00:00Z"),
					resource.TestCheckResourceAttr(name, "scopes.#", "1"),
					resource.TestCheckResourceAttr(name, "scopes.0", "mcp:read"),
					resource.TestMatchResourceAttr(name, "token", regexp.MustCompile(`^pat_[0-9a-f]{32,}$`)),
					// The new token actually authenticates: a client built on
					// its value reads the server version — reachable by any
					// token, scoped ones included.
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources[name]
						if !ok {
							return fmt.Errorf("resource %s not in state", name)
						}

						api := client.New(os.Getenv(envEndpoint), os.Getenv(envOrg),
							rs.Primary.Attributes["token"], "terraform-provider-solidping/test")

						_, err := api.GetVersion(context.Background())

						return err
					},
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]

						uidBefore = rs.Primary.ID
						tokenBefore = rs.Primary.Attributes["token"]

						return nil
					},
				),
			},
			{
				// The token value is never returned again, and the timestamps
				// the list answers with (a truncated created_at, a
				// last_used_at that moved when the token was used above) do
				// not compare to the state.
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       importID(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "created_at", "last_used_at"},
			},
			{
				// Renaming replaces the token: the old one is revoked and a new
				// value is minted.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_api_token" "test" {
  name       = "TF acc %[1]s renamed"
  expires_at = "2027-06-01T00:00:00Z"
  scopes     = ["mcp:read"]
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc "+suffix+" renamed"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]

						if rs.Primary.ID == uidBefore {
							return fmt.Errorf("the token was not replaced: same uid %s", uidBefore)
						}

						if rs.Primary.Attributes["token"] == tokenBefore {
							return fmt.Errorf("the token value was not replaced")
						}

						tokens, err := testAccClient().ListAPITokens(context.Background())
						if err != nil {
							return err
						}

						found := 0

						for i := range tokens {
							switch tokens[i].UID {
							case uidBefore:
								return fmt.Errorf("the old token %s is still listed: it was not revoked", uidBefore)
							case rs.Primary.ID:
								found++
							}
						}

						if found != 1 {
							return fmt.Errorf("expected exactly one replacement token in the list, got %d", found)
						}

						return nil
					},
				),
			},
		},
	})
}
