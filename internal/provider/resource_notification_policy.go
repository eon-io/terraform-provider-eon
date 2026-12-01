package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &NotificationPolicyResource{}
var _ resource.ResourceWithImportState = &NotificationPolicyResource{}
var _ resource.ResourceWithValidateConfig = &NotificationPolicyResource{}

func NewNotificationPolicyResource() resource.Resource {
	return &NotificationPolicyResource{}
}

type NotificationPolicyResource struct {
	client *client.EonClient
}

type NotificationPolicyResourceModel struct {
	Id          types.String                        `tfsdk:"id"`
	Name        types.String                        `tfsdk:"name"`
	Enabled     types.Bool                          `tfsdk:"enabled"`
	Events      []NotificationPolicyEventModel      `tfsdk:"event"`
	Destination *NotificationPolicyDestinationModel `tfsdk:"destination"`
}

type NotificationPolicyEventModel struct {
	Type types.String `tfsdk:"type"`
}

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

type NotificationPolicyServiceNowModel struct {
	InstanceUrl            types.String                            `tfsdk:"instance_url"`
	AuthMethod             types.String                            `tfsdk:"auth_method"`
	Basic                  *NotificationPolicyServiceNowBasicModel `tfsdk:"basic"`
	OAuthClientCredentials *NotificationPolicyServiceNowOAuthModel `tfsdk:"oauth_client_credentials"`
}

type NotificationPolicyServiceNowBasicModel struct {
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
}

type NotificationPolicyServiceNowOAuthModel struct {
	ClientId     types.String `tfsdk:"client_id"`
	ClientSecret types.String `tfsdk:"client_secret"`
}

type NotificationPolicyDatadogModel struct {
	Site   types.String `tfsdk:"site"`
	ApiKey types.String `tfsdk:"api_key"`
}

// notificationPolicyDestinationAttributes maps each destination type to the name of
// the nested attribute that configures it.
var notificationPolicyDestinationAttributes = map[string]string{
	client.NotificationPolicyDestinationTypeSlack:      "slack",
	client.NotificationPolicyDestinationTypeEmail:      "email",
	client.NotificationPolicyDestinationTypeSns:        "sns",
	client.NotificationPolicyDestinationTypeSplunk:     "splunk",
	client.NotificationPolicyDestinationTypeWebhook:    "webhook",
	client.NotificationPolicyDestinationTypeServiceNow: "service_now",
	client.NotificationPolicyDestinationTypeDatadog:    "datadog",
}

// notificationPolicyDestinationTypes lists the destination types in documentation order.
var notificationPolicyDestinationTypes = []string{
	client.NotificationPolicyDestinationTypeSlack,
	client.NotificationPolicyDestinationTypeEmail,
	client.NotificationPolicyDestinationTypeSns,
	client.NotificationPolicyDestinationTypeSplunk,
	client.NotificationPolicyDestinationTypeWebhook,
	client.NotificationPolicyDestinationTypeServiceNow,
	client.NotificationPolicyDestinationTypeDatadog,
}

const notificationPolicyCredentialNote = " The API never returns it, so the provider keeps the value from your configuration and does not detect changes made outside Terraform. " +
	"Required when the policy is created. If you omit it later, for example after an import, the stored value is kept."

func (r *NotificationPolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_policy"
}

