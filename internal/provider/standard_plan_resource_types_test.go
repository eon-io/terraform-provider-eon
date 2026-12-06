package provider

import (
	"context"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStandardPlanResourceTypes(t *testing.T) {
	t.Parallel()

	rds := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("AWS_RDS")})
	empty := types.ListValueMust(types.StringType, []attr.Value{})

	tests := []struct {
		name string
		in   types.List
		want []externalEonSdkAPI.ResourceType
	}{
		{name: "omitted keeps saved scope", in: types.ListNull(types.StringType), want: nil},
		{name: "unknown keeps saved scope", in: types.ListUnknown(types.StringType), want: nil},
		{name: "explicit empty clears scope", in: empty, want: []externalEonSdkAPI.ResourceType{}},
		{name: "scoped", in: rds, want: []externalEonSdkAPI.ResourceType{"AWS_RDS"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, diags := standardPlanResourceTypes(context.Background(), tt.in)
			require.False(t, diags.HasError())
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.want == nil, got == nil, "nil vs empty decides omit vs clear on the wire")
		})
	}
}

func TestStandardPlanResourceTypesWireForm(t *testing.T) {
	t.Parallel()

	plan := externalEonSdkAPI.NewStandardBackupPolicyPlan(nil)
	m, err := plan.ToMap()
	require.NoError(t, err)
	assert.NotContains(t, m, "resourceTypes")

	plan.SetResourceTypes([]externalEonSdkAPI.ResourceType{})
	m, err = plan.ToMap()
	require.NoError(t, err)
	assert.Contains(t, m, "resourceTypes")
}

func TestFlattenStandardPlanResourceTypes(t *testing.T) {
	t.Parallel()

	planType, diags := nestedObjectType(policySchemaType(t), "backup_plan")
	require.False(t, diags.HasError())
	standardType, diags := nestedObjectType(planType, "standard_plan")
	require.False(t, diags.HasError())

	tests := []struct {
		name string
		api  []externalEonSdkAPI.ResourceType
		want []attr.Value
	}{
		{name: "externally scoped policy is imported with its scope", api: []externalEonSdkAPI.ResourceType{"AWS_RDS"}, want: []attr.Value{types.StringValue("AWS_RDS")}},
		{name: "unrestricted policy flattens to an empty list", api: nil, want: []attr.Value{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan := externalEonSdkAPI.NewStandardBackupPolicyPlan(nil)
			plan.ResourceTypes = tt.api
			got, diags := flattenStandardPlan(context.Background(), standardType, *plan, types.ObjectNull(standardType.AttrTypes))
			require.False(t, diags.HasError(), diags)
			assert.Equal(t, types.ListValueMust(types.StringType, tt.want), got.Attributes()["resource_types"])
		})
	}
}

func TestResourceTypeListValidator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      types.List
		wantErr bool
	}{
		{name: "valid", in: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("AWS_RDS")})},
		{name: "empty", in: types.ListValueMust(types.StringType, []attr.Value{})},
		{name: "null", in: types.ListNull(types.StringType)},
		{name: "typo", in: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("RDS")}), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			resp := &validator.ListResponse{}
			resourceTypeListValidator{}.ValidateList(context.Background(), validator.ListRequest{ConfigValue: tt.in}, resp)
			assert.Equal(t, tt.wantErr, resp.Diagnostics.HasError())
		})
	}
}
