package provider

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Vaults and backup policies carry key-value tags. The older labels attribute is a deprecated view of
// the tag keys: the API returns the sorted tag keys as labels, and a write that sends only labels
// replaces the key set, keeps the values of the keys it retains and gives new keys an empty value.

const (
	maxTags              = 50
	maxTagKeyLength      = 128
	maxTagValueLength    = 256
	reservedTagKeyPrefix = "eon:"

	tagsAttributeDescription = "Key-value tags for the %[1]s, used for filtering and search. " +
		"They don't affect backup behavior, access control, or the tags Eon sets on your cloud resources. " +
		"Up to 50 tags. A key has 1 to 128 characters, starts with a letter or a digit, contains only letters, digits, spaces " +
		"and the characters `_ . : / + - @`, does not end with a space and must not start with `eon:`; a value has up to 256 characters. " +
		"Keys the %[1]s already has keep working even if they don't follow this format. " +
		"Conflicts with `labels`."
	labelsAttributeDescription = "**Deprecated**: use `tags`. Support for `labels` ends on March 31, 2027. User-defined metadata labels, used for filtering and search only. " +
		"When `tags` is set, this attribute holds the sorted tag keys. Conflicts with `tags`."
	labelsDeprecationMessage = "Use tags instead. Support for labels ends on March 31, 2027, and labels will be removed in a later version; " +
		"labels = [\"a\", \"b\"] is equivalent to tags = { a = \"\", b = \"\" }."
)

// tagsFromMap reads a tags map into the map the SDK takes. A null or unknown map yields nil, which
// the callers treat as "tags not supplied"; a known empty map yields an empty, non-nil map.
func tagsFromMap(value types.Map) map[string]string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}

	tags := make(map[string]string, len(value.Elements()))
	for key, element := range value.Elements() {
		if str, ok := element.(types.String); ok && !str.IsNull() && !str.IsUnknown() {
			tags[key] = str.ValueString()
		}
	}

	return tags
}

// tagsToState turns the API's tags into state. No tags become null, except when the prior value (the
// plan or the previous state) is a known empty map: then the empty map is kept, so `tags = {}` in the
// configuration does not produce an inconsistent result or a perpetual diff.
func tagsToState(tags map[string]string, prior types.Map) types.Map {
	if len(tags) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return types.MapValueMust(types.StringType, map[string]attr.Value{})
		}
		return types.MapNull(types.StringType)
	}

	elements := make(map[string]attr.Value, len(tags))
	for key, value := range tags {
		elements[key] = types.StringValue(value)
	}

	return types.MapValueMust(types.StringType, elements)
}

// labelsToState turns the API's labels into state, keeping a known empty prior set for the same reason
// tagsToState keeps an empty map.
func labelsToState(labels []string, prior types.Set) types.Set {
	if len(labels) == 0 && !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
		return types.SetValueMust(types.StringType, []attr.Value{})
	}

	return labelsToSet(labels)
}

// metadataToWrite decides what a write sends from the configured tags and labels. Configured tags win
// and are returned as a non-nil map, empty included. Otherwise non-empty labels are returned. With
// neither set, an empty, non-nil tags map is returned, which clears the tags on an update.
func metadataToWrite(tags types.Map, labels types.Set) (map[string]string, []string) {
	if configured := tagsFromMap(tags); configured != nil {
		return configured, nil
	}

	if configured := labelsFromSet(labels); len(configured) > 0 {
		return nil, configured
	}

	return map[string]string{}, nil
}

// configuredMetadata reads the tags and labels attributes from the configuration and returns what a
// write sends, as metadataToWrite does. The configuration, not the plan, is the source: the plan fills
// in labels from tags (and tags from state in labels-only mode), which would hide which one the user set.
func configuredMetadata(ctx context.Context, config tfsdk.Config) (map[string]string, []string, diag.Diagnostics) {
	var tags types.Map
	var labels types.Set

	diags := config.GetAttribute(ctx, path.Root("tags"), &tags)
	diags.Append(config.GetAttribute(ctx, path.Root("labels"), &labels)...)
	if diags.HasError() {
		return nil, nil, diags
	}

	if bothMetadataSet(tags, labels) {
		diags.Append(conflictingMetadataError())
		return nil, nil, diags
	}

	tagsToSend, labelsToSend := metadataToWrite(tags, labels)
	return tagsToSend, labelsToSend, diags
}

