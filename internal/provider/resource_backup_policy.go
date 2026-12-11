package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &BackupPolicyResource{}
var _ resource.ResourceWithImportState = &BackupPolicyResource{}
var _ resource.ResourceWithModifyPlan = &BackupPolicyResource{}

func NewBackupPolicyResource() resource.Resource {
	return &BackupPolicyResource{}
}

type BackupPolicyResource struct {
	client *client.EonClient
}

type BackupPolicyResourceModel struct {
	Id               types.String `tfsdk:"id"`
	Name             types.String `tfsdk:"name"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	ResourceSelector types.Object `tfsdk:"resource_selector"`
	BackupPlan       types.Object `tfsdk:"backup_plan"`
	CreatedAt        types.String `tfsdk:"created_at"`
	UpdatedAt        types.String `tfsdk:"updated_at"`
	Labels           types.Set    `tfsdk:"labels"`
	Tags             types.Map    `tfsdk:"tags"`
}

type ResourceSelectorModel struct {
	ResourceSelectionMode     types.String `tfsdk:"resource_selection_mode"`
	ResourceInclusionOverride types.List   `tfsdk:"resource_inclusion_override"`
	ResourceExclusionOverride types.List   `tfsdk:"resource_exclusion_override"`
	Expression                types.Object `tfsdk:"expression"`
}

type StandardPlanModel struct {
	ResourceTypes    types.List   `tfsdk:"resource_types"`
	BackupSchedules  types.List   `tfsdk:"backup_schedules"`
	ScheduleTimezone types.String `tfsdk:"schedule_timezone"`
	VaultStorageTier types.String `tfsdk:"vault_storage_tier"`
}

type HighFrequencyPlanModel struct {
	ResourceTypes    types.List   `tfsdk:"resource_types"`
	BackupSchedules  types.List   `tfsdk:"backup_schedules"`
	VaultStorageTier types.String `tfsdk:"vault_storage_tier"`
}

type AwsNativePitrPlanModel struct {
	RetentionDays types.Int64  `tfsdk:"retention_days"`
	ResourceType  types.String `tfsdk:"resource_type"`
}

type AwsNativeStandardPlanModel struct {
	BackupSchedules types.List `tfsdk:"backup_schedules"`
}

type GoogleWorkspacePlanModel struct {
	VaultId       types.String `tfsdk:"vault_id"`
	RetentionDays types.Int64  `tfsdk:"retention_days"`
}

type BackupScheduleModel struct {
	VaultId        types.String `tfsdk:"vault_id"`
	RetentionDays  types.Int64  `tfsdk:"retention_days"`
	ScheduleConfig types.Object `tfsdk:"schedule_config"`
}

type AwsNativeStandardScheduleModel struct {
	TargetRegion   types.String `tfsdk:"target_region"`
	RetentionDays  types.Int64  `tfsdk:"retention_days"`
	ScheduleConfig types.Object `tfsdk:"schedule_config"`
}

type DailyConfigModel struct {
	TimeOfDayHour      types.Int64 `tfsdk:"time_of_day_hour"`
	TimeOfDayMinutes   types.Int64 `tfsdk:"time_of_day_minutes"`
	StartWindowMinutes types.Int64 `tfsdk:"start_window_minutes"`
}

type WeeklyConfigModel struct {
	DayOfWeek          types.String `tfsdk:"day_of_week"`
	TimeOfDayHour      types.Int64  `tfsdk:"time_of_day_hour"`
	TimeOfDayMinutes   types.Int64  `tfsdk:"time_of_day_minutes"`
	StartWindowMinutes types.Int64  `tfsdk:"start_window_minutes"`
}

type MonthlyConfigModel struct {
	DayOfMonth         types.Int64 `tfsdk:"day_of_month"`
	TimeOfDayHour      types.Int64 `tfsdk:"time_of_day_hour"`
	TimeOfDayMinutes   types.Int64 `tfsdk:"time_of_day_minutes"`
	StartWindowMinutes types.Int64 `tfsdk:"start_window_minutes"`
}

type AnnuallyConfigModel struct {
	Month              types.String `tfsdk:"month"`
	DayOfMonth         types.Int64  `tfsdk:"day_of_month"`
	TimeOfDayHour      types.Int64  `tfsdk:"time_of_day_hour"`
	TimeOfDayMinutes   types.Int64  `tfsdk:"time_of_day_minutes"`
	StartWindowMinutes types.Int64  `tfsdk:"start_window_minutes"`
}

type IntervalConfigModel struct {
	IntervalMinutes    types.Int64 `tfsdk:"interval_minutes"`
	IntervalHours      types.Int64 `tfsdk:"interval_hours"`
	StartWindowMinutes types.Int64 `tfsdk:"start_window_minutes"`
}

type ExpressionModel struct {
	// Direct condition types
	Environment    types.Object `tfsdk:"environment"`
	ResourceType   types.Object `tfsdk:"resource_type"`
	DataClasses    types.Object `tfsdk:"data_classes"`
	TagKeyValues   types.Object `tfsdk:"tag_key_values"`
	TagKeys        types.Object `tfsdk:"tag_keys"`
	ResourceNames  types.Object `tfsdk:"resource_names"`
	ResourceIds    types.Object `tfsdk:"resource_ids"`
	ResourceLabels types.Object `tfsdk:"resource_labels"`
	Apps           types.Object `tfsdk:"apps"`
	Regions        types.Object `tfsdk:"regions"`
	Vpc            types.Object `tfsdk:"vpc"`
	Subnets        types.Object `tfsdk:"subnets"`

	Group types.Object `tfsdk:"group"`
}

type ConditionalExpressionModel struct {
	Group types.Object `tfsdk:"group"`
}

type GroupConditionModel struct {
	Operator types.String `tfsdk:"operator"`
	Operands types.List   `tfsdk:"operands"`
}

type OperandModel struct {
	ResourceType      types.Object `tfsdk:"resource_type"`
	Environment       types.Object `tfsdk:"environment"`
	TagKeys           types.Object `tfsdk:"tag_keys"`
	TagKeyValues      types.Object `tfsdk:"tag_key_values"`
	DataClasses       types.Object `tfsdk:"data_classes"`
	Apps              types.Object `tfsdk:"apps"`
	CloudProvider     types.Object `tfsdk:"cloud_provider"`
	AccountId         types.Object `tfsdk:"account_id"`
	SourceRegion      types.Object `tfsdk:"source_region"`
	Vpc               types.Object `tfsdk:"vpc"`
	Subnets           types.Object `tfsdk:"subnets"`
	ResourceGroupName types.Object `tfsdk:"resource_group_name"`
	ResourceName      types.Object `tfsdk:"resource_name"`
	ResourceId        types.Object `tfsdk:"resource_id"`
	Group             types.Object `tfsdk:"group"`
}

type ResourceTypeConditionModel struct {
	Operator      types.String `tfsdk:"operator"`
	ResourceTypes types.List   `tfsdk:"resource_types"`
}

type EnvironmentConditionModel struct {
	Operator     types.String `tfsdk:"operator"`
	Environments types.List   `tfsdk:"environments"`
}

type TagKeyValuesConditionModel struct {
	Operator     types.String `tfsdk:"operator"`
	TagKeyValues types.List   `tfsdk:"tag_key_values"`
}

type TagKeyValueModel struct {
	Key   types.String `tfsdk:"key"`
	Value types.String `tfsdk:"value"`
}

type DataClassesConditionModel struct {
	Operator    types.String `tfsdk:"operator"`
	DataClasses types.List   `tfsdk:"data_classes"`
}

type AppsConditionModel struct {
	Operator types.String `tfsdk:"operator"`
	Apps     types.List   `tfsdk:"apps"`
}

type CloudProviderConditionModel struct {
	Operator       types.String `tfsdk:"operator"`
	CloudProviders types.List   `tfsdk:"cloud_providers"`
}

type AccountIdConditionModel struct {
	Operator   types.String `tfsdk:"operator"`
	AccountIds types.List   `tfsdk:"account_ids"`
}

type SourceRegionConditionModel struct {
	Operator      types.String `tfsdk:"operator"`
	SourceRegions types.List   `tfsdk:"source_regions"`
}

type VpcConditionModel struct {
	Operator types.String `tfsdk:"operator"`
	Vpcs     types.List   `tfsdk:"vpcs"`
}

type SubnetsConditionModel struct {
	Operator types.String `tfsdk:"operator"`
	Subnets  types.List   `tfsdk:"subnets"`
}

type ResourceGroupNameConditionModel struct {
	Operator           types.String `tfsdk:"operator"`
	ResourceGroupNames types.List   `tfsdk:"resource_group_names"`
}

type ResourceNameConditionModel struct {
	Operator      types.String `tfsdk:"operator"`
	ResourceNames types.List   `tfsdk:"resource_names"`
}

type ResourceIdConditionModel struct {
	Operator    types.String `tfsdk:"operator"`
	ResourceIds types.List   `tfsdk:"resource_ids"`
}

type TagKeysConditionModel struct {
	Operator types.String `tfsdk:"operator"`
	TagKeys  types.List   `tfsdk:"tag_keys"`
}

func (r *BackupPolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_backup_policy"
}

func (r *BackupPolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Eon backup policy resource for managing backup policies",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Backup policy identifier",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name for the backup policy",
				Required:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the backup policy is enabled",
				Required:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: fmt.Sprintf(tagsAttributeDescription, "backup policy") + " Removing `tags` from the configuration removes all tags from the policy.",
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				Validators:          []validator.Map{tagsValidator{}},
				PlanModifiers:       []planmodifier.Map{tagsFromLabelsPlanModifier{}, tagKeyFormatPlanModifier{}},
			},
			"labels": schema.SetAttribute{
				MarkdownDescription: labelsAttributeDescription,
				DeprecationMessage:  labelsDeprecationMessage,
				Optional:            true,
				Computed:            true,
				ElementType:         types.StringType,
				PlanModifiers:       []planmodifier.Set{labelsFromTagsPlanModifier{}},
			},
			"resource_selector": schema.SingleNestedAttribute{
				MarkdownDescription: "Resource selector configuration",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"resource_selection_mode": schema.StringAttribute{
						MarkdownDescription: "Resource selection mode: 'ALL', 'NONE', or 'CONDITIONAL'",
						Required:            true,
					},
					"resource_inclusion_override": schema.ListAttribute{
						MarkdownDescription: "List of resource IDs to include regardless of selection mode",
						ElementType:         types.StringType,
						Optional:            true,
					},
					"resource_exclusion_override": schema.ListAttribute{
						MarkdownDescription: "List of resource IDs to exclude regardless of selection mode",
						ElementType:         types.StringType,
						Optional:            true,
					},
					"expression": schema.SingleNestedAttribute{
						MarkdownDescription: "Conditional expression for CONDITIONAL resource selection mode",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"environment": schema.SingleNestedAttribute{
								MarkdownDescription: "Environment condition",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"operator": schema.StringAttribute{
										MarkdownDescription: "Operator: 'IN' or 'NOT_IN'",
										Required:            true,
									},
									"environments": schema.ListAttribute{
										MarkdownDescription: "List of environments",
										ElementType:         types.StringType,
										Required:            true,
									},
								},
							},
							"resource_type": schema.SingleNestedAttribute{
								MarkdownDescription: "Resource type condition",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"operator": schema.StringAttribute{
										MarkdownDescription: "Operator: 'IN' or 'NOT_IN'",
										Required:            true,
									},
									"resource_types": schema.ListAttribute{
										MarkdownDescription: "List of resource types",
										ElementType:         types.StringType,
										Required:            true,
									},
								},
							},
							"tag_key_values": schema.SingleNestedAttribute{
								MarkdownDescription: "Tag key-value pairs condition",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"operator": schema.StringAttribute{
										MarkdownDescription: "Operator: 'IN' or 'NOT_IN'",
										Required:            true,
									},
									"tag_key_values": schema.ListNestedAttribute{
										MarkdownDescription: "List of tag key-value pairs to match",
										Required:            true,
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"key": schema.StringAttribute{
													MarkdownDescription: "Tag key",
													Required:            true,
												},
												"value": schema.StringAttribute{
													MarkdownDescription: "Tag value",
													Required:            true,
												},
											},
										},
									},
								},
							},
							"tag_keys": schema.SingleNestedAttribute{
								MarkdownDescription: "Tag keys condition",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"operator": schema.StringAttribute{
										MarkdownDescription: "Operator: 'IN' or 'NOT_IN'",
										Required:            true,
									},
									"tag_keys": schema.ListAttribute{
										MarkdownDescription: "List of tag keys to match",
										ElementType:         types.StringType,
										Required:            true,
									},
								},
							},
							"group": schema.SingleNestedAttribute{
								MarkdownDescription: "Group condition with logical operator and operands. Operands may nest further groups (AND/OR) up to 3 levels deep, matching the console resource selector.",
								Optional:            true,
								Attributes: map[string]schema.Attribute{
									"operator": schema.StringAttribute{
										MarkdownDescription: "Logical operator: 'AND' or 'OR'",
										Required:            true,
									},
									"operands": schema.ListNestedAttribute{
										MarkdownDescription: "List of conditions. Each operand may be a leaf condition or a nested group (AND/OR), matching the console resource selector.",
										Required:            true,
										NestedObject: schema.NestedAttributeObject{
											Attributes: backupPolicyOperandAttributes(backupPolicyMaxNestedGroupDepth),
										},
									},
								},
							},
						},
					},
				},
			},
			"backup_plan": schema.SingleNestedAttribute{
				MarkdownDescription: "Backup plan configuration",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"backup_policy_type": schema.StringAttribute{
						MarkdownDescription: "Backup policy type: 'STANDARD', 'HIGH_FREQUENCY', 'PITR', 'AWS_NATIVE_PITR', 'AWS_NATIVE_STANDARD', or 'GOOGLE_WORKSPACE'",
						Required:            true,
					},
					"standard_plan": schema.SingleNestedAttribute{
						MarkdownDescription: "Standard backup plan configuration",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"resource_types": schema.ListAttribute{
								MarkdownDescription: "Resource types this standard plan is scoped to (for example 'AWS_RDS'; validated against the SDK resource type enum). The scope selects the per-resource-type minimum retention that applies to the schedules. When omitted, the existing scope is kept on update and the policy is unrestricted on create; an explicit empty list clears the scope.",
								Optional:            true,
								Computed:            true,
								ElementType:         types.StringType,
								PlanModifiers:       []planmodifier.List{listplanmodifier.UseStateForUnknown()},
								Validators:          []validator.List{resourceTypeListValidator{}},
							},
							"schedule_timezone": schema.StringAttribute{
								MarkdownDescription: "Time zone applied to every schedule window on this policy (mirrors the console's \"Schedules are in\" setting): 'UTC' runs windows at a fixed UTC hour; 'RESOURCE' runs them at the same local hour in each resource's own region time zone. Defaults to 'UTC' when omitted.",
								Optional:            true,
								Validators:          []validator.String{scheduleTimezoneValidator{}},
							},
							"vault_storage_tier": vaultStorageTierAttribute(
								" On a policy with no resource_types, 'COLD' and 'FROM_SOURCE_STORAGE_CLASS' scope it to 'AWS_S3'.",
							),
							"backup_schedules": schema.ListNestedAttribute{
								MarkdownDescription: "List of backup schedules",
								Required:            true,
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"vault_id": schema.StringAttribute{
											MarkdownDescription: "Vault ID",
											Required:            true,
										},
										"retention_days": schema.Int64Attribute{
											MarkdownDescription: "Retention days",
											Required:            true,
										},
										"schedule_config": scheduleConfigAttribute(
											"Interval in minutes. Either this or interval_hours must be specified (not both). For STANDARD policies, must be divisible by 60",
											"Interval in hours. Either this or interval_minutes must be specified (not both). More convenient for STANDARD policies",
										),
									},
								},
							},
						},
					},
					"high_frequency_plan": schema.SingleNestedAttribute{
						MarkdownDescription: "High frequency backup plan configuration",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"resource_types": schema.ListAttribute{
								MarkdownDescription: "List of resource types for high frequency backups",
								ElementType:         types.StringType,
								Required:            true,
							},
							"vault_storage_tier": vaultStorageTierAttribute(""),
							"backup_schedules": schema.ListNestedAttribute{
								MarkdownDescription: "List of backup schedules",
								Required:            true,
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"vault_id": schema.StringAttribute{
											MarkdownDescription: "Vault ID",
											Required:            true,
										},
										"retention_days": schema.Int64Attribute{
											MarkdownDescription: "Retention days",
											Required:            true,
										},
										"schedule_config": schema.SingleNestedAttribute{
											MarkdownDescription: "Schedule configuration",
											Required:            true,
											Attributes: map[string]schema.Attribute{
												"frequency": schema.StringAttribute{
													MarkdownDescription: "Frequency: 'INTERVAL'",
													Required:            true,
												},
												"interval_config": schema.SingleNestedAttribute{
													MarkdownDescription: "Interval configuration. Specify either interval_minutes OR interval_hours (not both)",
													Required:            true,
													Attributes: map[string]schema.Attribute{
														"interval_minutes": schema.Int64Attribute{
															MarkdownDescription: "Interval in minutes for high frequency backups. Either this or interval_hours must be specified (not both)",
															Optional:            true,
														},
														"interval_hours": schema.Int64Attribute{
															MarkdownDescription: "Interval in hours for high frequency backups. Either this or interval_minutes must be specified (not both). Will be converted to minutes",
															Optional:            true,
														},
														"start_window_minutes": schema.Int64Attribute{
															MarkdownDescription: "Start window in minutes",
															Optional:            true,
														},
													},
												},
											},
										},
									},
								},
							},
						},
					},
					"aws_native_pitr_plan": schema.SingleNestedAttribute{
						MarkdownDescription: "AWS native PITR (Point-in-Time Recovery) backup plan for RDS/Aurora continuous backups",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"retention_days": schema.Int64Attribute{
								MarkdownDescription: "Number of days to retain continuous backups using AWS Backup. AWS allows 1-35 days for RDS/Aurora continuous backups",
								Required:            true,
							},
							"resource_type": schema.StringAttribute{
								MarkdownDescription: "Resource type for PITR backup, e.g. 'AWS_RDS'",
								Required:            true,
							},
						},
					},
					"aws_native_standard_plan": schema.SingleNestedAttribute{
						MarkdownDescription: "AWS native standard backup plan, storing snapshots in the AWS source account instead of an Eon vault (mirrors the console's \"Store snapshots in: AWS source account\" destination). Required when backup_policy_type is 'AWS_NATIVE_STANDARD', which is the only way to back up EFS and FSx, whose native backups cannot leave the source account",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"backup_schedules": schema.ListNestedAttribute{
								MarkdownDescription: "List of backup schedules",
								Required:            true,
								NestedObject: schema.NestedAttributeObject{
									Attributes: map[string]schema.Attribute{
										"target_region": schema.StringAttribute{
											MarkdownDescription: "AWS region the backups are copied to, e.g. 'us-east-1'. Omit to keep each backup in its resource's own region",
											Optional:            true,
										},
										"retention_days": schema.Int64Attribute{
											MarkdownDescription: "Retention days. Minimum 1 for DAILY and INTERVAL, 14 for WEEKLY, 60 for MONTHLY, 730 for ANNUALLY; maximum 36500, the AWS Backup ceiling",
											Required:            true,
										},
										"schedule_config": scheduleConfigAttribute(
											"Interval in minutes. Either this or interval_hours must be specified (not both). Must be divisible by 60",
											"Interval in hours. Either this or interval_minutes must be specified (not both)",
										),
									},
									Validators: []validator.Object{awsNativeStandardScheduleValidator{}},
								},
							},
						},
					},
					"google_workspace_plan": schema.SingleNestedAttribute{
						MarkdownDescription: "Google Workspace backup plan. Required when backup_policy_type is 'GOOGLE_WORKSPACE'. Backups run on a fixed daily cadence into the given vault, so only the vault and retention are configurable. Select the workspace with resource_selection_mode 'NONE' and its resource ID in resource_inclusion_override",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"vault_id": schema.StringAttribute{
								MarkdownDescription: "ID of the vault the Google Workspace backups are written to. Must be a GCP vault",
								Required:            true,
							},
							"retention_days": schema.Int64Attribute{
								MarkdownDescription: "Number of days to retain each backup. Minimum 1",
								Required:            true,
							},
						},
						Validators: []validator.Object{googleWorkspacePlanValidator{}},
					},
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Time at which Terraform created this policy. Eon does not report policy timestamps, so this records the local apply time and is not refreshed afterwards",
				Computed:            true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Time at which Terraform last applied a change to this policy. Eon does not report policy timestamps, so this records the local apply time and is not refreshed afterwards",
				Computed:            true,
			},
		},
	}
}

func (r *BackupPolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*client.EonClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected *client.EonClient, got: %T", req.ProviderData))
		return
	}

	r.client = client
}

func (r *BackupPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data BackupPolicyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceSelectorAttrs, err := objectAttributes(data.ResourceSelector, "resource_selector")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Resource Selector", err.Error())
		return
	}

	resourceSelectionMode, err := stringAttr(resourceSelectorAttrs, "resource_selector", "resource_selection_mode")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Resource Selector", err.Error())
		return
	}

	resourceSelector := externalEonSdkAPI.NewBackupPolicyResourceSelector(
		externalEonSdkAPI.ResourceSelectorMode(resourceSelectionMode.ValueString()),
	)

	if expressionObj, exists := resourceSelectorAttrs["expression"]; exists && !expressionObj.IsNull() {
		var resourceSelectorModel ResourceSelectorModel
		diags := data.ResourceSelector.As(ctx, &resourceSelectorModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		expression, err := createBackupPolicyExpression(ctx, &resourceSelectorModel)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Conditional Expression", fmt.Sprintf("Failed to create conditional expression: %s", err))
			return
		}
		resourceSelector.SetExpression(*expression)
	}

	if inclusionOverrideObj, exists := resourceSelectorAttrs["resource_inclusion_override"]; exists && !inclusionOverrideObj.IsNull() {
		var inclusionOverride []string
		diags := inclusionOverrideObj.(types.List).ElementsAs(ctx, &inclusionOverride, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		resourceSelector.SetResourceInclusionOverride(inclusionOverride)
	}

	if exclusionOverrideObj, exists := resourceSelectorAttrs["resource_exclusion_override"]; exists && !exclusionOverrideObj.IsNull() {
		var exclusionOverride []string
		diags := exclusionOverrideObj.(types.List).ElementsAs(ctx, &exclusionOverride, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		resourceSelector.SetResourceExclusionOverride(exclusionOverride)
	}

	backupPlanAttrs, err := objectAttributes(data.BackupPlan, "backup_plan")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Backup Plan", err.Error())
		return
	}

	backupPolicyType, err := stringAttr(backupPlanAttrs, "backup_plan", "backup_policy_type")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Backup Plan", err.Error())
		return
	}

	backupPlan := externalEonSdkAPI.NewBackupPolicyPlan(
		externalEonSdkAPI.BackupPolicyType(backupPolicyType.ValueString()),
	)

	var diags diag.Diagnostics
	switch backupPolicyType.ValueString() {
	case "STANDARD", "PITR":
		standardPlanObj, err := requiredPlanObject(backupPlanAttrs, "standard_plan", backupPolicyType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing Standard Plan", err.Error())
			return
		}
		var standardPlanModel StandardPlanModel
		diags = standardPlanObj.As(ctx, &standardPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var backupSchedules []externalEonSdkAPI.StandardBackupSchedules
		var schedules []BackupScheduleModel
		diags = standardPlanModel.BackupSchedules.ElementsAs(ctx, &schedules, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		for _, schedule := range schedules {
			scheduleConfig, err := createStandardScheduleConfig(&schedule)
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Schedule Configuration",
					fmt.Sprintf("Failed to create schedule configuration for %s policy: %s", backupPolicyType.ValueString(), err),
				)
				return
			}

			retentionDays, err := SafeInt32Conversion(schedule.RetentionDays.ValueInt64())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Retention Days",
					fmt.Sprintf("Failed to validate retention days: %s", err),
				)
				return
			}

			backupSchedule := externalEonSdkAPI.NewStandardBackupSchedules(
				schedule.VaultId.ValueString(),
				*scheduleConfig,
				retentionDays,
			)
			backupSchedules = append(backupSchedules, *backupSchedule)
		}

		standardPlan := externalEonSdkAPI.NewStandardBackupPolicyPlan(backupSchedules)
		applyScheduleTimezone(standardPlan, standardPlanModel.ScheduleTimezone)
		if tier, ok := vaultStorageTier(standardPlanModel.VaultStorageTier); ok {
			standardPlan.SetVaultStorageTier(tier)
		}
		resourceTypes, rtDiags := standardPlanResourceTypes(ctx, standardPlanModel.ResourceTypes)
		if rtDiags.HasError() {
			resp.Diagnostics.Append(rtDiags...)
			return
		}
		if resourceTypes != nil {
			standardPlan.SetResourceTypes(resourceTypes)
		}
		backupPlan.SetStandardPlan(*standardPlan)

	case "HIGH_FREQUENCY":
		highFrequencyPlanObj, err := requiredPlanObject(backupPlanAttrs, "high_frequency_plan", backupPolicyType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing High Frequency Plan", err.Error())
			return
		}
		var highFrequencyPlanModel HighFrequencyPlanModel
		diags = highFrequencyPlanObj.As(ctx, &highFrequencyPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var resourceTypeStrings []string
		diags = highFrequencyPlanModel.ResourceTypes.ElementsAs(ctx, &resourceTypeStrings, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var resourceTypes []externalEonSdkAPI.HighFrequencyBackupResourceType
		for _, resourceTypeStr := range resourceTypeStrings {
			resourceType := externalEonSdkAPI.NewHighFrequencyBackupResourceType()
			sdkResourceType := externalEonSdkAPI.ResourceType(resourceTypeStr)
			resourceType.SetResourceType(sdkResourceType)
			resourceTypes = append(resourceTypes, *resourceType)
		}

		var backupSchedules []externalEonSdkAPI.HighFrequencyBackupSchedules
		var schedules []BackupScheduleModel
		diags = highFrequencyPlanModel.BackupSchedules.ElementsAs(ctx, &schedules, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		for _, schedule := range schedules {
			scheduleConfig, err := createHighFrequencyScheduleConfig(&schedule)
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Schedule Configuration",
					fmt.Sprintf("Failed to create high frequency schedule configuration: %s", err),
				)
				return
			}

			retentionDays, err := SafeInt32Conversion(schedule.RetentionDays.ValueInt64())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Retention Days",
					fmt.Sprintf("Failed to validate retention days: %s", err),
				)
				return
			}

			backupSchedule := externalEonSdkAPI.NewHighFrequencyBackupSchedules(
				schedule.VaultId.ValueString(),
				*scheduleConfig,
				retentionDays,
			)
			backupSchedules = append(backupSchedules, *backupSchedule)
		}

		highFrequencyPlan := externalEonSdkAPI.NewHighFrequencyBackupPolicyPlan(
			resourceTypes,
			backupSchedules,
		)
		if tier, ok := vaultStorageTier(highFrequencyPlanModel.VaultStorageTier); ok {
			highFrequencyPlan.SetVaultStorageTier(tier)
		}
		backupPlan.SetHighFrequencyPlan(*highFrequencyPlan)

	case "AWS_NATIVE_PITR":
		awsNativePitrPlanObj, ok := backupPlanAttrs["aws_native_pitr_plan"].(types.Object)
		if !ok || awsNativePitrPlanObj.IsNull() || awsNativePitrPlanObj.IsUnknown() {
			resp.Diagnostics.AddError(
				"Missing AWS Native PITR Plan",
				"The 'aws_native_pitr_plan' attribute is required when backup_policy_type is 'AWS_NATIVE_PITR'.",
			)
			return
		}
		var awsNativePitrPlanModel AwsNativePitrPlanModel
		diags = awsNativePitrPlanObj.As(ctx, &awsNativePitrPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		retentionDays, err := SafeInt32Conversion(awsNativePitrPlanModel.RetentionDays.ValueInt64())
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid Retention Days",
				fmt.Sprintf("Failed to validate retention days: %s", err),
			)
			return
		}

		resourceType := externalEonSdkAPI.NewAwsNativePitrBackupResourceType()
		resourceType.SetResourceType(externalEonSdkAPI.ResourceType(awsNativePitrPlanModel.ResourceType.ValueString()))

		awsNativePitrPlan := externalEonSdkAPI.NewAwsNativePitrBackupPolicyPlan(retentionDays, *resourceType)
		backupPlan.SetAwsNativePitrPlan(*awsNativePitrPlan)

	case "AWS_NATIVE_STANDARD":
		awsNativeStandardPlan, planDiags := buildAwsNativeStandardPlan(ctx, backupPlanAttrs)
		resp.Diagnostics.Append(planDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		backupPlan.SetAwsNativeStandardPlan(*awsNativeStandardPlan)

	case "GOOGLE_WORKSPACE":
		googleWorkspacePlan, planDiags := buildGoogleWorkspacePlan(ctx, backupPlanAttrs)
		resp.Diagnostics.Append(planDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		backupPlan.SetGoogleWorkspacePlan(*googleWorkspacePlan)

	default:
		resp.Diagnostics.AddError(
			"Unsupported Backup Policy Type",
			fmt.Sprintf("Backup policy type '%s' is not supported. Supported types: %s.",
				backupPolicyType.ValueString(), supportedBackupPolicyTypes),
		)
		return
	}

	createReq := externalEonSdkAPI.NewCreateBackupPolicyRequest(
		data.Name.ValueString(),
		*resourceSelector,
		*backupPlan,
	)

	if !data.Enabled.IsNull() {
		enabled := data.Enabled.ValueBool()
		createReq.SetEnabled(enabled)
	}

	tags, labels, diags := configuredMetadata(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if len(tags) > 0 {
		createReq.SetTags(tags)
	} else if len(labels) > 0 {
		createReq.SetLabels(labels)
	}

	tflog.Debug(ctx, "Creating backup policy", map[string]interface{}{
		"name":    data.Name.ValueString(),
		"enabled": data.Enabled.ValueBool(),
	})

	policy, err := r.client.CreateBackupPolicy(ctx, *createReq)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to create backup policy: %s", err))
		return
	}

	resp.Diagnostics.Append(r.resolveUnknownBackupPlanValues(ctx, policy.BackupPlan, &data.BackupPlan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.Id = types.StringValue(policy.Id)
	data.Name = types.StringValue(policy.Name)
	data.Labels = labelsToState(policy.GetLabels(), data.Labels)
	data.Tags = tagsToState(policy.GetTags(), data.Tags)
	data.Enabled = types.BoolValue(policy.Enabled)
	data.CreatedAt = types.StringValue(time.Now().Format(time.RFC3339))
	data.UpdatedAt = types.StringValue(time.Now().Format(time.RFC3339))

	tflog.Debug(ctx, "Backup policy created", map[string]interface{}{
		"id":   data.Id.ValueString(),
		"name": data.Name.ValueString(),
	})

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *BackupPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data BackupPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.GetBackupPolicy(ctx, data.Id.ValueString())
	if err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			tflog.Warn(ctx, "Backup policy not found, removing from state", map[string]interface{}{
				"id": data.Id.ValueString(),
			})
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read backup policy: %s", err))
		return
	}

	schemaType, ok := r.schemaObjectType(ctx)
	if !ok {
		resp.Diagnostics.AddError("Backup Policy Refresh Failed", "The backup policy schema is not an object type")
		return
	}

	resp.Diagnostics.Append(flattenBackupPolicy(ctx, policy, schemaType, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// ModifyPlan marks updated_at unknown whenever the plan changes the policy, and created_at too when it
// is null (an imported policy), since Update sets both. Terraform marks computed attributes unknown only
// when the configuration changes, so a change that comes from a plan modifier alone (such as removing
// tags from the configuration, which plans tags and labels as null) would otherwise keep the old values
// in the plan and fail with an inconsistent result after apply.
func (r *BackupPolicyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || resp.Plan.Raw.IsNull() || resp.Plan.Raw.Equal(req.State.Raw) {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("updated_at"), types.StringUnknown())...)

	var createdAt types.String
	resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, path.Root("created_at"), &createdAt)...)
	if createdAt.IsNull() {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("created_at"), types.StringUnknown())...)
	}

	resp.Diagnostics.Append(planS3ScopeForS3OnlyTier(ctx, req.Config, &resp.Plan)...)
}

// planS3ScopeForS3OnlyTier leaves standard_plan.resource_types unknown when an unscoped STANDARD policy
// moves to an S3-only tier: Eon then scopes the policy to AWS_S3, so the empty list UseStateForUnknown
// copies from state would fail the apply as an inconsistent result. A tier not yet known at plan time
// counts too, because the final plan made once it resolves may not turn a known scope unknown.
func planS3ScopeForS3OnlyTier(ctx context.Context, config tfsdk.Config, plan *tfsdk.Plan) diag.Diagnostics {
	var diags diag.Diagnostics
	standardPlanPath := path.Root("backup_plan").AtName("standard_plan")

	var policyType types.String
	diags.Append(plan.GetAttribute(ctx, path.Root("backup_plan").AtName("backup_policy_type"), &policyType)...)
	var tier types.String
	diags.Append(plan.GetAttribute(ctx, standardPlanPath.AtName("vault_storage_tier"), &tier)...)
	var configured types.List
	diags.Append(config.GetAttribute(ctx, standardPlanPath.AtName("resource_types"), &configured)...)
	var planned types.List
	diags.Append(plan.GetAttribute(ctx, standardPlanPath.AtName("resource_types"), &planned)...)
	if diags.HasError() {
		return diags
	}

	mayBeS3OnlyTier := tier.IsUnknown() ||
		tier.ValueString() == string(externalEonSdkAPI.VAULT_STORAGE_TIER_COLD) ||
		tier.ValueString() == string(externalEonSdkAPI.VAULT_STORAGE_TIER_FROM_SOURCE_STORAGE_CLASS)
	if policyType.ValueString() != "STANDARD" || !mayBeS3OnlyTier || !configured.IsNull() ||
		planned.IsNull() || planned.IsUnknown() || len(planned.Elements()) > 0 {
		return diags
	}

	diags.Append(plan.SetAttribute(ctx, standardPlanPath.AtName("resource_types"), types.ListUnknown(types.StringType))...)
	return diags
}

// resolveUnknownBackupPlanValues replaces the backup plan values the plan left for the provider to compute
// (such as the vault storage tier and the standard plan's resource scope) with what Eon saved, since state
// may not hold unknown values after apply. Known values keep their planned form, for example
// interval_hours rather than the minutes Eon reports.
func (r *BackupPolicyResource) resolveUnknownBackupPlanValues(
	ctx context.Context,
	saved externalEonSdkAPI.BackupPolicyPlan,
	planned *types.Object,
) diag.Diagnostics {
	var diags diag.Diagnostics

	schemaType, ok := r.schemaObjectType(ctx)
	if !ok {
		diags.AddError("Backup Policy Apply Failed", "Cannot read the backup policy schema")
		return diags
	}
	planType, typeDiags := nestedObjectType(schemaType, "backup_plan")
	diags.Append(typeDiags...)
	if diags.HasError() {
		return diags
	}

	savedPlan, flattenDiags := flattenBackupPlan(ctx, planType, saved, *planned)
	diags.Append(flattenDiags...)
	if diags.HasError() {
		return diags
	}

	resolved, resolveDiags := fillUnknownValues(ctx, *planned, savedPlan)
	diags.Append(resolveDiags...)
	if diags.HasError() {
		return diags
	}
	resolvedPlan, ok := resolved.(types.Object)
	if !ok {
		diags.AddError("Backup Policy Apply Failed", fmt.Sprintf("Resolved backup_plan is %T, expected an object", resolved))
		return diags
	}
	*planned = resolvedPlan
	return diags
}

// schemaObjectType exposes the resource schema as an object type so the refresh path can read the
// shape of each nested attribute from the schema rather than restating it.
func (r *BackupPolicyResource) schemaObjectType(ctx context.Context) (types.ObjectType, bool) {
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	objectType, ok := schemaResp.Schema.Type().(types.ObjectType)
	return objectType, ok
}

func (r *BackupPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan BackupPolicyResourceModel
	var state BackupPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceSelectorAttrs, err := objectAttributes(plan.ResourceSelector, "resource_selector")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Resource Selector", err.Error())
		return
	}

	resourceSelectionMode, err := stringAttr(resourceSelectorAttrs, "resource_selector", "resource_selection_mode")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Resource Selector", err.Error())
		return
	}

	resourceSelector := externalEonSdkAPI.NewBackupPolicyResourceSelector(
		externalEonSdkAPI.ResourceSelectorMode(resourceSelectionMode.ValueString()),
	)

	if expressionObj, exists := resourceSelectorAttrs["expression"]; exists && !expressionObj.IsNull() {
		var resourceSelectorModel ResourceSelectorModel
		diags := plan.ResourceSelector.As(ctx, &resourceSelectorModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		expression, err := createBackupPolicyExpression(ctx, &resourceSelectorModel)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Conditional Expression", fmt.Sprintf("Failed to create conditional expression: %s", err))
			return
		}
		resourceSelector.SetExpression(*expression)
	}

	if inclusionOverrideObj, exists := resourceSelectorAttrs["resource_inclusion_override"]; exists && !inclusionOverrideObj.IsNull() {
		var inclusionOverride []string
		diags := inclusionOverrideObj.(types.List).ElementsAs(ctx, &inclusionOverride, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		resourceSelector.SetResourceInclusionOverride(inclusionOverride)
	}

	if exclusionOverrideObj, exists := resourceSelectorAttrs["resource_exclusion_override"]; exists && !exclusionOverrideObj.IsNull() {
		var exclusionOverride []string
		diags := exclusionOverrideObj.(types.List).ElementsAs(ctx, &exclusionOverride, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}
		resourceSelector.SetResourceExclusionOverride(exclusionOverride)
	}

	backupPlanAttrs, err := objectAttributes(plan.BackupPlan, "backup_plan")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Backup Plan", err.Error())
		return
	}

	backupPolicyType, err := stringAttr(backupPlanAttrs, "backup_plan", "backup_policy_type")
	if err != nil {
		resp.Diagnostics.AddError("Invalid Backup Plan", err.Error())
		return
	}

	backupPlan := externalEonSdkAPI.NewBackupPolicyPlan(
		externalEonSdkAPI.BackupPolicyType(backupPolicyType.ValueString()),
	)

	switch backupPolicyType.ValueString() {
	case "STANDARD", "PITR":
		standardPlanObj, err := requiredPlanObject(backupPlanAttrs, "standard_plan", backupPolicyType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing Standard Plan", err.Error())
			return
		}
		var standardPlanModel StandardPlanModel
		diags := standardPlanObj.As(ctx, &standardPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var backupSchedules []externalEonSdkAPI.StandardBackupSchedules
		var schedules []BackupScheduleModel
		diags = standardPlanModel.BackupSchedules.ElementsAs(ctx, &schedules, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		for _, schedule := range schedules {
			scheduleConfig, err := createStandardScheduleConfig(&schedule)
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Schedule Configuration",
					fmt.Sprintf("Failed to create schedule configuration: %s", err),
				)
				return
			}

			retentionDays, err := SafeInt32Conversion(schedule.RetentionDays.ValueInt64())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Retention Days",
					fmt.Sprintf("Failed to validate retention days: %s", err),
				)
				return
			}

			backupSchedule := externalEonSdkAPI.NewStandardBackupSchedules(
				schedule.VaultId.ValueString(),
				*scheduleConfig,
				retentionDays,
			)
			backupSchedules = append(backupSchedules, *backupSchedule)
		}

		standardPlan := externalEonSdkAPI.NewStandardBackupPolicyPlan(backupSchedules)
		applyScheduleTimezone(standardPlan, standardPlanModel.ScheduleTimezone)
		if tier, ok := vaultStorageTier(standardPlanModel.VaultStorageTier); ok {
			standardPlan.SetVaultStorageTier(tier)
		}
		resourceTypes, rtDiags := standardPlanResourceTypes(ctx, standardPlanModel.ResourceTypes)
		if rtDiags.HasError() {
			resp.Diagnostics.Append(rtDiags...)
			return
		}
		if resourceTypes != nil {
			standardPlan.SetResourceTypes(resourceTypes)
		}
		backupPlan.SetStandardPlan(*standardPlan)

	case "HIGH_FREQUENCY":
		highFrequencyPlanObj, err := requiredPlanObject(backupPlanAttrs, "high_frequency_plan", backupPolicyType.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Missing High Frequency Plan", err.Error())
			return
		}
		var highFrequencyPlanModel HighFrequencyPlanModel
		diags := highFrequencyPlanObj.As(ctx, &highFrequencyPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var resourceTypeStrings []string
		diags = highFrequencyPlanModel.ResourceTypes.ElementsAs(ctx, &resourceTypeStrings, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		var resourceTypes []externalEonSdkAPI.HighFrequencyBackupResourceType
		for _, resourceTypeStr := range resourceTypeStrings {
			resourceType := externalEonSdkAPI.NewHighFrequencyBackupResourceType()
			sdkResourceType := externalEonSdkAPI.ResourceType(resourceTypeStr)
			resourceType.SetResourceType(sdkResourceType)
			resourceTypes = append(resourceTypes, *resourceType)
		}

		var backupSchedules []externalEonSdkAPI.HighFrequencyBackupSchedules
		var schedules []BackupScheduleModel
		diags = highFrequencyPlanModel.BackupSchedules.ElementsAs(ctx, &schedules, false)
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		for _, schedule := range schedules {
			scheduleConfig, err := createHighFrequencyScheduleConfig(&schedule)
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Schedule Configuration",
					fmt.Sprintf("Failed to create high frequency schedule configuration: %s", err),
				)
				return
			}

			retentionDays, err := SafeInt32Conversion(schedule.RetentionDays.ValueInt64())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Retention Days",
					fmt.Sprintf("Failed to validate retention days: %s", err),
				)
				return
			}

			backupSchedule := externalEonSdkAPI.NewHighFrequencyBackupSchedules(
				schedule.VaultId.ValueString(),
				*scheduleConfig,
				retentionDays,
			)
			backupSchedules = append(backupSchedules, *backupSchedule)
		}

		highFrequencyPlan := externalEonSdkAPI.NewHighFrequencyBackupPolicyPlan(
			resourceTypes,
			backupSchedules,
		)
		if tier, ok := vaultStorageTier(highFrequencyPlanModel.VaultStorageTier); ok {
			highFrequencyPlan.SetVaultStorageTier(tier)
		}
		backupPlan.SetHighFrequencyPlan(*highFrequencyPlan)

	case "AWS_NATIVE_PITR":
		awsNativePitrPlanObj, ok := backupPlanAttrs["aws_native_pitr_plan"].(types.Object)
		if !ok || awsNativePitrPlanObj.IsNull() || awsNativePitrPlanObj.IsUnknown() {
			resp.Diagnostics.AddError(
				"Missing AWS Native PITR Plan",
				"The 'aws_native_pitr_plan' attribute is required when backup_policy_type is 'AWS_NATIVE_PITR'.",
			)
			return
		}
		var awsNativePitrPlanModel AwsNativePitrPlanModel
		diags := awsNativePitrPlanObj.As(ctx, &awsNativePitrPlanModel, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			resp.Diagnostics.Append(diags...)
			return
		}

		retentionDays, err := SafeInt32Conversion(awsNativePitrPlanModel.RetentionDays.ValueInt64())
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid Retention Days",
				fmt.Sprintf("Failed to validate retention days: %s", err),
			)
			return
		}

		resourceType := externalEonSdkAPI.NewAwsNativePitrBackupResourceType()
		resourceType.SetResourceType(externalEonSdkAPI.ResourceType(awsNativePitrPlanModel.ResourceType.ValueString()))

		awsNativePitrPlan := externalEonSdkAPI.NewAwsNativePitrBackupPolicyPlan(retentionDays, *resourceType)
		backupPlan.SetAwsNativePitrPlan(*awsNativePitrPlan)

	case "AWS_NATIVE_STANDARD":
		awsNativeStandardPlan, planDiags := buildAwsNativeStandardPlan(ctx, backupPlanAttrs)
		resp.Diagnostics.Append(planDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		backupPlan.SetAwsNativeStandardPlan(*awsNativeStandardPlan)

	case "GOOGLE_WORKSPACE":
		googleWorkspacePlan, planDiags := buildGoogleWorkspacePlan(ctx, backupPlanAttrs)
		resp.Diagnostics.Append(planDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		backupPlan.SetGoogleWorkspacePlan(*googleWorkspacePlan)

	default:
		resp.Diagnostics.AddError(
			"Unsupported Backup Policy Type",
			fmt.Sprintf("Backup policy type '%s' is not supported. Supported types: %s.",
				backupPolicyType.ValueString(), supportedBackupPolicyTypes),
		)
		return
	}

	updateReq := externalEonSdkAPI.NewUpdateBackupPolicyRequest(
		plan.Name.ValueString(),
		*resourceSelector,
		*backupPlan,
	)

	if !plan.Enabled.IsNull() {
		enabled := plan.Enabled.ValueBool()
		updateReq.SetEnabled(enabled)
	}

	// updateBackupPolicy is a strict PUT: omitting tags and labels clears the tags. Tags are always sent
	// unless the deprecated labels are configured, so the result matches the plan.
	tags, labels, diags := plannedMetadata(ctx, req.Config, plan.Tags, plan.Labels)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if tags != nil {
		updateReq.SetTags(tags)
	} else {
		updateReq.SetLabels(labels)
	}

	tflog.Debug(ctx, "Updating backup policy", map[string]interface{}{
		"name":    plan.Name.ValueString(),
		"enabled": plan.Enabled.ValueBool(),
	})

	updatedPolicy, err := r.client.UpdateBackupPolicy(ctx, state.Id.ValueString(), *updateReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating backup policy",
			"Could not update backup policy, unexpected error: "+err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(r.resolveUnknownBackupPlanValues(ctx, updatedPolicy.BackupPlan, &plan.BackupPlan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.Id = types.StringValue(updatedPolicy.Id)
	plan.Name = types.StringValue(updatedPolicy.Name)
	plan.Labels = labelsToState(updatedPolicy.GetLabels(), plan.Labels)
	plan.Tags = tagsToState(updatedPolicy.GetTags(), plan.Tags)
	plan.Enabled = types.BoolValue(updatedPolicy.Enabled)
	plan.CreatedAt = state.CreatedAt
	if plan.CreatedAt.IsNull() || plan.CreatedAt.IsUnknown() {
		plan.CreatedAt = types.StringValue(time.Now().Format(time.RFC3339))
	}
	plan.UpdatedAt = types.StringValue(time.Now().Format(time.RFC3339))

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BackupPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data BackupPolicyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteBackupPolicy(ctx, data.Id.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to delete backup policy: %s", err))
		return
	}
}

func (r *BackupPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func createDailyConfigFromModel(data *DailyConfigModel) (*externalEonSdkAPI.DailyConfig, error) {
	dailyConfig := externalEonSdkAPI.NewDailyConfigWithDefaults()

	if !data.TimeOfDayHour.IsNull() && !data.TimeOfDayMinutes.IsNull() {
		hour, err := SafeInt32Conversion(data.TimeOfDayHour.ValueInt64())
		if err != nil {
			return nil, err
		}

		minutes, err := SafeInt32Conversion(data.TimeOfDayMinutes.ValueInt64())
		if err != nil {
			return nil, err
		}

		timeOfDay := externalEonSdkAPI.NewTimeOfDay(hour, minutes)
		dailyConfig.SetTimeOfDay(*timeOfDay)
	}

	if !data.StartWindowMinutes.IsNull() {
		value, err := SafeInt32Conversion(data.StartWindowMinutes.ValueInt64())
		if err != nil {
			return nil, err
		}
		dailyConfig.SetStartWindowMinutes(value)
	}

	return dailyConfig, nil
}

// scheduleConfigAttribute builds the frequency configuration shared by the vault-backed standard
// schedules and the AWS source-account schedules, which differ only in the intervals they accept.
func scheduleConfigAttribute(intervalMinutesDescription, intervalHoursDescription string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "Schedule configuration",
		Required:            true,
		Attributes: map[string]schema.Attribute{
			"frequency": schema.StringAttribute{
				MarkdownDescription: "Frequency: 'DAILY', 'WEEKLY', 'MONTHLY', 'ANNUALLY', 'INTERVAL'",
				Required:            true,
			},
			"daily_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Daily configuration",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"time_of_day_hour": schema.Int64Attribute{
						MarkdownDescription: "Hour of day (0-23)",
						Optional:            true,
					},
					"time_of_day_minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes of hour (0-59)",
						Optional:            true,
					},
					"start_window_minutes": schema.Int64Attribute{
						MarkdownDescription: "Start window in minutes",
						Optional:            true,
					},
				},
			},
			"weekly_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Weekly configuration",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"day_of_week": schema.StringAttribute{
						MarkdownDescription: "Day of week: 'MON', 'TUE', 'WED', 'THU', 'FRI', 'SAT', 'SUN'",
						Required:            true,
					},
					"time_of_day_hour": schema.Int64Attribute{
						MarkdownDescription: "Hour of day (0-23)",
						Optional:            true,
					},
					"time_of_day_minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes of hour (0-59)",
						Optional:            true,
					},
					"start_window_minutes": schema.Int64Attribute{
						MarkdownDescription: "Start window in minutes",
						Optional:            true,
					},
				},
			},
			"monthly_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Monthly configuration",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"day_of_month": schema.Int64Attribute{
						MarkdownDescription: "Day of month (1-31)",
						Required:            true,
					},
					"time_of_day_hour": schema.Int64Attribute{
						MarkdownDescription: "Hour of day (0-23)",
						Optional:            true,
					},
					"time_of_day_minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes of hour (0-59)",
						Optional:            true,
					},
					"start_window_minutes": schema.Int64Attribute{
						MarkdownDescription: "Start window in minutes",
						Optional:            true,
					},
				},
			},
			"annually_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Annually configuration",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"month": schema.StringAttribute{
						MarkdownDescription: "Month: 'JANUARY', 'FEBRUARY', 'MARCH', 'APRIL', 'MAY', 'JUNE', 'JULY', 'AUGUST', 'SEPTEMBER', 'OCTOBER', 'NOVEMBER', 'DECEMBER'",
						Required:            true,
					},
					"day_of_month": schema.Int64Attribute{
						MarkdownDescription: "Day of month (1-31)",
						Required:            true,
					},
					"time_of_day_hour": schema.Int64Attribute{
						MarkdownDescription: "Hour of day (0-23)",
						Optional:            true,
					},
					"time_of_day_minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes of hour (0-59)",
						Optional:            true,
					},
					"start_window_minutes": schema.Int64Attribute{
						MarkdownDescription: "Start window in minutes",
						Optional:            true,
					},
				},
			},
			"interval_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Interval configuration. Specify either interval_minutes OR interval_hours (not both)",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"interval_minutes": schema.Int64Attribute{
						MarkdownDescription: intervalMinutesDescription,
						Optional:            true,
					},
					"interval_hours": schema.Int64Attribute{
						MarkdownDescription: intervalHoursDescription,
						Optional:            true,
					},
					"start_window_minutes": schema.Int64Attribute{
						MarkdownDescription: "Start window in minutes",
						Optional:            true,
					},
				},
			},
		},
	}
}

// awsNativeStandardScheduleValidator reports the interval and retention limits AWS Backup enforces
// while the practitioner is still looking at a plan, instead of letting the apply fail on the API.
type awsNativeStandardScheduleValidator struct{}

func (awsNativeStandardScheduleValidator) Description(_ context.Context) string {
	return fmt.Sprintf("interval must be one of %s hours and retention must respect the per-frequency minimum",
		intervalHoursList(awsNativeStandardIntervalHours))
}

func (v awsNativeStandardScheduleValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (awsNativeStandardScheduleValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	scheduleAttrs := req.ConfigValue.Attributes()
	scheduleConfig, ok := scheduleAttrs["schedule_config"].(types.Object)
	if !ok || scheduleConfig.IsNull() || scheduleConfig.IsUnknown() {
		return
	}

	configAttrs := scheduleConfig.Attributes()
	frequencyValue, ok := configAttrs["frequency"].(types.String)
	if !ok || frequencyValue.IsNull() || frequencyValue.IsUnknown() {
		return
	}
	frequency := frequencyValue.ValueString()

	if frequency == "INTERVAL" {
		validateAwsNativeStandardInterval(req.Path, configAttrs["interval_config"], resp)
	}

	retention, ok := scheduleAttrs["retention_days"].(types.Int64)
	if !ok || retention.IsNull() || retention.IsUnknown() {
		return
	}

	days := retention.ValueInt64()
	if minimum, known := awsNativeStandardMinRetentionDays[frequency]; known && days < minimum {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("retention_days"), "Invalid retention_days",
			fmt.Sprintf("AWS source-account %s backups require at least %d retention days, got %d", frequency, minimum, days))
	}
	if days > awsNativeStandardMaxRetentionDays {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("retention_days"), "Invalid retention_days",
			fmt.Sprintf("retention_days must not exceed %d, got %d", awsNativeStandardMaxRetentionDays, days))
	}
}

func validateAwsNativeStandardInterval(schedulePath path.Path, intervalValue attr.Value, resp *validator.ObjectResponse) {
	intervalConfig, ok := intervalValue.(types.Object)
	if !ok || intervalConfig.IsNull() || intervalConfig.IsUnknown() {
		return
	}
	intervalPath := schedulePath.AtName("schedule_config").AtName("interval_config")

	intervalAttrs := intervalConfig.Attributes()
	minutes, hasMinutes := knownInt64(intervalAttrs["interval_minutes"])
	hours, hasHours := knownInt64(intervalAttrs["interval_hours"])

	if hasMinutes && hasHours {
		resp.Diagnostics.AddAttributeError(intervalPath, "Conflicting interval",
			"Specify either interval_minutes or interval_hours, not both")
		return
	}

	if hasMinutes {
		if minutes%60 != 0 {
			resp.Diagnostics.AddAttributeError(intervalPath.AtName("interval_minutes"), "Invalid interval_minutes",
				fmt.Sprintf("interval_minutes must be divisible by 60, got %d", minutes))
			return
		}
		hours = minutes / 60
	} else if !hasHours {
		return
	}

	if !allowedInterval(hours, awsNativeStandardIntervalHours) {
		resp.Diagnostics.AddAttributeError(intervalPath, "Invalid interval",
			fmt.Sprintf("AWS source-account backup interval must be %s hours, got %d hours",
				intervalHoursList(awsNativeStandardIntervalHours), hours))
	}
}

func knownInt64(value attr.Value) (int64, bool) {
	typed, ok := value.(types.Int64)
	if !ok || typed.IsNull() || typed.IsUnknown() {
		return 0, false
	}
	return typed.ValueInt64(), true
}

// scheduleTimezoneValidator rejects values outside the SDK's allowed set at plan time. Without it a
// typo would silently map to UTC on the server (the enum is x-extensible, so unknown values are not
// rejected there). Sourced from the SDK enum so it stays correct if the allowed set grows.
type scheduleTimezoneValidator struct{}

func (scheduleTimezoneValidator) Description(_ context.Context) string {
	return fmt.Sprintf("value must be one of: %v", externalEonSdkAPI.AllowedScheduleTimezoneEnumValues)
}

func (v scheduleTimezoneValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (scheduleTimezoneValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	got := externalEonSdkAPI.ScheduleTimezone(req.ConfigValue.ValueString())
	for _, allowed := range externalEonSdkAPI.AllowedScheduleTimezoneEnumValues {
		if got == allowed {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid schedule_timezone",
		fmt.Sprintf("must be one of %v, got %q", externalEonSdkAPI.AllowedScheduleTimezoneEnumValues, req.ConfigValue.ValueString()))
}

// resourceTypeListValidator rejects resource types outside the SDK enum at plan time instead of
// letting the API fail the apply.
type resourceTypeListValidator struct{}

func (resourceTypeListValidator) Description(_ context.Context) string {
	return fmt.Sprintf("each value must be one of: %v", externalEonSdkAPI.AllowedResourceTypeEnumValues)
}

func (v resourceTypeListValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (resourceTypeListValidator) ValidateList(ctx context.Context, req validator.ListRequest, resp *validator.ListResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var values []types.String
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &values, false)...)
	for _, value := range values {
		if value.IsNull() || value.IsUnknown() {
			continue
		}
		if !slices.Contains(externalEonSdkAPI.AllowedResourceTypeEnumValues, externalEonSdkAPI.ResourceType(value.ValueString())) {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid resource_types",
				fmt.Sprintf("must be one of %v, got %q", externalEonSdkAPI.AllowedResourceTypeEnumValues, value.ValueString()))
		}
	}
}

// standardPlanResourceTypes returns nil when the attribute is null or unknown so the API keeps the
// saved scope, and a non-nil (possibly empty) slice when configured so an empty list clears it.
func standardPlanResourceTypes(ctx context.Context, list types.List) ([]externalEonSdkAPI.ResourceType, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var values []string
	diags := list.ElementsAs(ctx, &values, false)
	resourceTypes := make([]externalEonSdkAPI.ResourceType, 0, len(values))
	for _, v := range values {
		resourceTypes = append(resourceTypes, externalEonSdkAPI.ResourceType(v))
	}
	return resourceTypes, diags
}

// applyScheduleTimezone sets the plan-level schedule time zone when the config provides one.
// An empty value leaves the SDK default (UTC) so existing policies keep their historical behavior.
func applyScheduleTimezone(plan *externalEonSdkAPI.StandardBackupPolicyPlan, tz types.String) {
	if v := tz.ValueString(); v != "" {
		plan.SetScheduleTimezone(externalEonSdkAPI.ScheduleTimezone(v))
	}
}

// vaultStorageTierAttribute keeps the state value when the attribute is omitted, because the API keeps
// a policy's tier when an update leaves it out, and is Computed so import and refresh record the tier
// Eon reports.
func vaultStorageTierAttribute(planSpecificDescription string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Storage tier for this policy's snapshot data in the Eon vault. " +
			"'STANDARD' keeps all data in the standard tier. 'COLD' keeps all data in the cold tier. " +
			"'FROM_SOURCE_STORAGE_CLASS' places each S3 object by its source storage class: objects in S3 Standard go to the standard tier; " +
			"objects in S3 Standard-IA, S3 One Zone-IA and S3 Glacier Instant Retrieval go to the cold tier, and so do objects in " +
			"S3 Intelligent-Tiering last modified more than 30 days before the backup. " +
			"'COLD' and 'FROM_SOURCE_STORAGE_CLASS' apply to S3 buckets only, and every schedule's retention_days must be at least " +
			"the account's cold-tier minimum retention." + planSpecificDescription +
			" A new policy defaults to 'STANDARD'; when omitted on update, the policy keeps its current tier.",
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		Validators:    []validator.String{vaultStorageTierValidator{}},
	}
}

// vaultStorageTierValidator rejects values outside the SDK enum at plan time: the enum is
// x-extensible, so the API does not reject an unknown tier and the policy would silently keep its old one.
type vaultStorageTierValidator struct{}

func (vaultStorageTierValidator) Description(_ context.Context) string {
	return fmt.Sprintf("value must be one of: %v", externalEonSdkAPI.AllowedVaultStorageTierEnumValues)
}

func (v vaultStorageTierValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (vaultStorageTierValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !slices.Contains(externalEonSdkAPI.AllowedVaultStorageTierEnumValues, externalEonSdkAPI.VaultStorageTier(req.ConfigValue.ValueString())) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid vault_storage_tier",
			fmt.Sprintf("must be one of %v, got %q", externalEonSdkAPI.AllowedVaultStorageTierEnumValues, req.ConfigValue.ValueString()))
	}
}

// vaultStorageTier reports false when the tier is null or unknown so the request omits it and the API
// keeps the policy's current tier.
func vaultStorageTier(tier types.String) (externalEonSdkAPI.VaultStorageTier, bool) {
	if tier.IsNull() || tier.IsUnknown() || tier.ValueString() == "" {
		return "", false
	}
	return externalEonSdkAPI.VaultStorageTier(tier.ValueString()), true
}

const supportedBackupPolicyTypes = "STANDARD, PITR, HIGH_FREQUENCY, AWS_NATIVE_PITR, AWS_NATIVE_STANDARD, GOOGLE_WORKSPACE"

// Vault-backed standard policies only accept the three intervals the console offers, while AWS
// source-account policies map onto AWS Backup rules and accept the shorter ones too.
var (
	standardIntervalHours          = []int32{6, 8, 12}
	awsNativeStandardIntervalHours = []int32{1, 2, 4, 6, 8, 12}
)

// AWS Backup enforces a retention floor per frequency, so a rejected plan is worth catching before
// the apply reaches the API.
var awsNativeStandardMinRetentionDays = map[string]int64{
	"DAILY":    1,
	"INTERVAL": 1,
	"WEEKLY":   14,
	"MONTHLY":  60,
	"ANNUALLY": 730,
}

const awsNativeStandardMaxRetentionDays = 36500

func allowedInterval(hours int64, allowed []int32) bool {
	for _, candidate := range allowed {
		if hours == int64(candidate) {
			return true
		}
	}
	return false
}

func intervalHoursList(allowed []int32) string {
	parts := make([]string, 0, len(allowed))
	for _, hours := range allowed {
		parts = append(parts, strconv.FormatInt(int64(hours), 10))
	}
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", or " + parts[len(parts)-1]
}

// buildAwsNativeStandardPlan converts the aws_native_standard_plan block into the API plan whose
// schedules stay in the AWS source account, keyed by target region instead of an Eon vault.
func buildAwsNativeStandardPlan(
	ctx context.Context,
	backupPlanAttrs map[string]attr.Value,
) (*externalEonSdkAPI.AwsNativeStandardBackupPolicyPlan, diag.Diagnostics) {
	var diags diag.Diagnostics

	planObj, err := requiredPlanObject(backupPlanAttrs, "aws_native_standard_plan", "AWS_NATIVE_STANDARD")
	if err != nil {
		diags.AddError("Missing AWS Native Standard Plan", err.Error())
		return nil, diags
	}

	var planModel AwsNativeStandardPlanModel
	diags.Append(planObj.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	var schedules []AwsNativeStandardScheduleModel
	diags.Append(planModel.BackupSchedules.ElementsAs(ctx, &schedules, false)...)
	if diags.HasError() {
		return nil, diags
	}

	backupSchedules := make([]externalEonSdkAPI.AwsNativeStandardBackupSchedules, 0, len(schedules))
	for _, schedule := range schedules {
		scheduleConfig, configErr := createAwsNativeStandardScheduleConfig(&schedule)
		if configErr != nil {
			diags.AddError(
				"Invalid Schedule Configuration",
				fmt.Sprintf("Failed to create AWS native standard schedule configuration: %s", configErr),
			)
			return nil, diags
		}

		retentionDays, retentionErr := SafeInt32Conversion(schedule.RetentionDays.ValueInt64())
		if retentionErr != nil {
			diags.AddError("Invalid Retention Days", fmt.Sprintf("Failed to validate retention days: %s", retentionErr))
			return nil, diags
		}

		backupSchedules = append(backupSchedules, *externalEonSdkAPI.NewAwsNativeStandardBackupSchedules(
			schedule.TargetRegion.ValueString(),
			*scheduleConfig,
			retentionDays,
		))
	}

	return externalEonSdkAPI.NewAwsNativeStandardBackupPolicyPlan(backupSchedules), nil
}

// createAwsNativeStandardScheduleConfig reuses the standard frequency configuration and re-keys it
// onto the AWS native schedule type, which differs only in the intervals it accepts.
func createAwsNativeStandardScheduleConfig(
	schedule *AwsNativeStandardScheduleModel,
) (*externalEonSdkAPI.AwsNativeStandardBackupScheduleConfig, error) {
	standardConfig, err := buildStandardScheduleConfig(schedule.ScheduleConfig, awsNativeStandardIntervalHours)
	if err != nil {
		return nil, err
	}

	config := externalEonSdkAPI.NewAwsNativeStandardBackupScheduleConfig(standardConfig.Frequency)
	if interval := standardConfig.IntervalConfig.Get(); interval != nil {
		config.SetIntervalConfig(*externalEonSdkAPI.NewAwsNativeStandardIntervalConfig(interval.IntervalHours))
	}
	if daily := standardConfig.DailyConfig.Get(); daily != nil {
		config.SetDailyConfig(*daily)
	}
	if weekly := standardConfig.WeeklyConfig.Get(); weekly != nil {
		config.SetWeeklyConfig(*weekly)
	}
	if monthly := standardConfig.MonthlyConfig.Get(); monthly != nil {
		config.SetMonthlyConfig(*monthly)
	}
	if annually := standardConfig.AnnuallyConfig.Get(); annually != nil {
		config.SetAnnuallyConfig(*annually)
	}

	return config, nil
}

// createStandardScheduleConfig creates a StandardBackupScheduleConfig based on the policy type and frequency
func createStandardScheduleConfig(schedule *BackupScheduleModel) (*externalEonSdkAPI.StandardBackupScheduleConfig, error) {
	return buildStandardScheduleConfig(schedule.ScheduleConfig, standardIntervalHours)
}

func buildStandardScheduleConfig(
	scheduleConfigObj types.Object,
	allowedIntervalHours []int32,
) (*externalEonSdkAPI.StandardBackupScheduleConfig, error) {
	scheduleConfigAttrs := scheduleConfigObj.Attributes()
	frequencyObj := scheduleConfigAttrs["frequency"]
	if frequencyObj == nil {
		return nil, fmt.Errorf("frequency field is required in schedule config")
	}

	frequency := frequencyObj.(types.String).ValueString()

	switch frequency {
	case "DAILY":
		scheduleConfig := externalEonSdkAPI.NewStandardBackupScheduleConfig(externalEonSdkAPI.STANDARD_BACKUP_SCHEDULE_DAILY)

		if dailyConfigObj, exists := scheduleConfigAttrs["daily_config"]; exists && !dailyConfigObj.IsNull() {
			dailyConfigAttrs := dailyConfigObj.(types.Object).Attributes()

			timeOfDayHour, err := SafeInt32Conversion(dailyConfigAttrs["time_of_day_hour"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day hour: %s", err)
			}
			timeOfDayMinutes, err := SafeInt32Conversion(dailyConfigAttrs["time_of_day_minutes"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day minutes: %s", err)
			}

			timeOfDay := externalEonSdkAPI.NewTimeOfDay(
				timeOfDayHour,
				timeOfDayMinutes,
			)

			dailyConfig := externalEonSdkAPI.NewDailyConfig()
			dailyConfig.SetTimeOfDay(*timeOfDay)

			if startWindowObj, exists := dailyConfigAttrs["start_window_minutes"]; exists && !startWindowObj.IsNull() {
				startWindow, err := SafeInt32Conversion(startWindowObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid start window minutes: %s", err)
				}
				dailyConfig.SetStartWindowMinutes(startWindow)
			}

			scheduleConfig.SetDailyConfig(*dailyConfig)
		}

		return scheduleConfig, nil

	case "WEEKLY":
		scheduleConfig := externalEonSdkAPI.NewStandardBackupScheduleConfig(externalEonSdkAPI.STANDARD_BACKUP_SCHEDULE_WEEKLY)

		if weeklyConfigObj, exists := scheduleConfigAttrs["weekly_config"]; exists && !weeklyConfigObj.IsNull() {
			weeklyConfigAttrs := weeklyConfigObj.(types.Object).Attributes()

			dayOfWeek := externalEonSdkAPI.DayOfWeek(weeklyConfigAttrs["day_of_week"].(types.String).ValueString())

			timeOfDayHour, err := SafeInt32Conversion(weeklyConfigAttrs["time_of_day_hour"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day hour: %s", err)
			}
			timeOfDayMinutes, err := SafeInt32Conversion(weeklyConfigAttrs["time_of_day_minutes"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day minutes: %s", err)
			}

			timeOfDay := externalEonSdkAPI.NewTimeOfDay(
				timeOfDayHour,
				timeOfDayMinutes,
			)

			daysOfWeek := []externalEonSdkAPI.DayOfWeek{dayOfWeek}
			weeklyConfig := externalEonSdkAPI.NewWeeklyConfig(daysOfWeek, *timeOfDay)

			if startWindowObj, exists := weeklyConfigAttrs["start_window_minutes"]; exists && !startWindowObj.IsNull() {
				startWindow, err := SafeInt32Conversion(startWindowObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid start window minutes: %s", err)
				}
				weeklyConfig.SetStartWindowMinutes(startWindow)
			}

			scheduleConfig.SetWeeklyConfig(*weeklyConfig)
		}

		return scheduleConfig, nil

	case "MONTHLY":
		scheduleConfig := externalEonSdkAPI.NewStandardBackupScheduleConfig(externalEonSdkAPI.STANDARD_BACKUP_SCHEDULE_MONTHLY)

		if monthlyConfigObj, exists := scheduleConfigAttrs["monthly_config"]; exists && !monthlyConfigObj.IsNull() {
			monthlyConfigAttrs := monthlyConfigObj.(types.Object).Attributes()

			dayOfMonth, err := SafeInt32Conversion(monthlyConfigAttrs["day_of_month"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid day of month: %s", err)
			}

			timeOfDayHour, err := SafeInt32Conversion(monthlyConfigAttrs["time_of_day_hour"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day hour: %s", err)
			}
			timeOfDayMinutes, err := SafeInt32Conversion(monthlyConfigAttrs["time_of_day_minutes"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day minutes: %s", err)
			}

			timeOfDay := externalEonSdkAPI.NewTimeOfDay(
				timeOfDayHour,
				timeOfDayMinutes,
			)

			monthlyConfig := externalEonSdkAPI.NewMonthlyConfig()
			monthlyConfig.SetTimeOfDay(*timeOfDay)
			monthlyConfig.SetDaysOfMonth([]int32{dayOfMonth})

			if startWindowObj, exists := monthlyConfigAttrs["start_window_minutes"]; exists && !startWindowObj.IsNull() {
				startWindow, err := SafeInt32Conversion(startWindowObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid start window minutes: %s", err)
				}
				monthlyConfig.SetStartWindowMinutes(startWindow)
			}

			scheduleConfig.SetMonthlyConfig(*monthlyConfig)
		}

		return scheduleConfig, nil

	case "ANNUALLY":
		scheduleConfig := externalEonSdkAPI.NewStandardBackupScheduleConfig(externalEonSdkAPI.STANDARD_BACKUP_SCHEDULE_ANNUALLY)

		if annuallyConfigObj, exists := scheduleConfigAttrs["annually_config"]; exists && !annuallyConfigObj.IsNull() {
			annuallyConfigAttrs := annuallyConfigObj.(types.Object).Attributes()

			dayOfMonth, err := SafeInt32Conversion(annuallyConfigAttrs["day_of_month"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid day of month: %s", err)
			}

			month, err := monthNumber(annuallyConfigAttrs["month"].(types.String).ValueString())
			if err != nil {
				return nil, fmt.Errorf("invalid month: %s", err)
			}

			timeOfDayHour, err := SafeInt32Conversion(annuallyConfigAttrs["time_of_day_hour"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day hour: %s", err)
			}
			timeOfDayMinutes, err := SafeInt32Conversion(annuallyConfigAttrs["time_of_day_minutes"].(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid time of day minutes: %s", err)
			}

			timeOfDay := externalEonSdkAPI.NewTimeOfDay(
				timeOfDayHour,
				timeOfDayMinutes,
			)

			annuallyConfig := externalEonSdkAPI.NewAnnuallyConfig()
			annuallyConfig.SetTimeOfDay(*timeOfDay)
			annuallyConfig.SetTimeOfYear(*externalEonSdkAPI.NewTimeOfYear(month, dayOfMonth))

			if startWindowObj, exists := annuallyConfigAttrs["start_window_minutes"]; exists && !startWindowObj.IsNull() {
				startWindow, err := SafeInt32Conversion(startWindowObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid start window minutes: %s", err)
				}
				annuallyConfig.SetStartWindowMinutes(startWindow)
			}

			scheduleConfig.SetAnnuallyConfig(*annuallyConfig)
		}

		return scheduleConfig, nil

	case "INTERVAL":
		scheduleConfig := externalEonSdkAPI.NewStandardBackupScheduleConfig(externalEonSdkAPI.STANDARD_BACKUP_SCHEDULE_INTERVAL)

		if intervalConfigObj, exists := scheduleConfigAttrs["interval_config"]; exists && !intervalConfigObj.IsNull() {
			intervalConfigAttrs := intervalConfigObj.(types.Object).Attributes()

			intervalMinutesObj := intervalConfigAttrs["interval_minutes"]
			intervalHoursObj := intervalConfigAttrs["interval_hours"]

			hasMinutes := intervalMinutesObj != nil && !intervalMinutesObj.(types.Int64).IsNull()
			hasHours := intervalHoursObj != nil && !intervalHoursObj.(types.Int64).IsNull()

			if !hasMinutes && !hasHours {
				return nil, fmt.Errorf("either interval_minutes or interval_hours must be specified for INTERVAL frequency")
			}
			if hasMinutes && hasHours {
				return nil, fmt.Errorf("cannot specify both interval_minutes and interval_hours, please provide only one")
			}

			var intervalHours int32
			var err error

			if hasMinutes {
				intervalMinutes, err := SafeInt32Conversion(intervalMinutesObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid interval_minutes: %s", err)
				}

				if intervalMinutes%60 != 0 {
					return nil, fmt.Errorf("interval_minutes must be divisible by 60 for STANDARD policies (got %d minutes). Use HIGH_FREQUENCY policy for sub-hourly intervals", intervalMinutes)
				}
				intervalHours = intervalMinutes / 60

				if !allowedInterval(int64(intervalHours), allowedIntervalHours) {
					return nil, fmt.Errorf("backup interval must be %s hours, got %d hours (%d minutes)", intervalHoursList(allowedIntervalHours), intervalHours, intervalMinutes)
				}
			} else {
				intervalHours, err = SafeInt32Conversion(intervalHoursObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid interval_hours: %s", err)
				}

				if !allowedInterval(int64(intervalHours), allowedIntervalHours) {
					return nil, fmt.Errorf("backup interval must be %s hours, got %d hours", intervalHoursList(allowedIntervalHours), intervalHours)
				}
			}

			intervalConfig := externalEonSdkAPI.NewStandardIntervalConfig(intervalHours)

			if startWindowObj, exists := intervalConfigAttrs["start_window_minutes"]; exists && !startWindowObj.IsNull() {
				startWindow, err := SafeInt32Conversion(startWindowObj.(types.Int64).ValueInt64())
				if err != nil {
					return nil, fmt.Errorf("invalid start window minutes: %s", err)
				}
				// Note: Standard interval config may not support start window minutes
				// Remove this setter if it doesn't exist in the SDK
				_ = startWindow // Use this to prevent unused variable error for now
			}

			scheduleConfig.SetIntervalConfig(*intervalConfig)
		}

		return scheduleConfig, nil

	default:
		return nil, fmt.Errorf("unsupported schedule frequency: %s", frequency)
	}
}

func createHighFrequencyScheduleConfig(schedule *BackupScheduleModel) (*externalEonSdkAPI.HighFrequencyBackupScheduleConfig, error) {
	scheduleConfigAttrs := schedule.ScheduleConfig.Attributes()
	frequencyObj := scheduleConfigAttrs["frequency"]
	if frequencyObj == nil {
		return nil, fmt.Errorf("frequency field is required in schedule config")
	}

	frequency := frequencyObj.(types.String).ValueString()

	highFreqScheduleConfig := externalEonSdkAPI.NewHighFrequencyBackupScheduleConfig()

	switch frequency {
	case "INTERVAL":
		highFreqScheduleConfig.SetFrequency(externalEonSdkAPI.HIGH_FREQUENCY_BACKUP_SCHEDULE_INTERVAL)

		intervalConfigObj := scheduleConfigAttrs["interval_config"]
		if intervalConfigObj == nil {
			return nil, fmt.Errorf("interval_config field is required for INTERVAL frequency")
		}

		intervalConfigAttrs := intervalConfigObj.(types.Object).Attributes()

		intervalMinutesObj := intervalConfigAttrs["interval_minutes"]
		intervalHoursObj := intervalConfigAttrs["interval_hours"]

		hasMinutes := intervalMinutesObj != nil && !intervalMinutesObj.(types.Int64).IsNull()
		hasHours := intervalHoursObj != nil && !intervalHoursObj.(types.Int64).IsNull()

		if !hasMinutes && !hasHours {
			return nil, fmt.Errorf("either interval_minutes or interval_hours must be specified for INTERVAL frequency")
		}
		if hasMinutes && hasHours {
			return nil, fmt.Errorf("cannot specify both interval_minutes and interval_hours, please provide only one")
		}

		var intervalMinutes int32
		var err error

		if hasMinutes {
			intervalMinutes, err = SafeInt32Conversion(intervalMinutesObj.(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid interval_minutes: %s", err)
			}
		} else {
			intervalHours, err := SafeInt32Conversion(intervalHoursObj.(types.Int64).ValueInt64())
			if err != nil {
				return nil, fmt.Errorf("invalid interval_hours: %s", err)
			}
			intervalMinutes = intervalHours * 60
		}

		intervalConfig := externalEonSdkAPI.NewHighFrequencyIntervalConfig(intervalMinutes)
		highFreqScheduleConfig.SetIntervalConfig(*intervalConfig)

		return highFreqScheduleConfig, nil

	default:
		return nil, fmt.Errorf("unsupported high frequency schedule frequency: %s", frequency)
	}
}

func createBackupPolicyExpression(ctx context.Context, data *ResourceSelectorModel) (*externalEonSdkAPI.BackupPolicyExpression, error) {
	if data.Expression.IsNull() {
		return nil, fmt.Errorf("expression is required for CONDITIONAL resource selection mode")
	}

	expressionAttrs := data.Expression.Attributes()
	expr := externalEonSdkAPI.NewBackupPolicyExpression()

	if environmentObj, exists := expressionAttrs["environment"]; exists && !environmentObj.IsNull() {
		var envCondition EnvironmentConditionModel
		diags := environmentObj.(types.Object).As(ctx, &envCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			tflog.Error(ctx, "Failed to parse environment condition", map[string]interface{}{
				"error": diags.Errors(),
			})
			return nil, fmt.Errorf("failed to parse environment condition")
		}

		var environments []string
		diags = envCondition.Environments.ElementsAs(ctx, &environments, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse environments list")
		}

		var environmentEnums []externalEonSdkAPI.Environment
		for _, env := range environments {
			environmentEnums = append(environmentEnums, externalEonSdkAPI.Environment(env))
		}

		operator := externalEonSdkAPI.ScalarOperators(envCondition.Operator.ValueString())
		envConditionApi := externalEonSdkAPI.NewEnvironmentCondition(operator, environmentEnums)
		expr.SetEnvironment(*envConditionApi)

		tflog.Debug(ctx, "Successfully created environment condition", map[string]interface{}{
			"operator":     envCondition.Operator.ValueString(),
			"environments": environments,
		})

		return expr, nil
	}

	if resourceTypeObj, exists := expressionAttrs["resource_type"]; exists && !resourceTypeObj.IsNull() {
		var resourceTypeCondition ResourceTypeConditionModel
		diags := resourceTypeObj.(types.Object).As(ctx, &resourceTypeCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource type condition")
		}

		var resourceTypes []string
		diags = resourceTypeCondition.ResourceTypes.ElementsAs(ctx, &resourceTypes, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource types list")
		}

		var resourceTypeEnums []externalEonSdkAPI.ResourceType
		for _, rt := range resourceTypes {
			resourceTypeEnums = append(resourceTypeEnums, externalEonSdkAPI.ResourceType(rt))
		}

		operator := externalEonSdkAPI.ScalarOperators(resourceTypeCondition.Operator.ValueString())
		resourceTypeConditionApi := externalEonSdkAPI.NewResourceTypeCondition(operator, resourceTypeEnums)
		expr.SetResourceType(*resourceTypeConditionApi)

		return expr, nil
	}

	if tagKeyValuesObj, exists := expressionAttrs["tag_key_values"]; exists && !tagKeyValuesObj.IsNull() {
		var tagKeyValuesCondition TagKeyValuesConditionModel
		diags := tagKeyValuesObj.(types.Object).As(ctx, &tagKeyValuesCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			tflog.Error(ctx, "Failed to parse tag key-value condition", map[string]interface{}{
				"error": diags.Errors(),
			})
			return nil, fmt.Errorf("failed to parse tag key-value condition")
		}

		var tagKeyValues []TagKeyValueModel
		diags = tagKeyValuesCondition.TagKeyValues.ElementsAs(ctx, &tagKeyValues, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag key-value list")
		}

		var tagKeyValueEnums []externalEonSdkAPI.TagKeyValue
		for _, kv := range tagKeyValues {
			tagKeyValue := externalEonSdkAPI.NewTagKeyValue(kv.Key.ValueString())
			tagKeyValue.SetValue(kv.Value.ValueString())
			tagKeyValueEnums = append(tagKeyValueEnums, *tagKeyValue)
		}

		operator := externalEonSdkAPI.ListOperators(tagKeyValuesCondition.Operator.ValueString())
		tagKeyValuesConditionApi := externalEonSdkAPI.NewTagKeyValuesCondition(operator, tagKeyValueEnums)
		expr.SetTagKeyValues(*tagKeyValuesConditionApi)

		tflog.Debug(ctx, "Successfully created tag key-value condition", map[string]interface{}{
			"operator":       tagKeyValuesCondition.Operator.ValueString(),
			"tag_key_values": tagKeyValues,
		})

		return expr, nil
	}

	if tagKeysObj, exists := expressionAttrs["tag_keys"]; exists && !tagKeysObj.IsNull() {
		var tagKeysCondition TagKeysConditionModel
		diags := tagKeysObj.(types.Object).As(ctx, &tagKeysCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			tflog.Error(ctx, "Failed to parse tag keys condition", map[string]interface{}{
				"error": diags.Errors(),
			})
			return nil, fmt.Errorf("failed to parse tag keys condition")
		}

		var tagKeys []string
		diags = tagKeysCondition.TagKeys.ElementsAs(ctx, &tagKeys, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag keys list")
		}

		operator := externalEonSdkAPI.ListOperators(tagKeysCondition.Operator.ValueString())
		tagKeysConditionApi := externalEonSdkAPI.NewTagKeysCondition(operator, tagKeys)
		expr.SetTagKeys(*tagKeysConditionApi)

		tflog.Debug(ctx, "Successfully created tag keys condition", map[string]interface{}{
			"operator": tagKeysCondition.Operator.ValueString(),
			"tag_keys": tagKeys,
		})

		return expr, nil
	}

	if groupObj, exists := expressionAttrs["group"]; exists && !groupObj.IsNull() {
		groupConditionApi, err := createBackupPolicyGroupCondition(ctx, groupObj.(types.Object))
		if err != nil {
			return nil, err
		}
		expr.SetGroup(*groupConditionApi)

		tflog.Debug(ctx, "Successfully created group condition", map[string]interface{}{
			"operator":       string(groupConditionApi.Operator),
			"operands_count": len(groupConditionApi.Operands),
		})

		return expr, nil
	}

	return nil, fmt.Errorf("expression must have at least one condition (environment, resource_type, tag_key_values, tag_keys, group, etc.)")
}

func createBackupPolicyGroupCondition(ctx context.Context, groupObj types.Object) (*externalEonSdkAPI.BackupPolicyGroupCondition, error) {
	// Walk attributes directly so nested group depths with different operand schemas
	// (innermost has no `group` attr) still parse — ElementsAs into OperandModel fails there.
	attrs := groupObj.Attributes()

	opAttr, ok := attrs["operator"]
	if !ok || opAttr.IsNull() || opAttr.IsUnknown() {
		return nil, fmt.Errorf("group operator is required")
	}
	operator := opAttr.(types.String).ValueString()

	operandsAttr, ok := attrs["operands"]
	if !ok || operandsAttr.IsNull() || operandsAttr.IsUnknown() {
		return nil, fmt.Errorf("group operands are required")
	}
	operandsList, ok := operandsAttr.(types.List)
	if !ok {
		return nil, fmt.Errorf("group operands must be a list")
	}

	expressions := make([]externalEonSdkAPI.BackupPolicyExpression, 0, len(operandsList.Elements()))
	for i, elem := range operandsList.Elements() {
		operandObj, ok := elem.(types.Object)
		if !ok {
			return nil, fmt.Errorf("operand %d is not an object", i)
		}
		operandExpr, err := createBackupPolicyOperandExpression(ctx, operandObj)
		if err != nil {
			return nil, fmt.Errorf("operand %d: %w", i, err)
		}
		expressions = append(expressions, *operandExpr)
	}

	return externalEonSdkAPI.NewBackupPolicyGroupCondition(externalEonSdkAPI.LogicalOperator(operator), expressions), nil
}

func createBackupPolicyOperandExpression(ctx context.Context, operandObj types.Object) (*externalEonSdkAPI.BackupPolicyExpression, error) {
	attrs := operandObj.Attributes()
	operandExpr := externalEonSdkAPI.NewBackupPolicyExpression()

	if groupVal, ok := attrs["group"]; ok && !groupVal.IsNull() && !groupVal.IsUnknown() {
		groupConditionApi, err := createBackupPolicyGroupCondition(ctx, groupVal.(types.Object))
		if err != nil {
			return nil, err
		}
		operandExpr.SetGroup(*groupConditionApi)
		return operandExpr, nil
	}

	if obj, ok := optionalObjectAttr(attrs, "resource_type"); ok {
		var resourceTypeCondition ResourceTypeConditionModel
		diags := obj.As(ctx, &resourceTypeCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource type condition in operand")
		}

		var resourceTypes []string
		diags = resourceTypeCondition.ResourceTypes.ElementsAs(ctx, &resourceTypes, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource types in operand")
		}

		var resourceTypeEnums []externalEonSdkAPI.ResourceType
		for _, rt := range resourceTypes {
			resourceTypeEnums = append(resourceTypeEnums, externalEonSdkAPI.ResourceType(rt))
		}

		operator := externalEonSdkAPI.ScalarOperators(resourceTypeCondition.Operator.ValueString())
		resourceTypeConditionApi := externalEonSdkAPI.NewResourceTypeCondition(operator, resourceTypeEnums)
		operandExpr.SetResourceType(*resourceTypeConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "environment"); ok {
		var envCondition EnvironmentConditionModel
		diags := obj.As(ctx, &envCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse environment condition in operand")
		}

		var environments []string
		diags = envCondition.Environments.ElementsAs(ctx, &environments, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse environments in operand")
		}

		var environmentEnums []externalEonSdkAPI.Environment
		for _, env := range environments {
			environmentEnums = append(environmentEnums, externalEonSdkAPI.Environment(env))
		}

		operator := externalEonSdkAPI.ScalarOperators(envCondition.Operator.ValueString())
		envConditionApi := externalEonSdkAPI.NewEnvironmentCondition(operator, environmentEnums)
		operandExpr.SetEnvironment(*envConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "tag_keys"); ok {
		var tagKeysCondition TagKeysConditionModel
		diags := obj.As(ctx, &tagKeysCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag keys condition in operand")
		}

		var tagKeys []string
		diags = tagKeysCondition.TagKeys.ElementsAs(ctx, &tagKeys, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag keys in operand")
		}

		operator := externalEonSdkAPI.ListOperators(tagKeysCondition.Operator.ValueString())
		tagKeysConditionApi := externalEonSdkAPI.NewTagKeysCondition(operator, tagKeys)
		operandExpr.SetTagKeys(*tagKeysConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "tag_key_values"); ok {
		var tagKeyValuesCondition TagKeyValuesConditionModel
		diags := obj.As(ctx, &tagKeyValuesCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag key-values condition in operand")
		}

		var tagKeyValues []TagKeyValueModel
		diags = tagKeyValuesCondition.TagKeyValues.ElementsAs(ctx, &tagKeyValues, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse tag key-values in operand")
		}

		var tagKeyValueEnums []externalEonSdkAPI.TagKeyValue
		for _, kv := range tagKeyValues {
			tagKeyValue := externalEonSdkAPI.NewTagKeyValue(kv.Key.ValueString())
			tagKeyValue.SetValue(kv.Value.ValueString())
			tagKeyValueEnums = append(tagKeyValueEnums, *tagKeyValue)
		}

		operator := externalEonSdkAPI.ListOperators(tagKeyValuesCondition.Operator.ValueString())
		tagKeyValuesConditionApi := externalEonSdkAPI.NewTagKeyValuesCondition(operator, tagKeyValueEnums)
		operandExpr.SetTagKeyValues(*tagKeyValuesConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "data_classes"); ok {
		var dataClassesCondition DataClassesConditionModel
		diags := obj.As(ctx, &dataClassesCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse data_classes condition in operand")
		}

		var dataClasses []string
		diags = dataClassesCondition.DataClasses.ElementsAs(ctx, &dataClasses, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse data_classes list in operand")
		}

		operator := externalEonSdkAPI.ListOperators(dataClassesCondition.Operator.ValueString())
		dataClassesConditionApi := externalEonSdkAPI.NewDataClassesCondition(operator, dataClasses)
		operandExpr.SetDataClasses(*dataClassesConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "apps"); ok {
		var appsCondition AppsConditionModel
		diags := obj.As(ctx, &appsCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse apps condition in operand")
		}

		var apps []string
		diags = appsCondition.Apps.ElementsAs(ctx, &apps, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse apps list in operand")
		}

		operator := externalEonSdkAPI.ListOperators(appsCondition.Operator.ValueString())
		appsConditionApi := externalEonSdkAPI.NewAppsCondition(operator, apps)
		operandExpr.SetApps(*appsConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "cloud_provider"); ok {
		var cloudProviderCondition CloudProviderConditionModel
		diags := obj.As(ctx, &cloudProviderCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse cloud_provider condition in operand")
		}

		var cloudProviders []string
		diags = cloudProviderCondition.CloudProviders.ElementsAs(ctx, &cloudProviders, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse cloud_providers list in operand")
		}

		var providerEnums []externalEonSdkAPI.Provider
		for _, cp := range cloudProviders {
			providerEnums = append(providerEnums, externalEonSdkAPI.Provider(cp))
		}

		operator := externalEonSdkAPI.ScalarOperators(cloudProviderCondition.Operator.ValueString())
		cloudProviderConditionApi := externalEonSdkAPI.NewCloudProviderCondition(operator, providerEnums)
		operandExpr.SetCloudProvider(*cloudProviderConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "account_id"); ok {
		var accountIdCondition AccountIdConditionModel
		diags := obj.As(ctx, &accountIdCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse account_id condition in operand")
		}

		var accountIds []string
		diags = accountIdCondition.AccountIds.ElementsAs(ctx, &accountIds, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse account_ids list in operand")
		}

		operator := externalEonSdkAPI.ScalarOperators(accountIdCondition.Operator.ValueString())
		accountIdConditionApi := externalEonSdkAPI.NewAccountIdCondition(operator, accountIds)
		operandExpr.SetAccountId(*accountIdConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "source_region"); ok {
		var sourceRegionCondition SourceRegionConditionModel
		diags := obj.As(ctx, &sourceRegionCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse source_region condition in operand")
		}

		var sourceRegions []string
		diags = sourceRegionCondition.SourceRegions.ElementsAs(ctx, &sourceRegions, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse source_regions list in operand")
		}

		operator := externalEonSdkAPI.ScalarOperators(sourceRegionCondition.Operator.ValueString())
		sourceRegionConditionApi := externalEonSdkAPI.NewRegionCondition(operator, sourceRegions)
		operandExpr.SetSourceRegion(*sourceRegionConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "vpc"); ok {
		var vpcCondition VpcConditionModel
		diags := obj.As(ctx, &vpcCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse vpc condition in operand")
		}

		var vpcs []string
		diags = vpcCondition.Vpcs.ElementsAs(ctx, &vpcs, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse vpcs list in operand")
		}

		operator := externalEonSdkAPI.ScalarOperators(vpcCondition.Operator.ValueString())
		vpcConditionApi := externalEonSdkAPI.NewVpcCondition(operator, vpcs)
		operandExpr.SetVpc(*vpcConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "subnets"); ok {
		var subnetsCondition SubnetsConditionModel
		diags := obj.As(ctx, &subnetsCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse subnets condition in operand")
		}

		var subnets []string
		diags = subnetsCondition.Subnets.ElementsAs(ctx, &subnets, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse subnets list in operand")
		}

		operator := externalEonSdkAPI.ListOperators(subnetsCondition.Operator.ValueString())
		subnetsConditionApi := externalEonSdkAPI.NewSubnetsCondition(operator, subnets)
		operandExpr.SetSubnets(*subnetsConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "resource_group_name"); ok {
		var resourceGroupNameCondition ResourceGroupNameConditionModel
		diags := obj.As(ctx, &resourceGroupNameCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_group_name condition in operand")
		}

		var resourceGroupNames []string
		diags = resourceGroupNameCondition.ResourceGroupNames.ElementsAs(ctx, &resourceGroupNames, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_group_names list in operand")
		}

		operator := externalEonSdkAPI.ScalarOperators(resourceGroupNameCondition.Operator.ValueString())
		resourceGroupNameConditionApi := externalEonSdkAPI.NewResourceGroupNameCondition(operator, resourceGroupNames)
		operandExpr.SetResourceGroupName(*resourceGroupNameConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "resource_name"); ok {
		var resourceNameCondition ResourceNameConditionModel
		diags := obj.As(ctx, &resourceNameCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_name condition in operand")
		}

		var resourceNames []string
		diags = resourceNameCondition.ResourceNames.ElementsAs(ctx, &resourceNames, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_names list in operand")
		}

		operator := externalEonSdkAPI.StringOperators(normalizeResourceNameOperator(resourceNameCondition.Operator.ValueString()))
		resourceNameConditionApi := externalEonSdkAPI.NewResourceNameCondition(operator, resourceNames)
		operandExpr.SetResourceName(*resourceNameConditionApi)
	}

	if obj, ok := optionalObjectAttr(attrs, "resource_id"); ok {
		var resourceIdCondition ResourceIdConditionModel
		diags := obj.As(ctx, &resourceIdCondition, basetypes.ObjectAsOptions{})
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_id condition in operand")
		}

		var resourceIds []string
		diags = resourceIdCondition.ResourceIds.ElementsAs(ctx, &resourceIds, false)
		if diags.HasError() {
			return nil, fmt.Errorf("failed to parse resource_ids list in operand")
		}

		operator := externalEonSdkAPI.ScalarOperators(resourceIdCondition.Operator.ValueString())
		resourceIdConditionApi := externalEonSdkAPI.NewResourceIdCondition(operator, resourceIds)
		operandExpr.SetResourceId(*resourceIdConditionApi)
	}

	return operandExpr, nil
}

func optionalObjectAttr(attrs map[string]attr.Value, name string) (types.Object, bool) {
	v, ok := attrs[name]
	if !ok || v.IsNull() || v.IsUnknown() {
		return types.Object{}, false
	}
	obj, ok := v.(types.Object)
	return obj, ok
}

// normalizeResourceNameOperator accepts the console-style alias DOES_NOT_CONTAIN.
func normalizeResourceNameOperator(operator string) string {
	if operator == "DOES_NOT_CONTAIN" {
		return "NOT_CONTAINS"
	}
	return operator
}

// googleWorkspacePlanValidator rejects a retention Eon would refuse, so the mistake surfaces at
// plan time rather than on apply.
type googleWorkspacePlanValidator struct{}

func (googleWorkspacePlanValidator) Description(_ context.Context) string {
	return fmt.Sprintf("retention_days must be at least %d", googleWorkspaceMinRetentionDays)
}

func (v googleWorkspacePlanValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (googleWorkspacePlanValidator) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	retention, ok := req.ConfigValue.Attributes()["retention_days"].(types.Int64)
	if !ok || retention.IsNull() || retention.IsUnknown() {
		return
	}
	if days := retention.ValueInt64(); days < googleWorkspaceMinRetentionDays {
		resp.Diagnostics.AddAttributeError(req.Path.AtName("retention_days"), "Invalid retention_days",
			fmt.Sprintf("retention_days must be at least %d, got %d", googleWorkspaceMinRetentionDays, days))
	}
}

const googleWorkspaceMinRetentionDays = 1

// buildGoogleWorkspacePlan converts the google_workspace_plan block into the API plan. Google
// Workspace backups always run daily, so the plan carries only the vault and retention.
func buildGoogleWorkspacePlan(
	ctx context.Context,
	backupPlanAttrs map[string]attr.Value,
) (*externalEonSdkAPI.GoogleWorkspaceBackupPolicyPlan, diag.Diagnostics) {
	var diags diag.Diagnostics

	planObj, err := requiredPlanObject(backupPlanAttrs, "google_workspace_plan", "GOOGLE_WORKSPACE")
	if err != nil {
		diags.AddError("Missing Google Workspace Plan", err.Error())
		return nil, diags
	}

	var planModel GoogleWorkspacePlanModel
	diags.Append(planObj.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	retentionDays, err := SafeInt32Conversion(planModel.RetentionDays.ValueInt64())
	if err != nil {
		diags.AddError("Invalid Retention Days", fmt.Sprintf("Failed to validate retention days: %s", err))
		return nil, diags
	}

	return externalEonSdkAPI.NewGoogleWorkspaceBackupPolicyPlan(planModel.VaultId.ValueString(), retentionDays), nil
}
