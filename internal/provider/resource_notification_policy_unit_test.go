package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func notificationEvents(names ...string) []NotificationPolicyEventModel {
	events := make([]NotificationPolicyEventModel, 0, len(names))
	for _, name := range names {
		events = append(events, NotificationPolicyEventModel{Type: types.StringValue(name)})
	}
	return events
}

func notificationEmailsSet(t *testing.T, emails ...string) types.Set {
	t.Helper()
	set, diags := types.SetValueFrom(context.Background(), types.StringType, emails)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
	return set
}

func unmarshalNotificationPolicy(t *testing.T, body string) *externalEonSdkAPI.NotificationPolicy {
	t.Helper()
	var policy externalEonSdkAPI.NotificationPolicy
	require.NoError(t, json.Unmarshal([]byte(body), &policy))
	return &policy
}

func TestNotificationPolicyResource_Unit(t *testing.T) {
	t.Parallel()
	assert.NotNil(t, NewNotificationPolicyResource())
}

func TestNotificationPolicyResource_SchemaIsValid(t *testing.T) {
	t.Parallel()

	r := NewNotificationPolicyResource()

	metadata := resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "eon"}, &metadata)
	assert.Equal(t, "eon_notification_policy", metadata.TypeName)

	schemaResp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	assert.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
}

// notificationPolicyDestinationCase pairs a destination model with the request the API is expected to receive.
type notificationPolicyDestinationCase struct {
	name        string
	destination *NotificationPolicyDestinationModel
	check       func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination)
}

func notificationPolicyDestinationCases(t *testing.T) []notificationPolicyDestinationCase {
	t.Helper()

	return []notificationPolicyDestinationCase{
		{
			name: "slack",
			destination: &NotificationPolicyDestinationModel{
				Type:  types.StringValue("SLACK"),
				Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C0123456789"), Token: types.StringValue("xoxb-1")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				slack := dest.GetSlack()
				assert.Equal(t, "C0123456789", slack.GetChannel())
				assert.Equal(t, "xoxb-1", slack.GetToken())
			},
		},
		{
			name: "email",
			destination: &NotificationPolicyDestinationModel{
				Type:  types.StringValue("EMAIL"),
				Email: &NotificationPolicyEmailModel{Emails: notificationEmailsSet(t, "a@example.com", "b@example.com")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				email := dest.GetEmail()
				assert.ElementsMatch(t, []string{"a@example.com", "b@example.com"}, email.GetEmails())
			},
		},
		{
			name: "sns",
			destination: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SNS"),
				Sns:  &NotificationPolicySnsModel{TopicArn: types.StringValue("arn:aws:sns:us-east-1:123456789012:eon")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				sns := dest.GetSns()
				assert.Equal(t, "arn:aws:sns:us-east-1:123456789012:eon", sns.GetTopicArn())
			},
		},
		{
			name: "splunk",
			destination: &NotificationPolicyDestinationModel{
				Type:   types.StringValue("SPLUNK"),
				Splunk: &NotificationPolicySplunkModel{Url: types.StringValue("https://splunk.example.com:8088"), Token: types.StringValue("hec-token")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				splunk := dest.GetSplunk()
				assert.Equal(t, "https://splunk.example.com:8088", splunk.GetUrl())
				assert.Equal(t, "hec-token", splunk.GetToken())
			},
		},
		{
			name: "webhook with headers",
			destination: &NotificationPolicyDestinationModel{
				Type: types.StringValue("WEBHOOK"),
				Webhook: &NotificationPolicyWebhookModel{
					Url: types.StringValue("https://hooks.example.com/eon"),
					Headers: []NotificationPolicyWebhookHeaderModel{
						{Name: types.StringValue("Authorization"), Value: types.StringValue("Bearer t")},
					},
				},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				webhook := dest.GetWebhook()
				assert.Equal(t, "https://hooks.example.com/eon", webhook.GetUrl())
				require.Len(t, webhook.GetHeaders(), 1)
				assert.Equal(t, "Authorization", webhook.GetHeaders()[0].GetName())
				assert.Equal(t, "Bearer t", webhook.GetHeaders()[0].GetValue())
			},
		},
		{
			name: "webhook without headers",
			destination: &NotificationPolicyDestinationModel{
				Type:    types.StringValue("WEBHOOK"),
				Webhook: &NotificationPolicyWebhookModel{Url: types.StringValue("https://hooks.example.com/eon")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				webhook := dest.GetWebhook()
				assert.Empty(t, webhook.GetHeaders())
			},
		},
		{
			name: "service now basic",
			destination: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl: types.StringValue("https://example.service-now.com"),
					AuthMethod:  types.StringValue("BASIC"),
					Basic:       &NotificationPolicyServiceNowBasicModel{Username: types.StringValue("svc"), Password: types.StringValue("pw")},
				},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				serviceNow := dest.GetServiceNow()
				assert.Equal(t, "https://example.service-now.com", serviceNow.GetInstanceUrl())
				assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_BASIC, serviceNow.GetAuthMethod())
				basic := serviceNow.GetBasic()
				assert.Equal(t, "svc", basic.GetUsername())
				assert.Equal(t, "pw", basic.GetPassword())
				assert.False(t, serviceNow.HasOauthClientCredentials())
			},
		},
		{
			name: "service now oauth",
			destination: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl:            types.StringValue("https://example.service-now.com"),
					AuthMethod:             types.StringValue("OAUTH_CLIENT_CREDENTIALS"),
					OauthClientCredentials: &NotificationPolicyServiceNowOAuthClientModel{ClientId: types.StringValue("cid"), ClientSecret: types.StringValue("csecret")},
				},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				serviceNow := dest.GetServiceNow()
				assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_OAUTH_CLIENT_CREDENTIALS, serviceNow.GetAuthMethod())
				oauth := serviceNow.GetOauthClientCredentials()
				assert.Equal(t, "cid", oauth.GetClientId())
				assert.Equal(t, "csecret", oauth.GetClientSecret())
				assert.False(t, serviceNow.HasBasic())
			},
		},
		{
			name: "datadog",
			destination: &NotificationPolicyDestinationModel{
				Type:    types.StringValue("DATADOG"),
				Datadog: &NotificationPolicyDatadogModel{Site: types.StringValue("datadoghq.eu"), ApiKey: types.StringValue("dd-key")},
			},
			check: func(t *testing.T, dest *externalEonSdkAPI.NotificationPolicyDestination) {
				datadog := dest.GetDatadog()
				assert.Equal(t, "datadoghq.eu", datadog.GetSite())
				assert.Equal(t, "dd-key", datadog.GetApiKey())
			},
		},
	}
}

