package provider

import (
	"context"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVaultStorageTier(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		in     types.String
		want   externalEonSdkAPI.VaultStorageTier
		wantOk bool
	}{
		{name: "omitted keeps the saved tier", in: types.StringNull()},
		{name: "unknown keeps the saved tier", in: types.StringUnknown()},
		{name: "cold", in: types.StringValue("COLD"), want: externalEonSdkAPI.VAULT_STORAGE_TIER_COLD, wantOk: true},
		{
			name: "from source storage class", in: types.StringValue("FROM_SOURCE_STORAGE_CLASS"),
			want: externalEonSdkAPI.VAULT_STORAGE_TIER_FROM_SOURCE_STORAGE_CLASS, wantOk: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := vaultStorageTier(tt.in)
			assert.Equal(t, tt.wantOk, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestVaultStorageTierWireForm(t *testing.T) {
	t.Parallel()

	plan := externalEonSdkAPI.NewStandardBackupPolicyPlan(nil)
	m, err := plan.ToMap()
	require.NoError(t, err)
	assert.NotContains(t, m, "vaultStorageTier", "an omitted tier must stay off the wire so the API keeps the saved one")

	plan.SetVaultStorageTier(externalEonSdkAPI.VAULT_STORAGE_TIER_COLD)
	body, err := plan.MarshalJSON()
	require.NoError(t, err)
	assert.Contains(t, string(body), `"vaultStorageTier":"COLD"`)
}

func TestVaultStorageTierValidator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      types.String
		wantErr bool
	}{
		{name: "standard", in: types.StringValue("STANDARD")},
		{name: "cold", in: types.StringValue("COLD")},
		{name: "from source storage class", in: types.StringValue("FROM_SOURCE_STORAGE_CLASS")},
		{name: "null", in: types.StringNull()},
		{name: "unknown", in: types.StringUnknown()},
		{name: "lowercase", in: types.StringValue("cold"), wantErr: true},
		{name: "typo", in: types.StringValue("GLACIER"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := &validator.StringResponse{}
			vaultStorageTierValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: tt.in}, resp)
			assert.Equal(t, tt.wantErr, resp.Diagnostics.HasError())
		})
	}
}

func TestFlattenPlanVaultStorageTier(t *testing.T) {
	t.Parallel()

	planType, diags := nestedObjectType(policySchemaType(t), "backup_plan")
	require.False(t, diags.HasError())
	standardType, diags := nestedObjectType(planType, "standard_plan")
	require.False(t, diags.HasError())
	highFrequencyType, diags := nestedObjectType(planType, "high_frequency_plan")
	require.False(t, diags.HasError())

	cold := externalEonSdkAPI.VAULT_STORAGE_TIER_COLD
	tests := []struct {
		name  string
		api   *externalEonSdkAPI.VaultStorageTier
		prior types.String
		want  types.String
	}{
		{name: "reported tier is recorded", api: &cold, prior: types.StringNull(), want: types.StringValue("COLD")},
		{name: "reported tier wins over prior", api: &cold, prior: types.StringValue("STANDARD"), want: types.StringValue("COLD")},
		{name: "no reported tier keeps prior", prior: types.StringValue("COLD"), want: types.StringValue("COLD")},
		{name: "no reported tier and no prior stays null", prior: types.StringNull(), want: types.StringNull()},
		{name: "no reported tier and unknown prior is null", prior: types.StringUnknown(), want: types.StringNull()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			standard := externalEonSdkAPI.NewStandardBackupPolicyPlan(nil)
			standard.VaultStorageTier = tt.api
			standardPrior := objectWith(t, standardType, "vault_storage_tier", tt.prior)
			got, diags := flattenStandardPlan(context.Background(), standardType, *standard, standardPrior)
			require.False(t, diags.HasError(), diags)
			assert.Equal(t, tt.want, got.Attributes()["vault_storage_tier"])

			highFrequency := externalEonSdkAPI.NewHighFrequencyBackupPolicyPlan(nil, nil)
			highFrequency.VaultStorageTier = tt.api
			highFrequencyPrior := objectWith(t, highFrequencyType, "vault_storage_tier", tt.prior)
			got, diags = flattenHighFrequencyPlan(context.Background(), highFrequencyType, *highFrequency, highFrequencyPrior)
			require.False(t, diags.HasError(), diags)
			assert.Equal(t, tt.want, got.Attributes()["vault_storage_tier"])
		})
	}
}

