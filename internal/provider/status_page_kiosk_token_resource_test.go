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

// kioskPageAcc creates a scratch status page for the kiosk-token tests (and
// deletes it when the test ends).
func kioskPageAcc(t *testing.T) string {
	t.Helper()

	api := testAccClient()
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)

	page, err := api.CreateStatusPage(context.Background(), client.Payload{
		"name":       "TF acc kiosk " + suffix,
		"slug":       "tf-acc-kiosk-" + suffix,
		"visibility": "private",
	})
	if err != nil {
		t.Fatalf("creating the scratch status page: %v", err)
	}

	t.Cleanup(func() {
		_ = api.DeleteStatusPage(context.Background(), page.UID)
	})

	return page.UID
}

// hasKioskToken reports whether the page carries a kiosk token.
func hasKioskToken(ctx context.Context, uid string) (bool, error) {
	page, err := testAccClient().GetStatusPage(ctx, uid)
	if err != nil {
		return false, err
	}

	return page.HasKioskToken, nil
}

func TestAccStatusPageKioskTokenResource(t *testing.T) {
	if os.Getenv(envEndpoint) == "" {
		t.Skip("acceptance test: set SOLIDPING_ENDPOINT")
	}

	testAccPreCheck(t)

	if !serverAtLeast(0, 73) {
		t.Skipf("the kiosk token needs SolidPing 0.73+ (server: %s)", accVersion)
	}

	uid := kioskPageAcc(t)
	var minted string

	name := "solidping_status_page_kiosk_token.test"

	config := func(extra string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page_kiosk_token" "test" {
  status_page_uid = %[1]q
  %[2]s
}
`, uid, extra)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			got, err := hasKioskToken(context.Background(), uid)
			if err != nil {
				return err
			}

			if got {
				return fmt.Errorf("%s: the kiosk token still exists on the server", name)
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", uid),
					resource.TestCheckResourceAttr(name, "status_page_uid", uid),
					resource.TestCheckResourceAttr(name, "has_kiosk_token", "true"),
					resource.TestMatchResourceAttr(name, "token", regexp.MustCompile(`^[A-Za-z0-9_-]{40,}$`)),
					func(s *terraform.State) error {
						minted = s.RootModule().Resources[name].Primary.Attributes["token"]

						got, err := hasKioskToken(context.Background(), uid)
						if err != nil {
							return err
						}

						if !got {
							return fmt.Errorf("%s: no kiosk token on the server after the create", name)
						}

						return nil
					},
				),
			},
			{
				// The token is shown once: it cannot be verified on import.
				ResourceName:            name,
				ImportState:             true,
				ImportStateIdFunc:       func(*terraform.State) (string, error) { return uid, nil },
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token"},
			},
			{
				// Re-planning after an import must be empty: the lost token stays
				// known-null instead of "known after apply".
				Config: config(""),
				Check:  resource.TestCheckResourceAttr(name, "has_kiosk_token", "true"),
			},
			{
				// Rotating mints a new token and invalidates the old one.
				Config: config("rotate_token = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "rotate_token", "true"),
					func(s *terraform.State) error {
						token := s.RootModule().Resources[name].Primary.Attributes["token"]
						if token == "" || token == minted {
							return fmt.Errorf("%s: the token was not rotated", name)
						}

						minted = token

						got, err := hasKioskToken(context.Background(), uid)
						if err != nil {
							return err
						}

						if !got {
							return fmt.Errorf("%s: no kiosk token on the server after the rotation", name)
						}

						return nil
					},
				),
			},
			{
				// Reset the flag, so a future true rotates again.
				Config: config("rotate_token = false"),
				Check:  resource.TestCheckResourceAttr(name, "rotate_token", "false"),
			},
		},
	})
}

func TestAccStatusPageKioskTokenResource_vanishes(t *testing.T) {
	if os.Getenv(envEndpoint) == "" {
		t.Skip("acceptance test: set SOLIDPING_ENDPOINT")
	}

	testAccPreCheck(t)

	if !serverAtLeast(0, 73) {
		t.Skipf("the kiosk token needs SolidPing 0.73+ (server: %s)", accVersion)
	}

	uid := kioskPageAcc(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page_kiosk_token" "test" {
  status_page_uid = %[1]q
}
`, uid),
				Check: resource.TestCheckResourceAttr("solidping_status_page_kiosk_token.test", "has_kiosk_token", "true"),
			},
			{
				// Revoked out of band: the refresh drops it from the state, and the
				// next apply mints one again.
				PreConfig: func() {
					if err := testAccClient().RevokeStatusPageKioskToken(context.Background(), uid); err != nil {
						t.Errorf("revoking the token out of band: %v", err)
					}
				},
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page_kiosk_token" "test" {
  status_page_uid = %[1]q
}
`, uid),
				Check: resource.TestCheckResourceAttr("solidping_status_page_kiosk_token.test", "has_kiosk_token", "true"),
			},
		},
	})
}
