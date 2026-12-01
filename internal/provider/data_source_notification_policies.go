package provider

import (
	"context"
	"fmt"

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
	Events      []NotificationPolicyListEventModel     `tfsdk:"events"`
	Destination NotificationPolicyListDestinationModel `tfsdk:"destination"`
}

type NotificationPolicyListEventModel struct {
	Type types.String `tfsdk:"type"`
}

// NotificationPolicyListDestinationModel holds the destination fields the API
// returns. Credentials are write-only, so the data source has none of them.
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
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Retrieves a list of notification policies in the Eon project. Destination credentials are write-only in the Eon API, so they aren't returned.",
		Attributes: map[string]schema.Attribute{
			"policies": schema.ListNestedAttribute{
				MarkdownDescription: "List of notification policies.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":   computedString("Eon-assigned ID of the notification policy."),
						"name": computedString("Display name of the notification policy."),
						"enabled": schema.BoolAttribute{
							MarkdownDescription: "Whether the notification policy sends notifications.",
							Computed:            true,
						},
						"events": schema.SetNestedAttribute{
							MarkdownDescription: "Events that trigger a notification.",
							Computed:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"type": computedString("Event type, such as `BACKUP_JOB_FAILED`."),
								},
							},
						},
						"destination": schema.SingleNestedAttribute{
							MarkdownDescription: "Where notifications are sent. Only the nested attribute that matches `type` is set.",
							Computed:            true,
							Attributes: map[string]schema.Attribute{
								"type": computedString("Destination type. Possible values: " + backtickJoin(notificationPolicyDestinationTypes) + "."),
								"slack": schema.SingleNestedAttribute{
									MarkdownDescription: "Slack destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"channel": computedString("ID of the Slack channel."),
									},
								},
								"email": schema.SingleNestedAttribute{
									MarkdownDescription: "Email destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"emails": schema.SetAttribute{
											MarkdownDescription: "Email addresses notifications are sent to.",
											Computed:            true,
											ElementType:         types.StringType,
										},
									},
								},
								"sns": schema.SingleNestedAttribute{
									MarkdownDescription: "Amazon SNS destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"topic_arn": computedString("ARN of the SNS topic."),
									},
								},
								"splunk": schema.SingleNestedAttribute{
									MarkdownDescription: "Splunk destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"url": computedString("URL of the Splunk HTTP Event Collector (HEC) endpoint."),
									},
								},
								"webhook": schema.SingleNestedAttribute{
									MarkdownDescription: "Webhook destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"url": computedString("URL of the webhook endpoint."),
										"header_names": schema.ListAttribute{
											MarkdownDescription: "Names of the custom headers sent with each request. Header values are write-only.",
											Computed:            true,
											ElementType:         types.StringType,
										},
									},
								},
								"service_now": schema.SingleNestedAttribute{
									MarkdownDescription: "ServiceNow destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"instance_url": computedString("ServiceNow instance URL."),
										"auth_method":  computedString("How Eon authenticates to ServiceNow. Possible values: `BASIC`, `OAUTH_CLIENT_CREDENTIALS`. Null when the stored credentials can't be read."),
									},
								},
								"datadog": schema.SingleNestedAttribute{
									MarkdownDescription: "Datadog destination.",
									Computed:            true,
									Attributes: map[string]schema.Attribute{
										"site": computedString("Datadog site."),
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

	eonClient, ok := req.ProviderData.(*client.EonClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", fmt.Sprintf("Expected *client.EonClient, got: %T", req.ProviderData))
		return
	}

	d.client = eonClient
}

func (d *NotificationPoliciesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	policies, err := d.client.ListNotificationPolicies(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to list notification policies: %s", err))
		return
	}

	data := NotificationPoliciesDataSourceModel{Policies: make([]NotificationPolicyListItemModel, 0, len(policies))}
	for i := range policies {
		item, diags := notificationPolicyToListItem(ctx, &policies[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Policies = append(data.Policies, item)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func notificationPolicyToListItem(ctx context.Context, policy *client.NotificationPolicy) (NotificationPolicyListItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	events := make([]NotificationPolicyListEventModel, 0, len(policy.Events))
	for _, event := range policy.Events {
		events = append(events, NotificationPolicyListEventModel{Type: types.StringValue(event.Type)})
	}

	api := policy.Destination
	dest := NotificationPolicyListDestinationModel{Type: types.StringValue(api.Type)}

	if api.Slack != nil {
		dest.Slack = &NotificationPolicyListSlackModel{Channel: types.StringValue(api.Slack.Channel)}
	}
	if api.Email != nil {
		emails, d := types.SetValueFrom(ctx, types.StringType, api.Email.Emails)
		diags.Append(d...)
		dest.Email = &NotificationPolicyEmailModel{Emails: emails}
	}
	if api.Sns != nil {
		dest.Sns = &NotificationPolicySnsModel{TopicArn: types.StringValue(api.Sns.TopicArn)}
	}
	if api.Splunk != nil {
		dest.Splunk = &NotificationPolicyListSplunkModel{Url: types.StringValue(api.Splunk.Url)}
	}
	if api.Webhook != nil {
		names := make([]string, 0, len(api.Webhook.Headers))
		for _, h := range api.Webhook.Headers {
			names = append(names, h.Name)
		}
		headerNames, d := types.ListValueFrom(ctx, types.StringType, names)
		diags.Append(d...)
		dest.Webhook = &NotificationPolicyListWebhookModel{Url: types.StringValue(api.Webhook.Url), HeaderNames: headerNames}
	}
	if api.ServiceNow != nil {
		dest.ServiceNow = &NotificationPolicyListServiceNowModel{
			InstanceUrl: types.StringValue(api.ServiceNow.InstanceUrl),
			AuthMethod:  types.StringPointerValue(api.ServiceNow.AuthMethod),
		}
	}
	if api.Datadog != nil {
		dest.Datadog = &NotificationPolicyListDatadogModel{Site: types.StringValue(api.Datadog.Site)}
	}

	return NotificationPolicyListItemModel{
		Id:          types.StringValue(policy.Id),
		Name:        types.StringValue(policy.Name),
		Enabled:     types.BoolValue(policy.Enabled),
		Events:      events,
		Destination: dest,
	}, diags
}
