package models

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// ByocRestrictedFactsModel is the registration of a restricted-access BYOC
// infrastructure, shared by the resource and the data source.
type ByocRestrictedFactsModel struct {
	ClusterName              types.String `tfsdk:"cluster_name"`
	PlatformNodeGroup        types.String `tfsdk:"platform_node_group"`
	AvailabilityZones        types.List   `tfsdk:"availability_zones"`
	NamespacePrefix          types.String `tfsdk:"namespace_prefix"`
	ExecutorRoleArn          types.String `tfsdk:"executor_role_arn"`
	NodeRoleArns             types.List   `tfsdk:"node_role_arns"`
	ImageMode                types.String `tfsdk:"image_mode"`
	ImageRegistry            types.String `tfsdk:"image_registry"`
	DataBucket               types.String `tfsdk:"data_bucket"`
	BackupBucket             types.String `tfsdk:"backup_bucket"`
	StorageRoleArn           types.String `tfsdk:"storage_role_arn"`
	ScraperEndpoint          types.String `tfsdk:"scraper_endpoint"`
	EnableMonitoring         types.Bool   `tfsdk:"enable_monitoring"`
	EnableSnapshotController types.Bool   `tfsdk:"enable_snapshot_controller"`
	EnableAutoscaler         types.Bool   `tfsdk:"enable_autoscaler"`
}

func ByocRestrictedFactsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"cluster_name":               types.StringType,
		"platform_node_group":        types.StringType,
		"availability_zones":         types.ListType{ElemType: types.StringType},
		"namespace_prefix":           types.StringType,
		"executor_role_arn":          types.StringType,
		"node_role_arns":             types.ListType{ElemType: types.StringType},
		"image_mode":                 types.StringType,
		"image_registry":             types.StringType,
		"data_bucket":                types.StringType,
		"backup_bucket":              types.StringType,
		"storage_role_arn":           types.StringType,
		"scraper_endpoint":           types.StringType,
		"enable_monitoring":          types.BoolType,
		"enable_snapshot_controller": types.BoolType,
		"enable_autoscaler":          types.BoolType,
	}
}

// ByocMergeReportedRestrictedFacts refreshes the facts the API reports and
// keeps prior's value for the ones it leaves out, so a fact applied with
// Terraform survives the read. Unknown prior values become null; nil
// reported facts (a standard infrastructure) keep prior as it is.
func ByocMergeReportedRestrictedFacts(ctx context.Context, reported *api.ByocReportedRestrictedFacts, prior types.Object) (types.Object, diag.Diagnostics) {
	if reported == nil {
		return ByocResolveUnknownRestrictedFacts(ctx, prior)
	}
	attrTypes := ByocRestrictedFactsAttrTypes()
	values := map[string]attr.Value{}
	for name, t := range attrTypes {
		values[name] = nullValueOf(t)
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		for name, value := range prior.Attributes() {
			if !value.IsUnknown() {
				values[name] = value
			}
		}
	}

	// The API stores facts trimmed, so a reported value that only drops the
	// configured surrounding whitespace keeps the configured spelling.
	var diags diag.Diagnostics
	setString := func(name string, v *string) {
		if v == nil {
			return
		}
		reportedValue := types.StringValue(*v)
		if !ByocFactValuesEquivalent(values[name], reportedValue) {
			values[name] = reportedValue
		}
	}
	setBool := func(name string, v *bool) {
		if v != nil {
			values[name] = types.BoolValue(*v)
		}
	}
	setList := func(name string, v []string) {
		if v == nil {
			return
		}
		list, d := stringListOrNull(ctx, v)
		diags.Append(d...)
		if !ByocFactValuesEquivalent(values[name], list) {
			values[name] = list
		}
	}
	setString("cluster_name", reported.ClusterName)
	setString("platform_node_group", reported.PlatformNodeGroup)
	setList("availability_zones", reported.AvailabilityZones)
	setString("namespace_prefix", reported.NamespacePrefix)
	setString("executor_role_arn", reported.ExecutorRoleArn)
	setList("node_role_arns", reported.NodeRoleArns)
	setString("image_mode", reported.ImageMode)
	setString("image_registry", reported.ImageRegistry)
	setString("data_bucket", reported.DataBucket)
	setString("backup_bucket", reported.BackupBucket)
	setString("storage_role_arn", reported.StorageRoleArn)
	setString("scraper_endpoint", reported.ScraperEndpoint)
	setBool("enable_monitoring", reported.EnableMonitoring)
	setBool("enable_snapshot_controller", reported.EnableSnapshotController)
	setBool("enable_autoscaler", reported.EnableAutoscaler)
	if diags.HasError() {
		return types.ObjectNull(attrTypes), diags
	}
	obj, d := types.ObjectValue(attrTypes, values)
	diags.Append(d...)
	return obj, diags
}

