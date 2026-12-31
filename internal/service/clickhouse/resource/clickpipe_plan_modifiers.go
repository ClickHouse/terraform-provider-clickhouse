package resource

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// requiresReplaceIfSourceTypeChanges is a custom plan modifier that requires replacement
// only when the source type changes (null → non-null or non-null → null), but allows
// updates to fields within the same source type.
type requiresReplaceIfSourceTypeChanges struct{}

func (r requiresReplaceIfSourceTypeChanges) Description(ctx context.Context) string {
	return "Requires replacement if the source type changes (e.g., switching from Kafka to Postgres)."
}

func (r requiresReplaceIfSourceTypeChanges) MarkdownDescription(ctx context.Context) string {
	return "Requires replacement if the source type changes (e.g., switching from Kafka to Postgres)."
}

func (r requiresReplaceIfSourceTypeChanges) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	// If we're creating or destroying the entire resource, don't need to check
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	// Check if this source type attribute is transitioning between null and non-null
	stateIsNull := req.StateValue.IsNull()
	planIsNull := req.PlanValue.IsNull()

	// If transitioning from null to non-null or vice versa, this means the source type
	// is changing (e.g., kafka → postgres), so require replacement
	if stateIsNull != planIsNull {
		resp.RequiresReplace = true
	}

	// If both are non-null (values changing within same source type), no replacement needed
	// If both are null (staying null), no replacement needed
}

type requiresReplaceIfSchemaRegistryChanges struct{}

func (r requiresReplaceIfSchemaRegistryChanges) Description(_ context.Context) string {
	return "Requires replacement if the schema registry changes (it is immutable after creation). " +
		"Credential differences are ignored while the state holds no credentials (fresh import)."
}

func (r requiresReplaceIfSchemaRegistryChanges) MarkdownDescription(ctx context.Context) string {
	return r.Description(ctx)
}

func (r requiresReplaceIfSchemaRegistryChanges) PlanModifyObject(_ context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	// If we're creating or destroying the entire resource, don't need to check
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}

	state, plan := req.StateValue, req.PlanValue
	// Never plan a destructive replacement on an unknown value, but warn
	if plan.IsUnknown() {
		addUnknownSchemaRegistryWarning(req.Path, resp)
		return
	}
	if state.IsNull() && plan.IsNull() {
		return
	}
	// Adding a registry to a pipe without one (or removing it) is an immutable change.
	if state.IsNull() != plan.IsNull() {
		resp.RequiresReplace = true
		return
	}

	stateAttrs, planAttrs := state.Attributes(), plan.Attributes()
	for name, stateVal := range stateAttrs {
		if name == "credentials" {
			continue
		}
		planVal, ok := planAttrs[name]
		if !ok {
			resp.RequiresReplace = true
			return
		}
		// A value not known until apply (e.g. url from another resource's output) can't
		// prove a change; warn rather than force a destructive replacement on a guess.
		// The glue block is known even when one of its attributes (e.g. role_arn from an
		// aws_iam_role output) is not, so check inside it too.
		if containsUnknown(planVal) {
			addUnknownSchemaRegistryWarning(req.Path, resp)
			return
		}
		// State written before `type` existed holds null, which has always meant a Confluent registry.
		if name == "type" && stateVal.IsNull() {
			stateVal = types.StringValue(api.ClickPipeKafkaSchemaRegistryTypeConfluent)
		}
		if !planVal.Equal(stateVal) {
			resp.RequiresReplace = true
			return
		}
	}

	// Credentials: compare only once state holds them.
	// `terraform import` cannot read credentials, so the first post-import plan sees config
	// credentials against null state credentials; that difference alone must not force a replacement.
	stateCreds, ok := stateAttrs["credentials"].(types.Object)
	if !ok || stateCreds.IsNull() {
		return
	}
	planCreds, ok := planAttrs["credentials"].(types.Object)
	if !ok {
		return
	}
	if planCreds.IsUnknown() {
		addUnknownSchemaRegistryWarning(req.Path, resp)
		return
	}
	if credentialsObjectChanged(planCreds, stateCreds) {
		resp.RequiresReplace = true
	}
}

// containsUnknown reports whether value is unknown or is an object with an unknown attribute at any depth.
func containsUnknown(value attr.Value) bool {
	if value.IsUnknown() {
		return true
	}
	object, ok := value.(types.Object)
	if !ok || object.IsNull() {
		return false
	}
	for _, attribute := range object.Attributes() {
		if containsUnknown(attribute) {
			return true
		}
	}
	return false
}

