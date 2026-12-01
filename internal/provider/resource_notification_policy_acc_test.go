package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeNotificationPolicies is the fake server's notification policy store. Like
// the real API, it never returns credentials. It records the last create or
// update body so tests can check which credentials the provider sent.
type fakeNotificationPolicies struct {
	policies    map[string]*client.NotificationPolicy
	lastRequest *client.NotificationPolicyRequest
	// mpa makes update and delete answer 201, as when an action approval policy covers them.
	mpa bool
}

func (f *fakeEonServer) setNotificationPolicyMPA(enabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notificationPolicies.mpa = enabled
}

func (f *fakeEonServer) deleteNotificationPolicy(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.notificationPolicies.policies, id)
}

func (f *fakeEonServer) lastNotificationPolicyRequest() *client.NotificationPolicyRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.notificationPolicies.lastRequest
}

// handleNotificationPolicies serves the notification policy endpoints and
// reports whether the path was one of them.
func (f *fakeEonServer) handleNotificationPolicies(w http.ResponseWriter, r *http.Request, path string) bool {
	prefix := fmt.Sprintf("/v1/projects/%s/notification-policies", f.projectID)
	if path != prefix && !strings.HasPrefix(path, prefix+"/") {
		return false
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	store := &f.notificationPolicies
	if store.policies == nil {
		store.policies = make(map[string]*client.NotificationPolicy)
	}

	switch {
	case r.Method == http.MethodPost && path == prefix:
		req, ok := decodeFakeNotificationPolicyRequest(w, r)
		if !ok {
			return true
		}
		store.lastRequest = req
		id := fmt.Sprintf("np-%d", f.nextID)
		f.nextID++
		store.policies[id] = fakeNotificationPolicyFromRequest(id, req)
		writeJSON(w, http.StatusOK, map[string]any{"notificationPolicy": store.policies[id]})
	case r.Method == http.MethodPost && path == prefix+"/list":
		items := make([]*client.NotificationPolicy, 0, len(store.policies))
		for _, p := range store.policies {
			items = append(items, p)
		}
		writeJSON(w, http.StatusOK, map[string]any{"notificationPolicies": items, "totalCount": len(items)})
	default:
		id := strings.TrimPrefix(path, prefix+"/")
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return true
		}
		if _, ok := store.policies[id]; !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "notification policy not found"})
			return true
		}
		mpaIntercepted := map[string]any{"actionApprovalRequest": map[string]string{"id": "mpa-request-1"}, "mpaPolicies": map[string]any{}}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, map[string]any{"notificationPolicy": store.policies[id]})
		case http.MethodPut:
			if store.mpa {
				writeJSON(w, http.StatusCreated, mpaIntercepted)
				return true
			}
			req, ok := decodeFakeNotificationPolicyRequest(w, r)
			if !ok {
				return true
			}
			store.lastRequest = req
			store.policies[id] = fakeNotificationPolicyFromRequest(id, req)
			writeJSON(w, http.StatusOK, map[string]any{"notificationPolicy": store.policies[id]})
		case http.MethodDelete:
			if store.mpa {
				writeJSON(w, http.StatusCreated, mpaIntercepted)
				return true
			}
			delete(store.policies, id)
			writeJSON(w, http.StatusOK, map[string]any{})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}
	return true
}

func decodeFakeNotificationPolicyRequest(w http.ResponseWriter, r *http.Request) (*client.NotificationPolicyRequest, bool) {
	var req client.NotificationPolicyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": err.Error()})
		return nil, false
	}
	// Like the API gateway, reject a body without events or with a repeated event type.
	if len(req.Events) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "events must have at least 1 item"})
		return nil, false
	}
	seen := map[string]bool{}
	for _, event := range req.Events {
		if seen[event.Type] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "duplicate event type " + event.Type})
			return nil, false
		}
		seen[event.Type] = true
	}
	return &req, true
}

// fakeNotificationPolicyFromRequest stores the policy without its credentials,
// since the API never returns them.
func fakeNotificationPolicyFromRequest(id string, req *client.NotificationPolicyRequest) *client.NotificationPolicy {
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	dest := req.Destination
	if dest.Slack != nil {
		dest.Slack = &client.NotificationPolicyDestinationSlack{Channel: dest.Slack.Channel}
	}
	if dest.Splunk != nil {
		dest.Splunk = &client.NotificationPolicyDestinationSplunk{Url: dest.Splunk.Url}
	}
	if dest.Datadog != nil {
		dest.Datadog = &client.NotificationPolicyDestinationDatadog{Site: dest.Datadog.Site}
	}
	if dest.Webhook != nil {
		webhook := &client.NotificationPolicyDestinationWebhook{Url: dest.Webhook.Url}
		for _, h := range dest.Webhook.Headers {
			webhook.Headers = append(webhook.Headers, client.NotificationPolicyWebhookHeader{Name: h.Name})
		}
		dest.Webhook = webhook
	}
	if dest.ServiceNow != nil {
		dest.ServiceNow = &client.NotificationPolicyDestinationServiceNow{InstanceUrl: dest.ServiceNow.InstanceUrl, AuthMethod: dest.ServiceNow.AuthMethod}
	}

	return &client.NotificationPolicy{Id: id, Name: req.Name, Enabled: enabled, Destination: dest, Events: req.Events}
}

