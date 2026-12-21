package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var (
	ageHybridIdentityRegexp  = regexp.MustCompile(`^AGE-SECRET-KEY-PQ-1[0-9A-Z]+$`)
	ageHybridRecipientRegexp = regexp.MustCompile(`^age1pq1[0-9a-z]+$`)
	regionKeyFingerprintRe   = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

func TestGenerateRegionKey(t *testing.T) {
	identity, recipient, fingerprint, err := generateRegionKey()
	if err != nil {
		t.Fatal(err)
	}

	if !ageHybridIdentityRegexp.MatchString(identity) {
		t.Errorf("identity does not look like a hybrid age identity: %q", identity[:min(len(identity), 30)])
	}

	if !ageHybridRecipientRegexp.MatchString(recipient) {
		t.Errorf("recipient does not look like a hybrid age recipient: %q", recipient[:min(len(recipient), 30)])
	}

	if derived, err := recipientOfIdentity(identity); err != nil || derived != recipient {
		t.Errorf("recipientOfIdentity() = %q, %v; want %q", derived, err, recipient)
	}

	if want := recipientFingerprint(recipient); fingerprint != want {
		t.Errorf("fingerprint = %q; want %q", fingerprint, want)
	}

	if !regionKeyFingerprintRe.MatchString(fingerprint) {
		t.Errorf("fingerprint = %q; want 16 lowercase hex characters", fingerprint)
	}
}

// checkRegionKeyOnServer asserts the API's region key and key mode match the
// Terraform state of the key resource.
func checkRegionKeyOnServer(keyAddr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[keyAddr]
		if !ok {
			return fmt.Errorf("resource %s not in state", keyAddr)
		}

		attrs := rs.Primary.Attributes
		slug := attrs["region_slug"]

		regions, err := testAccClient().ListPrivateRegions(context.Background())
		if err != nil {
			return err
		}

		for i := range regions {
			if regions[i].Slug != slug {
				continue
			}

			if regions[i].RegionKey == nil {
				return fmt.Errorf("region %q has no shared key on the server", slug)
			}

			if regions[i].KeyMode != "shared" {
				return fmt.Errorf("region %q key mode = %q; want shared", slug, regions[i].KeyMode)
			}

			if regions[i].RegionKey.Recipient != attrs["recipient"] {
				return fmt.Errorf("server recipient = %q; state recipient = %q", regions[i].RegionKey.Recipient, attrs["recipient"])
			}

			if regions[i].RegionKey.Fingerprint != attrs["fingerprint"] {
				return fmt.Errorf("server fingerprint = %q; state fingerprint = %q", regions[i].RegionKey.Fingerprint, attrs["fingerprint"])
			}

			if derived := recipientFingerprint(attrs["recipient"]); derived != regions[i].RegionKey.Fingerprint {
				return fmt.Errorf("derived fingerprint = %q; server fingerprint = %q", derived, regions[i].RegionKey.Fingerprint)
			}

			return nil
		}

		return fmt.Errorf("region %q not found on the server", slug)
	}
}

func TestAccPrivateRegionKeyResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	slug := "tf-acc-" + suffix
	keyAddr := "solidping_private_region_key.test"

	var firstIdentity, firstFingerprint, rotatedFingerprint string

	captureKey := func(target *string, field string) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			rs, ok := s.RootModule().Resources[keyAddr]
			if !ok {
				return fmt.Errorf("resource %s not in state", keyAddr)
			}

			*target = rs.Primary.Attributes[field]

			return nil
		}
	}

	expectRotated := func(s *terraform.State) error {
		rs := s.RootModule().Resources[keyAddr]
		if rs == nil {
			return fmt.Errorf("resource %s not in state", keyAddr)
		}

		if got := rs.Primary.Attributes["identity"]; got == firstIdentity {
			return fmt.Errorf("identity did not change on rotate")
		}

		if got := rs.Primary.Attributes["fingerprint"]; got == firstFingerprint {
			return fmt.Errorf("fingerprint did not change on rotate")
		}

		rotatedFingerprint = rs.Primary.Attributes["fingerprint"]

		return nil
	}

	config := func(rotateLine string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "solidping_private_region" "test" {
  slug = "%[1]s"
  name = "TF acc region key %[2]s"
}

resource "solidping_private_region_key" "test" {
  region_slug = solidping_private_region.test.id
%[3]s}
`, slug, suffix, rotateLine)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			regions, err := testAccClient().ListPrivateRegions(context.Background())
			if err != nil {
				return err
			}

			for i := range regions {
				if regions[i].Slug == slug {
					return fmt.Errorf("private region %q still exists", slug)
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(keyAddr, "id", slug),
					resource.TestCheckResourceAttr(keyAddr, "region_slug", slug),
					resource.TestMatchResourceAttr(keyAddr, "identity", ageHybridIdentityRegexp),
					resource.TestMatchResourceAttr(keyAddr, "recipient", ageHybridRecipientRegexp),
					resource.TestMatchResourceAttr(keyAddr, "fingerprint", regionKeyFingerprintRe),
					resource.TestCheckResourceAttrSet(keyAddr, "created_at"),
					checkRegionKeyOnServer(keyAddr),
					captureKey(&firstIdentity, "identity"),
					captureKey(&firstFingerprint, "fingerprint"),
				),
			},
			{
				ResourceName:      keyAddr,
				ImportState:       true,
				ImportStateIdFunc: importID(keyAddr),
				ImportStateVerify: true,
				// The identity cannot be read back from the server; rotate_key
				// and force are configuration-only.
				ImportStateVerifyIgnore: []string{"identity", "rotate_key", "force"},
			},
			{
				Config: config("  rotate_key = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(keyAddr, "identity", ageHybridIdentityRegexp),
					resource.TestMatchResourceAttr(keyAddr, "recipient", ageHybridRecipientRegexp),
					resource.TestMatchResourceAttr(keyAddr, "fingerprint", regionKeyFingerprintRe),
					expectRotated,
					checkRegionKeyOnServer(keyAddr),
				),
			},
			{
				// Flip rotate_key back to false: the key must not rotate again.
				Config: config("  rotate_key = false\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[keyAddr]
						if rs == nil {
							return fmt.Errorf("resource %s not in state", keyAddr)
						}

						if got := rs.Primary.Attributes["fingerprint"]; got != rotatedFingerprint {
							return fmt.Errorf("fingerprint changed when rotate_key was reset to false: %q != %q",
								got, rotatedFingerprint)
						}

						return nil
					},
					checkRegionKeyOnServer(keyAddr),
				),
			},
		},
	})
}

func TestAccPrivateRegionKeyResource_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + `
resource "solidping_private_region_key" "bad" {
  region_slug = "Bad_Slug"
}
`,
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
		},
	})
}
