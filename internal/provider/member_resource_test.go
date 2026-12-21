package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// accUserClient is the test client: the acceptance account must be an owner to
// manage members.
func accUserClient() *client.Client {
	return testAccClient()
}

// createDisposableUser invites a unique email and accepts the invitation
// anonymously, which creates the account (and a membership). The membership is
// removed right away: solidping_member adds members by email, and the API
// refuses a duplicate. The account itself stays behind (harmless, it is only a
// user of the test-mode server).
func createDisposableUser(t *testing.T, api *client.Client, email string) {
	t.Helper()

	ctx := context.Background()

	invite, err := api.CreateInvitation(ctx, client.Payload{"email": email, "role": "viewer"})
	if err != nil {
		t.Fatalf("inviting %s: %s", email, err)
	}

	// Accept the invitation anonymously: POST /api/v1/auth/accept-invite.
	body, _ := json.Marshal(map[string]string{
		"token":    invite.Token,
		"name":     "TF acc " + email,
		"password": "tf-acc-" + acctest.RandStringFromCharSet(12, acctest.CharSetAlphaNum),
	})

	endpoint := strings.TrimRight(os.Getenv(envEndpoint), "/")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/auth/accept-invite", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("building the accept-invite request: %s", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("accepting the invitation of %s: %s", email, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("accepting the invitation of %s: HTTP %d", email, resp.StatusCode)
	}

	// Remove the membership the acceptance created.
	members, err := api.ListMembers(ctx)
	if err != nil {
		t.Fatalf("listing members: %s", err)
	}

	for _, member := range members {
		if member.Email == email {
			if err := api.RemoveMember(ctx, member.UID); err != nil {
				t.Fatalf("removing the probe membership of %s: %s", email, err)
			}

			return
		}
	}

	t.Fatalf("membership of %s not found after acceptance", email)
}

func TestAccMemberResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_member.test"
	email := fmt.Sprintf("tf-acc-member-%s@acme.com", suffix)

	var memberUID string

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			createDisposableUser(t, accUserClient(), email)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_member", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetMember(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_member" "test" {
  email = %[1]q
  role  = "user"
}
`, email),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "email", email),
					resource.TestCheckResourceAttr(name, "role", "user"),
					resource.TestCheckResourceAttrSet(name, "user_uid"),
					resource.TestCheckResourceAttrSet(name, "name"),
					resource.TestCheckResourceAttrSet(name, "joined_at"),
					resource.TestCheckResourceAttrSet(name, "created_at"),
					func(s *terraform.State) error {
						memberUID = s.RootModule().Resources[name].Primary.ID

						member, err := testAccClient().GetMember(context.Background(), memberUID)
						if err != nil {
							return err
						}

						if member.Email != email || member.Role != "user" {
							return fmt.Errorf("member not created as expected: %+v", member)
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
				// The activity timestamps are server-managed and the acceptance
				// account's acceptance of the probe invitation counts as session
				// activity: they appear between create and import.
				ImportStateVerifyIgnore: []string{"last_session_activity_at", "last_token_activity_at"},
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_member" "test" {
  email = %[1]q
  role  = "viewer"
}
`, email),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "role", "viewer"),
					func(_ *terraform.State) error {
						member, err := testAccClient().GetMember(context.Background(), memberUID)
						if err != nil {
							return err
						}

						if member.Role != "viewer" {
							return fmt.Errorf("role not updated on the server: %+v", member)
						}

						return nil
					},
				),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_member" "test" {
  email = %[1]q
  role  = "user"
}
`, email),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "role", "user"),
				),
			},
		},
	})
}

func TestAccInvitationResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_invitation.test"
	email := fmt.Sprintf("tf-acc-invite-%s@acme.com", suffix)

	// The invite URL carries a secret token: it is shown once at creation and
	// kept in the state; the API never returns it again, so the import cannot
	// verify it.
	importIgnore := []string{"invite_url"}

	var uidBefore string

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources[name]
			if !ok {
				// CheckDestroy runs once per resource of the test, including
				// solidping_invitation.default, which has no such check.
				return nil
			}

			invites, err := testAccClient().ListInvitations(context.Background())
			if err != nil {
				return err
			}

			uid := rs.Primary.ID

			for _, invite := range invites {
				if invite.UID == uid {
					return fmt.Errorf("invitation %s still exists", uid)
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_invitation" "test" {
  email      = %[1]q
  role       = "admin"
  expires_in = "1h"
}
`, email),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "email", email),
					resource.TestCheckResourceAttr(name, "role", "admin"),
					resource.TestCheckResourceAttr(name, "expires_in", "1h"),
					resource.TestCheckResourceAttrSet(name, "invite_url"),
					resource.TestCheckResourceAttrSet(name, "expires_at"),
					resource.TestCheckResourceAttrSet(name, "created_at"),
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
				ImportStateVerifyIgnore: importIgnore,
			},
			{
				// Changing the role or the lifetime re-invites: the old pending
				// invitation is revoked and a new one is minted.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_invitation" "test" {
  email      = %[1]q
  role       = "viewer"
  expires_in = "6h"
}
`, email),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "role", "viewer"),
					resource.TestCheckResourceAttr(name, "expires_in", "6h"),
					func(s *terraform.State) error {
						if s.RootModule().Resources[name].Primary.ID == uidBefore {
							return fmt.Errorf("changing the role must replace the invitation, got the same UID")
						}

						return nil
					},
				),
			},
			{
				// Defaults: the server grants user for 24h.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_invitation" "default" {
  email = %[1]q
}
`, fmt.Sprintf("tf-acc-invite-default-%s@acme.com", suffix)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("solidping_invitation.default", "role", "user"),
					resource.TestCheckResourceAttr("solidping_invitation.default", "expires_in", "24h"),
				),
			},
		},
	})
}
