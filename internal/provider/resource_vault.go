package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/eon-io/terraform-provider-eon/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ resource.Resource = &VaultResource{}
var _ resource.ResourceWithImportState = &VaultResource{}

const defaultVaultCreateTimeout = 20 * time.Minute

// vaultStatusPollInterval is a variable so tests can poll faster.
var vaultStatusPollInterval = 5 * time.Second

func NewVaultResource() resource.Resource {
	return &VaultResource{}
}

type VaultResource struct {
	client *client.EonClient
}

type VaultResourceModel struct {
	Id                    types.String   `tfsdk:"id"`
	Name                  types.String   `tfsdk:"name"`
	Region                types.String   `tfsdk:"region"`
	CloudProvider         types.String   `tfsdk:"cloud_provider"`
	AwsKmsKeyArn          types.String   `tfsdk:"aws_kms_key_arn"`
	VaultAccountId        types.String   `tfsdk:"vault_account_id"`
	ProviderAccountId     types.String   `tfsdk:"provider_account_id"`
	IsManagedByEon        types.Bool     `tfsdk:"is_managed_by_eon"`
	Labels                types.Set      `tfsdk:"labels"`
	Tags                  types.Map      `tfsdk:"tags"`
	Status                types.String   `tfsdk:"status"`
	CreationFailureReason types.String   `tfsdk:"creation_failure_reason"`
	Timeouts              timeouts.Value `tfsdk:"timeouts"`
}

// nullVaultTimeouts is the typed null value of the timeouts block, for a model that is not built from a plan.
func nullVaultTimeouts() timeouts.Value {
	return timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{"create": types.StringType})}
}

// setStatusFromVault copies the vault status and creation failure reason. The API sends UNSPECIFIED, or no value,
// when a field does not apply (for example the failure reason of an active vault), so both become null.
func (m *VaultResourceModel) setStatusFromVault(vault *externalEonSdkAPI.BackupVault) {
	m.Status = types.StringNull()
	if status, ok := vault.GetStatusOk(); ok && *status != externalEonSdkAPI.VAULT_STATUS_UNSPECIFIED {
		m.Status = types.StringValue(string(*status))
	}

	m.CreationFailureReason = types.StringNull()
	if reason, ok := vault.GetCreationFailureReasonOk(); ok && *reason != externalEonSdkAPI.BACKUP_VAULT_CREATION_FAILURE_REASON_UNSPECIFIED {
		m.CreationFailureReason = types.StringValue(string(*reason))
	}
}

// VaultUserInput contains only user-configurable fields for vault creation.
// When you add a field here, you MUST handle it in:
//   - ToUserInput() method (extraction from model)
//   - ToCreateRequest() method (building API request)
type VaultUserInput struct {
	Name          string
	Region        string
	CloudProvider string
	AwsKmsKeyArn  *string
	// Tags is nil when the plan sets no tags; Labels is then the deprecated way to set the tag keys.
	Tags   map[string]string
	Labels []string
}

// ToUserInput extracts user-configurable fields from the Terraform model.
// If you add a field to VaultUserInput, the compiler will warn about missing field in struct literal.
func (m *VaultResourceModel) ToUserInput() VaultUserInput {
	input := VaultUserInput{
		Name:          m.Name.ValueString(),
		Region:        m.Region.ValueString(),
		CloudProvider: m.CloudProvider.ValueString(),
	}

	if !m.AwsKmsKeyArn.IsNull() && m.AwsKmsKeyArn.ValueString() != "" {
		kms := m.AwsKmsKeyArn.ValueString()
		input.AwsKmsKeyArn = &kms
	}

	// Configured tags win; otherwise the deprecated labels are used. The plan fills labels with the
	// tag keys, so they are read only when no tags are set.
	if tags := tagsFromMap(m.Tags); tags != nil {
		input.Tags = tags
	} else {
		input.Labels = labelsFromSet(m.Labels)
	}

	return input
}

