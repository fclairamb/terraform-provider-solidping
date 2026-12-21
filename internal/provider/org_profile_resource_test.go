package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

// resetOrgProfile pins the organization profile to a known baseline before the
// test and records it, so the test can put it back at the end: destroying the
// resource leaves the profile as it is, and the organization is shared.
var (
	origOrgName string
	origOrgLogo *string
)

func resetOrgProfile(t *testing.T) {
	t.Helper()

	api := testAccClient()

	baseline := "Test Organization"

	if _, err := api.UpdateOrgProfile(context.Background(), client.Payload{"name": baseline, "logoUrl": nil}); err != nil {
		t.Fatalf("resetting the organization profile: %s", err)
	}

	origOrgName, origOrgLogo = baseline, nil
}

// restoreOrgProfile puts the profile back the way the test found it.
func restoreOrgProfile(_ *terraform.State) error {
	api := testAccClient()

	if _, err := api.UpdateOrgProfile(context.Background(), client.Payload{"name": origOrgName, "logoUrl": origOrgLogo}); err != nil {
		return err
	}

	profile, err := api.GetCurrentUser(context.Background())
	if err != nil {
		return err
	}

	org := profile.Organization

	if org.Name != origOrgName || deref(org.LogoURL) != deref(origOrgLogo) {
		raw, _ := json.Marshal(org)

		return fmt.Errorf("organization profile not restored: %s", raw)
	}

	return nil
}

func TestAccOrgProfileResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_org_profile.test"
	url1 := "https://acme.com/logo-" + suffix + ".png"
	url2 := "https://acme.com/logo-" + suffix + "-v2.png"

	// A tiny valid PNG, generated in the test.
	var logo bytes.Buffer

	if err := png.Encode(&logo, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatalf("generating the test logo: %s", err)
	}

	logoBase64 := base64.StdEncoding.EncodeToString(logo.Bytes())

	// config builds the resource block. With no logo attribute the logo of the
	// organization is left alone.
	config := func(profile string) string {
		return testAccProviderConfig + "resource \"solidping_org_profile\" \"test\" {\n" + profile + "\n}\n"
	}

	withName := fmt.Sprintf("  name = %q", "TF acc profile "+suffix)
	withLogo := func(logoConfig string) string {
		return withName + "\n" + logoConfig
	}

	serverLogo := func() (string, error) {
		profile, err := testAccClient().GetCurrentUser(context.Background())
		if err != nil {
			return "", err
		}

		return deref(profile.Organization.LogoURL), nil
	}

	checkServerLogo := func(want func() string) resource.TestCheckFunc {
		return func(_ *terraform.State) error {
			got, err := serverLogo()
			if err != nil {
				return err
			}

			if got != want() {
				return fmt.Errorf("organization logo on the server: %q", got)
			}

			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			resetOrgProfile(t)
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             restoreOrgProfile,
		Steps: []resource.TestStep{
			{
				// Rename the organization.
				Config: config(withName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", os.Getenv(envOrg)),
					resource.TestCheckResourceAttr(name, "slug", os.Getenv(envOrg)),
					resource.TestCheckResourceAttr(name, "name", "TF acc profile "+suffix),
					checkServerLogo(func() string { return "" }),
				),
			},
			{
				// Import with `<org>`: the logo of the server (none) is adopted.
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     os.Getenv(envOrg),
				ImportStateVerify: true,
			},
			{
				// Set an external logo URL.
				Config: config(withLogo(fmt.Sprintf("  logo_url = %q", url1))),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "logo_url", url1),
					checkServerLogo(func() string { return url1 }),
				),
			},
			{
				// Clear it with "".
				Config: config(withLogo(`  logo_url = ""`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "logo_url", ""),
					checkServerLogo(func() string { return "" }),
				),
			},
			{
				// Upload a tiny PNG: the server serves it under /pub/assets/.
				Config: config(withLogo(fmt.Sprintf(
					"  logo_file_base64       = %q\n  logo_file_content_type = \"image/png\"", logoBase64))),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "logo_url", regexp.MustCompile(`^/pub/assets/[0-9a-f-]{36}$`)),
					func(_ *terraform.State) error {
						got, err := serverLogo()
						if err != nil {
							return err
						}

						if !regexp.MustCompile(`^/pub/assets/`).MatchString(got) {
							return fmt.Errorf("uploaded logo not in place: %q", got)
						}

						return nil
					},
				),
			},
			{
				// Switch back to an external URL: the uploaded image is retired
				// and its path stops resolving.
				Config: config(withLogo(fmt.Sprintf("  logo_url = %q", url2))),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "logo_url", url2),
					checkServerLogo(func() string { return url2 }),
				),
			},
			{
				// Leave the logo alone in the config: the name keeps its value and
				// logo_url shows what the server has.
				Config: config(withName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF acc profile "+suffix),
					resource.TestCheckResourceAttr(name, "logo_url", url2),
				),
			},
			{
				// Final config: clear the logo, then destroy restores the baseline.
				Config: config(withLogo(`  logo_url = ""`)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "logo_url", ""),
					checkServerLogo(func() string { return "" }),
				),
			},
		},
	})
}

func TestAccOrgProfileResource_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// An upload and an external URL cannot be combined.
				Config: testAccProviderConfig + `
resource "solidping_org_profile" "test" {
  logo_url               = "https://acme.com/logo.png"
  logo_file_base64       = "aGVsbG8="
  logo_file_content_type = "image/png"
}
`,
				ExpectError: regexp.MustCompile(`cannot be specified`),
			},
			{
				// The content type is required with the bytes.
				Config: testAccProviderConfig + `
resource "solidping_org_profile" "test" {
  logo_file_base64 = "aGVsbG8="
}
`,
				ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
			},
		},
	})
}
