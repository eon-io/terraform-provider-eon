package provider

import (
	"context"
	"fmt"
	"strings"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &NotificationPoliciesDataSource{}

func NewNotificationPoliciesDataSource() datasource.DataSource {
	return &NotificationPoliciesDataSource{}
}

type NotificationPoliciesDataSource struct {
	client *client.EonClient
}

type NotificationPoliciesDataSourceModel struct {
	Policies []NotificationPolicyListItemModel `tfsdk:"policies"`
}

type NotificationPolicyListItemModel struct {
	Id          types.String                           `tfsdk:"id"`
	Name        types.String                           `tfsdk:"name"`
	Enabled     types.Bool                             `tfsdk:"enabled"`
	Events      []NotificationPolicyEventModel         `tfsdk:"events"`
	Destination NotificationPolicyListDestinationModel `tfsdk:"destination"`
}

// NotificationPolicyListDestinationModel carries only what the API returns: credentials are never included.
type NotificationPolicyListDestinationModel struct {
	Type       types.String                           `tfsdk:"type"`
	Slack      *NotificationPolicyListSlackModel      `tfsdk:"slack"`
	Email      *NotificationPolicyEmailModel          `tfsdk:"email"`
	Sns        *NotificationPolicySnsModel            `tfsdk:"sns"`
	Splunk     *NotificationPolicyListSplunkModel     `tfsdk:"splunk"`
	Webhook    *NotificationPolicyListWebhookModel    `tfsdk:"webhook"`
	ServiceNow *NotificationPolicyListServiceNowModel `tfsdk:"service_now"`
	Datadog    *NotificationPolicyListDatadogModel    `tfsdk:"datadog"`
}

type NotificationPolicyListSlackModel struct {
	Channel types.String `tfsdk:"channel"`
}

type NotificationPolicyListSplunkModel struct {
	Url types.String `tfsdk:"url"`
}

type NotificationPolicyListWebhookModel struct {
	Url         types.String `tfsdk:"url"`
	HeaderNames types.List   `tfsdk:"header_names"`
}

type NotificationPolicyListServiceNowModel struct {
	InstanceUrl types.String `tfsdk:"instance_url"`
	AuthMethod  types.String `tfsdk:"auth_method"`
}

type NotificationPolicyListDatadogModel struct {
	Site types.String `tfsdk:"site"`
}

func (d *NotificationPoliciesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_policies"
}

func (d *NotificationPoliciesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Retrieves a list of notification policies in the Eon project. Credentials such as tokens and header values are never returned.",
		Attributes: map[string]schema.Attribute{
			"policies": schema.ListNestedAttribute{
				MarkdownDescription: "List of notification policies.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Eon-assigned ID of the notification policy.",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Display name of the notification policy.",
							Computed:            true,
						},
						"enabled": schema.BoolAttribute{
							MarkdownDescription: "Whether the notification policy is enabled.",
							Computed:            true,
						},
						"events": schema.SetNestedAttribute{
							MarkdownDescription: "Events that trigger a notification.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"type": schema.StringAttribute{
										MarkdownDescription: "Event type, such as `BACKUP_JOB_FAILED`.",
										Computed:            true,
									},
								},
							},
						},
						"destination": schema.SingleNestedAttribute{
							MarkdownDescription: "Where notifications are sent. The attribute matching `type` is set; the others are null.",
							Computed:            true,
							Attributes: map[string]schema.Attribute{
								"type": schema.StringAttribute{
									MarkdownDescription: "Kind of destination. Possible values: `" + strings.Join(notificationPolicyDestinationTypes(), "`, `") + "`.",
									Computed:            true,
								},
								"slack": schema.SingleNestedAttribute{
									MarkdownDescription: "Slack settings. Set when `type` is `SLACK`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"channel": schema.StringAttribute{
											MarkdownDescription: "ID of the Slack channel notifications are sent to.",
											Computed:            true,
										},
									},
								},
								"email": schema.SingleNestedAttribute{
									MarkdownDescription: "Email settings. Set when `type` is `EMAIL`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"emails": schema.SetAttribute{
											MarkdownDescription: "Email addresses notifications are sent to.",
											ElementType:         types.StringType,
											Computed:            true,
										},
									},
								},
								"sns": schema.SingleNestedAttribute{
									MarkdownDescription: "Amazon SNS settings. Set when `type` is `SNS`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"topic_arn": schema.StringAttribute{
											MarkdownDescription: "ARN of the SNS topic notifications are sent to.",
											Computed:            true,
										},
									},
								},
								"splunk": schema.SingleNestedAttribute{
									MarkdownDescription: "Splunk settings. Set when `type` is `SPLUNK`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"url": schema.StringAttribute{
											MarkdownDescription: "URL of the Splunk HTTP Event Collector (HEC) endpoint.",
											Computed:            true,
										},
									},
								},
								"webhook": schema.SingleNestedAttribute{
									MarkdownDescription: "Webhook settings. Set when `type` is `WEBHOOK`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"url": schema.StringAttribute{
											MarkdownDescription: "URL of the webhook endpoint.",
											Computed:            true,
										},
										"header_names": schema.ListAttribute{
											MarkdownDescription: "Names of the custom headers sent with each request. Header values are never returned.",
											ElementType:         types.StringType,
											Computed:            true,
										},
									},
								},
								"service_now": schema.SingleNestedAttribute{
									MarkdownDescription: "ServiceNow settings. Set when `type` is `SERVICE_NOW`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"instance_url": schema.StringAttribute{
											MarkdownDescription: "ServiceNow instance URL.",
											Computed:            true,
										},
										"auth_method": schema.StringAttribute{
											MarkdownDescription: "How Eon authenticates to ServiceNow. Possible values: `BASIC`, `OAUTH_CLIENT_CREDENTIALS`.",
											Computed:            true,
										},
									},
								},
								"datadog": schema.SingleNestedAttribute{
									MarkdownDescription: "Datadog settings. Set when `type` is `DATADOG`.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"site": schema.StringAttribute{
											MarkdownDescription: "Datadog site notifications are sent to.",
											Computed:            true,
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *NotificationPoliciesDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.EonClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.EonClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	d.client = c
}

