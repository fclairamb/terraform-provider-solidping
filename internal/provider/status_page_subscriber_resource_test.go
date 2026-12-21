package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/solidping/terraform-provider-solidping/internal/client"
)

func TestAccStatusPageEndpointSubscriberResource(t *testing.T) {
	suffix := acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	name := "solidping_status_page_endpoint_subscriber.test"

	var pageUID, subscriberUID string

	checkServerSubscriber := func(channel string) func(*terraform.State) error {
		return func(_ *terraform.State) error {
			api := testAccClient()

			subs, err := api.ListStatusPageSubscribers(context.Background(), pageUID)
			if err != nil {
				return err
			}

			for i := range subs {
				if subs[i].UID != subscriberUID {
					continue
				}

				if subs[i].Channel != channel {
					return fmt.Errorf("server channel is %q, want %q", subs[i].Channel, channel)
				}

				if !subs[i].Confirmed || subs[i].Scope != "page" || subs[i].Disabled {
					return fmt.Errorf("unexpected server subscriber: %+v", subs[i])
				}

				// The endpoint hint masks the URL but names its host.
				if !strings.HasPrefix(subs[i].Endpoint, "https://") {
					return fmt.Errorf("masked endpoint %q carries no host", subs[i].Endpoint)
				}

				return nil
			}

			return fmt.Errorf("subscriber %s not on the server", subscriberUID)
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			api := testAccClient()

			subs, err := api.ListStatusPageSubscribers(context.Background(), pageUID)
			if client.IsNotFound(err) {
				return nil // the page is gone with its subscribers
			}

			if err != nil {
				return err
			}

			for i := range subs {
				if subs[i].UID == subscriberUID {
					return fmt.Errorf("subscriber %s still exists", subscriberUID)
				}
			}

			return nil
		},
		Steps: []resource.TestStep{
			{
				// Create a webhook subscriber with a supplied signing secret.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc sub %[1]s"
  slug = "tf-acc-sub-%[1]s"
}

resource "solidping_status_page_endpoint_subscriber" "test" {
  status_page_uid = solidping_status_page.test.id
  channel         = "webhook"
  url             = "https://acme.com/hooks/tfacc-%[1]s"
  signing_secret  = "acc-verify-secret-%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(name, "id", regexp.MustCompile(`^[0-9a-f-]{36}$`)),
					resource.TestCheckResourceAttrPair(name, "status_page_uid", "solidping_status_page.test", "id"),
					resource.TestCheckResourceAttr(name, "channel", "webhook"),
					resource.TestCheckResourceAttr(name, "url", "https://acme.com/hooks/tfacc-"+suffix),
					resource.TestCheckResourceAttr(name, "signing_secret", "acc-verify-secret-"+suffix),
					resource.TestCheckResourceAttr(name, "scope", "page"),
					resource.TestCheckResourceAttr(name, "confirmed", "true"),
					resource.TestCheckResourceAttr(name, "disabled", "false"),
					resource.TestCheckResourceAttr(name, "failure_count", "0"),
					// The masked endpoint: scheme, host, first four characters of the last path segment.
					resource.TestCheckResourceAttr(name, "endpoint", "https://acme.com/…/tfac…"),
					resource.TestCheckResourceAttrSet(name, "created_at"),
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]
						subscriberUID = rs.Primary.ID
						pageUID = rs.Primary.Attributes["status_page_uid"]

						return checkServerSubscriber("webhook")(s)
					},
				),
			},
			{
				// Import: org/statusPageUid/subscriberUid. The URL and the secret
				// are unreadable; every other attribute is verified.
				ResourceName: name,
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs := s.RootModule().Resources[name]

					return "test/" + rs.Primary.Attributes["status_page_uid"] + "/" + rs.Primary.ID, nil
				},
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"url", "signing_secret"},
			},
			{
				// There is no update endpoint: changing the URL replaces the subscriber.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc sub %[1]s"
  slug = "tf-acc-sub-%[1]s"
}

resource "solidping_status_page_endpoint_subscriber" "test" {
  status_page_uid = solidping_status_page.test.id
  channel         = "webhook"
  url             = "https://acme.com/hooks/tfacc-%[1]s-v2"
  signing_secret  = "acc-verify-secret-%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]
						if rs.Primary.ID == subscriberUID {
							return fmt.Errorf("changing the URL must replace the subscriber, got the same UID")
						}

						subscriberUID = rs.Primary.ID

						return nil
					},
					resource.TestCheckResourceAttr(name, "endpoint", "https://acme.com/…/tfac…"),
					checkServerSubscriber("webhook"),
				),
			},
			{
				// A Slack subscriber, with a server-generated signing secret.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc sub %[1]s"
  slug = "tf-acc-sub-%[1]s"
}

resource "solidping_status_page_endpoint_subscriber" "test" {
  status_page_uid = solidping_status_page.test.id
  channel         = "slack"
  url             = "https://hooks.slack.com/services/T0000000/B0000000/tfacc%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]
						if rs.Primary.ID == subscriberUID {
							return fmt.Errorf("changing the channel must replace the subscriber, got the same UID")
						}

						subscriberUID = rs.Primary.ID

						return nil
					},
					resource.TestCheckResourceAttr(name, "channel", "slack"),
					resource.TestCheckResourceAttr(name, "endpoint", "https://hooks.slack.com/…/tfac…"),
					// The server generated a 43-character base64 signing secret.
					resource.TestMatchResourceAttr(name, "signing_secret",
						regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)),
					checkServerSubscriber("slack"),
				),
			},
			{
				// Changing the signing secret replaces the subscriber too.
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "solidping_status_page" "test" {
  name = "TF acc sub %[1]s"
  slug = "tf-acc-sub-%[1]s"
}

resource "solidping_status_page_endpoint_subscriber" "test" {
  status_page_uid = solidping_status_page.test.id
  channel         = "slack"
  url             = "https://hooks.slack.com/services/T0000000/B0000000/tfacc%[1]s"
  signing_secret  = "acc-slack-secret-%[1]s"
}
`, suffix),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						rs := s.RootModule().Resources[name]
						if rs.Primary.ID == subscriberUID {
							return fmt.Errorf("changing the signing secret must replace the subscriber, got the same UID")
						}

						subscriberUID = rs.Primary.ID

						return nil
					},
					resource.TestCheckResourceAttr(name, "signing_secret", "acc-slack-secret-"+suffix),
					checkServerSubscriber("slack"),
				),
			},
		},
	})
}
