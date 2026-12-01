package provider

import (
	"context"
	"testing"

	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNotificationPolicyResource_Unit(t *testing.T) {
	t.Parallel()
	assert.NotNil(t, NewNotificationPolicyResource())
	assert.NotNil(t, NewNotificationPoliciesDataSource())
}

func events(eventTypes ...string) []NotificationPolicyEventModel {
	models := make([]NotificationPolicyEventModel, 0, len(eventTypes))
	for _, eventType := range eventTypes {
		models = append(models, NotificationPolicyEventModel{Type: types.StringValue(eventType)})
	}
	return models
}

func TestNotificationPolicyRequestSendsOnlySelectedDestination(t *testing.T) {
	t.Parallel()

	plan := &NotificationPolicyResourceModel{
		Name:    types.StringValue("splunk"),
		Enabled: types.BoolValue(false),
		Events:  events("BACKUP_JOB_FAILED"),
		Destination: &NotificationPolicyDestinationModel{
			Type:   types.StringValue("SPLUNK"),
			Splunk: &NotificationPolicySplunkModel{Url: types.StringValue("https://splunk.example.com"), Token: types.StringValue("hec")},
			// Set by mistake; ValidateConfig rejects it, and the request must not carry it either.
			Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C1"), Token: types.StringValue("xoxb")},
		},
	}

	req, diags := notificationPolicyRequest(context.Background(), plan)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "splunk", req.Name)
	require.NotNil(t, req.Enabled)
	assert.False(t, *req.Enabled)
	assert.Equal(t, []client.NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}}, req.Events)
	assert.Equal(t, "SPLUNK", req.Destination.Type)
	require.NotNil(t, req.Destination.Splunk)
	assert.Equal(t, "hec", *req.Destination.Splunk.Token)
	assert.Nil(t, req.Destination.Slack)
}

func TestNotificationPolicyRequestOmitsNullCredentials(t *testing.T) {
	t.Parallel()

	plan := &NotificationPolicyResourceModel{
		Name:    types.StringValue("datadog"),
		Enabled: types.BoolValue(true),
		Events:  events("BACKUP_JOB_FAILED"),
		Destination: &NotificationPolicyDestinationModel{
			Type:    types.StringValue("DATADOG"),
			Datadog: &NotificationPolicyDatadogModel{Site: types.StringValue("datadoghq.com"), ApiKey: types.StringNull()},
		},
	}

	req, diags := notificationPolicyRequest(context.Background(), plan)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, req.Destination.Datadog)
	assert.Nil(t, req.Destination.Datadog.ApiKey, "an omitted credential is left out so the API keeps the stored value")
}

func TestNotificationPolicyRequestMissingDestinationObject(t *testing.T) {
	t.Parallel()

	plan := &NotificationPolicyResourceModel{
		Name:        types.StringValue("x"),
		Events:      events("BACKUP_JOB_FAILED"),
		Destination: &NotificationPolicyDestinationModel{Type: types.StringValue("SNS")},
	}

	_, diags := notificationPolicyRequest(context.Background(), plan)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Detail(), "destination.sns is required")
}

func TestNotificationPolicyToStateKeepsCredentials(t *testing.T) {
	t.Parallel()

	policy := &client.NotificationPolicy{
		Id:          "np-1",
		Name:        "slack",
		Enabled:     true,
		Events:      []client.NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}, {Type: "A_NEW_EVENT_TYPE"}},
		Destination: client.NotificationPolicyDestination{Type: "SLACK", Slack: &client.NotificationPolicyDestinationSlack{Channel: "C2"}},
	}
	prior := &NotificationPolicyResourceModel{
		Destination: &NotificationPolicyDestinationModel{
			Type:  types.StringValue("SLACK"),
			Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C1"), Token: types.StringValue("xoxb")},
		},
	}

	state, diags := notificationPolicyToState(context.Background(), policy, prior)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "np-1", state.Id.ValueString())
	assert.Equal(t, "C2", state.Destination.Slack.Channel.ValueString(), "non-secret fields come from the API, so drift is detected")
	assert.Equal(t, "xoxb", state.Destination.Slack.Token.ValueString(), "the token comes from prior state")
	assert.Equal(t, events("BACKUP_JOB_FAILED", "A_NEW_EVENT_TYPE"), state.Events, "unknown event types are kept")
}

func TestNotificationPolicyToStateAfterImport(t *testing.T) {
	t.Parallel()

	policy := &client.NotificationPolicy{
		Id:          "np-1",
		Name:        "datadog",
		Events:      []client.NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}},
		Destination: client.NotificationPolicyDestination{Type: "DATADOG", Datadog: &client.NotificationPolicyDestinationDatadog{Site: "datadoghq.com"}},
	}

	// On import, the prior state holds only the ID.
	state, diags := notificationPolicyToState(context.Background(), policy, &NotificationPolicyResourceModel{Id: types.StringValue("np-1")})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "datadoghq.com", state.Destination.Datadog.Site.ValueString())
	assert.True(t, state.Destination.Datadog.ApiKey.IsNull())
	assert.Nil(t, state.Destination.Slack)
}