func TestNotificationPolicyDestinationRequest(t *testing.T) {
	t.Parallel()

	for _, tt := range notificationPolicyDestinationCases(t) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dest, diags := notificationPolicyDestinationRequest(context.Background(), tt.destination)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
			require.NotNil(t, dest)
			assert.Equal(t, tt.destination.Type.ValueString(), string(dest.GetType()))
			tt.check(t, dest)
		})
	}
}

func TestNotificationPolicyDestinationRequestRejectsInvalid(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		destination *NotificationPolicyDestinationModel
	}{
		{name: "nil destination", destination: nil},
		{name: "invalid type", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("PAGERDUTY")}},
		{name: "slack settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("SLACK")}},
		{name: "email settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("EMAIL")}},
		{name: "sns settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("SNS")}},
		{name: "splunk settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("SPLUNK")}},
		{name: "webhook settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("WEBHOOK")}},
		{name: "service now settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("SERVICE_NOW")}},
		{name: "datadog settings missing", destination: &NotificationPolicyDestinationModel{Type: types.StringValue("DATADOG")}},
		{
			name: "settings of another type",
			destination: &NotificationPolicyDestinationModel{
				Type:  types.StringValue("EMAIL"),
				Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C1"), Token: types.StringValue("t")},
			},
		},
		{
			name: "service now invalid auth method",
			destination: &NotificationPolicyDestinationModel{
				Type:       types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{InstanceUrl: types.StringValue("https://x"), AuthMethod: types.StringValue("KERBEROS")},
			},
		},
		{
			name: "service now basic credentials missing",
			destination: &NotificationPolicyDestinationModel{
				Type:       types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{InstanceUrl: types.StringValue("https://x"), AuthMethod: types.StringValue("BASIC")},
			},
		},
		{
			name: "service now oauth credentials missing",
			destination: &NotificationPolicyDestinationModel{
				Type:       types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{InstanceUrl: types.StringValue("https://x"), AuthMethod: types.StringValue("OAUTH_CLIENT_CREDENTIALS")},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dest, diags := notificationPolicyDestinationRequest(context.Background(), tt.destination)
			assert.True(t, diags.HasError())
			assert.Nil(t, dest)
		})
	}
}

func TestNotificationPolicyRequests(t *testing.T) {
	t.Parallel()

	data := &NotificationPolicyResourceModel{
		Name:    types.StringValue("SOC Slack alerts"),
		Enabled: types.BoolValue(false),
		Events:  notificationEvents("BACKUP_JOB_FAILED", "RESTORE_JOB_FAILED"),
		Destination: &NotificationPolicyDestinationModel{
			Type:  types.StringValue("SLACK"),
			Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C0123456789"), Token: types.StringValue("xoxb-1")},
		},
	}

	createReq, diags := notificationPolicyCreateRequest(context.Background(), data)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
	assert.Equal(t, "SOC Slack alerts", createReq.GetName())
	assert.False(t, createReq.GetEnabled(), "an explicit false must be sent, not the SDK default of true")
	assert.ElementsMatch(t, []externalEonSdkAPI.NotificationPolicyEvent{
		*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED),
		*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_RESTORE_JOB_FAILED),
	}, createReq.GetEvents())
	createDest := createReq.GetDestination()
	assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK, createDest.GetType())

	updateReq, diags := notificationPolicyUpdateRequest(context.Background(), data)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
	assert.Equal(t, "SOC Slack alerts", updateReq.GetName())
	assert.False(t, updateReq.GetEnabled())
	assert.Len(t, updateReq.GetEvents(), 2)
	updateDest := updateReq.GetDestination()
	assert.Equal(t, externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK, updateDest.GetType())
}

func TestNotificationPolicyRequestsRejectInvalid(t *testing.T) {
	t.Parallel()

	valid := func() NotificationPolicyResourceModel {
		return NotificationPolicyResourceModel{
			Name:    types.StringValue("p"),
			Enabled: types.BoolValue(true),
			Events:  notificationEvents("BACKUP_JOB_FAILED"),
			Destination: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SNS"),
				Sns:  &NotificationPolicySnsModel{TopicArn: types.StringValue("arn:aws:sns:us-east-1:123456789012:eon")},
			},
		}
	}

	tests := []struct {
		name       string
		mutate     func(*NotificationPolicyResourceModel)
		wantErrors int
	}{
		{name: "invalid event type", mutate: func(m *NotificationPolicyResourceModel) {
			m.Events = notificationEvents("BACKUP_JOB_FAILED", "NOT_AN_EVENT")
		}, wantErrors: 1},
		{name: "every event type invalid reports each", mutate: func(m *NotificationPolicyResourceModel) {
			m.Events = notificationEvents("NOPE", "ALSO_NOPE")
		}, wantErrors: 2},
		{name: "invalid destination", mutate: func(m *NotificationPolicyResourceModel) {
			m.Destination = &NotificationPolicyDestinationModel{Type: types.StringValue("PAGERDUTY")}
		}, wantErrors: 1},
		{name: "invalid event type and destination", mutate: func(m *NotificationPolicyResourceModel) {
			m.Events = notificationEvents("NOPE")
			m.Destination = nil
		}, wantErrors: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data := valid()
			tt.mutate(&data)

			_, diags := notificationPolicyCreateRequest(context.Background(), &data)
			require.True(t, diags.HasError())
			assert.Len(t, diags.Errors(), tt.wantErrors)

			_, diags = notificationPolicyUpdateRequest(context.Background(), &data)
			require.True(t, diags.HasError())
			assert.Len(t, diags.Errors(), tt.wantErrors)
		})
	}
}

