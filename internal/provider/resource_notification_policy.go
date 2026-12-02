package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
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

func (r *NotificationPolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_policy"
}

func (r *NotificationPolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a notification policy: sends a notification to a destination, such as Slack, email or a webhook, when any of the selected events occurs in the Eon project. " +
			"The API never returns credentials (tokens, API keys, passwords and header values), so Terraform keeps the values from your configuration and can't detect when they change outside Terraform.\n\n" +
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
				MarkdownDescription: "Whether the notification policy is enabled. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"destination": schema.SingleNestedAttribute{
				MarkdownDescription: "Where notifications are sent. Set `type` and the attribute with the matching name, for example `slack` when `type` is `SLACK`.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{
						MarkdownDescription: "Kind of destination. Supported values: `" + strings.Join(notificationPolicyDestinationTypes(), "`, `") + "`.",
						Required:            true,
					},
					"slack": schema.SingleNestedAttribute{
						MarkdownDescription: "Slack settings. Required when `type` is `SLACK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"channel": schema.StringAttribute{
								MarkdownDescription: "ID of the Slack channel to send notifications to.",
								Required:            true,
							},
							"token": schema.StringAttribute{
								MarkdownDescription: "Slack bot user OAuth token.",
								Required:            true,
								Sensitive:           true,
							},
						},
					},
					"email": schema.SingleNestedAttribute{
						MarkdownDescription: "Email settings. Required when `type` is `EMAIL`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"emails": schema.SetAttribute{
								MarkdownDescription: "Email addresses to send notifications to.",
								ElementType:         types.StringType,
								Required:            true,
							},
						},
					},
					"sns": schema.SingleNestedAttribute{
						MarkdownDescription: "Amazon SNS settings. Required when `type` is `SNS`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"topic_arn": schema.StringAttribute{
								MarkdownDescription: "ARN of the SNS topic to send notifications to.",
								Required:            true,
							},
						},
					},
					"splunk": schema.SingleNestedAttribute{
						MarkdownDescription: "Splunk settings. Required when `type` is `SPLUNK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"url": schema.StringAttribute{
								MarkdownDescription: "URL of the Splunk HTTP Event Collector (HEC) endpoint.",
								Required:            true,
							},
							"token": schema.StringAttribute{
								MarkdownDescription: "Splunk HEC token.",
								Required:            true,
								Sensitive:           true,
							},
						},
					},
					"webhook": schema.SingleNestedAttribute{
						MarkdownDescription: "Webhook settings. Required when `type` is `WEBHOOK`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"url": schema.StringAttribute{
								MarkdownDescription: "URL of the webhook endpoint.",
								Required:            true,
							},
							"headers": schema.ListNestedAttribute{
								MarkdownDescription: "Custom headers to send with each request, such as `Authorization`. Omit to send none.",
								Optional:            true,
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"name": schema.StringAttribute{
											MarkdownDescription: "Header name. Names are case-insensitive and must be unique.",
											Required:            true,
										},
										"value": schema.StringAttribute{
											MarkdownDescription: "Header value.",
											Required:            true,
											Sensitive:           true,
										},
									},
								},
							},
						},
					},
					"service_now": schema.SingleNestedAttribute{
						MarkdownDescription: "ServiceNow settings. Required when `type` is `SERVICE_NOW`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"instance_url": schema.StringAttribute{
								MarkdownDescription: "ServiceNow instance URL.",
								Required:            true,
							},
							"auth_method": schema.StringAttribute{
								MarkdownDescription: "How Eon authenticates to ServiceNow. Supported values: `BASIC`, `OAUTH_CLIENT_CREDENTIALS`. " +
									"`BASIC` requires `basic`; `OAUTH_CLIENT_CREDENTIALS` requires `oauth_client_credentials`.",
								Required: true,
							},
							"basic": schema.SingleNestedAttribute{
								MarkdownDescription: "ServiceNow API username and password. Set when `auth_method` is `BASIC`.",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"username": schema.StringAttribute{
										MarkdownDescription: "ServiceNow API username.",
										Required:            true,
									},
									"password": schema.StringAttribute{
										MarkdownDescription: "ServiceNow API password.",
										Required:            true,
										Sensitive:           true,
									},
								},
							},
							"oauth_client_credentials": schema.SingleNestedAttribute{
								MarkdownDescription: "ServiceNow OAuth client credentials. Set when `auth_method` is `OAUTH_CLIENT_CREDENTIALS`.",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"client_id": schema.StringAttribute{
										MarkdownDescription: "ServiceNow OAuth client ID.",
										Required:            true,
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
						MarkdownDescription: "Datadog settings. Required when `type` is `DATADOG`.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"site": schema.StringAttribute{
								MarkdownDescription: "Datadog site, such as `datadoghq.com`, `us5.datadoghq.com` or `datadoghq.eu`.",
								Required:            true,
							},
							"api_key": schema.StringAttribute{
								MarkdownDescription: "Datadog API key.",
								Required:            true,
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
								"Supported values: " + notificationEventTypesMarkdown() + ".",
							Required: true,
						},
					},
				},
			},
		},
	}
}