func TestNotificationPolicyToStateDropsCredentialsOfOtherType(t *testing.T) {
	t.Parallel()

	// The destination was changed to email outside Terraform.
	policy := &client.NotificationPolicy{
		Id:          "np-1",
		Events:      []client.NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}},
		Destination: client.NotificationPolicyDestination{Type: "EMAIL", Email: &client.NotificationPolicyDestinationEmail{Emails: []string{"a@example.com"}}},
	}
	prior := &NotificationPolicyResourceModel{
		Destination: &NotificationPolicyDestinationModel{
			Type:  types.StringValue("SLACK"),
			Slack: &NotificationPolicySlackModel{Channel: types.StringValue("C1"), Token: types.StringValue("xoxb")},
		},
	}

	state, diags := notificationPolicyToState(context.Background(), policy, prior)
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "EMAIL", state.Destination.Type.ValueString())
	assert.Nil(t, state.Destination.Slack)
	require.NotNil(t, state.Destination.Email)
	assert.Len(t, state.Destination.Email.Emails.Elements(), 1)
}

func TestWebhookHeadersToState(t *testing.T) {
	t.Parallel()

	prior := &NotificationPolicyWebhookModel{Headers: []NotificationPolicyWebhookHeaderModel{
		{Name: types.StringValue("Authorization"), Value: types.StringValue("Bearer secret")},
		{Name: types.StringValue("X-Env"), Value: types.StringNull()},
	}}

	t.Run("values matched by case-insensitive name", func(t *testing.T) {
		t.Parallel()
		headers := webhookHeadersToState([]client.NotificationPolicyWebhookHeader{{Name: "x-env"}, {Name: "authorization"}, {Name: "X-New"}}, prior)
		require.Len(t, headers, 3)
		assert.Equal(t, "x-env", headers[0].Name.ValueString())
		assert.True(t, headers[0].Value.IsNull())
		assert.Equal(t, "authorization", headers[1].Name.ValueString())
		assert.Equal(t, "Bearer secret", headers[1].Value.ValueString())
		assert.True(t, headers[2].Value.IsNull(), "a header added outside Terraform has no known value")
	})

	t.Run("no headers and none configured", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, webhookHeadersToState(nil, &NotificationPolicyWebhookModel{}))
		assert.Nil(t, webhookHeadersToState(nil, nil))
	})

	t.Run("empty list configured", func(t *testing.T) {
		t.Parallel()
		headers := webhookHeadersToState(nil, &NotificationPolicyWebhookModel{Headers: []NotificationPolicyWebhookHeaderModel{}})
		assert.NotNil(t, headers)
		assert.Empty(t, headers)
	})
}

func TestServiceNowToState(t *testing.T) {
	t.Parallel()

	basic := &NotificationPolicyServiceNowBasicModel{Username: types.StringValue("u"), Password: types.StringValue("p")}
	prior := &NotificationPolicyServiceNowModel{
		InstanceUrl: types.StringValue("https://old.service-now.com"),
		AuthMethod:  types.StringValue("BASIC"),
		Basic:       basic,
	}
	basicMethod := "BASIC"
	oauthMethod := "OAUTH_CLIENT_CREDENTIALS"

	t.Run("same auth method keeps credentials", func(t *testing.T) {
		t.Parallel()
		sn := serviceNowToState(&client.NotificationPolicyDestinationServiceNow{InstanceUrl: "https://new.service-now.com", AuthMethod: &basicMethod}, prior)
		assert.Equal(t, "https://new.service-now.com", sn.InstanceUrl.ValueString())
		assert.Equal(t, basic, sn.Basic)
		assert.Nil(t, sn.OAuthClientCredentials)
	})

	t.Run("auth method changed outside Terraform drops credentials", func(t *testing.T) {
		t.Parallel()
		sn := serviceNowToState(&client.NotificationPolicyDestinationServiceNow{InstanceUrl: "https://old.service-now.com", AuthMethod: &oauthMethod}, prior)
		assert.Equal(t, "OAUTH_CLIENT_CREDENTIALS", sn.AuthMethod.ValueString())
		assert.Nil(t, sn.Basic)
		assert.Nil(t, sn.OAuthClientCredentials)
	})

	t.Run("omitted auth method keeps prior", func(t *testing.T) {
		t.Parallel()
		sn := serviceNowToState(&client.NotificationPolicyDestinationServiceNow{InstanceUrl: "https://old.service-now.com"}, prior)
		assert.Equal(t, "BASIC", sn.AuthMethod.ValueString())
		assert.Equal(t, basic, sn.Basic)
	})

	t.Run("no prior", func(t *testing.T) {
		t.Parallel()
		sn := serviceNowToState(&client.NotificationPolicyDestinationServiceNow{InstanceUrl: "https://x.service-now.com"}, nil)
		assert.True(t, sn.AuthMethod.IsNull())
		assert.Nil(t, sn.Basic)
	})
}

func TestNotificationPolicyToListItem(t *testing.T) {
	t.Parallel()

	oauth := "OAUTH_CLIENT_CREDENTIALS"
	item, diags := notificationPolicyToListItem(context.Background(), &client.NotificationPolicy{
		Id:     "np-1",
		Name:   "sn",
		Events: []client.NotificationPolicyEvent{{Type: "BACKUP_JOB_FAILED"}},
		Destination: client.NotificationPolicyDestination{
			Type:       "SERVICE_NOW",
			ServiceNow: &client.NotificationPolicyDestinationServiceNow{InstanceUrl: "https://x.service-now.com", AuthMethod: &oauth},
		},
	})
	require.False(t, diags.HasError(), "%v", diags)
	assert.Equal(t, "np-1", item.Id.ValueString())
	assert.Equal(t, []NotificationPolicyListEventModel{{Type: types.StringValue("BACKUP_JOB_FAILED")}}, item.Events)
	require.NotNil(t, item.Destination.ServiceNow)
	assert.Equal(t, "OAUTH_CLIENT_CREDENTIALS", item.Destination.ServiceNow.AuthMethod.ValueString())
	assert.Nil(t, item.Destination.Webhook)
}