// plannedMetadata returns what an update sends. The configuration says which attribute the user set
// (tags, or the deprecated labels), and the plan gives the values: with lifecycle.ignore_changes the
// plan keeps the state value while the configuration still holds the ignored edit, and the update must
// write what was planned. With neither attribute set, it returns an empty tags map, which clears the tags.
func plannedMetadata(ctx context.Context, config tfsdk.Config, planTags types.Map, planLabels types.Set) (map[string]string, []string, diag.Diagnostics) {
	var configTags types.Map
	var configLabels types.Set

	diags := config.GetAttribute(ctx, path.Root("tags"), &configTags)
	diags.Append(config.GetAttribute(ctx, path.Root("labels"), &configLabels)...)
	if diags.HasError() {
		return nil, nil, diags
	}
	if bothMetadataSet(configTags, configLabels) {
		diags.Append(conflictingMetadataError())
		return nil, nil, diags
	}

	if !configLabels.IsNull() {
		if labels := labelsFromSet(planLabels); len(labels) > 0 {
			return nil, labels, diags
		}
		return map[string]string{}, nil, diags
	}

	tags := tagsFromMap(planTags)
	if tags == nil {
		tags = map[string]string{}
	}
	return tags, nil, diags
}

// bothMetadataSet reports whether tags and labels are both known and set. An unknown value can still
// resolve to null, so it is not a conflict yet; the check runs again once the values are known.
func bothMetadataSet(tags types.Map, labels types.Set) bool {
	return !tags.IsNull() && !tags.IsUnknown() && !labels.IsNull() && !labels.IsUnknown()
}

func conflictingMetadataError() diag.Diagnostic {
	return diag.NewAttributeErrorDiagnostic(path.Root("tags"), "Conflicting Attributes",
		"Set either tags or labels, not both. labels is deprecated: move its values to tags as keys with empty values.")
}

// validateTag returns why a tag key and value are rejected, or "" when the API accepts them.
func validateTag(key, value string) string {
	switch {
	case strings.TrimSpace(key) == "":
		return "tag keys cannot be empty"
	case strings.ContainsRune(key, 0):
		return fmt.Sprintf("tag key %q cannot contain a null character", key)
	case utf8.RuneCountInString(key) > maxTagKeyLength:
		return fmt.Sprintf("tag key %q exceeds %d characters", key, maxTagKeyLength)
	case strings.HasPrefix(strings.ToLower(key), reservedTagKeyPrefix):
		return fmt.Sprintf("tag key %q cannot start with %q, which is reserved for Eon", key, reservedTagKeyPrefix)
	case strings.ContainsRune(value, 0):
		return fmt.Sprintf("the value of tag %q cannot contain a null character", key)
	case utf8.RuneCountInString(value) > maxTagValueLength:
		return fmt.Sprintf("the value of tag %q exceeds %d characters", key, maxTagValueLength)
	}

	return ""
}

