package provider

import (
	"context"
	"maps"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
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

// tagsTestVaultConfig builds a vault configuration that sets only the given tags and labels.
func tagsTestVaultConfig(t *testing.T, tags types.Map, labels types.Set) tfsdk.Config {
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
		Status: types.StringNull(), CreationFailureReason: types.StringNull(), Timeouts: nullVaultTimeouts(),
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
		req := validator.MapRequest{Path: path.Root("tags"), ConfigValue: tags, Config: tagsTestVaultConfig(t, tags, labels)}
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
	// An unknown value can still resolve to null, so it is not a conflict at plan time.
	if errs := validate(tagsMap(map[string]string{"env": "prod"}), types.SetUnknown(types.StringType)); len(errs) != 0 {
		t.Fatalf("tags with unknown labels: %v", errs)
	}
	if errs := validate(types.MapUnknown(types.StringType), labelsToSet([]string{"env"})); len(errs) != 0 {
		t.Fatalf("unknown tags with labels: %v", errs)
	}
	nullValue := types.MapValueMust(types.StringType, map[string]attr.Value{"env": types.StringNull()})
	if errs := validate(nullValue, types.SetNull(types.StringType)); len(errs) != 1 || !strings.Contains(errs[0], "cannot be null") {
		t.Fatalf("null tag value: %v", errs)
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

}

func TestPlannedMetadata(t *testing.T) {
	ctx := context.Background()
	noLabels := types.SetNull(types.StringType)
	noTags := types.MapNull(types.StringType)

	// With ignore_changes, the configuration holds the ignored edit and the plan holds the state value:
	// the plan wins.
	config := tagsTestVaultConfig(t, tagsMap(map[string]string{"env": "dev"}), noLabels)
	tags, labels, diags := plannedMetadata(ctx, config, tagsMap(map[string]string{"env": "prod"}), labelsToSet([]string{"env"}))
	if diags.HasError() || !maps.Equal(tags, map[string]string{"env": "prod"}) || labels != nil {
		t.Fatalf("tags mode: tags = %v, labels = %v, diags = %v", tags, labels, diags)
	}

	config = tagsTestVaultConfig(t, noTags, labelsToSet([]string{"new"}))
	tags, labels, diags = plannedMetadata(ctx, config, types.MapUnknown(types.StringType), labelsToSet([]string{"old"}))
	if diags.HasError() || tags != nil || !labelsEqual(labels, []string{"old"}) {
		t.Fatalf("labels mode: tags = %v, labels = %v, diags = %v", tags, labels, diags)
	}

	config = tagsTestVaultConfig(t, noTags, noLabels)
	tags, labels, diags = plannedMetadata(ctx, config, noTags, noLabels)
	if diags.HasError() || tags == nil || len(tags) != 0 || labels != nil {
		t.Fatalf("neither set: tags = %v, labels = %v, diags = %v", tags, labels, diags)
	}

	config = tagsTestVaultConfig(t, tagsMap(map[string]string{"env": "prod"}), labelsToSet([]string{"env"}))
	if _, _, diags = plannedMetadata(ctx, config, noTags, noLabels); !diags.HasError() {
		t.Fatal("tags with labels: want a conflict error")
	}
}

func TestTagsFromLabelsPlanModifier_UnknownLabel(t *testing.T) {
	ctx := context.Background()
	labels := types.SetValueMust(types.StringType, []attr.Value{types.StringValue("env"), types.StringUnknown()})
	config := tagsTestVaultConfig(t, types.MapNull(types.StringType), labels)
	stateTags := tagsMap(map[string]string{"env": "prod"})
	req := planmodifier.MapRequest{
		Path:        path.Root("tags"),
		Config:      config,
		ConfigValue: types.MapNull(types.StringType),
		Plan:        tfsdk.Plan{Schema: config.Schema, Raw: config.Raw},
		// The state's labels match the known label, so without the unknown check the plan would keep
		// the state's tags.
		State:      tfsdk.State{Schema: config.Schema, Raw: tagsTestVaultConfig(t, stateTags, labelsToSet([]string{"env"})).Raw},
		StateValue: stateTags,
		PlanValue:  types.MapNull(types.StringType),
	}
	resp := planmodifier.MapResponse{PlanValue: req.PlanValue}
	tagsFromLabelsPlanModifier{}.PlanModifyMap(ctx, req, &resp)
	if resp.Diagnostics.HasError() || !resp.PlanValue.IsUnknown() {
		t.Fatalf("plan = %v, diags = %v; want unknown", resp.PlanValue, resp.Diagnostics)
	}
}

func TestValidateTagKeyFormat(t *testing.T) {
	const (
		whitespace = "cannot start or end with whitespace"
		firstRune  = "must start with a letter or a digit"
		characters = "can contain only letters, digits, spaces and the characters _ . : / + - @"
	)
	tests := []struct {
		key     string
		wantErr string
	}{
		{key: "env"},
		{key: "Product ID"},
		{key: "team/app"},
		{key: "user@x"},
		{key: "a_b.c:d/e+f-g"},
		{key: "1st"},
		{key: "équipe"},
		{key: "環境"},
		{key: "Ümlaut 2"},
		{key: "-", wantErr: firstRune},
		{key: "_x", wantErr: firstRune},
		{key: "@x", wantErr: firstRune},
		{key: "＠x", wantErr: firstRune},
		{key: "a=b", wantErr: characters},
		{key: "user＠x", wantErr: characters},
		{key: "a\tb", wantErr: characters},
		{key: " a", wantErr: whitespace},
		{key: "a ", wantErr: whitespace},
		{key: "\ta", wantErr: whitespace},
		{key: "a\n", wantErr: whitespace},
	}

	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			got := validateTagKeyFormat(test.key)
			if test.wantErr == "" && got != "" {
				t.Fatalf("validateTagKeyFormat(%q) = %q, want no error", test.key, got)
			}
			if test.wantErr != "" && !strings.Contains(got, test.wantErr) {
				t.Fatalf("validateTagKeyFormat(%q) = %q, want it to contain %q", test.key, got, test.wantErr)
			}
			if test.wantErr != "" && !strings.Contains(got, strconv.Quote(test.key)) {
				t.Fatalf("validateTagKeyFormat(%q) = %q, want it to name the key", test.key, got)
			}
		})
	}
}