func notificationEventTypesMarkdown() string {
	names := make([]string, 0, len(externalEonSdkAPI.AllowedNotificationEventTypeEnumValues))
	for _, v := range externalEonSdkAPI.AllowedNotificationEventTypeEnumValues {
		names = append(names, string(v))
	}
	return "`" + strings.Join(names, "`, `") + "`"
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

// ValidateConfig checks the event blocks and that the destination attribute matching `type` is the only one set,
// so a mistake is reported at plan time rather than as an opaque 400 from the API. Values that aren't known yet are
// skipped. The event blocks are checked on their own, so an unknown destination doesn't hide a missing event.
func (r *NotificationPolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	validateNotificationPolicyEvents(ctx, req, resp)
	validateNotificationPolicyDestination(ctx, req, resp)
}

func validateNotificationPolicyDestination(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var destination types.Object
	diags := req.Config.GetAttribute(ctx, path.Root("destination"), &destination)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() || destination.IsNull() || destination.IsUnknown() {
		return
	}

	attrs := destination.Attributes()
	typeValue, ok := attrs["type"].(types.String)
	if !ok || typeValue.IsNull() || typeValue.IsUnknown() {
		return
	}

	destinationType, err := externalEonSdkAPI.NewNotificationPolicyDestinationTypeFromValue(typeValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("destination").AtName("type"), "Invalid Attribute Value", err.Error())
		return
	}

	wanted := notificationPolicyDestinationKey(*destinationType)
	for _, key := range []string{"slack", "email", "sns", "splunk", "webhook", "service_now", "datadog"} {
		value, ok := attrs[key].(types.Object)
		if !ok || value.IsUnknown() {
			continue
		}
		attrPath := path.Root("destination").AtName(key)
		switch {
		case key == wanted && value.IsNull():
			resp.Diagnostics.AddAttributeError(attrPath, "Missing Attribute Configuration",
				fmt.Sprintf("`%s` must be set when `type` is `%s`.", key, *destinationType))
		case key != wanted && !value.IsNull():
			resp.Diagnostics.AddAttributeError(attrPath, "Invalid Attribute Combination",
				fmt.Sprintf("`%s` can't be set when `type` is `%s`; set `%s` instead.", key, *destinationType, wanted))
		}
	}

	if serviceNow, ok := attrs["service_now"].(types.Object); ok && !serviceNow.IsNull() && !serviceNow.IsUnknown() {
		validateServiceNowConfig(serviceNow, &resp.Diagnostics)
	}
}

// validateNotificationPolicyEvents checks that the config has at least one event block, that each event type is
// supported, and that each event type appears only once, as the API requires.
func validateNotificationPolicyEvents(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	eventPath := path.Root("event")

	var events types.Set
	diags := req.Config.GetAttribute(ctx, eventPath, &events)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() || events.IsUnknown() {
		return
	}
	if len(events.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(eventPath, "Missing Event", "At least one event block is required.")
		return
	}

	var models []NotificationPolicyEventModel
	diags = events.ElementsAs(ctx, &models, false)
	resp.Diagnostics.Append(diags...)
	if diags.HasError() {
		return
	}
	seen := make(map[string]bool, len(models))
	for _, event := range models {
		if event.Type.IsNull() || event.Type.IsUnknown() {
			continue
		}
		name := event.Type.ValueString()
		if _, err := externalEonSdkAPI.NewNotificationEventTypeFromValue(name); err != nil {
			resp.Diagnostics.AddAttributeError(eventPath, "Invalid Attribute Value", err.Error())
			continue
		}
		if seen[name] {
			resp.Diagnostics.AddAttributeError(eventPath, "Duplicate Event Type",
				fmt.Sprintf("Event type %q is set in more than one event block. Set each event type only once.", name))
		}
		seen[name] = true
	}
}

