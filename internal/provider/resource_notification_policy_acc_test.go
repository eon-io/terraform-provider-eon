package provider

import (
	"fmt"
	"regexp"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccNotificationPolicy(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_notification_policy.test"
	dataSourceName := "data.eon_notification_policies.all"
	var policyID string

	recordID := func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		if rs.Primary.ID == "" {
			return fmt.Errorf("empty notification policy id")
		}
		policyID = rs.Primary.ID
		return nil
	}
	sameID := func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource not found: %s", resourceName)
		}
		if rs.Primary.ID != policyID {
			return fmt.Errorf("expected in-place update to keep id %q, got %q", policyID, rs.Primary.ID)
		}
		return nil
	}

	emailConfig := server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "ransomware-alerts"
  event {
    type = "RANSOMWARE_DETECTED_IN_RESOURCE"
  }
  event {
    type = "RANSOMWARE_DETECTED_IN_SNAPSHOT"
  }

  destination = {
    type = "EMAIL"
    email = {
      emails = ["security@example.com", "oncall@example.com"]
    }
  }
}

data "eon_notification_policies" "all" {
  depends_on = [eon_notification_policy.test]
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "job-failures"
  event {
    type = "BACKUP_JOB_FAILED"
  }
  event {
    type = "RESTORE_JOB_FAILED"
  }

  destination = {
    type = "SLACK"
    slack = {
      channel = "C0123456789"
      token   = "xoxb-first"
    }
  }
}

data "eon_notification_policies" "all" {
  depends_on = [eon_notification_policy.test]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "name", "job-failures"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "event.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "event.*", map[string]string{"type": "BACKUP_JOB_FAILED"}),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "event.*", map[string]string{"type": "RESTORE_JOB_FAILED"}),
					resource.TestCheckResourceAttr(resourceName, "destination.type", "SLACK"),
					resource.TestCheckResourceAttr(resourceName, "destination.slack.channel", "C0123456789"),
					resource.TestCheckResourceAttr(resourceName, "destination.slack.token", "xoxb-first"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.email"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.#", "1"),
					resource.TestCheckResourceAttrPair(dataSourceName, "policies.0.id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.name", "job-failures"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.enabled", "true"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.events.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(dataSourceName, "policies.0.events.*", map[string]string{"type": "BACKUP_JOB_FAILED"}),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.type", "SLACK"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.slack.channel", "C0123456789"),
					resource.TestCheckNoResourceAttr(dataSourceName, "policies.0.destination.slack.token"),
					resource.TestCheckNoResourceAttr(dataSourceName, "policies.0.destination.email"),
					recordID,
					func(s *terraform.State) error {
						dest, ok := server.NotificationPolicyDestination(policyID)
						if !ok {
							return fmt.Errorf("notification policy %q not found on the server", policyID)
						}
						slack := dest.GetSlack()
						if slack.GetToken() != "xoxb-first" {
							return fmt.Errorf("expected the Slack token to reach the API, got %q", slack.GetToken())
						}
						return nil
					},
				),
			},
			{
				// An in-place update that rotates a credential and switches the destination type.
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "policy-changes"
  enabled     = false
  event {
    type = "BACKUP_POLICY_CREATED"
  }
  event {
    type = "BACKUP_POLICY_UPDATED"
  }
  event {
    type = "BACKUP_POLICY_DELETED"
  }

  destination = {
    type = "WEBHOOK"
    webhook = {
      url = "https://hooks.example.com/eon"
      headers = [
        {
          name  = "Authorization"
          value = "Bearer second"
        },
        {
          name  = "X-Team"
          value = "storage"
        },
      ]
    }
  }
}