func TestAccNotificationPolicy(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_notification_policy.test"
	dataSourceName := "data.eon_notification_policies.all"
	var policyID string

	slackConfig := func(name string) string {
		return server.providerConfig() + fmt.Sprintf(`
resource "eon_notification_policy" "test" {
  name        = %q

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
      token   = "xoxb-secret"
    }
  }
}
`, name)
	}

	webhookConfig := server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "SOC webhook"
  enabled     = false

  event {
    type = "RANSOMWARE_DETECTED_IN_SNAPSHOT"
  }

  destination = {
    type = "WEBHOOK"
    webhook = {
      url = "https://hooks.example.com/eon"
      headers = [
        { name = "Authorization", value = "Bearer secret" },
        { name = "X-Env" },
      ]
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
				Config: slackConfig("SOC Slack alerts"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					resource.TestCheckResourceAttr(resourceName, "name", "SOC Slack alerts"),
					resource.TestCheckResourceAttr(resourceName, "enabled", "true"),
					resource.TestCheckResourceAttr(resourceName, "event.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "event.*", map[string]string{"type": "BACKUP_JOB_FAILED"}),
					resource.TestCheckTypeSetElemNestedAttrs(resourceName, "event.*", map[string]string{"type": "RESTORE_JOB_FAILED"}),
					resource.TestCheckResourceAttr(resourceName, "destination.type", "SLACK"),
					resource.TestCheckResourceAttr(resourceName, "destination.slack.channel", "C0123456789"),
					// The API doesn't return the token; the state keeps it from the configuration.
					resource.TestCheckResourceAttr(resourceName, "destination.slack.token", "xoxb-secret"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.email"),
					func(s *terraform.State) error {
						policyID = s.RootModule().Resources[resourceName].Primary.ID
						req := server.lastNotificationPolicyRequest()
						if req == nil || req.Destination.Slack == nil || req.Destination.Slack.Token == nil || *req.Destination.Slack.Token != "xoxb-secret" {
							return fmt.Errorf("create request did not send the Slack token: %+v", req)
						}
						if req.Enabled == nil || !*req.Enabled {
							return fmt.Errorf("create request did not send enabled=true")
						}
						return nil
					},
				),
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"destination.slack.token"},
			},
			{
				// An update intercepted by an action approval policy fails with the request ID.
				PreConfig:   func() { server.setNotificationPolicyMPA(true) },
				Config:      slackConfig("Renamed"),
				ExpectError: regexp.MustCompile(`Multi-Party\s+Approval\s+\(MPA\s+request\s+ID\s+"mpa-request-1"\)`),
			},
			{
				PreConfig: func() { server.setNotificationPolicyMPA(false) },
				Config:    slackConfig("Renamed"),
				Check:     resource.TestCheckResourceAttr(resourceName, "name", "Renamed"),
			},
			{
				Config: webhookConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "enabled", "false"),
					resource.TestCheckResourceAttr(resourceName, "destination.type", "WEBHOOK"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.slack"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.url", "https://hooks.example.com/eon"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.#", "2"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.0.name", "Authorization"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.0.value", "Bearer secret"),
					resource.TestCheckResourceAttr(resourceName, "destination.webhook.headers.1.name", "X-Env"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.webhook.headers.1.value"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.#", "1"),
					resource.TestCheckResourceAttrPair(dataSourceName, "policies.0.id", resourceName, "id"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.enabled", "false"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.type", "WEBHOOK"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.url", "https://hooks.example.com/eon"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.header_names.#", "2"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.destination.webhook.header_names.0", "Authorization"),
					resource.TestCheckResourceAttr(dataSourceName, "policies.0.events.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(dataSourceName, "policies.0.events.*", map[string]string{"type": "RANSOMWARE_DETECTED_IN_SNAPSHOT"}),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[resourceName].Primary.ID; got != policyID {
							return fmt.Errorf("policy was replaced: id %q, want %q", got, policyID)
						}
						req := server.lastNotificationPolicyRequest()
						if req == nil || req.Destination.Webhook == nil || len(req.Destination.Webhook.Headers) != 2 {
							return fmt.Errorf("update request has unexpected webhook: %+v", req)
						}
						headers := req.Destination.Webhook.Headers
						if headers[0].Value == nil || *headers[0].Value != "Bearer secret" {
							return fmt.Errorf("update request did not send the Authorization header value")
						}
						if headers[1].Value != nil {
							return fmt.Errorf("update request sent a value for X-Env, want it omitted to keep the stored value")
						}
						if req.Destination.Slack != nil {
							return fmt.Errorf("update request sent destination.slack for a WEBHOOK destination")
						}
						return nil
					},
				),
			},
			{
				// A policy deleted outside Terraform is removed from the state and planned for creation.
				PreConfig:          func() { server.deleteNotificationPolicy(policyID) },
				Config:             webhookConfig,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccNotificationPolicy_ServiceNowAndDatadog(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)
	resourceName := "eon_notification_policy.test"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "ServiceNow incidents"

  event {
    type = "BACKUP_JOB_FAILED"
  }

  destination = {
    type = "SERVICE_NOW"
    service_now = {
      instance_url = "https://mycompany.service-now.com"
      auth_method  = "OAUTH_CLIENT_CREDENTIALS"
      oauth_client_credentials = {
        client_id     = "client"
        client_secret = "secret"
      }
    }
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "destination.service_now.auth_method", "OAUTH_CLIENT_CREDENTIALS"),
					resource.TestCheckResourceAttr(resourceName, "destination.service_now.oauth_client_credentials.client_secret", "secret"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.service_now.basic"),
					func(s *terraform.State) error {
						req := server.lastNotificationPolicyRequest()
						if req == nil || req.Destination.ServiceNow == nil || req.Destination.ServiceNow.OAuthClientCredentials == nil ||
							req.Destination.ServiceNow.OAuthClientCredentials.ClientSecret != "secret" {
							return fmt.Errorf("create request did not send the ServiceNow OAuth credentials: %+v", req)
						}
						return nil
					},
				),
			},
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "Datadog events"

  event {
    type = "BACKUP_JOB_FAILED"
  }

  destination = {
    type = "DATADOG"
    datadog = {
      site    = "datadoghq.eu"
      api_key = "dd-key"
    }
  }
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "destination.type", "DATADOG"),
					resource.TestCheckResourceAttr(resourceName, "destination.datadog.site", "datadoghq.eu"),
					resource.TestCheckResourceAttr(resourceName, "destination.datadog.api_key", "dd-key"),
					resource.TestCheckNoResourceAttr(resourceName, "destination.service_now"),
				),
			},
			{
				// An MPA-protected delete fails with the request ID; the next step lets the destroy through.
				PreConfig:   func() { server.setNotificationPolicyMPA(true) },
				Config:      server.providerConfig(),
				ExpectError: regexp.MustCompile(`(?s)Unable to delete notification policy:.*Multi-Party\s+Approval`),
			},
			{
				PreConfig: func() { server.setNotificationPolicyMPA(false) },
				Config:    server.providerConfig(),
			},
		},
	})
}

