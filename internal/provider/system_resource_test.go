package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

func TestAccSystemParameterResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	plain := "solidping_system_parameter.plain"
	secret := "solidping_system_parameter.secret"
	plainKey := "tfacc.test." + suffix
	secretKey := "tfacc.secret." + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_system_parameter", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetSystemParameter(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_parameter" "plain" {
  key    = %[1]q
  value  = "first value"
  secret = false
}

resource "solidping_system_parameter" "secret" {
  key    = %[2]q
  value  = "s3cret-%[3]s"
  secret = true
}
`, plainKey, secretKey, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(plain, "id", plainKey),
					resource.TestCheckResourceAttr(plain, "key", plainKey),
					resource.TestCheckResourceAttr(plain, "value", "first value"),
					resource.TestCheckResourceAttr(plain, "secret", "false"),
					resource.TestCheckResourceAttrSet(plain, "updated_at"),
					resource.TestCheckResourceAttr(secret, "secret", "true"),
					resource.TestCheckResourceAttr(secret, "value", "s3cret-"+suffix),
				),
			},
			{
				ResourceName:      plain,
				ImportState:       true,
				ImportStateIdFunc: importByID(plain),
				ImportStateVerify: true,
			},
			{
				// The secret parameter is imported too: the value is masked, as documented.
				ResourceName:            secret,
				ImportState:             true,
				ImportStateIdFunc:       importByID(secret),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"value"},
			},
			{
				// Update both values: PUT rotates the parameter.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_parameter" "plain" {
  key    = %[1]q
  value  = "second value"
  secret = false
}

resource "solidping_system_parameter" "secret" {
  key    = %[2]q
  value  = "s3cret-%[3]s-v2"
  secret = true
}
`, plainKey, secretKey, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(plain, "value", "second value"),
					func(_ *terraform.State) error {
						param, err := testAccClient().GetSystemParameter(context.Background(), plainKey)
						if err != nil {
							return err
						}

						if param.Value != "second value" {
							return fmt.Errorf("value not updated on the server: %v", param.Value)
						}

						sec, err := testAccClient().GetSystemParameter(context.Background(), secretKey)
						if err != nil {
							return err
						}

						if sec.Value != "******" {
							return fmt.Errorf("the secret value is not masked: %v", sec.Value)
						}

						return nil
					},
				),
			},
			{
				// A secret parameter can be made plain: PUT rewrites the value.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_parameter" "plain" {
  key    = %[1]q
  value  = "second value"
  secret = false
}

resource "solidping_system_parameter" "secret" {
  key    = %[2]q
  value  = "now plain"
  secret = false
}
`, plainKey, secretKey),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(secret, "secret", "false"),
					resource.TestCheckResourceAttr(secret, "value", "now plain"),
				),
			},
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_parameter" "bad" {
  key   = "BadKey-%[1]s"
  value = "nope"
}
`, suffix),
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				// A last valid config: the post-test destroy runs on the final one.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_parameter" "plain" {
  key    = %[1]q
  value  = "second value"
  secret = false
}
`, plainKey),
			},
		},
	})
}

// importByID imports by the bare resource ID (system objects have no org
// part).
func importByID(name string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return "", fmt.Errorf("resource %s not in state", name)
		}

		return rs.Primary.ID, nil
	}
}

func TestAccSystemRegionsResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_system_regions.test"
	slug := "tfacc-x-" + suffix

	// The system region list is shared state: restore whatever it was. The
	// original is read in PreCheck, once the environment is known.
	var original *client.SystemRegionConfig

	t.Cleanup(func() {
		if original == nil {
			return
		}

		api := testAccClient()

		// The server fails to clear default regions it never stored (a 500
		// from an empty delete): set one first, so the restore can clear.
		if len(original.DefaultRegions) == 0 && len(original.Regions) > 0 {
			_, _ = api.SetSystemRegions(context.Background(), client.Payload{
				"regions":        original.Regions,
				"defaultRegions": []string{original.Regions[0].Slug},
			})
		}

		_, err := testAccClient().SetSystemRegions(context.Background(), client.Payload{
			"regions":        original.Regions,
			"defaultRegions": original.DefaultRegions,
		})
		if err != nil {
			t.Errorf("restore the system regions: %v", err)
		}
	})

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)

			var err error
			original, err = testAccClient().GetSystemRegions(context.Background())
			if err != nil {
				t.Fatalf("read the system regions: %v", err)
			}
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// The `default` region stays: the checks of the test server use it.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_regions" "test" {
  regions = [
    {
      slug  = "default"
      name  = "Default"
      emoji = "📍"
    },
    {
      slug  = %[1]q
      name  = "TF acc %[2]s"
      emoji = "🧪"
    },
  ]
  default_regions = ["default", %[1]q]
}
`, slug, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "system"),
					resource.TestCheckResourceAttr(name, "regions.#", "2"),
					resource.TestCheckResourceAttr(name, "regions.0.slug", "default"),
					resource.TestCheckResourceAttr(name, "regions.1.slug", slug),
					resource.TestCheckResourceAttr(name, "regions.1.name", "TF acc "+suffix),
					resource.TestCheckResourceAttr(name, "regions.1.emoji", "🧪"),
					resource.TestCheckTypeSetElemAttr(name, "default_regions.*", "default"),
					resource.TestCheckTypeSetElemAttr(name, "default_regions.*", slug),
					resource.TestCheckResourceAttr(name, "managed_by_env", "false"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     "system",
				ImportStateVerify: true,
			},
			{
				// Rename the extra region; the emoji cannot be cleared, so it stays.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_system_regions" "test" {
  regions = [
    {
      slug  = "default"
      name  = "Default"
      emoji = "📍"
    },
    {
      slug = %[1]q
      name = "TF acc %[2]s renamed"
    },
  ]
  default_regions = [%[1]q]
}
`, slug, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "regions.1.name", "TF acc "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "regions.1.emoji", "🧪"),
					resource.TestCheckTypeSetElemAttr(name, "default_regions.*", slug),
				),
			},
			{
				// Remove the extra region again.
				Config: testAccProviderConfig + `
resource "solidping_system_regions" "test" {
  regions = [
    {
      slug  = "default"
      name  = "Default"
      emoji = "📍"
    },
  ]
  default_regions = ["default"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "regions.#", "1"),
				),
			},
			{
				Config: testAccProviderConfig + `
resource "solidping_system_regions" "bad" {
  regions = [{ slug = "Bad_Slug" }]
  default_regions = []
}
`,
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				// A last valid config: the post-test destroy runs on the final one.
				Config: testAccProviderConfig + `
resource "solidping_system_regions" "test" {
  regions = [
    {
      slug  = "default"
      name  = "Default"
      emoji = "📍"
    },
  ]
  default_regions = ["default"]
}
`,
			},
		},
	})
}
