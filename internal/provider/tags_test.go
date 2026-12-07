package provider

import (
	"context"
	"maps"
	"strings"
	"testing"

	externalEonSdkAPI "github.com/eon-io/eon-sdk-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func tagsMap(tags map[string]string) types.Map {
	elements := make(map[string]attr.Value, len(tags))
	for key, value := range tags {
		elements[key] = types.StringValue(value)
	}
	return types.MapValueMust(types.StringType, elements)
}

func TestTagsFromMap(t *testing.T) {
	if got := tagsFromMap(types.MapNull(types.StringType)); got != nil {
		t.Fatalf("null map = %v, want nil", got)
	}
	if got := tagsFromMap(types.MapUnknown(types.StringType)); got != nil {
		t.Fatalf("unknown map = %v, want nil", got)
	}
	if got := tagsFromMap(tagsMap(nil)); got == nil || len(got) != 0 {
		t.Fatalf("empty map = %v, want an empty non-nil map", got)
	}
	want := map[string]string{"env": "prod", "team": ""}
	if got := tagsFromMap(tagsMap(want)); !maps.Equal(got, want) {
		t.Fatalf("tagsFromMap = %v, want %v", got, want)
	}
}

func TestTagsToState(t *testing.T) {
	tests := []struct {
		name      string
		tags      map[string]string
		prior     types.Map
		wantNull  bool
		wantEmpty bool
	}{
		{name: "no tags and null prior is null", prior: types.MapNull(types.StringType), wantNull: true},
		{name: "no tags and unknown prior is null", prior: types.MapUnknown(types.StringType), wantNull: true},
		{name: "no tags and zero-value prior is null", prior: types.Map{}, wantNull: true},
		{name: "no tags keeps an empty prior map", prior: tagsMap(nil), wantEmpty: true},
		{name: "no tags with a non-empty prior is null", prior: tagsMap(map[string]string{"a": ""}), wantNull: true},
		{name: "tags are set", tags: map[string]string{"env": "prod"}, prior: types.MapNull(types.StringType)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := tagsToState(test.tags, test.prior)
			if got.IsNull() != test.wantNull {
				t.Fatalf("IsNull() = %v, want %v", got.IsNull(), test.wantNull)
			}
			if test.wantNull {
				return
			}
			if test.wantEmpty && len(got.Elements()) != 0 {
				t.Fatalf("got %v, want an empty map", got)
			}
			if !test.wantEmpty && !maps.Equal(tagsFromMap(got), test.tags) {
				t.Fatalf("got %v, want %v", got, test.tags)
			}
		})
	}
}

func TestLabelsToState(t *testing.T) {
	empty := types.SetValueMust(types.StringType, []attr.Value{})
	if got := labelsToState(nil, empty); got.IsNull() || len(got.Elements()) != 0 {
		t.Fatalf("empty prior: got %v, want an empty set", got)
	}
	if got := labelsToState(nil, types.SetNull(types.StringType)); !got.IsNull() {
		t.Fatalf("null prior: got %v, want null", got)
	}
	if got := labelsFromSet(labelsToState([]string{"a"}, empty)); !labelsEqual(got, []string{"a"}) {
		t.Fatalf("labels: got %v, want [a]", got)
	}
}

func TestMetadataToWrite(t *testing.T) {
	labels := labelsToSet([]string{"a", "b"})
	tests := []struct {
		name       string
		tags       types.Map
		labels     types.Set
		wantTags   map[string]string
		wantLabels []string
	}{
		{name: "tags win", tags: tagsMap(map[string]string{"a": "1"}), labels: types.SetNull(types.StringType), wantTags: map[string]string{"a": "1"}},
		{name: "empty tags clear", tags: tagsMap(nil), labels: types.SetNull(types.StringType), wantTags: map[string]string{}},
		{name: "labels only", tags: types.MapNull(types.StringType), labels: labels, wantLabels: []string{"a", "b"}},
		{name: "neither clears", tags: types.MapNull(types.StringType), labels: types.SetNull(types.StringType), wantTags: map[string]string{}},
		{name: "empty labels clear", tags: types.MapNull(types.StringType), labels: types.SetValueMust(types.StringType, []attr.Value{}), wantTags: map[string]string{}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotTags, gotLabels := metadataToWrite(test.tags, test.labels)
			if (gotTags == nil) != (test.wantTags == nil) || !maps.Equal(gotTags, test.wantTags) {
				t.Fatalf("tags = %#v, want %#v", gotTags, test.wantTags)
			}
			if !labelsEqual(gotLabels, test.wantLabels) {
				t.Fatalf("labels = %v, want %v", gotLabels, test.wantLabels)
			}
		})
	}
}