func TestNotificationPolicyToState_PreservesWriteOnlyValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		api   string
		prior *NotificationPolicyDestinationModel
		check func(t *testing.T, dest *NotificationPolicyDestinationModel)
	}{
		{
			name: "slack token kept from prior",
			api:  `{"type":"SLACK","slack":{"channel":"C1"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type:  types.StringValue("SLACK"),
				Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C0"), Token: types.StringValue("xoxb-1")},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.Slack)
				assert.Equal(t, "C1", dest.Slack.Channel.ValueString(), "non-secret values come from the API")
				assert.Equal(t, "xoxb-1", dest.Slack.Token.ValueString())
				assert.Nil(t, dest.Email)
			},
		},
		{
			name: "slack token null after import",
			api:  `{"type":"SLACK","slack":{"channel":"C1"}}`,
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.Slack)
				assert.True(t, dest.Slack.Token.IsNull())
			},
		},
		{
			name: "token not carried across a type change",
			api:  `{"type":"SPLUNK","splunk":{"url":"https://splunk"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type:  types.StringValue("SLACK"),
				Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C0"), Token: types.StringValue("xoxb-1")},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				assert.Nil(t, dest.Slack)
				require.NotNil(t, dest.Splunk)
				assert.True(t, dest.Splunk.Token.IsNull())
			},
		},
		{
			name: "splunk token kept from prior",
			api:  `{"type":"SPLUNK","splunk":{"url":"https://splunk"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type:   types.StringValue("SPLUNK"),
				Splunk: &NotificationPolicySplunkModel{Url: types.StringValue("https://splunk"), Token: types.StringValue("hec")},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				assert.Equal(t, "hec", dest.Splunk.Token.ValueString())
			},
		},
		{
			name: "datadog key kept from prior",
			api:  `{"type":"DATADOG","datadog":{"site":"datadoghq.com"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type:    types.StringValue("DATADOG"),
				Datadog: &NotificationPolicyDatadogModel{Site: types.StringValue("datadoghq.com"), ApiKey: types.StringValue("dd")},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				assert.Equal(t, "datadoghq.com", dest.Datadog.Site.ValueString())
				assert.Equal(t, "dd", dest.Datadog.ApiKey.ValueString())
			},
		},
		{
			name: "email and sns have nothing to preserve",
			api:  `{"type":"EMAIL","email":{"emails":["b@example.com","a@example.com"]},"sns":{"topicArn":"arn:x"}}`,
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.Email)
				var emails []string
				require.False(t, dest.Email.Emails.ElementsAs(context.Background(), &emails, false).HasError())
				assert.ElementsMatch(t, []string{"a@example.com", "b@example.com"}, emails)
				require.NotNil(t, dest.Sns)
				assert.Equal(t, "arn:x", dest.Sns.TopicArn.ValueString())
			},
		},
		{
			name: "service now basic keeps password",
			api:  `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i","authMethod":"BASIC","basic":{"username":"svc2","password":"ignored"}}}`,
			prior: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl: types.StringValue("https://i"),
					AuthMethod:  types.StringValue("BASIC"),
					Basic:       &NotificationPolicyServiceNowBasicModel{Username: types.StringValue("svc"), Password: types.StringValue("pw")},
				},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.ServiceNow)
				assert.Equal(t, "BASIC", dest.ServiceNow.AuthMethod.ValueString())
				require.NotNil(t, dest.ServiceNow.Basic)
				assert.Equal(t, "svc2", dest.ServiceNow.Basic.Username.ValueString())
				assert.Equal(t, "pw", dest.ServiceNow.Basic.Password.ValueString())
				assert.Nil(t, dest.ServiceNow.OauthClientCredentials)
			},
		},
		{
			name: "service now basic credentials not returned",
			api:  `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i","authMethod":"BASIC"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl: types.StringValue("https://i"),
					AuthMethod:  types.StringValue("BASIC"),
					Basic:       &NotificationPolicyServiceNowBasicModel{Username: types.StringValue("svc"), Password: types.StringValue("pw")},
				},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.ServiceNow.Basic)
				assert.Equal(t, "svc", dest.ServiceNow.Basic.Username.ValueString())
				assert.Equal(t, "pw", dest.ServiceNow.Basic.Password.ValueString())
			},
		},
		{
			name: "service now switched to oauth drops stale basic",
			api:  `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i","authMethod":"OAUTH_CLIENT_CREDENTIALS","oauthClientCredentials":{"clientId":"cid2","clientSecret":"x"}}}`,
			prior: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl:            types.StringValue("https://i"),
					AuthMethod:             types.StringValue("OAUTH_CLIENT_CREDENTIALS"),
					Basic:                  &NotificationPolicyServiceNowBasicModel{Username: types.StringValue("svc"), Password: types.StringValue("pw")},
					OauthClientCredentials: &NotificationPolicyServiceNowOAuthClientModel{ClientId: types.StringValue("cid"), ClientSecret: types.StringValue("secret")},
				},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				assert.Nil(t, dest.ServiceNow.Basic)
				require.NotNil(t, dest.ServiceNow.OauthClientCredentials)
				assert.Equal(t, "cid2", dest.ServiceNow.OauthClientCredentials.ClientId.ValueString())
				assert.Equal(t, "secret", dest.ServiceNow.OauthClientCredentials.ClientSecret.ValueString())
			},
		},
		{
			name: "service now auth method kept from prior when not returned",
			api:  `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i"}}`,
			prior: &NotificationPolicyDestinationModel{
				Type: types.StringValue("SERVICE_NOW"),
				ServiceNow: &NotificationPolicyServiceNowModel{
					InstanceUrl:            types.StringValue("https://i"),
					AuthMethod:             types.StringValue("OAUTH_CLIENT_CREDENTIALS"),
					OauthClientCredentials: &NotificationPolicyServiceNowOAuthClientModel{ClientId: types.StringValue("cid"), ClientSecret: types.StringValue("secret")},
				},
			},
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				assert.Equal(t, "OAUTH_CLIENT_CREDENTIALS", dest.ServiceNow.AuthMethod.ValueString())
				require.NotNil(t, dest.ServiceNow.OauthClientCredentials)
				assert.Equal(t, "secret", dest.ServiceNow.OauthClientCredentials.ClientSecret.ValueString())
			},
		},
		{
			name: "service now after import has no auth method",
			api:  `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i"}}`,
			check: func(t *testing.T, dest *NotificationPolicyDestinationModel) {
				require.NotNil(t, dest.ServiceNow)
				assert.True(t, dest.ServiceNow.AuthMethod.IsNull())
				assert.Nil(t, dest.ServiceNow.Basic)
				assert.Nil(t, dest.ServiceNow.OauthClientCredentials)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			policy := unmarshalNotificationPolicy(t, fmt.Sprintf(
				`{"id":"np-1","name":"p","enabled":true,"destination":%s,"events":[{"type":"BACKUP_JOB_FAILED"}]}`, tt.api))

			data := &NotificationPolicyResourceModel{Destination: tt.prior}
			diags := notificationPolicyToState(context.Background(), policy, data)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())

			assert.Equal(t, "np-1", data.Id.ValueString())
			assert.Equal(t, "p", data.Name.ValueString())
			assert.True(t, data.Enabled.ValueBool())
			require.NotNil(t, data.Destination)
			tt.check(t, data.Destination)
		})
	}
}