// ByocFactValuesEquivalent reports whether two fact values are equal once
// the surrounding whitespace of each string, or of each list entry, is
// trimmed, as the API does before storing a registration.
func ByocFactValuesEquivalent(a, b attr.Value) bool {
	if a.Equal(b) {
		return true
	}
	if a.IsNull() || a.IsUnknown() || b.IsNull() || b.IsUnknown() {
		return false
	}
	switch x := a.(type) {
	case types.String:
		y, ok := b.(types.String)
		return ok && strings.TrimSpace(x.ValueString()) == strings.TrimSpace(y.ValueString())
	case types.List:
		y, ok := b.(types.List)
		if !ok || len(x.Elements()) != len(y.Elements()) {
			return false
		}
		yElements := y.Elements()
		for i, element := range x.Elements() {
			if !ByocFactValuesEquivalent(element, yElements[i]) {
				return false
			}
		}
		return true
	}
	return false
}

// ByocRestrictedFactsFromObject builds the API facts from a known object,
// with surrounding whitespace trimmed. Null and unknown optional attributes
// are omitted so the API applies its defaults.
func ByocRestrictedFactsFromObject(ctx context.Context, obj types.Object) (*api.ByocRestrictedFacts, diag.Diagnostics) {
	var diags diag.Diagnostics
	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}
	var model ByocRestrictedFactsModel
	diags.Append(obj.As(ctx, &model, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}
	facts := &api.ByocRestrictedFacts{
		ClusterName:              strings.TrimSpace(model.ClusterName.ValueString()),
		PlatformNodeGroup:        knownStringPointer(model.PlatformNodeGroup),
		NamespacePrefix:          knownStringPointer(model.NamespacePrefix),
		ExecutorRoleArn:          knownStringPointer(model.ExecutorRoleArn),
		ImageMode:                strings.TrimSpace(model.ImageMode.ValueString()),
		ImageRegistry:            knownStringPointer(model.ImageRegistry),
		DataBucket:               strings.TrimSpace(model.DataBucket.ValueString()),
		BackupBucket:             strings.TrimSpace(model.BackupBucket.ValueString()),
		StorageRoleArn:           strings.TrimSpace(model.StorageRoleArn.ValueString()),
		ScraperEndpoint:          knownStringPointer(model.ScraperEndpoint),
		EnableMonitoring:         knownBoolPointer(model.EnableMonitoring),
		EnableSnapshotController: knownBoolPointer(model.EnableSnapshotController),
		EnableAutoscaler:         knownBoolPointer(model.EnableAutoscaler),
	}
	if !model.AvailabilityZones.IsNull() && !model.AvailabilityZones.IsUnknown() {
		diags.Append(model.AvailabilityZones.ElementsAs(ctx, &facts.AvailabilityZones, false)...)
	}
	if !model.NodeRoleArns.IsNull() && !model.NodeRoleArns.IsUnknown() {
		diags.Append(model.NodeRoleArns.ElementsAs(ctx, &facts.NodeRoleArns, false)...)
	}
	trimEach(facts.AvailabilityZones)
	trimEach(facts.NodeRoleArns)
	return facts, diags
}

// ByocResolveUnknownRestrictedFacts nulls attributes left unknown in a
// planned facts object, so the plan can be persisted when the read-back that
// would resolve them failed.
func ByocResolveUnknownRestrictedFacts(ctx context.Context, obj types.Object) (types.Object, diag.Diagnostics) {
	if obj.IsNull() {
		return obj, nil
	}
	if obj.IsUnknown() {
		return types.ObjectNull(ByocRestrictedFactsAttrTypes()), nil
	}
	attrTypes := ByocRestrictedFactsAttrTypes()
	values := map[string]attr.Value{}
	for name, value := range obj.Attributes() {
		if value.IsUnknown() {
			value = nullValueOf(attrTypes[name])
		}
		values[name] = value
	}
	return types.ObjectValue(attrTypes, values)
}