func TestAccNotificationPolicy_ValidateConfig(t *testing.T) {
	testAccPreCheck(t)

	server := newFakeEonServer(t)

	config := func(destination string) string {
		return server.providerConfig() + fmt.Sprintf(`
resource "eon_notification_policy" "test" {
  name        = "invalid"

  event {
    type = "BACKUP_JOB_FAILED"
  }
  destination = %s
}
`, destination)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: server.providerConfig() + `
resource "eon_notification_policy" "test" {
  name        = "no events"
  destination = {
    type  = "EMAIL"
    email = { emails = ["soc@example.com"] }
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`At\s+least\s+one\s+event\s+block\s+is\s+required`),
			},
			{
				Config:      config(`{ type = "SLACK" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`destination.slack\s+is\s+required\s+when\s+destination.type\s+is\s+"SLACK"`),
			},
			{
				Config: config(`{
    type  = "EMAIL"
    email = { emails = ["soc@example.com"] }
    sns   = { topic_arn = "arn:aws:sns:us-east-1:123456789012:eon" }
  }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`destination.sns\s+can't\s+be\s+set\s+when\s+destination.type\s+is\s+"EMAIL"`),
			},
			{
				Config:      config(`{ type = "PAGERDUTY" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Unsupported\s+destination\s+type\s+"PAGERDUTY"`),
			},
			{
				Config: config(`{
    type = "SERVICE_NOW"
    service_now = {
      instance_url = "https://mycompany.service-now.com"
      auth_method  = "BASIC"
      oauth_client_credentials = { client_id = "a", client_secret = "b" }
    }
  }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`oauth_client_credentials\s+can't\s+be\s+set\s+when\s+auth_method\s+is\s+"BASIC"`),
			},
		},
	})
}
