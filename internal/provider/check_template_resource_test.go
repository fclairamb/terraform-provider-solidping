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

// TestAccCheckTemplateResource covers the definition (scratch) path of
// solidping_check_template: create, import, update (name, description, period,
// config, visibility) and destroy, plus the source_check_uid path.
func TestAccCheckTemplateResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_check_template.test"
	sourceName := "solidping_check_template.source"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_check_template", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				// Definition path: the scratch check is created, saved as a
				// template and deleted; the template is private by default.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name        = "TF tpl %[1]s"
  slug        = "tf-tpl-%[1]s"
  description = "Created by the acceptance tests"
  type        = "http"
  period      = "00:05:00"

  config = jsonencode({
    url     = "https://acme.com/%[1]s"
    headers = { "X-Probe" = "terraform" }
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "slug", "tf-tpl-"+suffix),
					resource.TestCheckResourceAttr(name, "name", "TF tpl "+suffix),
					resource.TestCheckResourceAttr(name, "type", "http"),
					resource.TestCheckResourceAttr(name, "period", "00:05:00"),
					resource.TestCheckResourceAttr(name, "visibility", "private"),
					resource.TestCheckResourceAttr(name, "expected_secrets.#", "0"),
					resource.TestCheckResourceAttr(name, "config", `{"headers":{"X-Probe":"terraform"},"url":"https://acme.com/`+suffix+`"}`),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				// Rename, change period and config, share by link.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name        = "TF tpl %[1]s renamed"
  slug        = "tf-tpl-%[1]s"
  description = "Renamed by the acceptance tests"
  type        = "http"
  period      = "00:10:00"
  visibility  = "link"

  config = jsonencode({
    url = "https://acme.com/%[1]s/v2"
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "name", "TF tpl "+suffix+" renamed"),
					resource.TestCheckResourceAttr(name, "period", "00:10:00"),
					resource.TestCheckResourceAttr(name, "visibility", "link"),
					resource.TestCheckResourceAttr(name, "config", `{"url":"https://acme.com/`+suffix+`/v2"}`),
				),
			},
			{
				// `listed` needs a super admin; the test account is one.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name       = "TF tpl %[1]s renamed"
  slug       = "tf-tpl-%[1]s"
  type       = "http"
  period     = "00:10:00"
  visibility = "listed"

  config = jsonencode({
    url = "https://acme.com/%[1]s/v2"
  })
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "visibility", "listed"),
				),
			},
			{
				// Source path: an existing check saved as a template (the
				// slug defaults to <check-slug>-template on the server).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check" "src" {
  name   = "TF tpl src %[1]s"
  slug   = "tf-tpl-src-%[1]s"
  type   = "http"
  period = "00:03:00"

  config = jsonencode({
    url = "https://acme.com/src-%[1]s"
  })
}

resource "solidping_check_template" "source" {
  source_check_uid = solidping_check.src.id
  description      = "Saved from a check"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(sourceName, "slug", "tf-tpl-src-"+suffix+"-template"),
					resource.TestCheckResourceAttr(sourceName, "type", "http"),
					resource.TestCheckResourceAttr(sourceName, "period", "00:03:00"),
					resource.TestCheckResourceAttr(sourceName, "visibility", "private"),
				),
			},
		},
	})
}