// ToCreateRequest builds a CreateVaultRequest from user input.
// If you add a field to VaultUserInput, the compiler may warn about unused field.
func (input *VaultUserInput) ToCreateRequest() (*externalEonSdkAPI.CreateVaultRequest, error) {
	cloudProvider := externalEonSdkAPI.Provider(input.CloudProvider)
	if cloudProvider != externalEonSdkAPI.AWS && cloudProvider != externalEonSdkAPI.AZURE && cloudProvider != externalEonSdkAPI.GCP {
		return nil, fmt.Errorf("cloud_provider must be one of: AWS, AZURE, GCP. Got: %s", input.CloudProvider)
	}

	// Validate that AWS-specific fields are not used with non-AWS providers
	if cloudProvider != externalEonSdkAPI.AWS && input.AwsKmsKeyArn != nil {
		return nil, fmt.Errorf("aws_kms_key_arn can only be used when cloud_provider is AWS. Got cloud_provider: %s", input.CloudProvider)
	}

	vaultAttributes := externalEonSdkAPI.NewVaultProviderAttributesInput(cloudProvider)

	// Handle AWS-specific configuration
	if cloudProvider == externalEonSdkAPI.AWS {
		awsConfig := externalEonSdkAPI.NewAwsVaultConfigInput()

		if input.AwsKmsKeyArn != nil {
			awsConfig.SetEncryptionKey(*input.AwsKmsKeyArn)
		}

		vaultAttributes.SetAws(*awsConfig)
	}

	createReq := externalEonSdkAPI.NewCreateVaultRequest(
		input.Name,
		input.Region,
		*vaultAttributes,
	)

	if len(input.Tags) > 0 {
		createReq.SetTags(input.Tags)
	} else if len(input.Labels) > 0 {
		createReq.SetLabels(input.Labels)
	}

	return createReq, nil
}

func (r *VaultResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vault"
}

func (r *VaultResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Creates and manages a backup vault for storing Eon backups. Create waits until the vault is active. **Note**: `terraform destroy` removes the vault from Terraform state only. To delete the vault, use the Eon console.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Vault identifier (UUID).",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Vault display name in Eon.",
				Required:            true,
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "Region where the vault is hosted (e.g., `us-east-1`, `eu-central-1`).",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"cloud_provider": schema.StringAttribute{
				MarkdownDescription: "Cloud provider. Possible values: `AWS`, `AZURE`, `GCP`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"aws_kms_key_arn": schema.StringAttribute{
				MarkdownDescription: "ARN of the AWS KMS customer-managed key (CMK) for encryption. If omitted, Eon uses its own managed encryption key. **Only applicable for AWS vaults.**",
				Optional:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"vault_account_id": schema.StringAttribute{
				MarkdownDescription: "Eon-assigned ID of the vault account.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"provider_account_id": schema.StringAttribute{
				MarkdownDescription: "Cloud provider-assigned ID of the vault account.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: fmt.Sprintf(tagsAttributeDescription, "vault") + " Removing `tags` from the configuration removes all tags from the vault.",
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
			"is_managed_by_eon": schema.BoolAttribute{
				MarkdownDescription: "Whether the vault is in an Eon-managed vault account.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			// No UseStateForUnknown on the two status attributes: the status can change between plan and apply.
			"status": schema.StringAttribute{
				MarkdownDescription: "Vault status, for example `CREATING`, `ACTIVE` or `CREATION_FAILED`.",
				Computed:            true,
			},
			"creation_failure_reason": schema.StringAttribute{
				MarkdownDescription: "Reason why the vault creation failed. Set only when `status` is `CREATION_FAILED`.",
				Computed:            true,
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true}),
		},
	}
}

