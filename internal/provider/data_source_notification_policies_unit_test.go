package provider

import (
	"context"
	"fmt"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNotificationPoliciesDataSource_Unit(t *testing.T) {
	t.Parallel()
	assert.NotNil(t, NewNotificationPoliciesDataSource())
}

func TestNotificationPoliciesDataSource_SchemaIsValid(t *testing.T) {
	t.Parallel()

	d := NewNotificationPoliciesDataSource()

	metadata := datasource.MetadataResponse{}
	d.Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "eon"}, &metadata)
	assert.Equal(t, "eon_notification_policies", metadata.TypeName)

	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	assert.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
}

func TestNotificationPoliciesDataSource_ListWithMockClient(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		shouldFail  bool
		numPolicies int
		expectError bool
	}{
		{"successful list with multiple policies", false, 2, false},
		{"successful list with no policies", false, 0, false},
		{"list failure", true, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mockClient := client.NewMockEonClient()
			mockClient.ShouldFailNotificationPolicyList = tt.shouldFail
			for i := 0; i < tt.numPolicies; i++ {
				sns := externalEonSdkAPI.NewNotificationPolicyDestinationSns(fmt.Sprintf("arn:aws:sns:us-east-1:123456789012:topic-%d", i+1))
				dest := externalEonSdkAPI.NewNotificationPolicyDestination(externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS)
				dest.SetSns(*sns)
				mockClient.AddMockNotificationPolicy(externalEonSdkAPI.NewNotificationPolicy(
					fmt.Sprintf("np-%d", i+1),
					fmt.Sprintf("policy-%d", i+1),
					true,
					*externalEonSdkAPI.NewNullableNotificationPolicyDestination(dest),
					[]externalEonSdkAPI.NotificationPolicyEvent{*externalEonSdkAPI.NewNotificationPolicyEvent(externalEonSdkAPI.NOTIFICATION_EVENT_TYPE_BACKUP_JOB_FAILED)},
				))
			}

			result, err := mockClient.ListNotificationPolicies(context.Background())
			if tt.expectError {
				assert.Error(t, err)
				assert.Nil(t, result)
			} else {
				assert.NoError(t, err)
				require.NotNil(t, result)
				assert.Len(t, result, tt.numPolicies)
			}
			assert.Equal(t, 1, mockClient.NotificationPolicyListCalls)
		})
	}
}

func TestNotificationPolicyListItem(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		destination string
		check       func(t *testing.T, dest NotificationPolicyListDestinationModel)
	}{
		{
			name:        "slack",
			destination: `{"type":"SLACK","slack":{"channel":"C1","token":"never-exposed"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Slack)
				assert.Equal(t, "C1", dest.Slack.Channel.ValueString())
				assert.Nil(t, dest.Email)
			},
		},
		{
			name:        "email",
			destination: `{"type":"EMAIL","email":{"emails":["a@example.com"]}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Email)
				assert.Len(t, dest.Email.Emails.Elements(), 1)
			},
		},
		{
			name:        "sns",
			destination: `{"type":"SNS","sns":{"topicArn":"arn:x"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Sns)
				assert.Equal(t, "arn:x", dest.Sns.TopicArn.ValueString())
			},
		},
		{
			name:        "splunk",
			destination: `{"type":"SPLUNK","splunk":{"url":"https://splunk","token":"never-exposed"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Splunk)
				assert.Equal(t, "https://splunk", dest.Splunk.Url.ValueString())
			},
		},
		{
			name:        "webhook exposes header names only",
			destination: `{"type":"WEBHOOK","webhook":{"url":"https://h","headers":[{"name":"Authorization","value":"never-exposed"},{"name":"X-Team"}]}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Webhook)
				assert.Equal(t, "https://h", dest.Webhook.Url.ValueString())
				names := dest.Webhook.HeaderNames.Elements()
				require.Len(t, names, 2)
				assert.Equal(t, `"Authorization"`, names[0].String())
				assert.Equal(t, `"X-Team"`, names[1].String())
			},
		},
		{
			name:        "webhook without headers",
			destination: `{"type":"WEBHOOK","webhook":{"url":"https://h"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Webhook)
				assert.False(t, dest.Webhook.HeaderNames.IsNull())
				assert.Empty(t, dest.Webhook.HeaderNames.Elements())
			},
		},
		{
			name:        "service now with auth method",
			destination: `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i","authMethod":"BASIC"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.ServiceNow)
				assert.Equal(t, "https://i", dest.ServiceNow.InstanceUrl.ValueString())
				assert.Equal(t, "BASIC", dest.ServiceNow.AuthMethod.ValueString())
			},
		},
		{
			name:        "service now without auth method",
			destination: `{"type":"SERVICE_NOW","serviceNow":{"instanceUrl":"https://i"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.ServiceNow)
				assert.True(t, dest.ServiceNow.AuthMethod.IsNull())
			},
		},
		{
			name:        "datadog",
			destination: `{"type":"DATADOG","datadog":{"site":"datadoghq.eu","apiKey":"never-exposed"}}`,
			check: func(t *testing.T, dest NotificationPolicyListDestinationModel) {
				require.NotNil(t, dest.Datadog)
				assert.Equal(t, "datadoghq.eu", dest.Datadog.Site.ValueString())
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			policy := unmarshalNotificationPolicy(t, fmt.Sprintf(
				`{"id":"np-1","name":"p","enabled":false,"destination":%s,"events":[{"type":"BACKUP_JOB_FAILED"},{"type":"RESTORE_JOB_FAILED"}]}`, tt.destination))

			item, diags := notificationPolicyListItem(context.Background(), policy)
			require.False(t, diags.HasError(), "unexpected diagnostics: %v", diags.Errors())

			assert.Equal(t, "np-1", item.Id.ValueString())
			assert.Equal(t, "p", item.Name.ValueString())
			assert.False(t, item.Enabled.ValueBool())
			assert.ElementsMatch(t, notificationEvents("BACKUP_JOB_FAILED", "RESTORE_JOB_FAILED"), item.Events)
			tt.check(t, item.Destination)
		})
	}
}
