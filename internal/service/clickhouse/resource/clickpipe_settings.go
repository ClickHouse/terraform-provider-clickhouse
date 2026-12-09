package resource

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

// The ClickPipes API returns every setting a pipe stores, including the ones
// the server fills in on its own (for example a default
// object_storage_concurrency). `settings` is not a computed attribute, so
// Terraform requires its state to match the configuration key for key. State
// therefore holds only the settings the configuration sets; the rest of what
// the API returns is left out.

// clickPipeSettingsAttributes returns the top-level keys of a `settings` value.
// The second result is false when the value holds no object at all.
func clickPipeSettingsAttributes(settings types.Dynamic) (map[string]attr.Value, bool) {
	object, ok := settings.UnderlyingValue().(types.Object)
	if !ok || object.IsNull() || object.IsUnknown() {
		return nil, false
	}
	return object.Attributes(), true
}

// managedClickPipeSettings narrows the settings the API returned to the keys
// in managed: the planned settings on create and update, the prior state on
// read.
func managedClickPipeSettings(ctx context.Context, managed types.Dynamic, apiSettings map[string]any) types.Dynamic {
	managedAttributes, ok := clickPipeSettingsAttributes(managed)
	if !ok {
		return types.DynamicNull()
	}

	elements := make(map[string]attr.Value, len(managedAttributes))
	attrTypes := make(map[string]attr.Type, len(managedAttributes))
	for key := range managedAttributes {
		value, returned := apiSettings[key]
		if !returned {
			continue
		}
		elements[key] = utils.ConvertJSONValueToTerraform(value)
		attrTypes[key] = elements[key].Type(ctx)
	}

	// attrTypes is derived from elements, so building the object cannot fail.
	object, _ := types.ObjectValue(attrTypes, elements)
	return types.DynamicValue(object)
}

// clickPipeSettingsInclude reports whether current holds every setting in
// wanted with the same value.
func clickPipeSettingsInclude(current, wanted map[string]attr.Value) bool {
	for key, value := range wanted {
		if existing, ok := current[key]; !ok || !value.Equal(existing) {
			return false
		}
	}
	return true
}

// clickPipeSettingsUpdate returns the settings an update has to send, or none
// when the ClickPipe already has every planned value.
//
// The settings endpoint merges the keys it receives and cannot unset one, so a
// setting that left the configuration is not sent: the ClickPipe keeps it. That
// also means an empty update, which the API rejects, is never sent.
func (c *ClickPipeResource) clickPipeSettingsUpdate(ctx context.Context, plan, state models.ClickPipeResourceModel) (map[string]any, error) {
	planned, _ := clickPipeSettingsAttributes(plan.Settings)
	tracked, _ := clickPipeSettingsAttributes(state.Settings)
	if clickPipeSettingsInclude(tracked, planned) {
		return map[string]any{}, nil
	}

	// State does not track a setting until the configuration sets it (the same
	// holds after an import), so the ClickPipe may already have the planned
	// value. Ask the API before sending it again.
	clickPipe, err := c.client.GetClickPipe(ctx, state.ServiceID.ValueString(), state.ID.ValueString())
	if err != nil {
		return nil, fmt.Errorf("read current ClickPipe settings: %w", err)
	}
	current := make(map[string]attr.Value, len(clickPipe.Settings))
	for key, value := range clickPipe.Settings {
		current[key] = utils.ConvertJSONValueToTerraform(value)
	}
	if clickPipeSettingsInclude(current, planned) {
		return map[string]any{}, nil
	}

	settings := make(map[string]any, len(planned))
	for key, value := range planned {
		settings[key] = utils.ConvertTerraformValueToJSON(value)
	}
	return settings, nil
}

// warnAboutSettingsLeavingState explains a plan that drops settings from
// state. The plan renders them as removed, which reads as a reset the settings
// endpoint cannot perform.
func warnAboutSettingsLeavingState(response *resource.ModifyPlanResponse, plan, state models.ClickPipeResourceModel) {
	if plan.Settings.IsUnknown() || response.Diagnostics.HasError() {
		return
	}

	planned, _ := clickPipeSettingsAttributes(plan.Settings)
	tracked, _ := clickPipeSettingsAttributes(state.Settings)
	var leaving []string
	for key := range tracked {
		if _, ok := planned[key]; !ok {
			leaving = append(leaving, key)
		}
	}
	if len(leaving) == 0 {
		return
	}
	slices.Sort(leaving)

	response.Diagnostics.AddWarning(
		"ClickPipe settings are not reset",
		fmt.Sprintf(
			"These settings are in the Terraform state but not in the configuration: %s. "+
				"Terraform stops tracking them. The ClickPipes API cannot unset a setting, so an existing ClickPipe keeps their current values. "+
				"To change one, set it to the value you want.",
			strings.Join(leaving, ", "),
		),
	)
}