func TestNotificationPolicyToState_WebhookHeaders(t *testing.T) {
	t.Parallel()

	prior := func(headers []NotificationPolicyWebhookHeaderModel) *NotificationPolicyDestinationModel {
		return &NotificationPolicyDestinationModel{
			Type:    types.StringValue("WEBHOOK"),
			Webhook: &NotificationPolicyWebhookModel{Url: types.StringValue("https://h"), Headers: headers},
		}
	}
	header := func(name, value string) NotificationPolicyWebhookHeaderModel {
		return NotificationPolicyWebhookHeaderModel{Name: types.StringValue(name), Value: types.StringValue(value)}
	}

	tests := []struct {
		name        string
		apiHeaders  string
		prior       *NotificationPolicyDestinationModel
		wantNames   []string
		wantValues  []string
		wantNil     bool
		wantEmptyNN bool
	}{
		{
			name:       "values kept and prior order wins",
			apiHeaders: `[{"name":"B-Header"},{"name":"A-Header"}]`,
			prior:      prior([]NotificationPolicyWebhookHeaderModel{header("A-Header", "a"), header("B-Header", "b")}),
			wantNames:  []string{"A-Header", "B-Header"},
			wantValues: []string{"a", "b"},
		},
		{
			name:       "name matched case-insensitively and API casing used",
			apiHeaders: `[{"name":"authorization"}]`,
			prior:      prior([]NotificationPolicyWebhookHeaderModel{header("Authorization", "Bearer t")}),
			wantNames:  []string{"authorization"},
			wantValues: []string{"Bearer t"},
		},
		{
			name:       "header removed out of band",
			apiHeaders: `[{"name":"A-Header"}]`,
			prior:      prior([]NotificationPolicyWebhookHeaderModel{header("A-Header", "a"), header("B-Header", "b")}),
			wantNames:  []string{"A-Header"},
			wantValues: []string{"a"},
		},
		{
			name:       "header added out of band has no value",
			apiHeaders: `[{"name":"A-Header"},{"name":"Extra"}]`,
			prior:      prior([]NotificationPolicyWebhookHeaderModel{header("A-Header", "a")}),
			wantNames:  []string{"A-Header", "Extra"},
			wantValues: []string{"a", ""},
		},
		{
			name:       "headers after import have no values",
			apiHeaders: `[{"name":"A-Header"}]`,
			wantNames:  []string{"A-Header"},
			wantValues: []string{""},
		},
		{
			name:    "no headers and none configured stays null",
			prior:   prior(nil),
			wantNil: true,
		},
		{
			name:        "no headers and an empty list configured stays empty",
			prior:       prior([]NotificationPolicyWebhookHeaderModel{}),
			wantEmptyNN: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			webhook := `{"type":"WEBHOOK","webhook":{"url":"https://h"}}`
			if tt.apiHeaders != "" {
				webhook = fmt.Sprintf(`{"type":"WEBHOOK","webhook":{"url":"https://h","headers":%s}}`, tt.apiHeaders)
			}
			policy := unmarshalNotificationPolicy(t, fmt.Sprintf(
				`{"id":"np-1","name":"p","enabled":true,"destination":%s,"events":[{"type":"BACKUP_JOB_FAILED"}]}`, webhook))

			data := &NotificationPolicyResourceModel{Destination: tt.prior}
			diags := notificationPolicyToState(context.Background(), policy, data)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())

			require.NotNil(t, data.Destination.Webhook)
			headers := data.Destination.Webhook.Headers
			if tt.wantNil {
				assert.Nil(t, headers)
				return
			}
			if tt.wantEmptyNN {
				assert.NotNil(t, headers)
				assert.Empty(t, headers)
				return
			}
			require.Len(t, headers, len(tt.wantNames))
			for i := range headers {
				assert.Equal(t, tt.wantNames[i], headers[i].Name.ValueString())
				if tt.wantValues[i] == "" {
					assert.True(t, headers[i].Value.IsNull())
				} else {
					assert.Equal(t, tt.wantValues[i], headers[i].Value.ValueString())
				}
			}
		})
	}
}