func (r *NotificationPolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a notification policy: sends a notification to one destination, such as Slack, email or a webhook, when selected events happen in the Eon project.\n\n" +
			"Destination credentials (tokens, API keys, passwords and webhook header values) are write-only in the Eon API. " +
			"They're marked sensitive and stored in the Terraform state from your configuration, and changes made to them outside Terraform aren't detected.\n\n" +
			"~> **Event filters aren't supported yet.** Every apply replaces the whole policy, so it removes event filters that were set on the policy in the Eon console.\n\n" +
			"Updating or deleting a policy can be protected by an action approval policy. " +
			"In that case the apply fails with the ID of the action approval request that Eon created. Get the request approved, then run the apply again.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Eon-assigned ID of the notification policy.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name of the notification policy.",
				Required:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the notification policy sends notifications. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"destination": schema.SingleNestedAttribute{
				MarkdownDescription: "Where notifications are sent. Set `type`, and set only the nested attribute that matches it.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{
						MarkdownDescription: "Destination type. Supported values: " + backtickJoin(notificationPolicyDestinationTypes) + ".",
						Required:            true,
					},
					"slack": schema.SingleNestedAttribute{
						MarkdownDescription: "Slack destination. Required when `type` is `SLACK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"channel": schema.StringAttribute{
								MarkdownDescription: "ID of the Slack channel to send notifications to, such as `C0123456789`.",
								Required:            true,
							},
							"token": schema.StringAttribute{
								MarkdownDescription: "Slack bot user OAuth token." + notificationPolicyCredentialNote,
								Optional:            true,
								Sensitive:           true,
							},
						},
					},
					"email": schema.SingleNestedAttribute{
						MarkdownDescription: "Email destination. Required when `type` is `EMAIL`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"emails": schema.SetAttribute{
								MarkdownDescription: "Email addresses to send notifications to. Up to 15 addresses.",
								Required:            true,
								ElementType:         types.StringType,
							},
						},
					},
					"sns": schema.SingleNestedAttribute{
						MarkdownDescription: "Amazon SNS destination. Required when `type` is `SNS`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"topic_arn": schema.StringAttribute{
								MarkdownDescription: "ARN of the SNS topic to send notifications to.",
								Required:            true,
							},
						},
					},
					"splunk": schema.SingleNestedAttribute{
						MarkdownDescription: "Splunk destination. Required when `type` is `SPLUNK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"url": schema.StringAttribute{
								MarkdownDescription: "URL of the Splunk HTTP Event Collector (HEC) endpoint. Changing it requires `token`.",
								Required:            true,
							},
							"token": schema.StringAttribute{
								MarkdownDescription: "Splunk HEC token. Also required when `url` changes." + notificationPolicyCredentialNote,
								Optional:            true,
								Sensitive:           true,
							},
						},
					},
					"webhook": schema.SingleNestedAttribute{
						MarkdownDescription: "Webhook destination. Required when `type` is `WEBHOOK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"url": schema.StringAttribute{
								MarkdownDescription: "URL of the webhook endpoint. Changing it requires a `value` for every header.",
								Required:            true,
							},
							"headers": schema.ListNestedAttribute{
								MarkdownDescription: "Custom headers to send with each request, such as `Authorization`. " +
									"The list replaces the stored headers: a header you leave out is removed.",
								Optional: true,
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"name": schema.StringAttribute{
											MarkdownDescription: "Header name. Names are case-insensitive and must be unique.",
											Required:            true,
										},
										"value": schema.StringAttribute{
											MarkdownDescription: "Header value. The API never returns it, so the provider keeps the value from your configuration and does not detect changes made outside Terraform. " +
												"Required for a new header and when `url` changes. Otherwise, omit it to keep the stored value of the header with this name.",
											Optional:  true,
											Sensitive: true,
										},
									},
								},
							},
						},
					},
					"service_now": schema.SingleNestedAttribute{
						MarkdownDescription: "ServiceNow destination. Required when `type` is `SERVICE_NOW`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"instance_url": schema.StringAttribute{
								MarkdownDescription: "ServiceNow instance URL, such as `https://mycompany.service-now.com`. Changing it requires the credentials for `auth_method`.",
								Required:            true,
							},
							"auth_method": schema.StringAttribute{
								MarkdownDescription: "How Eon authenticates to ServiceNow, and which credentials attribute is used. Supported values: `BASIC` (uses `basic`), `OAUTH_CLIENT_CREDENTIALS` (uses `oauth_client_credentials`).",
								Required:            true,
							},
							"basic": schema.SingleNestedAttribute{
								MarkdownDescription: "Username and password of a ServiceNow API user. Used only when `auth_method` is `BASIC`. " +
									"Also required when `auth_method` or `instance_url` changes." + notificationPolicyCredentialNote,
								Optional: true,
								// Only the inner attributes are sensitive. A sensitive object here makes
								// Terraform 1.9 plan a spurious in-place update after every apply.
								Attributes: map[string]schema.Attribute{
									"username": schema.StringAttribute{
										MarkdownDescription: "ServiceNow API username.",
										Required:            true,
										Sensitive:           true,
									},
									"password": schema.StringAttribute{
										MarkdownDescription: "ServiceNow API password.",
										Required:            true,
										Sensitive:           true,
									},
								},
							},
							"oauth_client_credentials": schema.SingleNestedAttribute{
								MarkdownDescription: "OAuth client credentials of a ServiceNow application that allows the client credentials grant. Used only when `auth_method` is `OAUTH_CLIENT_CREDENTIALS`. " +
									"Also required when `auth_method` or `instance_url` changes." + notificationPolicyCredentialNote,
								Optional: true,
								// Only the inner attributes are sensitive. A sensitive object here makes
								// Terraform 1.9 plan a spurious in-place update after every apply.
								Attributes: map[string]schema.Attribute{
									"client_id": schema.StringAttribute{
										MarkdownDescription: "ServiceNow OAuth client ID.",
										Required:            true,
										Sensitive:           true,
									},
									"client_secret": schema.StringAttribute{
										MarkdownDescription: "ServiceNow OAuth client secret.",
										Required:            true,
										Sensitive:           true,
									},
								},
							},
						},
					},
					"datadog": schema.SingleNestedAttribute{
						MarkdownDescription: "Datadog destination. Required when `type` is `DATADOG`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"site": schema.StringAttribute{
								MarkdownDescription: "Datadog site, such as `datadoghq.com`, `us5.datadoghq.com` or `datadoghq.eu`.",
								Required:            true,
							},
							"api_key": schema.StringAttribute{
								MarkdownDescription: "Datadog API key." + notificationPolicyCredentialNote,
								Optional:            true,
								Sensitive:           true,
							},
						},
					},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"event": schema.SetNestedBlock{
				MarkdownDescription: "An event that triggers a notification. Set at least one `event` block, and set each event type only once. " +
					"Per-event settings, such as filters, will be added to this block later.",
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							MarkdownDescription: "Event type, such as `BACKUP_JOB_FAILED` or `RESTORE_JOB_SUCCEEDED`. " +
								"Eon adds new event types over time, so the provider doesn't restrict the values.",
							Required: true,
						},
					},
				},
			},
		},
	}
}

