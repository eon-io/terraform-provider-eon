package provider

import (
	"context"
	"fmt"
	"strings"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NotificationPolicyDestinationModel is the resource-side destination. The API never returns the secret
// fields (tokens, API keys, passwords, header values), so they are carried over from the prior state or plan.
type NotificationPolicyDestinationModel struct {
	Type       types.String                       `tfsdk:"type"`
	Slack      *NotificationPolicySlackModel      `tfsdk:"slack"`
	Email      *NotificationPolicyEmailModel      `tfsdk:"email"`
	Sns        *NotificationPolicySnsModel        `tfsdk:"sns"`
	Splunk     *NotificationPolicySplunkModel     `tfsdk:"splunk"`
	Webhook    *NotificationPolicyWebhookModel    `tfsdk:"webhook"`
	ServiceNow *NotificationPolicyServiceNowModel `tfsdk:"service_now"`
	Datadog    *NotificationPolicyDatadogModel    `tfsdk:"datadog"`
}

type NotificationPolicySlackModel struct {
	Channel types.String `tfsdk:"channel"`
	Token   types.String `tfsdk:"token"`
}

type NotificationPolicyEmailModel struct {
	Emails types.Set `tfsdk:"emails"`
}

type NotificationPolicySnsModel struct {
	TopicArn types.String `tfsdk:"topic_arn"`
}

type NotificationPolicySplunkModel struct {
	Url   types.String `tfsdk:"url"`
	Token types.String `tfsdk:"token"`
}

type NotificationPolicyWebhookModel struct {
	Url     types.String                           `tfsdk:"url"`
	Headers []NotificationPolicyWebhookHeaderModel `tfsdk:"headers"`
}

type NotificationPolicyWebhookHeaderModel struct {
	Name  types.String `tfsdk:"name"`
	Value types.String `tfsdk:"value"`
}

type NotificationPolicyDatadogModel struct {
	Site   types.String `tfsdk:"site"`
	ApiKey types.String `tfsdk:"api_key"`
}

type NotificationPolicyServiceNowModel struct {
	InstanceUrl            types.String                                  `tfsdk:"instance_url"`
	AuthMethod             types.String                                  `tfsdk:"auth_method"`
	Basic                  *NotificationPolicyServiceNowBasicModel       `tfsdk:"basic"`
	OauthClientCredentials *NotificationPolicyServiceNowOAuthClientModel `tfsdk:"oauth_client_credentials"`
}

type NotificationPolicyServiceNowBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

type NotificationPolicyServiceNowOAuthClientModel struct {
	ClientId     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
}

// notificationPolicyDestinationTypes lists the destination types in the order they appear in docs and messages.
func notificationPolicyDestinationTypes() []string {
	out := make([]string, 0, len(externalEonSdkAPI.AllowedNotificationPolicyDestinationTypeEnumValues))
	for _, v := range externalEonSdkAPI.AllowedNotificationPolicyDestinationTypeEnumValues {
		out = append(out, string(v))
	}
	return out
}

// notificationPolicyDestinationKey returns the destination attribute that carries the settings for a destination type.
func notificationPolicyDestinationKey(destinationType externalEonSdkAPI.NotificationPolicyDestinationType) string {
	switch destinationType {
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK:
		return "slack"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_EMAIL:
		return "email"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS:
		return "sns"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SPLUNK:
		return "splunk"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_WEBHOOK:
		return "webhook"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SERVICE_NOW:
		return "service_now"
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_DATADOG:
		return "datadog"
	}
	return ""
}

// NotificationPolicyEventModel is one `event` block of eon_notification_policy.
type NotificationPolicyEventModel struct {
	Type types.String `tfsdk:"type"`
}

// notificationPolicyEvents validates event type names through the SDK, so a typo is reported
// before the request is sent rather than as an opaque 400 from the API.
func notificationPolicyEvents(models []NotificationPolicyEventModel) ([]externalEonSdkAPI.NotificationPolicyEvent, diag.Diagnostics) {
	var diags diag.Diagnostics

	events := make([]externalEonSdkAPI.NotificationPolicyEvent, 0, len(models))
	for _, model := range models {
		eventType, err := externalEonSdkAPI.NewNotificationEventTypeFromValue(model.Type.ValueString())
		if err != nil {
			diags.AddError("Invalid Attribute", fmt.Sprintf("event.type: %s", err))
			continue
		}
		events = append(events, *externalEonSdkAPI.NewNotificationPolicyEvent(*eventType))
	}
	return events, diags
}

// notificationPolicyEventsToModel maps the API events to `event` blocks. The blocks are a set, so a reordered API
// response does not show as drift.
func notificationPolicyEventsToModel(events []externalEonSdkAPI.NotificationPolicyEvent) []NotificationPolicyEventModel {
	models := make([]NotificationPolicyEventModel, 0, len(events))
	for _, e := range events {
		models = append(models, NotificationPolicyEventModel{Type: types.StringValue(string(e.GetType()))})
	}
	return models
}

func stringPtrIfSet(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// notificationPolicyDestinationRequest converts the planned destination into the SDK model. The destination
// attribute matching `type` must be set; the others are ignored.
func notificationPolicyDestinationRequest(ctx context.Context, d *NotificationPolicyDestinationModel) (*externalEonSdkAPI.NotificationPolicyDestination, diag.Diagnostics) {
	var diags diag.Diagnostics
	if d == nil {
		diags.AddError("Invalid Attribute", "destination: must be set")
		return nil, diags
	}

	destinationType, err := externalEonSdkAPI.NewNotificationPolicyDestinationTypeFromValue(d.Type.ValueString())
	if err != nil {
		diags.AddError("Invalid Attribute", fmt.Sprintf("destination.type: %s", err))
		return nil, diags
	}

	dest := externalEonSdkAPI.NewNotificationPolicyDestination(*destinationType)
	missing := func() {
		diags.AddError("Invalid Attribute", fmt.Sprintf("destination.%s: must be set when destination.type is %s", notificationPolicyDestinationKey(*destinationType), *destinationType))
	}

	switch *destinationType {
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SLACK:
		if d.Slack == nil {
			missing()
			break
		}
		slack := externalEonSdkAPI.NewNotificationPolicyDestinationSlack(d.Slack.Channel.ValueString())
		if token := stringPtrIfSet(d.Slack.Token); token != nil {
			slack.SetToken(*token)
		}
		dest.SetSlack(*slack)
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_EMAIL:
		if d.Email == nil {
			missing()
			break
		}
		var emails []string
		diags.Append(d.Email.Emails.ElementsAs(ctx, &emails, false)...)
		dest.SetEmail(*externalEonSdkAPI.NewNotificationPolicyDestinationEmail(emails))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SNS:
		if d.Sns == nil {
			missing()
			break
		}
		dest.SetSns(*externalEonSdkAPI.NewNotificationPolicyDestinationSns(d.Sns.TopicArn.ValueString()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SPLUNK:
		if d.Splunk == nil {
			missing()
			break
		}
		splunk := externalEonSdkAPI.NewNotificationPolicyDestinationSplunk(d.Splunk.Url.ValueString())
		if token := stringPtrIfSet(d.Splunk.Token); token != nil {
			splunk.SetToken(*token)
		}
		dest.SetSplunk(*splunk)
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_WEBHOOK:
		if d.Webhook == nil {
			missing()
			break
		}
		webhook := externalEonSdkAPI.NewNotificationPolicyDestinationWebhook(d.Webhook.Url.ValueString())
		if len(d.Webhook.Headers) > 0 {
			headers := make([]externalEonSdkAPI.NotificationPolicyWebhookHeader, 0, len(d.Webhook.Headers))
			for _, h := range d.Webhook.Headers {
				header := externalEonSdkAPI.NewNotificationPolicyWebhookHeader(h.Name.ValueString())
				if value := stringPtrIfSet(h.Value); value != nil {
					header.SetValue(*value)
				}
				headers = append(headers, *header)
			}
			webhook.SetHeaders(headers)
		}
		dest.SetWebhook(*webhook)
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_SERVICE_NOW:
		if d.ServiceNow == nil {
			missing()
			break
		}
		serviceNow, serviceNowDiags := notificationPolicyServiceNowRequest(d.ServiceNow)
		diags.Append(serviceNowDiags...)
		if serviceNow != nil {
			dest.SetServiceNow(*serviceNow)
		}
	case externalEonSdkAPI.NOTIFICATION_POLICY_DESTINATION_TYPE_DATADOG:
		if d.Datadog == nil {
			missing()
			break
		}
		datadog := externalEonSdkAPI.NewNotificationPolicyDestinationDatadog(d.Datadog.Site.ValueString())
		if apiKey := stringPtrIfSet(d.Datadog.ApiKey); apiKey != nil {
			datadog.SetApiKey(*apiKey)
		}
		dest.SetDatadog(*datadog)
	}

	if diags.HasError() {
		return nil, diags
	}
	return dest, diags
}

func notificationPolicyServiceNowRequest(m *NotificationPolicyServiceNowModel) (*externalEonSdkAPI.NotificationPolicyDestinationServiceNow, diag.Diagnostics) {
	var diags diag.Diagnostics

	authMethod, err := externalEonSdkAPI.NewNotificationPolicyServiceNowAuthMethodFromValue(m.AuthMethod.ValueString())
	if err != nil {
		diags.AddError("Invalid Attribute", fmt.Sprintf("destination.service_now.auth_method: %s", err))
		return nil, diags
	}

	serviceNow := externalEonSdkAPI.NewNotificationPolicyDestinationServiceNow(m.InstanceUrl.ValueString())
	serviceNow.SetAuthMethod(*authMethod)

	switch *authMethod {
	case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_BASIC:
		if m.Basic == nil {
			diags.AddError("Invalid Attribute", "destination.service_now.basic: must be set when auth_method is BASIC")
			return nil, diags
		}
		serviceNow.SetBasic(*externalEonSdkAPI.NewNotificationPolicyServiceNowBasicCredentials(m.Basic.Username.ValueString(), m.Basic.Password.ValueString()))
	case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_OAUTH_CLIENT_CREDENTIALS:
		if m.OauthClientCredentials == nil {
			diags.AddError("Invalid Attribute", "destination.service_now.oauth_client_credentials: must be set when auth_method is OAUTH_CLIENT_CREDENTIALS")
			return nil, diags
		}
		serviceNow.SetOauthClientCredentials(*externalEonSdkAPI.NewNotificationPolicyServiceNowOAuthClientCredentials(
			m.OauthClientCredentials.ClientId.ValueString(),
			m.OauthClientCredentials.ClientSecret.ValueString(),
		))
	}

	return serviceNow, diags
}

// notificationPolicyDestinationToModel maps an API destination to the resource model. Secret fields are never
// returned by the API, so they are taken from prior (the plan or the previous state) when it has the same type.
func notificationPolicyDestinationToModel(ctx context.Context, dest *externalEonSdkAPI.NotificationPolicyDestination, prior *NotificationPolicyDestinationModel) (*NotificationPolicyDestinationModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	out := &NotificationPolicyDestinationModel{Type: types.StringValue(string(dest.GetType()))}
	if prior == nil {
		prior = &NotificationPolicyDestinationModel{}
	}

	if slack, ok := dest.GetSlackOk(); ok && slack != nil {
		out.Slack = &NotificationPolicySlackModel{Channel: types.StringValue(slack.GetChannel()), Token: types.StringNull()}
		if prior.Slack != nil {
			out.Slack.Token = prior.Slack.Token
		}
	}

	if email, ok := dest.GetEmailOk(); ok && email != nil {
		emails, d := types.SetValueFrom(ctx, types.StringType, email.GetEmails())
		diags.Append(d...)
		out.Email = &NotificationPolicyEmailModel{Emails: emails}
	}

	if sns, ok := dest.GetSnsOk(); ok && sns != nil {
		out.Sns = &NotificationPolicySnsModel{TopicArn: types.StringValue(sns.GetTopicArn())}
	}

	if splunk, ok := dest.GetSplunkOk(); ok && splunk != nil {
		out.Splunk = &NotificationPolicySplunkModel{Url: types.StringValue(splunk.GetUrl()), Token: types.StringNull()}
		if prior.Splunk != nil {
			out.Splunk.Token = prior.Splunk.Token
		}
	}

	if webhook, ok := dest.GetWebhookOk(); ok && webhook != nil {
		out.Webhook = &NotificationPolicyWebhookModel{
			Url:     types.StringValue(webhook.GetUrl()),
			Headers: notificationPolicyWebhookHeadersToModel(webhook.GetHeaders(), prior.Webhook),
		}
	}

	if serviceNow, ok := dest.GetServiceNowOk(); ok && serviceNow != nil {
		out.ServiceNow = notificationPolicyServiceNowToModel(serviceNow, prior.ServiceNow)
	}

	if datadog, ok := dest.GetDatadogOk(); ok && datadog != nil {
		out.Datadog = &NotificationPolicyDatadogModel{Site: types.StringValue(datadog.GetSite()), ApiKey: types.StringNull()}
		if prior.Datadog != nil {
			out.Datadog.ApiKey = prior.Datadog.ApiKey
		}
	}

	return out, diags
}

// notificationPolicyWebhookHeadersToModel keeps the order of the prior headers and their write-only values.
// Header names are case-insensitive, so a prior header matches the API's by case-folded name.
func notificationPolicyWebhookHeadersToModel(apiHeaders []externalEonSdkAPI.NotificationPolicyWebhookHeader, prior *NotificationPolicyWebhookModel) []NotificationPolicyWebhookHeaderModel {
	var priorHeaders []NotificationPolicyWebhookHeaderModel
	if prior != nil {
		priorHeaders = prior.Headers
	}

	if len(apiHeaders) == 0 {
		if priorHeaders != nil {
			return []NotificationPolicyWebhookHeaderModel{}
		}
		return nil
	}

	remaining := make(map[string]externalEonSdkAPI.NotificationPolicyWebhookHeader, len(apiHeaders))
	for _, h := range apiHeaders {
		remaining[strings.ToLower(h.GetName())] = h
	}

	out := make([]NotificationPolicyWebhookHeaderModel, 0, len(apiHeaders))
	for _, p := range priorHeaders {
		key := strings.ToLower(p.Name.ValueString())
		h, ok := remaining[key]
		if !ok {
			continue
		}
		delete(remaining, key)
		out = append(out, NotificationPolicyWebhookHeaderModel{Name: types.StringValue(h.GetName()), Value: p.Value})
	}
	for _, h := range apiHeaders {
		if _, ok := remaining[strings.ToLower(h.GetName())]; ok {
			out = append(out, NotificationPolicyWebhookHeaderModel{Name: types.StringValue(h.GetName()), Value: types.StringNull()})
		}
	}
	return out
}

func notificationPolicyServiceNowToModel(serviceNow *externalEonSdkAPI.NotificationPolicyDestinationServiceNow, prior *NotificationPolicyServiceNowModel) *NotificationPolicyServiceNowModel {
	if prior == nil {
		prior = &NotificationPolicyServiceNowModel{AuthMethod: types.StringNull()}
	}

	out := &NotificationPolicyServiceNowModel{
		InstanceUrl: types.StringValue(serviceNow.GetInstanceUrl()),
		AuthMethod:  prior.AuthMethod,
	}
	if serviceNow.HasAuthMethod() {
		out.AuthMethod = types.StringValue(string(serviceNow.GetAuthMethod()))
	}

	switch externalEonSdkAPI.NotificationPolicyServiceNowAuthMethod(out.AuthMethod.ValueString()) {
	case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_BASIC:
		out.Basic = prior.Basic
		if basic, ok := serviceNow.GetBasicOk(); ok && basic != nil {
			password := types.StringNull()
			if prior.Basic != nil {
				password = prior.Basic.Password
			}
			out.Basic = &NotificationPolicyServiceNowBasicModel{Username: types.StringValue(basic.GetUsername()), Password: password}
		}
	case externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_OAUTH_CLIENT_CREDENTIALS:
		out.OauthClientCredentials = prior.OauthClientCredentials
		if oauth, ok := serviceNow.GetOauthClientCredentialsOk(); ok && oauth != nil {
			secret := types.StringNull()
			if prior.OauthClientCredentials != nil {
				secret = prior.OauthClientCredentials.ClientSecret
			}
			out.OauthClientCredentials = &NotificationPolicyServiceNowOAuthClientModel{ClientId: types.StringValue(oauth.GetClientId()), ClientSecret: secret}
		}
	}

	return out
}
