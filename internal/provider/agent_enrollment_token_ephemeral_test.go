package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

var (
	agentEnrollmentTokenRegexp = regexp.MustCompile(`^spe_[0-9a-f]{64}$`)
	uuidRegexp                 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	rfc3339Regexp              = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
)

func testAccProviderFactoriesWithEcho() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"solidping": testAccProtoV6ProviderFactories["solidping"],
		"echo":      echoprovider.NewProviderServer(),
	}
}

func TestAccAgentEnrollmentTokenEphemeralResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	slug := "tf-acc-" + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactoriesWithEcho(),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_10_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_private_region" "test" {
  slug = "%[1]s"
  name = "TF acc enrollment %[2]s"
}

ephemeral "solidping_agent_enrollment_token" "test" {
  region_slug = solidping_private_region.test.slug
  expires_in  = "1h"
}

provider "echo" {
  data = ephemeral.solidping_agent_enrollment_token.test
}

resource "echo" "test" {}
`, slug, suffix),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("region_slug"),
						knownvalue.StringExact(slug)),
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("expires_in"),
						knownvalue.StringExact("1h")),
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("uid"),
						knownvalue.StringRegexp(uuidRegexp)),
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("token"),
						knownvalue.StringRegexp(agentEnrollmentTokenRegexp)),
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("region"),
						knownvalue.StringExact("@"+slug)),
					statecheck.ExpectKnownValue("echo.test",
						tfjsonpath.New("data").AtMapKey("expires_at"),
						knownvalue.StringRegexp(rfc3339Regexp)),
				},
			},
		},
	})
}

func TestAccAgentEnrollmentTokenEphemeralResource_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactoriesWithEcho(),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_10_0),
		},
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + `
ephemeral "solidping_agent_enrollment_token" "bad" {
  region_slug = "Bad_Slug"
}

provider "echo" {
  data = ephemeral.solidping_agent_enrollment_token.bad
}

resource "echo" "bad" {}
`,
				ExpectError: regexp.MustCompile(`lowercase letters`),
			},
			{
				Config: testAccProviderConfig + `
ephemeral "solidping_agent_enrollment_token" "bad" {
  region_slug = "does-not-exist"
}

provider "echo" {
  data = ephemeral.solidping_agent_enrollment_token.bad
}

resource "echo" "bad" {}
`,
				ExpectError: regexp.MustCompile(`Private region not found`),
			},
		},
	})
}