func backtickJoin(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "`" + v + "`"
	}
	return strings.Join(quoted, ", ")
}

func (r *NotificationPolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	eonClient, ok := req.ProviderData.(*client.EonClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected *client.EonClient, got: %T", req.ProviderData))
		return
	}

	r.client = eonClient
}

// validateNotificationPolicyEvents checks that the config has at least one event
// block and that each event type appears only once, as the API requires.
func validateNotificationPolicyEvents(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	eventPath := path.Root("event")

	var events types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, eventPath, &events)...)
	if resp.Diagnostics.HasError() || events.IsUnknown() {
		return
	}
	if len(events.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(eventPath, "Missing Event", "At least one event block is required.")
		return
	}

	var models []NotificationPolicyEventModel
	resp.Diagnostics.Append(events.ElementsAs(ctx, &models, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := make(map[string]bool, len(models))
	for _, event := range models {
		if event.Type.IsNull() || event.Type.IsUnknown() {
			continue
		}
		if seen[event.Type.ValueString()] {
			resp.Diagnostics.AddAttributeError(eventPath, "Duplicate Event Type",
				fmt.Sprintf("Event type %q is set in more than one event block. Set each event type only once.", event.Type.ValueString()))
		}
		seen[event.Type.ValueString()] = true
	}
}

// ValidateConfig checks that the destination sets only the nested attribute that
// matches its type, and that a ServiceNow destination sets only the credentials
// that match its auth method. Unknown values are skipped; they're checked at apply.
func (r *NotificationPolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	validateNotificationPolicyEvents(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	destPath := path.Root("destination")

	var destType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, destPath.AtName("type"), &destType)...)
	if resp.Diagnostics.HasError() || destType.IsNull() || destType.IsUnknown() {
		return
	}

	selected, ok := notificationPolicyDestinationAttributes[destType.ValueString()]
	if !ok {
		resp.Diagnostics.AddAttributeError(destPath.AtName("type"), "Invalid Destination Type",
			fmt.Sprintf("Unsupported destination type %q. Supported values: %s.", destType.ValueString(), strings.Join(notificationPolicyDestinationTypes, ", ")))
		return
	}

	for _, attrName := range notificationPolicyDestinationAttributes {
		var obj types.Object
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, destPath.AtName(attrName), &obj)...)
		if resp.Diagnostics.HasError() {
			return
		}
		switch {
		case attrName == selected && obj.IsNull():
			resp.Diagnostics.AddAttributeError(destPath.AtName(attrName), "Missing Destination Configuration",
				fmt.Sprintf("destination.%s is required when destination.type is %q.", attrName, destType.ValueString()))
		case attrName != selected && !obj.IsNull():
			resp.Diagnostics.AddAttributeError(destPath.AtName(attrName), "Conflicting Destination Configuration",
				fmt.Sprintf("destination.%s can't be set when destination.type is %q. Set only destination.%s.", attrName, destType.ValueString(), selected))
		}
	}

	if selected != "service_now" {
		return
	}

	snPath := destPath.AtName("service_now")
	var authMethod types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, snPath.AtName("auth_method"), &authMethod)...)
	if resp.Diagnostics.HasError() || authMethod.IsNull() || authMethod.IsUnknown() {
		return
	}

	var unused string
	switch authMethod.ValueString() {
	case client.NotificationPolicyServiceNowAuthMethodBasic:
		unused = "oauth_client_credentials"
	case client.NotificationPolicyServiceNowAuthMethodOAuthClientCredentials:
		unused = "basic"
	default:
		resp.Diagnostics.AddAttributeError(snPath.AtName("auth_method"), "Invalid Auth Method",
			fmt.Sprintf("Unsupported auth method %q. Supported values: %s, %s.", authMethod.ValueString(),
				client.NotificationPolicyServiceNowAuthMethodBasic, client.NotificationPolicyServiceNowAuthMethodOAuthClientCredentials))
		return
	}

	var unusedObj types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, snPath.AtName(unused), &unusedObj)...)
	if !resp.Diagnostics.HasError() && !unusedObj.IsNull() {
		resp.Diagnostics.AddAttributeError(snPath.AtName(unused), "Conflicting ServiceNow Credentials",
			fmt.Sprintf("destination.service_now.%s can't be set when auth_method is %q.", unused, authMethod.ValueString()))
	}
}