// TestAccCheckFromTemplate covers the `template` attribute of
// solidping_check: create from a template of the organization (linked), the
// computed template_source, the config merge, the detach flip and the refused
// re-attach.
func TestAccCheckFromTemplate(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	org := os.Getenv(envOrg)
	checkName := "solidping_check.from_tpl"
	templateRef := org + "/tf-tpl-" + suffix

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// The template is deleted while the check may still reference it: the
		// server allows deleting a template that has linked checks.
		CheckDestroy: checkDestroyed("solidping_check", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetCheck(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name   = "TF fromtpl %[1]s"
  slug   = "tf-tpl-%[1]s"
  type   = "http"
  period = "00:07:00"

  config = jsonencode({
    url = "https://acme.com/tpl-%[1]s"
  })
}

resource "solidping_check" "from_tpl" {
  name            = "TF fromtpl check %[1]s"
  slug            = "tf-from-%[1]s"
  template        = "%[2]s"
  template_linked = true

  depends_on = [solidping_check_template.test]

  config = jsonencode({
    url = "https://acme.com/from-%[1]s"
  })
}
`, suffix, templateRef),
				Check: resource.ComposeAggregateTestCheckFunc(
					// Type and period come from the template.
					resource.TestCheckResourceAttr(checkName, "type", "http"),
					resource.TestCheckResourceAttr(checkName, "period", "00:07:00"),
					resource.TestCheckResourceAttr(checkName, "template", templateRef),
					resource.TestCheckResourceAttr(checkName, "template_linked", "true"),
					resource.TestCheckResourceAttr(checkName, "template_source.kind", "linked"),
					resource.TestCheckResourceAttr(checkName, "template_source.ref", templateRef),
					resource.TestMatchResourceAttr(checkName, "template_source.hash", regexp.MustCompile(`^[0-9a-f]{64}$`)),
					resource.TestCheckResourceAttr(checkName, "template_source.state", "upToDate"),
					// The planned config wins over the template's.
					resource.TestCheckResourceAttr(checkName, "config", `{"url":"https://acme.com/from-`+suffix+`"}`),
				),
			},
			{
				// Detach: the check keeps a frozen copy of the template.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name   = "TF fromtpl %[1]s"
  slug   = "tf-tpl-%[1]s"
  type   = "http"
  period = "00:07:00"

  config = jsonencode({
    url = "https://acme.com/tpl-%[1]s"
  })
}

resource "solidping_check" "from_tpl" {
  name            = "TF fromtpl check %[1]s"
  slug            = "tf-from-%[1]s"
  template        = "%[2]s"
  template_linked = false

  depends_on = [solidping_check_template.test]

  config = jsonencode({
    url = "https://acme.com/from-%[1]s"
  })
}
`, suffix, templateRef),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(checkName, "template_linked", "false"),
					resource.TestCheckResourceAttr(checkName, "template_source.kind", "source"),
					resource.TestCheckResourceAttr(checkName, "template_source.ref", templateRef),
				),
			},
			{
				// Re-attaching is refused: there is no attach API.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name   = "TF fromtpl %[1]s"
  slug   = "tf-tpl-%[1]s"
  type   = "http"
  period = "00:07:00"

  config = jsonencode({
    url = "https://acme.com/tpl-%[1]s"
  })
}

resource "solidping_check" "from_tpl" {
  name            = "TF fromtpl check %[1]s"
  slug            = "tf-from-%[1]s"
  template        = "%[2]s"
  template_linked = true

  depends_on = [solidping_check_template.test]

  config = jsonencode({
    url = "https://acme.com/from-%[1]s"
  })
}
`, suffix, templateRef),
				ExpectError: regexp.MustCompile(`cannot be linked to a template again`),
			},
		},
	})
}

// The template-sharing feature of the server, for the version guard of the
// shared-template data sources.
const (
	accMinimumMajor      = 0
	templateSharingMinor = 73
)

// TestAccSharedCheckTemplate covers the public data sources over a `listed`
// template. Guarded: template sharing is a SolidPing 0.73 feature.
func TestAccSharedCheckTemplate(t *testing.T) {
	if !serverAtLeast(0, templateSharingMinor) {
		t.Skip("template sharing needs SolidPing 0.73+")
	}

	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	org := os.Getenv(envOrg)
	name := "solidping_check_template.test"
	listName := "data.solidping_shared_check_templates.all"
	oneName := "data.solidping_shared_check_template.one"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_check_template" "test" {
  name        = "TF shared %[1]s"
  slug        = "tf-shared-%[1]s"
  description = "Shared by the acceptance tests"
  type        = "http"
  visibility  = "listed"

  config = jsonencode({
    url = "https://acme.com/shared-%[1]s"
  })
}

data "solidping_shared_check_templates" "all" {
  q = "TF shared %[1]s"

  depends_on = [solidping_check_template.test]
}

data "solidping_shared_check_template" "one" {
  org  = "%[2]s"
  slug = "tf-shared-%[1]s"

  depends_on = [solidping_check_template.test]
}
`, suffix, org),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "visibility", "listed"),
					resource.TestCheckResourceAttr(listName, "templates.#", "1"),
					resource.TestCheckResourceAttr(listName, "templates.0.ref", org+"/tf-shared-"+suffix),
					resource.TestCheckResourceAttr(listName, "templates.0.type", "http"),
					resource.TestCheckResourceAttr(listName, "templates.0.name", "TF shared "+suffix),
					resource.TestMatchResourceAttr(listName, "templates.0.hash", regexp.MustCompile(`^[0-9a-f]{64}$`)),
					resource.TestCheckResourceAttr(oneName, "ref", org+"/tf-shared-"+suffix),
					resource.TestCheckResourceAttr(oneName, "type", "http"),
					resource.TestCheckResourceAttr(oneName, "id", org+"/tf-shared-"+suffix),
					resource.TestMatchResourceAttr(oneName, "hash", regexp.MustCompile(`^[0-9a-f]{64}$`)),
					resource.TestMatchResourceAttr(oneName, "document", regexp.MustCompile(`"url":"https://acme.com/shared-`+suffix+`"`)),
					resource.TestMatchResourceAttr(oneName, "document", regexp.MustCompile(`"ref":"`+org+`/tf-shared-`+suffix+`"`)),
				),
			},
		},
	})
}