func TestTagKeyFormatPlanModifier(t *testing.T) {
	ctx := context.Background()
	modify := func(configTags, stateTags types.Map) []string {
		config := tagsTestVaultConfig(t, configTags, types.SetNull(types.StringType))
		state := tfsdk.State{Schema: config.Schema, Raw: tftypes.NewValue(config.Schema.Type().TerraformType(ctx), nil)}
		if !stateTags.IsNull() {
			state.Raw = tagsTestVaultConfig(t, stateTags, types.SetNull(types.StringType)).Raw
		}
		req := planmodifier.MapRequest{
			Path:        path.Root("tags"),
			Config:      config,
			ConfigValue: configTags,
			Plan:        tfsdk.Plan{Schema: config.Schema, Raw: config.Raw},
			PlanValue:   configTags,
			State:       state,
			StateValue:  stateTags,
		}
		resp := planmodifier.MapResponse{PlanValue: req.PlanValue}
		tagKeyFormatPlanModifier{}.PlanModifyMap(ctx, req, &resp)
		if !resp.PlanValue.Equal(configTags) {
			t.Fatalf("plan = %v, want it unchanged", resp.PlanValue)
		}
		var details []string
		for _, d := range resp.Diagnostics.Errors() {
			details = append(details, d.Detail())
		}
		return details
	}
	noState := types.MapNull(types.StringType)

	if errs := modify(tagsMap(map[string]string{"env": "prod", "Product ID": "x"}), noState); len(errs) != 0 {
		t.Fatalf("valid keys on create: %v", errs)
	}
	if errs := modify(tagsMap(map[string]string{"a=b": "", "_x": "", "env": ""}), noState); len(errs) != 2 ||
		!strings.Contains(errs[0], `"_x"`) || !strings.Contains(errs[1], `"a=b"`) {
		t.Fatalf("invalid keys on create: %v", errs)
	}
	// A stored key can predate the format rule; the API accepts it when written back unchanged.
	stored := tagsMap(map[string]string{"legacy=key": "v"})
	if errs := modify(tagsMap(map[string]string{"legacy=key": "new value", "env": ""}), stored); len(errs) != 0 {
		t.Fatalf("stored key kept: %v", errs)
	}
	if errs := modify(tagsMap(map[string]string{"legacy=key": "", "new=key": ""}), stored); len(errs) != 1 || !strings.Contains(errs[0], `"new=key"`) {
		t.Fatalf("new invalid key next to a stored one: %v", errs)
	}
	if errs := modify(noState, stored); len(errs) != 0 {
		t.Fatalf("null tags: %v", errs)
	}
	if errs := modify(types.MapUnknown(types.StringType), noState); len(errs) != 0 {
		t.Fatalf("unknown tags: %v", errs)
	}
}