func (r *VaultResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VaultResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VaultResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The validator skips the tags/labels conflict while either value is unknown; check it again now.
	_, _, diags := configuredMetadata(ctx, req.Config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	userInput := data.ToUserInput()

	// Build create request
	createReq, err := userInput.ToCreateRequest()
	if err != nil {
		resp.Diagnostics.AddError("Invalid Configuration", err.Error())
		return
	}

	tflog.Debug(ctx, "Creating vault", map[string]interface{}{
		"name":           userInput.Name,
		"region":         userInput.Region,
		"cloud_provider": userInput.CloudProvider,
		"has_cmk":        userInput.AwsKmsKeyArn != nil,
	})

	createTimeout, diags := data.Timeouts.Create(ctx, defaultVaultCreateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	vault, err := r.client.CreateVault(ctx, *createReq)
	if err != nil {
		detail := fmt.Sprintf("Unable to create vault: %s", err)
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
			detail += "\n\nTo manage an existing vault with Terraform, import it with 'terraform import' or an import block."
		}
		resp.Diagnostics.AddError("Failed to Create Vault", detail)
		return
	}

	tflog.Info(ctx, "Created vault", map[string]interface{}{
		"id":     vault.Id,
		"name":   vault.Name,
		"region": vault.Region,
		"status": vault.GetStatus(),
	})

	// Save the vault in state before the wait, so that Terraform keeps its ID when the wait fails.
	data.setFromCreatedVault(vault)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vault, timedOut := r.waitWhileCreating(ctx, vault, createTimeout)
	data.setFromCreatedVault(vault)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	resp.Diagnostics.Append(vaultCreateResultDiagnostics(vault, timedOut, createTimeout)...)
}

// setFromCreatedVault sets the computed fields from a create or get answer.
func (m *VaultResourceModel) setFromCreatedVault(vault *externalEonSdkAPI.BackupVault) {
	m.Id = types.StringValue(vault.Id)
	m.VaultAccountId = types.StringValue(vault.VaultAccountId)
	m.ProviderAccountId = types.StringValue(vault.ProviderAccountId)
	m.IsManagedByEon = types.BoolValue(vault.IsManagedByEon)

	if vault.VaultAttributes.Aws.IsSet() {
		awsConfig := vault.VaultAttributes.Aws.Get()
		if awsConfig.EncryptionKey != nil {
			m.AwsKmsKeyArn = types.StringValue(*awsConfig.EncryptionKey)
		} else {
			m.AwsKmsKeyArn = types.StringNull()
		}
	}

	m.Labels = labelsToState(vault.GetLabels(), m.Labels)
	m.Tags = tagsToState(vault.GetTags(), m.Tags)
	m.setStatusFromVault(vault)
}

// waitWhileCreating reads the vault until its status is no longer CREATING or the timeout ends. It returns the last
// vault it read and true when the timeout ended first. A failed read is retried: an error here would taint the
// resource, and because destroy only removes it from state, the replacement would create a second vault.
func (r *VaultResource) waitWhileCreating(ctx context.Context, vault *externalEonSdkAPI.BackupVault, timeout time.Duration) (*externalEonSdkAPI.BackupVault, bool) {
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for vault.GetStatus() == externalEonSdkAPI.VAULT_STATUS_CREATING {
		select {
		case <-waitCtx.Done():
			return vault, true
		case <-time.After(vaultStatusPollInterval):
		}

		latest, err := r.client.GetVault(waitCtx, vault.Id)
		if err != nil {
			tflog.Warn(ctx, "Unable to read vault status, trying again", map[string]interface{}{
				"id":    vault.Id,
				"error": err.Error(),
			})
			continue
		}
		vault = latest
	}

	return vault, false
}

// vaultCreateResultDiagnostics turns the vault status after the wait into diagnostics. Only CREATION_FAILED is an
// error, so Terraform taints only a vault that can never become active. An absent or UNSPECIFIED status counts as
// active, for servers that do not send a status.
func vaultCreateResultDiagnostics(vault *externalEonSdkAPI.BackupVault, timedOut bool, timeout time.Duration) diag.Diagnostics {
	var diags diag.Diagnostics
	status := vault.GetStatus()

	switch {
	case timedOut:
		diags.AddWarning(
			"Vault Not Active Yet",
			fmt.Sprintf("Vault '%s' (ID: %s) is not active after %s. Its status is %s. "+
				"Terraform saved the vault in state. Run 'terraform apply' or 'terraform refresh' later to read its status.",
				vault.Name, vault.Id, timeout, status))
	case status == externalEonSdkAPI.VAULT_STATUS_CREATION_FAILED:
		diags.AddError(
			"Vault Creation Failed",
			fmt.Sprintf("Eon could not create vault '%s' (ID: %s).\n"+
				"Reason: %s\n"+
				"Message: %s\n\n"+
				"Terraform marked this resource as tainted, so the next apply creates a new vault. "+
				"Delete the failed vault in the Eon console. "+
				"To keep this vault in state instead, run 'terraform untaint' with the resource address.",
				vault.Name, vault.Id, vault.GetCreationFailureReason(), vault.GetCreationErrorMessage()))
	case status == "" || status == externalEonSdkAPI.VAULT_STATUS_UNSPECIFIED || status == externalEonSdkAPI.VAULT_STATUS_ACTIVE:
	default:
		diags.AddWarning(
			"Unexpected Vault Status",
			fmt.Sprintf("Vault '%s' (ID: %s) has status %s after create. Terraform saved the vault in state.",
				vault.Name, vault.Id, status))
	}

	return diags
}

func (r *VaultResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VaultResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vault, err := r.client.GetVault(ctx, data.Id.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read vault: %s", err))
		return
	}

	// Update state from API response
	data.Name = types.StringValue(vault.Name)
	data.Region = types.StringValue(vault.Region)
	data.VaultAccountId = types.StringValue(vault.VaultAccountId)
	data.ProviderAccountId = types.StringValue(vault.ProviderAccountId)
	data.IsManagedByEon = types.BoolValue(vault.IsManagedByEon)
	data.CloudProvider = types.StringValue(string(vault.VaultAttributes.CloudProvider))

	// Extract encryption key from response if present
	if vault.VaultAttributes.Aws.IsSet() {
		awsConfig := vault.VaultAttributes.Aws.Get()
		if awsConfig.EncryptionKey != nil {
			data.AwsKmsKeyArn = types.StringValue(*awsConfig.EncryptionKey)
		} else {
			data.AwsKmsKeyArn = types.StringNull()
		}
	} else {
		data.AwsKmsKeyArn = types.StringNull()
	}

	data.Labels = labelsToState(vault.GetLabels(), data.Labels)
	data.Tags = tagsToState(vault.GetTags(), data.Tags)
	data.setStatusFromVault(vault)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *VaultResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan VaultResourceModel
	var state VaultResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Name, tags and labels are the only mutable fields; the rest are marked RequiresReplace.
	if !plan.Name.Equal(state.Name) || !plan.Tags.Equal(state.Tags) || !plan.Labels.Equal(state.Labels) {
		updateReq := externalEonSdkAPI.NewUpdateVaultRequest(plan.Name.ValueString())

		// updateVault is a PATCH: an omitted field is left unchanged. Tags are therefore always sent
		// unless the deprecated labels are configured, and an empty map clears them, so removing tags
		// from the configuration removes them from the vault.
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

		tflog.Debug(ctx, "Updating vault name", map[string]interface{}{
			"id":       state.Id.ValueString(),
			"old_name": state.Name.ValueString(),
			"new_name": plan.Name.ValueString(),
		})

		vault, err := r.client.UpdateVault(ctx, state.Id.ValueString(), *updateReq)
		if err != nil {
			resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to update vault: %s", err))
			return
		}

		// Update state with the new name from response
		plan.Name = types.StringValue(vault.Name)
		plan.Labels = labelsToState(vault.GetLabels(), plan.Labels)
		plan.Tags = tagsToState(vault.GetTags(), plan.Tags)
		plan.setStatusFromVault(vault)

		tflog.Debug(ctx, "Vault name updated", map[string]interface{}{
			"id":   state.Id.ValueString(),
			"name": vault.Name,
		})
	} else {
		// Without an API call (for example when only timeouts changed), keep the status that the last read saw.
		plan.Status = state.Status
		plan.CreationFailureReason = state.CreationFailureReason
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VaultResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VaultResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The public API has no vault delete, so destroy removes the vault from state only.
	resp.Diagnostics.AddWarning(
		"Vault Not Deleted",
		fmt.Sprintf("Terraform removed vault '%s' (ID: %s) from its state only. The vault still exists in Eon. If you do not need it, delete it in the Eon console.",
			data.Name.ValueString(),
			data.Id.ValueString()),
	)

	tflog.Warn(ctx, "Removing vault from Terraform state only", map[string]interface{}{
		"id":   data.Id.ValueString(),
		"name": data.Name.ValueString(),
		"note": "The vault still exists in Eon. Delete it in the Eon console if it is not needed.",
	})
}

func (r *VaultResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Set the ID from the import request
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)

	// Fetch the vault details
	vault, err := r.client.GetVault(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Client Error", fmt.Sprintf("Unable to read vault during import: %s", err))
		return
	}

	// Populate state
	var data VaultResourceModel
	data.Id = types.StringValue(vault.Id)
	data.Name = types.StringValue(vault.Name)
	data.Region = types.StringValue(vault.Region)
	data.VaultAccountId = types.StringValue(vault.VaultAccountId)
	data.ProviderAccountId = types.StringValue(vault.ProviderAccountId)
	data.IsManagedByEon = types.BoolValue(vault.IsManagedByEon)
	data.CloudProvider = types.StringValue(string(vault.VaultAttributes.CloudProvider))

	// Extract encryption key if present
	if vault.VaultAttributes.Aws.IsSet() {
		awsConfig := vault.VaultAttributes.Aws.Get()
		if awsConfig.EncryptionKey != nil {
			data.AwsKmsKeyArn = types.StringValue(*awsConfig.EncryptionKey)
		} else {
			data.AwsKmsKeyArn = types.StringNull()
		}
	} else {
		data.AwsKmsKeyArn = types.StringNull()
	}

	data.Labels = labelsToSet(vault.GetLabels())
	data.Tags = tagsToState(vault.GetTags(), types.MapNull(types.StringType))
	data.setStatusFromVault(vault)
	data.Timeouts = nullVaultTimeouts()

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)

	tflog.Info(ctx, "Successfully imported vault", map[string]interface{}{
		"id":     data.Id.ValueString(),
		"name":   data.Name.ValueString(),
		"region": data.Region.ValueString(),
	})
}
