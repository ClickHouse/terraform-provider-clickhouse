package resource

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// In-place updates of BigQuery pipes. The API PATCH only takes the CDC
// settings below and the table mappings to add, remove and resync, for pipes
// that are paused and not in snapshot replication mode. Every other BigQuery
// attribute forces a replacement, except snapshot_staging_path and
// credentials, which the API cannot change and ModifyPlan rejects.

// bigQueryUpdatableSettings are the settings the API changes in place.
var bigQueryUpdatableSettings = []string{
	"sync_interval_seconds",
	"sync_cron",
	"query_cdc_pull_sync_parallelism",
	"sync_delay_seconds",
	"pull_window_size_seconds",
}

// bigQueryTableMappingKey identifies a BigQuery mapping by source table, as the API does.
func bigQueryTableMappingKey(m models.ClickPipeBigQueryTableMappingModel) string {
	return fmt.Sprintf("%s.%s", m.SourceDatasetName.ValueString(), m.SourceTable.ValueString())
}

// bigQueryTableMappingChange is sqlTableMappingChange for BigQuery mappings.
func bigQueryTableMappingChange(prior, planned models.ClickPipeBigQueryTableMappingModel) string {
	switch {
	case prior.TargetTable.ValueString() != planned.TargetTable.ValueString():
		return clickPipeTargetTable
	case !sameSet(prior.ExcludedColumns, planned.ExcludedColumns):
		return "excluded_columns"
	case !sameList(prior.SortingKeys, planned.SortingKeys):
		return "sorting_keys"
	case !prior.UseCustomSortingKey.Equal(planned.UseCustomSortingKey):
		return "use_custom_sorting_key"
	case !prior.TableEngine.Equal(planned.TableEngine):
		return "table_engine"
	case !prior.QueryCDCWatermarkColumn.Equal(planned.QueryCDCWatermarkColumn):
		return "query_cdc_watermark_column"
	case !prior.EventsFunction.Equal(planned.EventsFunction):
		return "events_function"
	}
	return ""
}

func bigQueryTableMappingDeltas(ctx context.Context, diagnostics *diag.Diagnostics, planList, stateList types.List) (toAdd []api.ClickPipeBigQueryTableMapping, toRemove []api.ClickPipeBigQueryTableRef, toResync []api.ClickPipeBigQueryTableMapping) {
	resync := func(prior, planned models.ClickPipeBigQueryTableMappingModel) bool {
		return resyncVersionChanged(prior.ResyncVersion, planned.ResyncVersion)
	}
	add, remove, res := tableMappingDeltas(ctx, diagnostics, planList, stateList, bigQueryTableMappingKey, resync)
	toAPI := func(m models.ClickPipeBigQueryTableMappingModel) api.ClickPipeBigQueryTableMapping {
		return convertBigQueryTableMappingModelToAPI(ctx, diagnostics, m)
	}
	toRef := func(m models.ClickPipeBigQueryTableMappingModel) api.ClickPipeBigQueryTableRef {
		return api.ClickPipeBigQueryTableRef{SourceDatasetName: m.SourceDatasetName.ValueString(), SourceTable: m.SourceTable.ValueString()}
	}
	return convertAll(add, toAPI), convertAll(remove, toRef), convertAll(res, toAPI)
}

func convertBigQueryTableMappingModelToAPI(ctx context.Context, diagnostics *diag.Diagnostics, mappingModel models.ClickPipeBigQueryTableMappingModel) api.ClickPipeBigQueryTableMapping {
	mapping := api.ClickPipeBigQueryTableMapping{
		SourceDatasetName: mappingModel.SourceDatasetName.ValueString(),
		SourceTable:       mappingModel.SourceTable.ValueString(),
		TargetTable:       mappingModel.TargetTable.ValueString(),
	}

	if !mappingModel.ExcludedColumns.IsNull() && len(mappingModel.ExcludedColumns.Elements()) > 0 {
		excludedCols := make([]string, len(mappingModel.ExcludedColumns.Elements()))
		diagnostics.Append(mappingModel.ExcludedColumns.ElementsAs(ctx, &excludedCols, false)...)
		mapping.ExcludedColumns = excludedCols
	}

	if !mappingModel.UseCustomSortingKey.IsNull() {
		val := mappingModel.UseCustomSortingKey.ValueBool()
		mapping.UseCustomSortingKey = &val
	}

	if !mappingModel.SortingKeys.IsNull() && len(mappingModel.SortingKeys.Elements()) > 0 {
		sortingKeys := make([]string, len(mappingModel.SortingKeys.Elements()))
		diagnostics.Append(mappingModel.SortingKeys.ElementsAs(ctx, &sortingKeys, false)...)
		mapping.SortingKeys = sortingKeys
	}

	if !mappingModel.TableEngine.IsNull() {
		mapping.TableEngine = mappingModel.TableEngine.ValueStringPointer()
	}

	if !mappingModel.QueryCDCWatermarkColumn.IsNull() && !mappingModel.QueryCDCWatermarkColumn.IsUnknown() {
		mapping.QueryCDCWatermarkColumn = mappingModel.QueryCDCWatermarkColumn.ValueStringPointer()
	}

	if !mappingModel.EventsFunction.IsNull() && !mappingModel.EventsFunction.IsUnknown() {
		mapping.EventsFunction = mappingModel.EventsFunction.ValueStringPointer()
	}

	return mapping
}