func validateServiceNowConfig(serviceNow types.Object, diags *diag.Diagnostics) {
	attrs := serviceNow.Attributes()
	authValue, ok := attrs["auth_method"].(types.String)
	if !ok || authValue.IsNull() || authValue.IsUnknown() {
		return
	}

	authMethod, err := externalEonSdkAPI.NewNotificationPolicyServiceNowAuthMethodFromValue(authValue.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("destination").AtName("service_now").AtName("auth_method"), "Invalid Attribute Value", err.Error())
		return
	}

	wanted, other := "basic", "oauth_client_credentials"
	if *authMethod == externalEonSdkAPI.NOTIFICATION_POLICY_SERVICE_NOW_AUTH_METHOD_OAUTH_CLIENT_CREDENTIALS {
		wanted, other = other, wanted
	}

	if v, ok := attrs[wanted].(types.Object); ok && v.IsNull() {
		diags.AddAttributeError(path.Root("destination").AtName("service_now").AtName(wanted), "Missing Attribute Configuration",
			fmt.Sprintf("`%s` must be set when `auth_method` is `%s`.", wanted, *authMethod))
	}
	if v, ok := attrs[other].(types.Object); ok && !v.IsNull() && !v.IsUnknown() {
		diags.AddAttributeError(path.Root("destination").AtName("service_now").AtName(other), "Invalid Attribute Combination",
			fmt.Sprintf("`%s` can't be set when `auth_method` is `%s`; set `%s` instead.", other, *authMethod, wanted))
	}
}

func (r *NotificationPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq, diags := notificationPolicyCreateRequest(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating notification policy", map[string]interface{}{
		"name":             data.Name.ValueString(),
		"destination_type": data.Destination.Type.ValueString(),
	})

	policy, err := r.client.CreateNotificationPolicy(ctx, createReq)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create notification policy: %s", err))
		return
	}

	resp.Diagnostics.Append(notificationPolicyToState(ctx, policy, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *NotificationPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.GetNotificationPolicy(ctx, data.Id.ValueString())
	if err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Notification policy not found, removing from state", map[string]interface{}{"id": data.Id.ValueString()})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read notification policy: %s", err))
		return
	}

	resp.Diagnostics.Append(notificationPolicyToState(ctx, policy, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *NotificationPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data NotificationPolicyResourceModel
	var state NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updateReq, diags := notificationPolicyUpdateRequest(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.UpdateNotificationPolicy(ctx, state.Id.ValueString(), updateReq)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update notification policy: %s", err))
		return
	}

	resp.Diagnostics.Append(notificationPolicyToState(ctx, policy, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *NotificationPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data NotificationPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteNotificationPolicy(ctx, data.Id.ValueString()); err != nil {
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

func notificationPolicyCreateRequest(ctx context.Context, data *NotificationPolicyResourceModel) (externalEonSdkAPI.CreateNotificationPolicyRequest, diag.Diagnostics) {
	events, diags := notificationPolicyEvents(data.Events)
	destination, destinationDiags := notificationPolicyDestinationRequest(ctx, data.Destination)
	diags.Append(destinationDiags...)
	if diags.HasError() {
		return externalEonSdkAPI.CreateNotificationPolicyRequest{}, diags
	}

	req := externalEonSdkAPI.NewCreateNotificationPolicyRequest(
		data.Name.ValueString(),
		*externalEonSdkAPI.NewNullableNotificationPolicyDestination(destination),
		events,
	)
	req.SetEnabled(data.Enabled.ValueBool())

	return *req, diags
}

func notificationPolicyUpdateRequest(ctx context.Context, data *NotificationPolicyResourceModel) (externalEonSdkAPI.UpdateNotificationPolicyRequest, diag.Diagnostics) {
	events, diags := notificationPolicyEvents(data.Events)
	destination, destinationDiags := notificationPolicyDestinationRequest(ctx, data.Destination)
	diags.Append(destinationDiags...)
	if diags.HasError() {
		return externalEonSdkAPI.UpdateNotificationPolicyRequest{}, diags
	}

	req := externalEonSdkAPI.NewUpdateNotificationPolicyRequest(
		data.Name.ValueString(),
		*externalEonSdkAPI.NewNullableNotificationPolicyDestination(destination),
		events,
	)
	req.SetEnabled(data.Enabled.ValueBool())

	return *req, diags
}

// notificationPolicyToState maps the API response onto data. The destination's credentials are not part of the
// response, so they are kept from data's current destination.
func notificationPolicyToState(ctx context.Context, policy *externalEonSdkAPI.NotificationPolicy, data *NotificationPolicyResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	data.Id = types.StringValue(policy.GetId())
	data.Name = types.StringValue(policy.GetName())
	data.Enabled = types.BoolValue(policy.GetEnabled())

	data.Events = notificationPolicyEventsToModel(policy.GetEvents())

	apiDestination := policy.GetDestination()
	destination, destinationDiags := notificationPolicyDestinationToModel(ctx, &apiDestination, data.Destination)
	diags.Append(destinationDiags...)
	data.Destination = destination

	return diags
}