func TestNotificationPolicyToState_Events(t *testing.T) {
	t.Parallel()

	policy := unmarshalNotificationPolicy(t, `{"id":"np-1","name":"p","enabled":false,"destination":{"type":"SNS","sns":{"topicArn":"arn:x"}},"events":[{"type":"RESTORE_JOB_FAILED"},{"type":"BACKUP_JOB_FAILED"}]}`)

	data := &NotificationPolicyResourceModel{}
	diags := notificationPolicyToState(context.Background(), policy, data)
	require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())

	assert.False(t, data.Enabled.ValueBool())
	assert.ElementsMatch(t, notificationEvents("BACKUP_JOB_FAILED", "RESTORE_JOB_FAILED"), data.Events)
}

func TestNotificationPolicyRoundTripThroughMockClient(t *testing.T) {
	t.Parallel()

	for _, tt := range notificationPolicyDestinationCases(t) {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			mockClient := client.NewMockEonClient()

			data := &NotificationPolicyResourceModel{
				Name:        types.StringValue("policy"),
				Enabled:     types.BoolValue(true),
				Events:      notificationEvents("BACKUP_JOB_FAILED"),
				Destination: tt.destination,
			}

			createReq, diags := notificationPolicyCreateRequest(ctx, data)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
			created, err := mockClient.CreateNotificationPolicy(ctx, createReq)
			require.NoError(t, err)
			require.False(t, notificationPolicyToState(ctx, created, data).HasError())
			assert.Equal(t, tt.destination.Type.ValueString(), data.Destination.Type.ValueString())

			data.Name = types.StringValue("renamed")
			data.Enabled = types.BoolValue(false)
			updateReq, diags := notificationPolicyUpdateRequest(ctx, data)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())
			updated, err := mockClient.UpdateNotificationPolicy(ctx, data.Id.ValueString(), updateReq)
			require.NoError(t, err)
			require.False(t, notificationPolicyToState(ctx, updated, data).HasError())
			assert.Equal(t, "renamed", data.Name.ValueString())
			assert.False(t, data.Enabled.ValueBool())

			got, err := mockClient.GetNotificationPolicy(ctx, data.Id.ValueString())
			require.NoError(t, err)
			assert.Equal(t, "renamed", got.GetName())

			require.NoError(t, mockClient.DeleteNotificationPolicy(ctx, data.Id.ValueString()))
			_, err = mockClient.GetNotificationPolicy(ctx, data.Id.ValueString())
			assert.Error(t, err)
		})
	}
}