func (r *NotificationPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq, diags := notificationPolicyRequest(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating notification policy", map[string]interface{}{
		"name":             plan.Name.ValueString(),
		"destination_type": createReq.Destination.Type,
	})

	policy, err := r.client.CreateNotificationPolicy(ctx, createReq)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create notification policy: %s", err))
		return
	}

	state, diags := notificationPolicyToState(ctx, policy, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *NotificationPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.GetNotificationPolicy(ctx, prior.Id.ValueString())
	if err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Notification policy not found, removing from state", map[string]interface{}{"id": prior.Id.ValueString()})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read notification policy: %s", err))
		return
	}

	state, diags := notificationPolicyToState(ctx, policy, &prior)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *NotificationPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan NotificationPolicyResourceModel
	var current NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &current)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updateReq, diags := notificationPolicyRequest(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.UpdateNotificationPolicy(ctx, current.Id.ValueString(), updateReq)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update notification policy: %s", err))
		return
	}

	state, diags := notificationPolicyToState(ctx, policy, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *NotificationPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteNotificationPolicy(ctx, state.Id.ValueString()); err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete notification policy: %s", err))
		return
	}
}

func (r *NotificationPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// knownStringPtr returns a pointer to the value, or nil when it's null or unknown,
// so the field is left out of the request and the API keeps its stored value.
func knownStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// notificationPolicyRequest builds the create or update body from the plan. Only
// the destination object that matches the type is sent.
func notificationPolicyRequest(ctx context.Context, plan *NotificationPolicyResourceModel) (client.NotificationPolicyRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	req := client.NotificationPolicyRequest{Name: plan.Name.ValueString()}

	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		enabled := plan.Enabled.ValueBool()
		req.Enabled = &enabled
	}

	req.Events = make([]client.NotificationPolicyEvent, 0, len(plan.Events))
	for _, event := range plan.Events {
		req.Events = append(req.Events, client.NotificationPolicyEvent{Type: event.Type.ValueString()})
	}

	dest := plan.Destination
	if dest == nil {
		diags.AddError("Missing Destination", "destination is required.")
		return req, diags
	}
	req.Destination.Type = dest.Type.ValueString()

	missing := func(attrName string) {
		diags.AddAttributeError(path.Root("destination").AtName(attrName), "Missing Destination Configuration",
			fmt.Sprintf("destination.%s is required when destination.type is %q.", attrName, req.Destination.Type))
	}

	switch req.Destination.Type {
	case client.NotificationPolicyDestinationTypeSlack:
		if dest.Slack == nil {
			missing("slack")
			break
		}
		req.Destination.Slack = &client.NotificationPolicyDestinationSlack{
			Channel: dest.Slack.Channel.ValueString(),
			Token:   knownStringPtr(dest.Slack.Token),
		}
	case client.NotificationPolicyDestinationTypeEmail:
		if dest.Email == nil {
			missing("email")
			break
		}
		email := &client.NotificationPolicyDestinationEmail{}
		diags.Append(dest.Email.Emails.ElementsAs(ctx, &email.Emails, false)...)
		req.Destination.Email = email
	case client.NotificationPolicyDestinationTypeSns:
		if dest.Sns == nil {
			missing("sns")
			break
		}
		req.Destination.Sns = &client.NotificationPolicyDestinationSns{TopicArn: dest.Sns.TopicArn.ValueString()}
	case client.NotificationPolicyDestinationTypeSplunk:
		if dest.Splunk == nil {
			missing("splunk")
			break
		}
		req.Destination.Splunk = &client.NotificationPolicyDestinationSplunk{
			Url:   dest.Splunk.Url.ValueString(),
			Token: knownStringPtr(dest.Splunk.Token),
		}
	case client.NotificationPolicyDestinationTypeWebhook:
		if dest.Webhook == nil {
			missing("webhook")
			break
		}
		webhook := &client.NotificationPolicyDestinationWebhook{Url: dest.Webhook.Url.ValueString()}
		for _, h := range dest.Webhook.Headers {
			webhook.Headers = append(webhook.Headers, client.NotificationPolicyWebhookHeader{
				Name:  h.Name.ValueString(),
				Value: knownStringPtr(h.Value),
			})
		}
		req.Destination.Webhook = webhook
	case client.NotificationPolicyDestinationTypeServiceNow:
		if dest.ServiceNow == nil {
			missing("service_now")
			break
		}
		sn := &client.NotificationPolicyDestinationServiceNow{
			InstanceUrl: dest.ServiceNow.InstanceUrl.ValueString(),
			AuthMethod:  knownStringPtr(dest.ServiceNow.AuthMethod),
		}
		if b := dest.ServiceNow.Basic; b != nil {
			sn.Basic = &client.NotificationPolicyServiceNowBasicCredentials{Username: b.Username.ValueString(), Password: b.Password.ValueString()}
		}
		if o := dest.ServiceNow.OAuthClientCredentials; o != nil {
			sn.OAuthClientCredentials = &client.NotificationPolicyServiceNowOAuthClientCredentials{ClientId: o.ClientId.ValueString(), ClientSecret: o.ClientSecret.ValueString()}
		}
		req.Destination.ServiceNow = sn
	case client.NotificationPolicyDestinationTypeDatadog:
		if dest.Datadog == nil {
			missing("datadog")
			break
		}
		req.Destination.Datadog = &client.NotificationPolicyDestinationDatadog{
			Site:   dest.Datadog.Site.ValueString(),
			ApiKey: knownStringPtr(dest.Datadog.ApiKey),
		}
	default:
		diags.AddAttributeError(path.Root("destination").AtName("type"), "Invalid Destination Type",
			fmt.Sprintf("Unsupported destination type %q. Supported values: %s.", req.Destination.Type, strings.Join(notificationPolicyDestinationTypes, ", ")))
	}

	return req, diags
}