// ByocRestoreUnknownRestrictedFacts restores attributes left unknown in a
// planned facts object from the prior state, null included, so an update can
// be persisted when the read-back that would resolve them failed.
func ByocRestoreUnknownRestrictedFacts(ctx context.Context, planned, prior types.Object) (types.Object, diag.Diagnostics) {
	if planned.IsUnknown() {
		return prior, nil
	}
	if planned.IsNull() {
		return planned, nil
	}
	attrTypes := ByocRestrictedFactsAttrTypes()
	priorValues := map[string]attr.Value{}
	if !prior.IsNull() && !prior.IsUnknown() {
		priorValues = prior.Attributes()
	}
	values := map[string]attr.Value{}
	for name, value := range planned.Attributes() {
		if value.IsUnknown() {
			value = nullValueOf(attrTypes[name])
			if priorValue, ok := priorValues[name]; ok && !priorValue.IsUnknown() {
				value = priorValue
			}
		}
		values[name] = value
	}
	return types.ObjectValue(attrTypes, values)
}

type ByocConnectorModel struct {
	LastHeartbeatAt types.String `tfsdk:"last_heartbeat_at"`
	PlatformState   types.String `tfsdk:"platform_state"`
	PlatformDetail  types.String `tfsdk:"platform_detail"`
	Components      types.List   `tfsdk:"components"`
}

type ByocConnectorComponentModel struct {
	Name            types.String `tfsdk:"name"`
	State           types.String `tfsdk:"state"`
	Version         types.String `tfsdk:"version"`
	LastHeartbeatAt types.String `tfsdk:"last_heartbeat_at"`
}

func ByocConnectorComponentAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":              types.StringType,
		"state":             types.StringType,
		"version":           types.StringType,
		"last_heartbeat_at": types.StringType,
	}
}

func ByocConnectorAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"last_heartbeat_at": types.StringType,
		"platform_state":    types.StringType,
		"platform_detail":   types.StringType,
		"components":        types.ListType{ElemType: types.ObjectType{AttrTypes: ByocConnectorComponentAttrTypes()}},
	}
}

// ByocConnectorObjectFromAPI maps the connector liveness; nil (standard
// infrastructures) yields null.
func ByocConnectorObjectFromAPI(ctx context.Context, connector *api.ByocConnector) (types.Object, diag.Diagnostics) {
	if connector == nil {
		return types.ObjectNull(ByocConnectorAttrTypes()), nil
	}
	components := make([]ByocConnectorComponentModel, 0, len(connector.Components))
	for _, c := range connector.Components {
		components = append(components, ByocConnectorComponentModel{
			Name:            types.StringValue(c.Name),
			State:           types.StringValue(c.State),
			Version:         types.StringPointerValue(c.Version),
			LastHeartbeatAt: types.StringPointerValue(c.LastHeartbeatAt),
		})
	}
	var diags diag.Diagnostics
	componentList, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: ByocConnectorComponentAttrTypes()}, components)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(ByocConnectorAttrTypes()), diags
	}
	obj, d := types.ObjectValueFrom(ctx, ByocConnectorAttrTypes(), ByocConnectorModel{
		LastHeartbeatAt: types.StringPointerValue(connector.LastHeartbeatAt),
		PlatformState:   types.StringPointerValue(connector.PlatformState),
		PlatformDetail:  types.StringPointerValue(connector.PlatformDetail),
		Components:      componentList,
	})
	diags.Append(d...)
	return obj, diags
}

func stringListOrNull(ctx context.Context, values []string) (types.List, diag.Diagnostics) {
	if values == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(ctx, types.StringType, values)
}

func knownStringPointer(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	trimmed := strings.TrimSpace(v.ValueString())
	return &trimmed
}

func trimEach(values []string) {
	for i, value := range values {
		values[i] = strings.TrimSpace(value)
	}
}

func knownBoolPointer(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}

func nullValueOf(t attr.Type) attr.Value {
	switch t := t.(type) {
	case types.ListType:
		return types.ListNull(t.ElemType)
	case basetypes.BoolType:
		return types.BoolNull()
	default:
		return types.StringNull()
	}
}
