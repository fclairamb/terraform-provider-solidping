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

// TestAccKnowledgeResource_context covers an org-scoped context: create with
// fields, import, update body and fields, clear every optional part.
func TestAccKnowledgeResource_context(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_knowledge.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_knowledge", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetKnowledge(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "context"
  body       = "Acme context %[1]s: the platform team owns this organization."

  fields = {
    owner       = "platform@acme.com"
    access      = "SSH bastion.acme.com"
    criticality = "high"
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "scope_type", "org"),
					resource.TestCheckResourceAttr(name, "kind", "context"),
					resource.TestCheckResourceAttr(name, "body", "Acme context "+suffix+": the platform team owns this organization."),
					resource.TestCheckNoResourceAttr(name, "title"),
					resource.TestCheckResourceAttr(name, "fields.owner", "platform@acme.com"),
					resource.TestCheckResourceAttr(name, "fields.criticality", "high"),
					resource.TestCheckNoResourceAttr(name, "fields.logs"),
					resource.TestCheckResourceAttr(name, "status", "active"),
					resource.TestCheckResourceAttr(name, "author_type", "user"),
					resource.TestCheckResourceAttr(name, "version", "1"),
					resource.TestCheckResourceAttr(name, "can_edit", "true"),
					resource.TestCheckNoResourceAttr(name, "trigger"),
					func(s *terraform.State) error {
						entry, err := testAccClient().GetKnowledge(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if entry.Fields["access"] != "SSH bastion.acme.com" {
							return fmt.Errorf("unexpected fields on the server: %+v", entry.Fields)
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
			},
			{
				// Update the body and the fields (whole-set replace).
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "context"
  body       = "Acme context %[1]s v2."

  fields = {
    owner       = "sre@acme.com"
    logs        = "Loki, tenant acme"
    criticality = "critical"
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "body", "Acme context "+suffix+" v2."),
					resource.TestCheckResourceAttr(name, "fields.owner", "sre@acme.com"),
					resource.TestCheckResourceAttr(name, "fields.logs", "Loki, tenant acme"),
					resource.TestCheckNoResourceAttr(name, "fields.access"),
					resource.TestCheckResourceAttr(name, "version", "2"),
				),
			},
			{
				// Remove fields from the configuration: cleared on the server.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "context"
  body       = "Acme context %[1]s v2."
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "fields"),
					func(s *terraform.State) error {
						entry, err := testAccClient().GetKnowledge(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if len(entry.Fields) != 0 {
							return fmt.Errorf("fields not cleared on the server: %+v", entry.Fields)
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccKnowledgeResource_runbook covers a check-scoped runbook with a
// trigger and the archived/active lifecycle.
func TestAccKnowledgeResource_runbook(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_knowledge.test"

	check := fmt.Sprintf(`
resource "solidping_check" "test" {
  type   = "http"
  name   = "TF acc knowledge %[1]s"
  config = jsonencode({ url = "https://acme.com/k-%[1]s" })
}
`, suffix)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: checkDestroyed("solidping_knowledge", func(ctx context.Context, api *client.Client, rs *terraform.ResourceState) error {
			_, err := api.GetKnowledge(ctx, rs.Primary.ID)

			return err
		}),
		Steps: []resource.TestStep{
			{
				Config: testAccProviderConfig + check + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "check"
  scope_uid  = solidping_check.test.id
  kind       = "runbook"
  title      = "Runbook %[1]s"
  body       = "1. Check the deployment.\n2. Roll back."
  status     = "archived"

  trigger = {
    on                     = "incident"
    check_types            = ["http"]
    failure_reason_contains = ["500"]
    labels                 = ["service:api"]
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttr(name, "kind", "runbook"),
					resource.TestCheckResourceAttr(name, "title", "Runbook "+suffix),
					resource.TestCheckResourceAttr(name, "status", "archived"),
					resource.TestCheckResourceAttr(name, "trigger.on", "incident"),
					resource.TestCheckResourceAttr(name, "trigger.check_types.#", "1"),
					resource.TestCheckResourceAttr(name, "trigger.check_types.0", "http"),
					resource.TestCheckResourceAttr(name, "trigger.failure_reason_contains.#", "1"),
					resource.TestCheckResourceAttr(name, "trigger.labels.#", "1"),
					resource.TestCheckResourceAttrPair(name, "scope_uid", "solidping_check.test", "id"),
				),
			},
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateIdFunc: importID(name),
				ImportStateVerify: true,
			},
			{
				// Back to active, with a trimmed trigger (only `on`).
				Config: testAccProviderConfig + check + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "check"
  scope_uid  = solidping_check.test.id
  kind       = "runbook"
  title      = "Runbook %[1]s"
  body       = "1. Check the deployment.\n2. Roll back."
  status     = "active"

  trigger = {
    on = "degraded"
  }
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "status", "active"),
					resource.TestCheckResourceAttr(name, "trigger.on", "degraded"),
					resource.TestCheckNoResourceAttr(name, "trigger.check_types"),
					resource.TestCheckNoResourceAttr(name, "trigger.labels"),
				),
			},
			{
				// Remove the trigger from the configuration: cleared on the server.
				Config: testAccProviderConfig + check + fmt.Sprintf(`
resource "solidping_knowledge" "test" {
  scope_type = "check"
  scope_uid  = solidping_check.test.id
  kind       = "runbook"
  title      = "Runbook %[1]s"
  body       = "1. Check the deployment.\n2. Roll back."
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(name, "trigger"),
					resource.TestCheckResourceAttr(name, "status", "active"),
					func(s *terraform.State) error {
						entry, err := testAccClient().GetKnowledge(context.Background(), s.RootModule().Resources[name].Primary.ID)
						if err != nil {
							return err
						}

						if entry.Trigger != nil {
							return fmt.Errorf("trigger not cleared on the server: %+v", entry.Trigger)
						}

						return nil
					},
				),
			},
		},
	})
}

// TestAccKnowledgeResource_validation refuses the kind-dependent combinations
// the server refuses, at plan time.
func TestAccKnowledgeResource_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// A context has no title.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "context"
  title      = "Refused"
  body       = "A context with a title."
}
`,
				ExpectError: regexp.MustCompile(`A context has no title`),
			},
			{
				// A note needs a title.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "note"
  body       = "A titleless note."
}
`,
				ExpectError: regexp.MustCompile(`Missing title`),
			},
			{
				// Fields are refused outside a context.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "note"
  title      = "Fields on a note"
  body       = "Refused."

  fields = { owner = "platform@acme.com" }
}
`,
				ExpectError: regexp.MustCompile(`Only a context has fields`),
			},
			{
				// A trigger is refused outside a runbook.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "org"
  kind       = "context"
  body       = "Refused."

  trigger = { on = "incident" }
}
`,
				ExpectError: regexp.MustCompile(`Only a runbook has a trigger`),
			},
			{
				// A check scope needs a scope_uid.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "check"
  kind       = "note"
  title      = "Missing scope"
  body       = "Refused."
}
`,
				ExpectError: regexp.MustCompile(`Missing scope_uid`),
			},
			{
				// An org scope ignores no scope_uid.
				Config: testAccProviderConfig + `
resource "solidping_knowledge" "test" {
  scope_type = "org"
  scope_uid  = "whatever"
  kind       = "context"
  body       = "Refused."
}
`,
				ExpectError: regexp.MustCompile(`scope_uid is not used by org scopes`),
			},
		},
	})
}