// notificationPolicyToState builds the state from the API policy. The API never
// returns credentials, so they're copied from prior (the plan or the previous
// state) when the destination type, and for ServiceNow the auth method, still
// match. This keeps credentials out of drift detection.
func notificationPolicyToState(ctx context.Context, policy *client.NotificationPolicy, prior *NotificationPolicyResourceModel) (*NotificationPolicyResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	events := make([]NotificationPolicyEventModel, 0, len(policy.Events))
	for _, event := range policy.Events {
		events = append(events, NotificationPolicyEventModel{Type: types.StringValue(event.Type)})
	}

	state := &NotificationPolicyResourceModel{
		Id:          types.StringValue(policy.Id),
		Name:        types.StringValue(policy.Name),
		Enabled:     types.BoolValue(policy.Enabled),
		Events:      events,
		Destination: &NotificationPolicyDestinationModel{Type: types.StringValue(policy.Destination.Type)},
	}

	var priorDest NotificationPolicyDestinationModel
	if prior != nil && prior.Destination != nil {
		priorDest = *prior.Destination
	}

	dest := state.Destination
	api := policy.Destination

	switch api.Type {
	case client.NotificationPolicyDestinationTypeSlack:
		if api.Slack != nil {
			dest.Slack = &NotificationPolicySlackModel{Channel: types.StringValue(api.Slack.Channel), Token: types.StringNull()}
			if priorDest.Slack != nil {
				dest.Slack.Token = priorDest.Slack.Token
			}
		}
	case client.NotificationPolicyDestinationTypeEmail:
		if api.Email != nil {
			emails, d := types.SetValueFrom(ctx, types.StringType, api.Email.Emails)
			diags.Append(d...)
			dest.Email = &NotificationPolicyEmailModel{Emails: emails}
		}
	case client.NotificationPolicyDestinationTypeSns:
		if api.Sns != nil {
			dest.Sns = &NotificationPolicySnsModel{TopicArn: types.StringValue(api.Sns.TopicArn)}
		}
	case client.NotificationPolicyDestinationTypeSplunk:
		if api.Splunk != nil {
			dest.Splunk = &NotificationPolicySplunkModel{Url: types.StringValue(api.Splunk.Url), Token: types.StringNull()}
			if priorDest.Splunk != nil {
				dest.Splunk.Token = priorDest.Splunk.Token
			}
		}
	case client.NotificationPolicyDestinationTypeWebhook:
		if api.Webhook != nil {
			dest.Webhook = &NotificationPolicyWebhookModel{
				Url:     types.StringValue(api.Webhook.Url),
				Headers: webhookHeadersToState(api.Webhook.Headers, priorDest.Webhook),
			}
		}
	case client.NotificationPolicyDestinationTypeServiceNow:
		if api.ServiceNow != nil {
			dest.ServiceNow = serviceNowToState(api.ServiceNow, priorDest.ServiceNow)
		}
	case client.NotificationPolicyDestinationTypeDatadog:
		if api.Datadog != nil {
			dest.Datadog = &NotificationPolicyDatadogModel{Site: types.StringValue(api.Datadog.Site), ApiKey: types.StringNull()}
			if priorDest.Datadog != nil {
				dest.Datadog.ApiKey = priorDest.Datadog.ApiKey
			}
		}
	}

	return state, diags
}