func TestNotificationPolicyMockClientFailures(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	newRequest := func() externalEonSdkAPI.CreateNotificationPolicyRequest {
		sns := externalEonSdkAPI.NewNotificationPolicyDestinationSns("arn:x")
		dest := externalEonSdkAPI.NewNotificationPolicyDestination(externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS)
		dest.SetSns(*sns)
		return *externalEonSdkAPI.NewCreateNotificationPolicyRequest("p", *externalEonSdkAPI.NewNullableNotificationPolicyDestination(dest),
			[]externalEonSdkAPI.NotificationPolicyEvent{*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED)})
	}

	tests := []struct {
		name string
		run  func(m *client.MockEonClient) error
	}{
		{"create", func(m *client.MockEonClient) error {
			m.ShouldFailNotificationPolicyCreate = true
			_, err := m.CreateNotificationPolicy(ctx, newRequest())
			return err
		}},
		{"read", func(m *client.MockEonClient) error {
			m.ShouldFailNotificationPolicyRead = true
			_, err := m.GetNotificationPolicy(ctx, "x")
			return err
		}},
		{"read missing", func(m *client.MockEonClient) error {
			_, err := m.GetNotificationPolicy(ctx, "missing")
			return err
		}},
		{"update", func(m *client.MockEonClient) error {
			m.ShouldFailNotificationPolicyUpdate = true
			_, err := m.UpdateNotificationPolicy(ctx, "x", externalEonSdkAPI.UpdateNotificationPolicyRequest{})
			return err
		}},
		{"update missing", func(m *client.MockEonClient) error {
			_, err := m.UpdateNotificationPolicy(ctx, "missing", externalEonSdkAPI.UpdateNotificationPolicyRequest{})
			return err
		}},
		{"delete", func(m *client.MockEonClient) error {
			m.ShouldFailNotificationPolicyDelete = true
			return m.DeleteNotificationPolicy(ctx, "x")
		}},
		{"delete missing", func(m *client.MockEonClient) error {
			return m.DeleteNotificationPolicy(ctx, "missing")
		}},
		{"list", func(m *client.MockEonClient) error {
			m.ShouldFailNotificationPolicyList = true
			_, err := m.ListNotificationPolicies(ctx)
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Error(t, tt.run(client.NewMockEonClient()))
		})
	}
}