func addUnknownSchemaRegistryWarning(p path.Path, resp *planmodifier.ObjectResponse) {
	resp.Diagnostics.AddAttributeWarning(
		p,
		"Schema registry change cannot be determined",
		"The planned schema registry value is not known until apply, so the provider cannot tell "+
			"whether it differs from the pipe's immutable schema registry. Unknown values are recorded "+
			"in state but are never sent to the API, so the live pipe keeps its current schema registry. "+
			"To change the schema registry, recreate the pipe.",
	)
}

// planStateAttribute decides the planned `state` and must run as ModifyPlan's
// final step: the framework marks `state` Unknown whenever the proposed plan
// differs from prior state, even when ModifyPlan's repairs resolve the
// difference. Keep the prior value when nothing else changed so unchanged
// pipes plan as no-ops; otherwise leave it Unknown because an update may
// settle in a transient state (e.g., Snapshot).
func (c *ClickPipeResource) planStateAttribute(ctx context.Context, request resource.ModifyPlanRequest, response *resource.ModifyPlanResponse) {
	if request.State.Raw.IsNull() || request.Plan.Raw.IsNull() || response.Diagnostics.HasError() {
		return
	}

	var priorState types.String
	response.Diagnostics.Append(request.State.GetAttribute(ctx, path.Root("state"), &priorState)...)
	response.Diagnostics.Append(response.Plan.SetAttribute(ctx, path.Root("state"), priorState)...)
	if !response.Plan.Raw.Equal(request.State.Raw) {
		response.Diagnostics.Append(response.Plan.SetAttribute(ctx, path.Root("state"), types.StringUnknown())...)
	}
}

// useJsonNativeFormatRequiresReplace forces replacement when use_json_native_format changes,
// except null -> false: state written before the attribute existed is null, and false is the
// API default, so that transition is not a real change.
func useJsonNativeFormatRequiresReplace() planmodifier.Bool {
	return boolplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.ValueBool()
		},
		"Requires replacement if the value changes, except from unset to false (the API default).",
		"Requires replacement if the value changes, except from unset to `false` (the API default).",
	)
}

// requiresReplaceIfBigQuerySnapshot replaces a BigQuery pipe whose
// table_mappings change in snapshot replication mode: the API only adds,
// removes and resyncs tables of CDC pipes.
func requiresReplaceIfBigQuerySnapshot() planmodifier.List {
	return listplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
			var replicationMode types.String
			resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, req.Path.ParentPath().AtName("settings").AtName("replication_mode"), &replicationMode)...)
			resp.RequiresReplace = replicationMode.ValueString() == api.ClickPipeReplicationModeSnapshot
		},
		"Requires replacement if table_mappings change in snapshot replication mode.",
		"Requires replacement if `table_mappings` change in `snapshot` replication mode.",
	)
}

// bigQueryDefaultSyncIntervalSeconds is the sync interval the API gives a
// BigQuery CDC pipe when none is set.
const bigQueryDefaultSyncIntervalSeconds = 60

// bigQuerySyncIntervalPlanModifier plans an unconfigured BigQuery
// sync_interval_seconds. The API reads it back as null while sync_cron is
// set, and only clears sync_cron when sync_interval_seconds is sent, so:
//   - with sync_cron configured, it is null;
//   - with sync_cron removed, it goes back to the default, which Update sends;
//   - otherwise it keeps its state value, as UseStateForUnknown does, even a
//     null one: snapshot pipes have no sync interval.
type bigQuerySyncIntervalPlanModifier struct{}

func (m bigQuerySyncIntervalPlanModifier) Description(_ context.Context) string {
	return "Null while sync_cron is set, the default once sync_cron is removed, otherwise the prior state value."
}

func (m bigQuerySyncIntervalPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m bigQuerySyncIntervalPlanModifier) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	cronPath := req.Path.ParentPath().AtName("sync_cron")
	var syncCron types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, cronPath, &syncCron)...)
	if resp.Diagnostics.HasError() || syncCron.IsUnknown() {
		return
	}
	if !syncCron.IsNull() {
		resp.PlanValue = types.Int64Null()
		return
	}
	if req.State.Raw.IsNull() {
		return
	}
	var priorSyncCron types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, cronPath, &priorSyncCron)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if req.StateValue.IsNull() && !priorSyncCron.IsNull() {
		resp.PlanValue = types.Int64Value(bigQueryDefaultSyncIntervalSeconds)
		return
	}
	resp.PlanValue = req.StateValue
}