// webhookHeadersToState returns the headers in the API's order, each with the value
// that prior holds for the same name (names are case-insensitive). A header that
// prior doesn't have, for example after an import, gets a null value.
func webhookHeadersToState(apiHeaders []client.NotificationPolicyWebhookHeader, prior *NotificationPolicyWebhookModel) []NotificationPolicyWebhookHeaderModel {
	var priorHeaders []NotificationPolicyWebhookHeaderModel
	if prior != nil {
		priorHeaders = prior.Headers
	}

	if len(apiHeaders) == 0 {
		// Keep an empty list in the configuration from turning into null.
		if priorHeaders != nil {
			return []NotificationPolicyWebhookHeaderModel{}
		}
		return nil
	}

	values := make(map[string]types.String, len(priorHeaders))
	for _, h := range priorHeaders {
		values[strings.ToLower(h.Name.ValueString())] = h.Value
	}

	headers := make([]NotificationPolicyWebhookHeaderModel, 0, len(apiHeaders))
	for _, h := range apiHeaders {
		value, ok := values[strings.ToLower(h.Name)]
		if !ok {
			value = types.StringNull()
		}
		headers = append(headers, NotificationPolicyWebhookHeaderModel{Name: types.StringValue(h.Name), Value: value})
	}
	return headers
}

// serviceNowToState keeps the credentials from prior only for the auth method the
// API reports. The API omits the auth method when it can't read the stored
// credentials; then the auth method from prior is kept.
func serviceNowToState(api *client.NotificationPolicyDestinationServiceNow, prior *NotificationPolicyServiceNowModel) *NotificationPolicyServiceNowModel {
	sn := &NotificationPolicyServiceNowModel{InstanceUrl: types.StringValue(api.InstanceUrl), AuthMethod: types.StringNull()}
	if api.AuthMethod != nil && *api.AuthMethod != "" {
		sn.AuthMethod = types.StringValue(*api.AuthMethod)
	} else if prior != nil {
		sn.AuthMethod = prior.AuthMethod
	}

	if prior == nil {
		return sn
	}
	switch sn.AuthMethod.ValueString() {
	case client.NotificationPolicyServiceNowAuthMethodBasic:
		sn.Basic = prior.Basic
	case client.NotificationPolicyServiceNowAuthMethodOAuthClientCredentials:
		sn.OAuthClientCredentials = prior.OAuthClientCredentials
	}
	return sn
}