// tagKeyPattern is the API's format for new tag keys: Unicode letters and digits, spaces and
// _ . : / + - @, starting with a letter or a digit.
var tagKeyPattern = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.:/+\-@]*$`)

// validateTagKeyFormat returns why the API rejects a new tag key's format, or "" when it accepts it.
// Keys stored before the format rule are accepted when written back unchanged, so callers check only
// keys the resource does not have yet.
func validateTagKeyFormat(key string) string {
	first, _ := utf8.DecodeRuneInString(key)
	last, _ := utf8.DecodeLastRuneInString(key)

	switch {
	case key == "":
		return ""
	case unicode.IsSpace(first) || unicode.IsSpace(last):
		return fmt.Sprintf("tag key %q cannot start or end with whitespace", key)
	case !unicode.IsLetter(first) && !unicode.IsNumber(first):
		return fmt.Sprintf("tag key %q must start with a letter or a digit", key)
	case !tagKeyPattern.MatchString(key):
		return fmt.Sprintf("tag key %q can contain only letters, digits, spaces and the characters _ . : / + - @", key)
	}

	return ""
}

// tagsValidator checks the tags against the API's limits, and rejects tags set together with labels.
type tagsValidator struct{}

var _ validator.Map = tagsValidator{}

func (tagsValidator) Description(_ context.Context) string {
	return "tags must meet the API limits and cannot be set together with labels"
}

func (v tagsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (tagsValidator) ValidateMap(ctx context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() {
		return
	}

	var labels types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("labels"), &labels)...)
	if bothMetadataSet(req.ConfigValue, labels) {
		resp.Diagnostics.Append(conflictingMetadataError())
		return
	}

	if req.ConfigValue.IsUnknown() {
		return
	}

	elements := req.ConfigValue.Elements()
	if len(elements) > maxTags {
		resp.Diagnostics.AddAttributeError(req.Path, "Too Many Tags",
			fmt.Sprintf("A maximum of %d tags is allowed, got %d.", maxTags, len(elements)))
	}

	for _, key := range slices.Sorted(maps.Keys(elements)) {
		value, ok := elements[key].(types.String)
		if !ok || value.IsUnknown() {
			continue
		}
		if value.IsNull() {
			resp.Diagnostics.AddAttributeError(req.Path.AtMapKey(key), "Invalid Tag",
				fmt.Sprintf("the value of tag %q cannot be null: use an empty string, or remove the key", key))
			continue
		}
		if reason := validateTag(key, value.ValueString()); reason != "" {
			resp.Diagnostics.AddAttributeError(req.Path.AtMapKey(key), "Invalid Tag", reason)
		}
	}
}

// tagKeyFormatPlanModifier rejects new tag keys that do not match the API's key format. It runs at
// plan time rather than in tagsValidator because it needs the prior state: keys the resource already
// has can predate the format rule, and the API accepts them when they are written back unchanged.
type tagKeyFormatPlanModifier struct{}

var _ planmodifier.Map = tagKeyFormatPlanModifier{}

func (tagKeyFormatPlanModifier) Description(_ context.Context) string {
	return "Rejects new tag keys that do not match the API's key format; keys already in state are kept."
}

func (m tagKeyFormatPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (tagKeyFormatPlanModifier) PlanModifyMap(_ context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if req.Plan.Raw.IsNull() || req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	var stored map[string]attr.Value
	if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() {
		stored = req.StateValue.Elements()
	}

	for _, key := range slices.Sorted(maps.Keys(req.ConfigValue.Elements())) {
		if _, ok := stored[key]; ok {
			continue
		}
		if reason := validateTagKeyFormat(key); reason != "" {
			resp.Diagnostics.AddAttributeError(req.Path.AtMapKey(key), "Invalid Tag", reason)
		}
	}
}

// labelsFromTagsPlanModifier plans labels as the sorted tag keys when labels is not configured, which
// is what the API returns, so a configuration that sets only tags has no perpetual diff on labels.
type labelsFromTagsPlanModifier struct{}

var _ planmodifier.Set = labelsFromTagsPlanModifier{}

func (labelsFromTagsPlanModifier) Description(_ context.Context) string {
	return "When labels is not configured, plans it as the sorted keys of tags."
}

func (m labelsFromTagsPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (labelsFromTagsPlanModifier) PlanModifySet(ctx context.Context, req planmodifier.SetRequest, resp *planmodifier.SetResponse) {
	if req.Plan.Raw.IsNull() || !req.ConfigValue.IsNull() {
		return
	}

	var tags types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("tags"), &tags)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if tags.IsUnknown() {
		resp.PlanValue = types.SetUnknown(types.StringType)
		return
	}

	// With tags null too, both are unset and the write clears the tags, so labels become null.
	resp.PlanValue = labelsToSet(slices.Sorted(maps.Keys(tags.Elements())))
}

// tagsFromLabelsPlanModifier plans tags when tags is not configured. With labels unset too, the write
// clears the tags, so they plan as null. With labels set (the deprecated mode), the API derives the
// tags: they keep their state while the labels are unchanged and are unknown after a label change.
type tagsFromLabelsPlanModifier struct{}

var _ planmodifier.Map = tagsFromLabelsPlanModifier{}

func (tagsFromLabelsPlanModifier) Description(_ context.Context) string {
	return "When tags is not configured, plans it from labels: null without labels, otherwise derived by the API."
}

func (m tagsFromLabelsPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (tagsFromLabelsPlanModifier) PlanModifyMap(ctx context.Context, req planmodifier.MapRequest, resp *planmodifier.MapResponse) {
	if req.Plan.Raw.IsNull() || !req.ConfigValue.IsNull() {
		return
	}

	var labels types.Set
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("labels"), &labels)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A label that is not known yet (for example another resource's ID) can change the tag keys.
	if labels.IsUnknown() || slices.ContainsFunc(labels.Elements(), attr.Value.IsUnknown) {
		resp.PlanValue = types.MapUnknown(types.StringType)
		return
	}

	configuredLabels := labelsFromSet(labels)
	if len(configuredLabels) == 0 {
		resp.PlanValue = types.MapNull(types.StringType)
		return
	}

	if !req.State.Raw.IsNull() && !req.StateValue.IsUnknown() {
		var stateLabels types.Set
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("labels"), &stateLabels)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if labelsEqual(labelsFromSet(stateLabels), configuredLabels) {
			resp.PlanValue = req.StateValue
			return
		}
	}

	resp.PlanValue = types.MapUnknown(types.StringType)
}