// notificationPolicyConfigValue builds a config value for the resource schema from plain Go values. Attributes
// that are left out are null.
func notificationPolicyConfigValue(t *testing.T, schemaType tftypes.Type, v any) tftypes.Value {
	t.Helper()

	if explicit, ok := v.(tftypes.Value); ok {
		return explicit
	}

	switch typ := schemaType.(type) {
	case tftypes.Object:
		values := make(map[string]tftypes.Value, len(typ.AttributeTypes))
		given, _ := v.(map[string]any)
		for name, attrType := range typ.AttributeTypes {
			values[name] = notificationPolicyConfigValue(t, attrType, given[name])
		}
		if v == nil {
			return tftypes.NewValue(typ, nil)
		}
		return tftypes.NewValue(typ, values)
	case tftypes.Set:
		if v == nil {
			return tftypes.NewValue(typ, nil)
		}
		var elems []tftypes.Value
		for _, e := range v.([]any) {
			elems = append(elems, notificationPolicyConfigValue(t, typ.ElementType, e))
		}
		return tftypes.NewValue(typ, elems)
	case tftypes.List:
		if v == nil {
			return tftypes.NewValue(typ, nil)
		}
		var elems []tftypes.Value
		for _, e := range v.([]any) {
			elems = append(elems, notificationPolicyConfigValue(t, typ.ElementType, e))
		}
		return tftypes.NewValue(typ, elems)
	}

	if v == nil {
		return tftypes.NewValue(schemaType, nil)
	}
	return tftypes.NewValue(schemaType, v)
}