// bigQueryReplacementPlanned reports whether plan changes a BigQuery
// attribute that forces a replacement: any setting the API cannot change in
// place, the authentication or the project. ModifyPlan cannot see the
// framework's RequiresReplace, so it checks this before rejecting changes
// that would be invalid in place.
func bigQueryReplacementPlanned(plan, state models.ClickPipeBigQuerySourceModel) bool {
	if !plan.Authentication.Equal(state.Authentication) || !plan.ProjectID.Equal(state.ProjectID) {
		return true
	}
	if plan.Settings.IsUnknown() || state.Settings.IsUnknown() {
		return true
	}
	stateSettings := state.Settings.Attributes()
outer:
	for name, planValue := range plan.Settings.Attributes() {
		for _, updatable := range bigQueryUpdatableSettings {
			if name == updatable {
				continue outer
			}
		}
		if !planValue.Equal(stateSettings[name]) {
			return true
		}
	}
	return false
}

// bigQueryImmutableChange returns the attribute plan changes that the API
// cannot update and that does not force a replacement, or "" when there is
// none. Unknown values are not compared: Update checks them again once known.
// Credentials set in a state that holds none, as after an import, are no
// change: the API does not return them.
func bigQueryImmutableChange(plan, state models.ClickPipeBigQuerySourceModel) string {
	if !plan.SnapshotStagingPath.IsUnknown() && !plan.SnapshotStagingPath.Equal(state.SnapshotStagingPath) {
		return "snapshot_staging_path"
	}
	if !plan.Credentials.IsUnknown() && !state.Credentials.IsNull() && !plan.Credentials.Equal(state.Credentials) {
		return "credentials"
	}
	return ""
}

func addBigQueryImmutableChangeError(diagnostics *diag.Diagnostics, attribute string) {
	diagnostics.AddAttributeError(
		path.Root("source").AtName("bigquery").AtName(attribute),
		"BigQuery ClickPipe attribute cannot be updated",
		fmt.Sprintf("%s of a BigQuery ClickPipe cannot be changed in place. Revert the change, or recreate the ClickPipe, e.g. with terraform apply -replace, which loads every table again.", attribute),
	)
}

// validateBigQueryPlan rejects BigQuery changes that the API cannot apply in
// place. Changes that come with a replacement are not checked: that is any
// change to an attribute that forces one, which includes table_mappings in
// snapshot replication mode.
func validateBigQueryPlan(ctx context.Context, diagnostics *diag.Diagnostics, planObj, stateObj types.Object, stopped bool) {
	var planModel, stateModel models.ClickPipeBigQuerySourceModel
	if diags := planObj.As(ctx, &planModel, basetypes.ObjectAsOptions{}); diags.HasError() {
		return
	}
	if diags := stateObj.As(ctx, &stateModel, basetypes.ObjectAsOptions{}); diags.HasError() {
		return
	}
	var planSettings models.ClickPipeBigQuerySettingsModel
	if diags := planModel.Settings.As(ctx, &planSettings, basetypes.ObjectAsOptions{}); diags.HasError() {
		return
	}
	if bigQueryReplacementPlanned(planModel, stateModel) {
		return
	}
	snapshot := planSettings.ReplicationMode.ValueString() == api.ClickPipeReplicationModeSnapshot
	if snapshot && !planModel.TableMappings.Equal(stateModel.TableMappings) {
		return
	}

	if attribute := bigQueryImmutableChange(planModel, stateModel); attribute != "" {
		addBigQueryImmutableChangeError(diagnostics, attribute)
	}
	if snapshot {
		return
	}

	if planModel.TableMappings.IsUnknown() || stateModel.TableMappings.IsNull() || stateModel.TableMappings.IsUnknown() {
		return
	}
	var planMappings, stateMappings []models.ClickPipeBigQueryTableMappingModel
	diagnostics.Append(planModel.TableMappings.ElementsAs(ctx, &planMappings, false)...)
	diagnostics.Append(stateModel.TableMappings.ElementsAs(ctx, &stateMappings, false)...)
	if diagnostics.HasError() {
		return
	}
	if len(planMappings) == 0 {
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			"BigQuery CDC pipes require at least one table mapping.",
		)
		return
	}
	planByKey := make(map[string]models.ClickPipeBigQueryTableMappingModel, len(planMappings))
	for _, m := range planMappings {
		planByKey[bigQueryTableMappingKey(m)] = m
	}
	for _, prior := range stateMappings {
		table := bigQueryTableMappingKey(prior)
		if planned, exists := planByKey[table]; exists {
			validateTableMappingChange(diagnostics, table, bigQueryTableMappingChange(prior, planned), prior.ResyncVersion, planned.ResyncVersion, stopped)
		}
	}
}