func TestValidateTag(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{name: "valid", key: "env", value: "prod"},
		{name: "empty value", key: "env", value: ""},
		{name: "key with a colon", key: "team:owner", value: "x"},
		{name: "empty key", key: " ", wantErr: "cannot be empty"},
		{name: "reserved prefix", key: "eon:owner", wantErr: "reserved for Eon"},
		{name: "reserved prefix ignores case", key: "EON:owner", wantErr: "reserved for Eon"},
		{name: "null in key", key: "a\x00b", wantErr: "null character"},
		{name: "null in value", key: "env", value: "a\x00b", wantErr: "null character"},
		{name: "long key", key: strings.Repeat("k", maxTagKeyLength+1), wantErr: "exceeds 128"},
		{name: "longest key", key: strings.Repeat("é", maxTagKeyLength)},
		{name: "long value", key: "env", value: strings.Repeat("v", maxTagValueLength+1), wantErr: "exceeds 256"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := validateTag(test.key, test.value)
			if test.wantErr == "" && got != "" {
				t.Fatalf("validateTag = %q, want no error", got)
			}
			if test.wantErr != "" && !strings.Contains(got, test.wantErr) {
				t.Fatalf("validateTag = %q, want it to contain %q", got, test.wantErr)
			}
		})
	}
}

// vaultConfig builds a vault configuration that sets only the given tags and labels.
func vaultConfig(t *testing.T, tags types.Map, labels types.Set) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	NewVaultResource().Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: config.Raw}
	model := VaultResourceModel{
		Id: types.StringNull(), Name: types.StringValue("v"), Region: types.StringValue("us-east-1"),
		CloudProvider: types.StringValue("AWS"), AwsKmsKeyArn: types.StringNull(), VaultAccountId: types.StringNull(),
		ProviderAccountId: types.StringNull(), IsManagedByEon: types.BoolNull(), Labels: labels, Tags: tags,
	}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("building config: %v", diags)
	}
	config.Raw = state.Raw
	return config
}

func TestTagsValidator(t *testing.T) {
	ctx := context.Background()
	validate := func(tags types.Map, labels types.Set) []string {
		req := validator.MapRequest{Path: path.Root("tags"), ConfigValue: tags, Config: vaultConfig(t, tags, labels)}
		var resp validator.MapResponse
		tagsValidator{}.ValidateMap(ctx, req, &resp)
		var details []string
		for _, d := range resp.Diagnostics.Errors() {
			details = append(details, d.Detail())
		}
		return details
	}

	if errs := validate(tagsMap(map[string]string{"env": "prod"}), types.SetNull(types.StringType)); len(errs) != 0 {
		t.Fatalf("valid tags: %v", errs)
	}
	if errs := validate(tagsMap(map[string]string{"env": "prod"}), labelsToSet([]string{"env"})); len(errs) != 1 || !strings.Contains(errs[0], "not both") {
		t.Fatalf("tags with labels: %v", errs)
	}
	if errs := validate(tagsMap(map[string]string{"eon:a": "", "b": "\x00"}), types.SetNull(types.StringType)); len(errs) != 2 {
		t.Fatalf("two invalid tags: %v", errs)
	}
	tooMany := map[string]string{}
	for i := range maxTags + 1 {
		tooMany[strings.Repeat("k", i+1)] = ""
	}
	if errs := validate(tagsMap(tooMany), types.SetNull(types.StringType)); len(errs) != 1 || !strings.Contains(errs[0], "maximum of 50") {
		t.Fatalf("too many tags: %v", errs)
	}
}

func TestVaultUserInput_TagsWinOverLabels(t *testing.T) {
	model := VaultResourceModel{
		Name: types.StringValue("v"), Region: types.StringValue("us-east-1"), CloudProvider: types.StringValue("AWS"),
		AwsKmsKeyArn: types.StringNull(),
		Tags:         tagsMap(map[string]string{"env": "prod"}),
		// The plan fills labels with the tag keys; they must not be sent alongside the tags.
		Labels: labelsToSet([]string{"env"}),
	}
	input := model.ToUserInput()
	req, err := input.ToCreateRequest()
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(req.GetTags(), map[string]string{"env": "prod"}) || req.HasLabels() {
		t.Fatalf("create request tags = %v, labels = %v; want tags only", req.GetTags(), req.GetLabels())
	}

	model.Tags = types.MapUnknown(types.StringType)
	model.Labels = labelsToSet([]string{"legacy"})
	input = model.ToUserInput()
	req, err = input.ToCreateRequest()
	if err != nil {
		t.Fatal(err)
	}
	if req.HasTags() || !labelsEqual(req.GetLabels(), []string{"legacy"}) {
		t.Fatalf("create request tags = %v, labels = %v; want labels only", req.GetTags(), req.GetLabels())
	}

	vault := &externalEonSdkAPI.BackupVault{Name: "v", Region: "us-east-1", VaultAttributes: externalEonSdkAPI.VaultProviderAttributes{CloudProvider: externalEonSdkAPI.AWS}}
	vault.SetTags(map[string]string{"legacy": "kept"})
	vault.Labels = []string{"legacy"}
	if matches, reason := input.MatchesVault(vault); !matches {
		t.Fatalf("labels-only input should match the vault's tag keys: %s", reason)
	}
}