func TestPlanS3ScopeForS3OnlyTier(t *testing.T) {
	t.Parallel()

	empty := types.ListValueMust(types.StringType, []attr.Value{})
	rds := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("AWS_RDS")})
	null := types.ListNull(types.StringType)

	tests := []struct {
		name            string
		policyType      string
		tier            string
		configuredTypes types.List
		plannedTypes    types.List
		wantUnknown     bool
	}{
		{name: "unscoped policy moving to cold", policyType: "STANDARD", tier: "COLD", configuredTypes: null, plannedTypes: empty, wantUnknown: true},
		{
			name: "unscoped policy moving to source storage class", policyType: "STANDARD", tier: "FROM_SOURCE_STORAGE_CLASS",
			configuredTypes: null, plannedTypes: empty, wantUnknown: true,
		},
		{name: "standard tier keeps the planned scope", policyType: "STANDARD", tier: "STANDARD", configuredTypes: null, plannedTypes: empty},
		{name: "explicit empty scope is the user's choice", policyType: "STANDARD", tier: "COLD", configuredTypes: empty, plannedTypes: empty},
		{name: "scoped policy keeps its scope", policyType: "STANDARD", tier: "COLD", configuredTypes: null, plannedTypes: rds},
		{name: "PITR is never scoped by the tier", policyType: "PITR", tier: "COLD", configuredTypes: null, plannedTypes: empty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()

			config := s3ScopeTestPlan(t, tt.policyType, tt.tier, tt.configuredTypes)
			plan := s3ScopeTestPlan(t, tt.policyType, tt.tier, tt.plannedTypes)
			diags := planS3ScopeForS3OnlyTier(ctx, tfsdk.Config(config), &plan)
			require.False(t, diags.HasError(), diags)

			var got types.List
			require.False(t, plan.GetAttribute(ctx, path.Root("backup_plan").AtName("standard_plan").AtName("resource_types"), &got).HasError())
			if tt.wantUnknown {
				assert.True(t, got.IsUnknown(), "resource_types = %v, want unknown", got)
			} else {
				assert.Equal(t, tt.plannedTypes, got)
			}
		})
	}

	t.Run("plan without a standard plan is left alone", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		plan := s3ScopeTestPlan(t, "HIGH_FREQUENCY", "", null)
		require.False(t, plan.SetAttribute(ctx, path.Root("backup_plan").AtName("standard_plan"), types.ObjectNull(
			standardPlanObjectType(t).AttrTypes)).HasError())
		before := plan.Raw.Copy()
		diags := planS3ScopeForS3OnlyTier(ctx, tfsdk.Config(plan), &plan)
		require.False(t, diags.HasError(), diags)
		assert.True(t, before.Equal(plan.Raw))
	})
}

// s3ScopeTestPlan builds a backup policy plan that sets only the attributes planS3ScopeForS3OnlyTier reads.
func s3ScopeTestPlan(t *testing.T, policyType, tier string, resourceTypes types.List) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()

	var schemaResp resource.SchemaResponse
	(&BackupPolicyResource{}).Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}

	standardPlan := path.Root("backup_plan").AtName("standard_plan")
	require.False(t, plan.SetAttribute(ctx, path.Root("backup_plan").AtName("backup_policy_type"), types.StringValue(policyType)).HasError())
	if tier != "" {
		require.False(t, plan.SetAttribute(ctx, standardPlan.AtName("vault_storage_tier"), types.StringValue(tier)).HasError())
	}
	require.False(t, plan.SetAttribute(ctx, standardPlan.AtName("resource_types"), resourceTypes).HasError())
	return plan
}

func standardPlanObjectType(t *testing.T) types.ObjectType {
	t.Helper()
	planType, diags := nestedObjectType(policySchemaType(t), "backup_plan")
	require.False(t, diags.HasError())
	standardType, diags := nestedObjectType(planType, "standard_plan")
	require.False(t, diags.HasError())
	return standardType
}

// objectWith builds an object of type t whose only non-null attribute is name.
func objectWith(t *testing.T, objectType types.ObjectType, name string, value attr.Value) types.Object {
	t.Helper()
	object, diags := objectValue(objectType, map[string]attr.Value{name: value})
	require.False(t, diags.HasError(), diags)
	return object
}