// bigQuerySourceUpdate returns the BigQuery PATCH for the changes from state
// to plan, or nil when the API has nothing to change: the PATCH reloads the
// pipe, so unchanged settings are not sent.
func bigQuerySourceUpdate(ctx context.Context, diagnostics *diag.Diagnostics, planObj, stateObj types.Object) *api.ClickPipeBigQuerySource {
	var planModel, stateModel models.ClickPipeBigQuerySourceModel
	diagnostics.Append(planObj.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
	diagnostics.Append(stateObj.As(ctx, &stateModel, basetypes.ObjectAsOptions{})...)
	var planSettings, stateSettings models.ClickPipeBigQuerySettingsModel
	diagnostics.Append(planModel.Settings.As(ctx, &planSettings, basetypes.ObjectAsOptions{})...)
	diagnostics.Append(stateModel.Settings.As(ctx, &stateSettings, basetypes.ObjectAsOptions{})...)
	if diagnostics.HasError() {
		return nil
	}

	if attribute := bigQueryImmutableChange(planModel, stateModel); attribute != "" {
		addBigQueryImmutableChangeError(diagnostics, attribute)
		return nil
	}

	changed := func(planned, prior types.Int64) *int {
		if planned.Equal(prior) {
			return nil
		}
		return knownInt64ToIntPointer(planned)
	}
	// A removed sync_cron is not sent: the API cannot clear it, but sending
	// sync_interval_seconds does, which bigQuerySyncIntervalPlanModifier plans
	// then. A new sync_cron plans sync_interval_seconds null, so it is not
	// sent along: the API rejects both.
	var syncCron *string
	if !planSettings.SyncCron.IsNull() && !planSettings.SyncCron.IsUnknown() && !planSettings.SyncCron.Equal(stateSettings.SyncCron) {
		syncCron = planSettings.SyncCron.ValueStringPointer()
	}
	update := &api.ClickPipeBigQuerySource{
		Settings: api.ClickPipeBigQuerySettings{
			SyncIntervalSeconds:         changed(planSettings.SyncIntervalSeconds, stateSettings.SyncIntervalSeconds),
			SyncCron:                    syncCron,
			QueryCDCPullSyncParallelism: changed(planSettings.QueryCDCPullSyncParallelism, stateSettings.QueryCDCPullSyncParallelism),
			SyncDelaySeconds:            changed(planSettings.SyncDelaySeconds, stateSettings.SyncDelaySeconds),
			PullWindowSizeSeconds:       changed(planSettings.PullWindowSizeSeconds, stateSettings.PullWindowSizeSeconds),
		},
	}
	update.TableMappingsToAdd, update.TableMappingsToRemove, update.TableMappingsToResync = bigQueryTableMappingDeltas(ctx, diagnostics, planModel.TableMappings, stateModel.TableMappings)
	if diagnostics.HasError() {
		return nil
	}

	if update.Settings == (api.ClickPipeBigQuerySettings{}) &&
		len(update.TableMappingsToAdd)+len(update.TableMappingsToRemove)+len(update.TableMappingsToResync) == 0 {
		return nil
	}
	return update
}

// orderBigQueryMappingsByState orders the mappings the API returns like the
// mappings in state, with the ones state does not know last. The API appends
// added tables, so without this a table added in the middle of table_mappings
// would show as a reorder on every plan.
func orderBigQueryMappingsByState(mappings []api.ClickPipeBigQueryTableMapping, stateMappings []models.ClickPipeBigQueryTableMappingModel) []api.ClickPipeBigQueryTableMapping {
	position := make(map[string]int, len(stateMappings))
	for i, m := range stateMappings {
		position[bigQueryTableMappingKey(m)] = i
	}
	known := make([]*api.ClickPipeBigQueryTableMapping, len(stateMappings))
	ordered := make([]api.ClickPipeBigQueryTableMapping, 0, len(mappings))
	var unknown []api.ClickPipeBigQueryTableMapping
	for i := range mappings {
		if p, ok := position[mappings[i].SourceDatasetName+"."+mappings[i].SourceTable]; ok && known[p] == nil {
			known[p] = &mappings[i]
		} else {
			unknown = append(unknown, mappings[i])
		}
	}
	for _, m := range known {
		if m != nil {
			ordered = append(ordered, *m)
		}
	}
	return append(ordered, unknown...)
}