func (d *NotificationPoliciesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data NotificationPoliciesDataSourceModel

	policies, err := d.client.ListNotificationPolicies(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read notification policies: %s", err))
		return
	}

	for i := range policies {
		item, diags := notificationPolicyListItem(ctx, &policies[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Policies = append(data.Policies, item)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func notificationPolicyListItem(ctx context.Context, policy *externalEonSdkAPI.NotificationPolicy) (NotificationPolicyListItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	apiDestination := policy.GetDestination()
	destination, destinationDiags := notificationPolicyListDestination(ctx, &apiDestination)
	diags.Append(destinationDiags...)

	return NotificationPolicyListItemModel{
		Id:          types.StringValue(policy.GetId()),
		Name:        types.StringValue(policy.GetName()),
		Enabled:     types.BoolValue(policy.GetEnabled()),
		Events:      notificationPolicyEventsToModel(policy.GetEvents()),
		Destination: destination,
	}, diags
}

func notificationPolicyListDestination(ctx context.Context, dest *externalEonSdkAPI.NotificationPolicyDestination) (NotificationPolicyListDestinationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := NotificationPolicyListDestinationModel{Type: types.StringValue(string(dest.GetType()))}

	if slack, ok := dest.GetSlackOk(); ok && slack != nil {
		out.Slack = &NotificationPolicyListSlackModel{Channel: types.StringValue(slack.GetChannel())}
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
		out.Splunk = &NotificationPolicyListSplunkModel{Url: types.StringValue(splunk.GetUrl())}
	}
	if webhook, ok := dest.GetWebhookOk(); ok && webhook != nil {
		names := make([]string, 0, len(webhook.GetHeaders()))
		for _, h := range webhook.GetHeaders() {
			names = append(names, h.GetName())
		}
		headerNames, d := types.ListValueFrom(ctx, types.StringType, names)
		diags.Append(d...)
		out.Webhook = &NotificationPolicyListWebhookModel{Url: types.StringValue(webhook.GetUrl()), HeaderNames: headerNames}
	}
	if serviceNow, ok := dest.GetServiceNowOk(); ok && serviceNow != nil {
		authMethod := types.StringNull()
		if serviceNow.HasAuthMethod() {
			authMethod = types.StringValue(string(serviceNow.GetAuthMethod()))
		}
		out.ServiceNow = &NotificationPolicyListServiceNowModel{InstanceUrl: types.StringValue(serviceNow.GetInstanceUrl()), AuthMethod: authMethod}
	}
	if datadog, ok := dest.GetDatadogOk(); ok && datadog != nil {
		out.Datadog = &NotificationPolicyListDatadogModel{Site: types.StringValue(datadog.GetSite())}
	}

	return out, diags
}