data "eon_notification_policies" "all" {
  depends_on = [eon_notification_policy.test]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "policy-changes"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "false"),
					resource.TestCheckResourceAttr(resourceName, "event.#", "3"),
					resource.TestCheckResourceAttr(resourceName, "destination.type", "WEBHOOK"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.slack"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.url", "https://hooks.example.com/eon"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.0.name", "Authorization"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.0.value", "Bearer second"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.1.name", "X-Team"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.#", "1"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.enabled", "false"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.type", "WEBHOOK"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.url", "https://hooks.example.com/eon"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.header_names.#", "2"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.header_names.0", "Authorization"),
					resource.TestCheckNoResourceAttr(dataSourceName, "policies.0.destination.slack"),
					sameID,
					func(s *terraform.State) error {
						dest, ok := server.NotificationPolicyDestination(policyID)
						if !ok {
							return fmt.Errorf("notification policy %q not found on the server", policyID)
						}
						webhook := dest.GetWebhook()
						headers := webhook.GetHeaders()
						if len(headers) != 2 || headers[0].GetValue() != "Bearer second" || headers[1].GetValue() != "storage" {
							return fmt.Errorf("expected the header values to reach the API, got %+v", headers)
						}
						return nil
					},
				),
			},
			{
				// The API never returns header values, so they can't be verified after an import.
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"destination.webhook.headers.0.value", "destination.webhook.headers.1.value"},
			},
			{
				Config: emailConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", "ransomware-alerts"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "destination.type", "EMAIL"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.webhook"),
					resource.TestCheckResourceAttr(resourceName, "destination.email.emails.#", "2"),
					resource.TestCheckTypeSetElemAttr(resourceName, "destination.email.emails.*", "security@example.com"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.email.emails.#", "2"),
					resource.TestCheckNoResourceAttr(dataSourceName, "policies.0.destination.webhook"),
					sameID,
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "mismatched"
  event {
    type = "BACKUP_JOB_FAILED"
  }

  destination = {
    type = "SLACK"
    email = {
      emails = ["security@example.com"]
    }
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)must be set when .type. is .SLACK.`),
			},
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "bad-event"
  event {
    type = "NOT_AN_EVENT"
  }

  destination = {
    type = "EMAIL"
    email = {
      emails = ["security@example.com"]
    }
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)NOT_AN_EVENT`),
			},
			{
				PreConfig: func() {
					server.DeleteNotificationPolicy(policyID)
				},
				Config:             emailConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccNotificationPolicyDestinationTypes covers every destination type, so a type's request and response
// mapping is exercised end to end rather than only the ones the lifecycle test walks through.
func TestAccNotificationPolicyDestinationTypes(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)

	tests := []struct {
		name         string
		destination  string
		wantType     externalEonSdkAPI.NotificationPolicyDestinationType
		checks       []resource.TestCheckFunc
		importIgnore []string
	}{
		{
			name: "sns",
			destination: `{
    type = "SNS"
    sns = {
      topic_arn = "arn:aws:sns:us-east-1:123456789012:eon-alerts"
    }
  }`,
			wantType: externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS,
			checks: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.sns.topic_arn", "arn:aws:sns:us-east-1:123456789012:eon-alerts"),
			},
		},
		{
			name: "splunk",
			destination: `{
    type = "SPLUNK"
    splunk = {
      url   = "https://splunk.example.com:8088"
      token = "hec-token"
    }
  }`,
			wantType: externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SPLUNK,
			checks: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.splunk.url", "https://splunk.example.com:8088"),
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.splunk.token", "hec-token"),
			},
			importIgnore: []string{"destination.splunk.token"},
		},
		{
			name: "service now basic",
			destination: `{
    type = "SERVICE_NOW"
    service_now = {
      instance_url = "https://example.service-now.com"
      auth_method  = "BASIC"
      basic = {
        username = "svc"
        password = "pw"
      }
    }
  }`,
			wantType: externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SERVICE_NOW,
			checks: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.service_now.auth_method", "BASIC"),
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.service_now.basic.username", "svc"),
				resource.TestCheckNoResourceAttr("eon_notification_policy.test", "destination.service_now.oauth_client_credentials"),
			},
			importIgnore: []string{"destination.service_now.basic"},
		},
		{
			name: "service now oauth",
			destination: `{
    type = "SERVICE_NOW"
    service_now = {
      instance_url = "https://example.service-now.com"
      auth_method  = "OAUTH_CLIENT_CREDENTIALS"
      oauth_client_credentials = {
        client_id     = "cid"
        client_secret = "csecret"
      }
    }
  }`,
			wantType: externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SERVICE_NOW,
			checks: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.service_now.auth_method", "OAUTH_CLIENT_CREDENTIALS"),
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.service_now.oauth_client_credentials.client_id", "cid"),
				resource.TestCheckNoResourceAttr("eon_notification_policy.test", "destination.service_now.basic"),
			},
			importIgnore: []string{"destination.service_now.oauth_client_credentials"},
		},
		{
			name: "datadog",
			destination: `{
    type = "DATADOG"
    datadog = {
      site    = "datadoghq.eu"
      api_key = "dd-key"
    }
  }`,
			wantType: externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_DATADOG,
			checks: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.datadog.site", "datadoghq.eu"),
				resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.datadog.api_key", "dd-key"),
			},
			importIgnore: []string{"destination.datadog.api_key"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var policyID string

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: server.providerConfig() + fmt.Sprintf(`
resource "eon_notification_policy" "test" {
  name        = %q
  event {
    type = "BACKUP_JOB_FAILED"
  }

  destination = %s
}
`, tt.name, tt.destination),
						Check: resource.ComposeAggregateTestCheckFunc(
							append(tt.checks,
								resource.TestCheckResourceAttr("eon_notification_policy.test", "destination.type", string(tt.wantType)),
								func(s *terraform.State) error {
									policyID = s.RootModule().Resources["eon_notification_policy.test"].Primary.ID
									return nil
								},
							)...,
						),
					},
					{
						ResourceName:            "eon_notification_policy.test",
						ImportState:             true,
						ImportStateVerify:       true,
						ImportStateVerifyIgnore: tt.importIgnore,
					},
					{
						PreConfig: func() { server.DeleteNotificationPolicy(policyID) },
						Config: server.providerConfig() + fmt.Sprintf(`
resource "eon_notification_policy" "test" {
  name        = %q
  event {
    type = "BACKUP_JOB_FAILED"
  }

  destination = %s
}
`, tt.name, tt.destination),
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
				},
			})
		})
	}
}