func TestNotificationPolicyResource_ValidateConfig(t *testing.T) {
	t.Parallel()

	r := &NotificationPolicyResource{}
	schemaResp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	schemaType := schemaResp.Schema.Type().TerraformType(context.Background())

	events := []any{map[string]any{"type": "BACKUP_JOB_FAILED"}}
	slack := map[string]any{"channel": "C1", "token": "t"}
	email := map[string]any{"emails": []any{"a@example.com"}}

	tests := []struct {
		name       string
		config     map[string]any
		wantErrors int
	}{
		{
			name:   "valid slack",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SLACK", "slack": slack}},
		},
		{
			name:   "valid email",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "EMAIL", "email": email}},
		},
		{
			name: "valid service now oauth",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SERVICE_NOW", "service_now": map[string]any{
				"instance_url": "https://i", "auth_method": "OAUTH_CLIENT_CREDENTIALS",
				"oauth_client_credentials": map[string]any{"client_id": "c", "client_secret": "s"},
			}}},
		},
		{
			name:       "invalid destination type",
			config:     map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "PAGERDUTY", "slack": slack}},
			wantErrors: 1,
		},
		{
			name:       "matching settings missing",
			config:     map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SLACK"}},
			wantErrors: 1,
		},
		{
			name:       "settings of another type set",
			config:     map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SLACK", "slack": slack, "email": email}},
			wantErrors: 1,
		},
		{
			name:       "wrong settings only",
			config:     map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SLACK", "email": email}},
			wantErrors: 2,
		},
		{
			name: "service now basic without credentials",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SERVICE_NOW", "service_now": map[string]any{
				"instance_url": "https://i", "auth_method": "BASIC",
			}}},
			wantErrors: 1,
		},
		{
			name: "service now with credentials of the other method",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SERVICE_NOW", "service_now": map[string]any{
				"instance_url": "https://i", "auth_method": "BASIC",
				"basic":                    map[string]any{"username": "u", "password": "p"},
				"oauth_client_credentials": map[string]any{"client_id": "c", "client_secret": "s"},
			}}},
			wantErrors: 1,
		},
		{
			name: "service now invalid auth method",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{"type": "SERVICE_NOW", "service_now": map[string]any{
				"instance_url": "https://i", "auth_method": "KERBEROS",
			}}},
			wantErrors: 1,
		},
		{
			name:       "invalid event type",
			config:     map[string]any{"name": "p", "event": []any{map[string]any{"type": "BACKUP_JOB_FAILED"}, map[string]any{"type": "NOT_AN_EVENT"}}, "destination": map[string]any{"type": "SLACK", "slack": slack}},
			wantErrors: 1,
		},
		{
			name: "unknown destination type is skipped",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{
				"type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "slack": slack}},
		},
		{
			name: "unknown settings are skipped",
			config: map[string]any{"name": "p", "event": events, "destination": map[string]any{
				"type": "SLACK", "slack": tftypes.NewValue(schemaType.(tftypes.Object).AttributeTypes["destination"].(tftypes.Object).AttributeTypes["slack"], tftypes.UnknownValue)}},
		},
		{
			name:   "unknown destination is skipped",
			config: map[string]any{"name": "p", "event": events, "destination": tftypes.NewValue(schemaType.(tftypes.Object).AttributeTypes["destination"], tftypes.UnknownValue)},
		},
		{
			name:   "unknown events are skipped",
			config: map[string]any{"name": "p", "event": tftypes.NewValue(schemaType.(tftypes.Object).AttributeTypes["event"], tftypes.UnknownValue), "destination": map[string]any{"type": "SLACK", "slack": slack}},
		},
		{
			name: "duplicate event type",
			config: map[string]any{"name": "p", "event": []any{map[string]any{"type": "BACKUP_JOB_FAILED"}, map[string]any{"type": "BACKUP_JOB_FAILED"}},
				"destination": map[string]any{"type": "SLACK", "slack": slack}},
			wantErrors: 1,
		},
		{
			name:       "no event blocks with an unknown destination type",
			config:     map[string]any{"name": "p", "event": []any{}, "destination": map[string]any{"type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue), "slack": slack}},
			wantErrors: 1,
		},
		{
			name:       "no event blocks and an invalid destination type",
			config:     map[string]any{"name": "p", "event": []any{}, "destination": map[string]any{"type": "PAGERDUTY", "slack": slack}},
			wantErrors: 2,
		},
		{
			name:       "no event blocks",
			config:     map[string]any{"name": "p", "event": []any{}, "destination": map[string]any{"type": "SLACK", "slack": slack}},
			wantErrors: 1,
		},
		{
			name: "unknown event type is skipped",
			config: map[string]any{"name": "p", "event": []any{map[string]any{"type": tftypes.NewValue(tftypes.String, tftypes.UnknownValue)}},
				"destination": map[string]any{"type": "SLACK", "slack": slack}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			config := tfsdk.Config{
				Schema: schemaResp.Schema,
				Raw:    notificationPolicyConfigValue(t, schemaType, tt.config),
			}

			resp := resource.ValidateConfigResponse{}
			r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: config}, &resp)
			assert.Len(t, resp.Diagnostics.Errors(), tt.wantErrors, "diagnostics: %v", resp.Diagnostics)
		})
	}
}
