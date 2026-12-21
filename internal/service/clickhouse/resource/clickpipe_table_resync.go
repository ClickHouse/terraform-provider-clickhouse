package resource

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// Table-level resync of CDC pipes (Postgres, MySQL, MongoDB, BigQuery).
//
// A table is resynced when its mapping's resync_version changes. Like
// password_wo_version, the version is an intent shown in the plan that needs
// no reset after apply. Changing an existing mapping rebuilds its destination
// table from a fresh snapshot, so it requires changing the version too:
// otherwise the plan fails, as it did before resync existed.

const (
	clickPipeResyncVersion = "resync_version"
	// clickPipeReinferColumnsOnResync is the structured_ingestion attribute
	// that infers the columns of a resynced MongoDB collection again.
	clickPipeReinferColumnsOnResync = "reinfer_columns_on_resync"
)

// clickPipeResyncVersionAttribute is the resync_version attribute of a CDC
// table mapping. It is not sent to the API. The resync behavior is described
// once in the resource description (descriptions/clickpipe.md).
func clickPipeResyncVersionAttribute(tableNoun string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("Change this value to resync the %s. See *Table resync* above.", tableNoun),
		Optional:            true,
	}
}

// resyncVersionChanged reports whether a mapping's resync_version asks for a
// resync. An unknown planned version counts, as it is known at apply. A
// version set for the first time is a baseline, not a change: state holds no
// version after an import, and resyncing every imported mapping that has one
// in config would be costly.
func resyncVersionChanged(prior, planned types.Int64) bool {
	return !prior.IsNull() && !planned.IsNull() && !planned.Equal(prior)
}

func isNullOrEmptySet(s types.Set) bool {
	return s.IsNull() || (!s.IsUnknown() && len(s.Elements()) == 0)
}

func isNullOrEmptyList(l types.List) bool {
	return l.IsNull() || (!l.IsUnknown() && len(l.Elements()) == 0)
}

// sameSet and sameList treat null and empty as equal: the API stores both as
// unset, so switching between them changes nothing.
func sameSet(a, b types.Set) bool {
	return a.Equal(b) || (isNullOrEmptySet(a) && isNullOrEmptySet(b))
}

func sameList(a, b types.List) bool {
	return a.Equal(b) || (isNullOrEmptyList(a) && isNullOrEmptyList(b))
}

// sqlTableMappingChange returns the first attribute that differs between the
// prior and planned mapping of the same Postgres or MySQL source table, or ""
// when none does. Both sources share the mapping attributes, so MySQL mappings
// are converted to the Postgres model, which has the same fields.
// resync_version is not compared: it decides whether a change is applied.
func sqlTableMappingChange(prior, planned models.ClickPipePostgresTableMappingModel) string {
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
	case !prior.PartitionKey.Equal(planned.PartitionKey):
		return "partition_key"
	case !prior.PartitionByExpr.Equal(planned.PartitionByExpr):
		return "partition_by_expr"
	}
	return ""
}

// mongoDBTableMappingChange is sqlTableMappingChange for MongoDB mappings.
func mongoDBTableMappingChange(prior, planned models.ClickPipeMongoDBTableMappingModel) string {
	switch {
	case prior.TargetTable.ValueString() != planned.TargetTable.ValueString():
		return clickPipeTargetTable
	case !prior.TableEngine.Equal(planned.TableEngine):
		return "table_engine"
	case prior.PersistDeletedDocuments.ValueBool() != planned.PersistDeletedDocuments.ValueBool():
		return "persist_deleted_documents"
	case !sameStructuredIngestion(prior.StructuredIngestion, planned.StructuredIngestion):
		return "structured_ingestion"
	}
	return ""
}

// sameStructuredIngestion compares structured_ingestion attribute by
// attribute, with null and empty lists and sets equal as in
// sqlTableMappingChange. It ignores reinfer_columns_on_resync: it only applies
// when the collection is resynced, so setting it alone changes nothing.
func sameStructuredIngestion(a, b types.Object) bool {
	if a.IsNull() || a.IsUnknown() || b.IsNull() || b.IsUnknown() {
		return a.Equal(b)
	}
	attrsA, attrsB := a.Attributes(), b.Attributes()
	for name, value := range attrsA {
		if name == clickPipeReinferColumnsOnResync {
			continue
		}
		switch v := value.(type) {
		case types.Set:
			if other, ok := attrsB[name].(types.Set); ok && sameSet(v, other) {
				continue
			}
		case types.List:
			if other, ok := attrsB[name].(types.List); ok && sameList(v, other) {
				continue
			}
		}
		if !value.Equal(attrsB[name]) {
			return false
		}
	}
	return true
}

// validateTableMappingChange reports a planned change to an existing table
// mapping: an error unless its resync_version changed too, and a warning
// naming the table when it is resynced. A resynced table replaces its
// destination table under the same name, so target_table can never change.
// A resync is rejected when the plan keeps the pipe stopped: the API resumes
// the pipe to resync the table and cannot stop it until the resync completes.
func validateTableMappingChange(diagnostics *diag.Diagnostics, table, changed string, prior, planned types.Int64, stopped bool) {
	resync := resyncVersionChanged(prior, planned)
	switch {
	case changed == clickPipeTargetTable:
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			fmt.Sprintf("Cannot modify %s for existing table mapping '%s'. A resynced table keeps its destination table, so target_table cannot be changed even on resync: remove the mapping and add a new one.", changed, table),
		)
	case changed != "" && !resync && prior.IsNull() && !planned.IsNull():
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			fmt.Sprintf("Cannot modify %s for existing table mapping '%s'. Setting its %s for the first time resyncs nothing: apply the %s alone first, then change it together with %s to resync the table with its new settings.", changed, table, clickPipeResyncVersion, clickPipeResyncVersion, changed),
		)
	case changed != "" && !resync:
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			fmt.Sprintf("Cannot modify %s for existing table mapping '%s'. Change its %s in the same apply to resync the table with its new settings, which rebuilds its destination table from a fresh snapshot.", changed, table, clickPipeResyncVersion),
		)
	case resync && stopped:
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			fmt.Sprintf("Cannot resync table mapping '%s' while the pipe is stopped. A resync resumes the pipe, which cannot be stopped again until the resync completes: set stopped to false in the same apply, or change %s after resuming the pipe.", table, clickPipeResyncVersion),
		)
	case resync:
		diagnostics.AddWarning(
			"Table will be resynced",
			fmt.Sprintf("%s changed for table mapping '%s'. Applying this plan copies the table again from the source with its current settings, then replaces its current destination table. Replication of the other tables is paused until the resync completes. Track the resync progress in the ClickHouse Cloud console.", clickPipeResyncVersion, table),
		)
	}
}

// validateMongoDBResyncColumns rejects a structured ingestion resync without
// columns or reinfer_columns_on_resync: the API only infers the columns of a
// resynced collection when asked to. Existing structured ingestion mappings
// keep their inferred columns in the plan unless reinfer_columns_on_resync is
// set or excluded_columns changes (see repairMongoDBInferredColumnsPlan), so
// this only fires when structured ingestion is turned on or excluded_columns
// changes.
func validateMongoDBResyncColumns(ctx context.Context, diagnostics *diag.Diagnostics, table string, planned models.ClickPipeMongoDBTableMappingModel) {
	if planned.StructuredIngestion.IsNull() || planned.StructuredIngestion.IsUnknown() {
		return
	}
	var si models.ClickPipeMongoDBStructuredIngestionModel
	diagnostics.Append(planned.StructuredIngestion.As(ctx, &si, basetypes.ObjectAsOptions{})...)
	if diagnostics.HasError() {
		return
	}
	if (si.Columns.IsNull() || si.Columns.IsUnknown()) && !mayReinferColumns(si.ReinferColumnsOnResync) {
		diagnostics.AddError(
			"Invalid table_mappings configuration",
			fmt.Sprintf("Set structured_ingestion.columns, or set structured_ingestion.reinfer_columns_on_resync to true, to resync collection '%s' with structured ingestion: the columns of a resynced collection are only inferred with reinfer_columns_on_resync, and its current columns are not kept when structured ingestion is turned on or excluded_columns changes.", table),
		)
	}
}

// mappingCollection is the table_mappings attribute: a set, or a list for
// BigQuery.
type mappingCollection interface {
	IsNull() bool
	IsUnknown() bool
	ElementType(ctx context.Context) attr.Type
	ElementsAs(ctx context.Context, target interface{}, allowUnhandled bool) diag.Diagnostics
}

// tableMappingDeltas splits the difference between the prior and planned
// mappings into the tables to add, remove and resync. Mappings with the same
// key are the same table, and are resynced when resync says so. Other changes
// to them are rejected by ModifyPlan.
func tableMappingDeltas[M any](ctx context.Context, diagnostics *diag.Diagnostics, planSet, stateSet mappingCollection, key func(M) string, resync func(prior, planned M) bool) (toAdd, toRemove, toResync []M) {
	var planMappings, stateMappings []M
	diagnostics.Append(planSet.ElementsAs(ctx, &planMappings, false)...)
	diagnostics.Append(stateSet.ElementsAs(ctx, &stateMappings, false)...)
	if diagnostics.HasError() {
		return nil, nil, nil
	}

	stateByKey := make(map[string]M, len(stateMappings))
	for _, m := range stateMappings {
		stateByKey[key(m)] = m
	}
	planKeys := make(map[string]bool, len(planMappings))
	for _, planned := range planMappings {
		planKeys[key(planned)] = true
		prior, exists := stateByKey[key(planned)]
		switch {
		case !exists:
			toAdd = append(toAdd, planned)
		case resync(prior, planned):
			toResync = append(toResync, planned)
		}
	}
	for _, prior := range stateMappings {
		if !planKeys[key(prior)] {
			toRemove = append(toRemove, prior)
		}
	}
	return toAdd, toRemove, toResync
}

func convertAll[M, A any](mappings []M, convert func(M) A) []A {
	if len(mappings) == 0 {
		return nil
	}
	converted := make([]A, len(mappings))
	for i, m := range mappings {
		converted[i] = convert(m)
	}
	return converted
}

// sqlTableMappingKey identifies a Postgres or MySQL mapping by source and
// target table, so a changed target_table is an add plus a remove, which
// ModifyPlan rejects.
func sqlTableMappingKey(m models.ClickPipePostgresTableMappingModel) string {
	return fmt.Sprintf("%s.%s->%s", m.SourceSchemaName.ValueString(), m.SourceTable.ValueString(), m.TargetTable.ValueString())
}

func (c *ClickPipeResource) postgresTableMappingDeltas(ctx context.Context, diagnostics *diag.Diagnostics, planSet, stateSet types.Set) (toAdd, toRemove, toResync []api.ClickPipePostgresTableMapping) {
	resync := func(prior, planned models.ClickPipePostgresTableMappingModel) bool {
		return resyncVersionChanged(prior.ResyncVersion, planned.ResyncVersion)
	}
	add, remove, res := tableMappingDeltas(ctx, diagnostics, planSet, stateSet, sqlTableMappingKey, resync)
	toAPI := func(m models.ClickPipePostgresTableMappingModel) api.ClickPipePostgresTableMapping {
		return c.convertTableMappingModelToAPI(ctx, *diagnostics, m)
	}
	return convertAll(add, toAPI), convertAll(remove, toAPI), convertAll(res, toAPI)
}

func mySQLTableMappingDeltas(ctx context.Context, diagnostics *diag.Diagnostics, planSet, stateSet types.Set) (toAdd, toRemove, toResync []api.ClickPipeMySQLTableMapping) {
	key := func(m models.ClickPipeMySQLTableMappingModel) string {
		return sqlTableMappingKey(models.ClickPipePostgresTableMappingModel(m))
	}
	resync := func(prior, planned models.ClickPipeMySQLTableMappingModel) bool {
		return resyncVersionChanged(prior.ResyncVersion, planned.ResyncVersion)
	}
	add, remove, res := tableMappingDeltas(ctx, diagnostics, planSet, stateSet, key, resync)
	toAPI := func(m models.ClickPipeMySQLTableMappingModel) api.ClickPipeMySQLTableMapping {
		return convertMySQLTableMappingModelToAPI(ctx, diagnostics, m)
	}
	return convertAll(add, toAPI), convertAll(remove, toAPI), convertAll(res, toAPI)
}

// mongoDBTableMappingKey identifies a MongoDB mapping by source only.
func mongoDBTableMappingKey(m models.ClickPipeMongoDBTableMappingModel) string {
	return fmt.Sprintf("%s.%s", m.SourceDatabaseName.ValueString(), m.SourceCollection.ValueString())
}

func mongoDBTableMappingDeltas(ctx context.Context, diagnostics *diag.Diagnostics, planSet, stateSet types.Set) (toAdd, toRemove, toResync []api.ClickPipeMongoDBTableMapping) {
	resync := func(prior, planned models.ClickPipeMongoDBTableMappingModel) bool {
		return resyncVersionChanged(prior.ResyncVersion, planned.ResyncVersion)
	}
	add, remove, res := tableMappingDeltas(ctx, diagnostics, planSet, stateSet, mongoDBTableMappingKey, resync)
	// Additions and resyncs carry the whole mapping: the API replaces a resynced one entirely.
	toAPI := func(m models.ClickPipeMongoDBTableMappingModel) api.ClickPipeMongoDBTableMapping {
		return convertMongoDBTableMappingModelToAPI(ctx, diagnostics, m)
	}
	// reinferColumns is only accepted on resync, and not together with columns,
	// which the plan may still hold from state.
	toResyncAPI := func(m models.ClickPipeMongoDBTableMappingModel) api.ClickPipeMongoDBTableMapping {
		mapping := toAPI(m)
		reinfer, _ := m.StructuredIngestion.Attributes()[clickPipeReinferColumnsOnResync].(types.Bool)
		if mapping.StructuredIngestion != nil && reinfer.ValueBool() {
			mapping.StructuredIngestion.ReinferColumns = reinfer.ValueBoolPointer()
			mapping.StructuredIngestion.Columns = nil
		}
		return mapping
	}
	// A removal only identifies the collection: the API rejects mongoConfig and structuredIngestion here.
	toRemovalAPI := func(m models.ClickPipeMongoDBTableMappingModel) api.ClickPipeMongoDBTableMapping {
		mapping := toAPI(m)
		mapping.MongoConfig = nil
		mapping.StructuredIngestion = nil
		return mapping
	}
	return convertAll(add, toAPI), convertAll(remove, toRemovalAPI), convertAll(res, toResyncAPI)
}

// withPlannedResyncVersions returns state with the planned resync_version of
// each table mapping it shares with plan. Update saves it once the PATCH that
// resyncs the tables succeeds: the API does not store resync_version, so if a
// later step fails, the next apply would resync the same tables again.
func withPlannedResyncVersions(ctx context.Context, state, plan models.ClickPipeResourceModel) (models.ClickPipeResourceModel, diag.Diagnostics) {
	var diagnostics diag.Diagnostics
	if state.Source.IsNull() || plan.Source.IsNull() || plan.Source.IsUnknown() {
		return state, diagnostics
	}
	var stateSource, planSource models.ClickPipeSourceModel
	diagnostics.Append(state.Source.As(ctx, &stateSource, basetypes.ObjectAsOptions{})...)
	diagnostics.Append(plan.Source.As(ctx, &planSource, basetypes.ObjectAsOptions{})...)
	if diagnostics.HasError() {
		return state, diagnostics
	}

	switch {
	case !stateSource.Postgres.IsNull() && !planSource.Postgres.IsNull():
		var stateModel, planModel models.ClickPipePostgresSourceModel
		diagnostics.Append(stateSource.Postgres.As(ctx, &stateModel, basetypes.ObjectAsOptions{})...)
		diagnostics.Append(planSource.Postgres.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
		if diagnostics.HasError() {
			return state, diagnostics
		}
		stateModel.TableMappings = copyResyncVersions(ctx, &diagnostics, stateModel.TableMappings, planModel.TableMappings, sqlTableMappingKey,
			func(m *models.ClickPipePostgresTableMappingModel) *types.Int64 { return &m.ResyncVersion },
			models.ClickPipePostgresTableMappingModel.ObjectValue, types.SetValue)
		stateSource.Postgres = stateModel.ObjectValue()
	case !stateSource.MySQL.IsNull() && !planSource.MySQL.IsNull():
		var stateModel, planModel models.ClickPipeMySQLSourceModel
		diagnostics.Append(stateSource.MySQL.As(ctx, &stateModel, basetypes.ObjectAsOptions{})...)
		diagnostics.Append(planSource.MySQL.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
		if diagnostics.HasError() {
			return state, diagnostics
		}
		key := func(m models.ClickPipeMySQLTableMappingModel) string {
			return sqlTableMappingKey(models.ClickPipePostgresTableMappingModel(m))
		}
		stateModel.TableMappings = copyResyncVersions(ctx, &diagnostics, stateModel.TableMappings, planModel.TableMappings, key,
			func(m *models.ClickPipeMySQLTableMappingModel) *types.Int64 { return &m.ResyncVersion },
			models.ClickPipeMySQLTableMappingModel.ObjectValue, types.SetValue)
		stateSource.MySQL = stateModel.ObjectValue()
	case !stateSource.MongoDB.IsNull() && !planSource.MongoDB.IsNull():
		var stateModel, planModel models.ClickPipeMongoDBSourceModel
		diagnostics.Append(stateSource.MongoDB.As(ctx, &stateModel, basetypes.ObjectAsOptions{})...)
		diagnostics.Append(planSource.MongoDB.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
		if diagnostics.HasError() {
			return state, diagnostics
		}
		stateModel.TableMappings = copyResyncVersions(ctx, &diagnostics, stateModel.TableMappings, planModel.TableMappings, mongoDBTableMappingKey,
			func(m *models.ClickPipeMongoDBTableMappingModel) *types.Int64 { return &m.ResyncVersion },
			models.ClickPipeMongoDBTableMappingModel.ObjectValue, types.SetValue)
		stateSource.MongoDB = stateModel.ObjectValue()
	case !stateSource.BigQuery.IsNull() && !planSource.BigQuery.IsNull():
		var stateModel, planModel models.ClickPipeBigQuerySourceModel
		diagnostics.Append(stateSource.BigQuery.As(ctx, &stateModel, basetypes.ObjectAsOptions{})...)
		diagnostics.Append(planSource.BigQuery.As(ctx, &planModel, basetypes.ObjectAsOptions{})...)
		if diagnostics.HasError() {
			return state, diagnostics
		}
		stateModel.TableMappings = copyResyncVersions(ctx, &diagnostics, stateModel.TableMappings, planModel.TableMappings, bigQueryTableMappingKey,
			func(m *models.ClickPipeBigQueryTableMappingModel) *types.Int64 { return &m.ResyncVersion },
			models.ClickPipeBigQueryTableMappingModel.ObjectValue, types.ListValue)
		stateSource.BigQuery = stateModel.ObjectValue()
	default:
		return state, diagnostics
	}
	if diagnostics.HasError() {
		return state, diagnostics
	}
	state.Source = stateSource.ObjectValue()
	return state, diagnostics
}

// copyResyncVersions sets the resync_version of each mapping in stateSet to
// the one planned for the same table. build makes the collection, a set or a
// list, from the updated mappings.
func copyResyncVersions[M any, C mappingCollection](ctx context.Context, diagnostics *diag.Diagnostics, stateSet, planSet C, key func(M) string, version func(*M) *types.Int64, value func(M) types.Object, build func(attr.Type, []attr.Value) (C, diag.Diagnostics)) C {
	if stateSet.IsNull() || stateSet.IsUnknown() || planSet.IsNull() || planSet.IsUnknown() {
		return stateSet
	}
	var stateMappings, planMappings []M
	diagnostics.Append(stateSet.ElementsAs(ctx, &stateMappings, false)...)
	diagnostics.Append(planSet.ElementsAs(ctx, &planMappings, false)...)
	if diagnostics.HasError() {
		return stateSet
	}
	planned := make(map[string]types.Int64, len(planMappings))
	for i := range planMappings {
		planned[key(planMappings[i])] = *version(&planMappings[i])
	}
	elements := make([]attr.Value, len(stateMappings))
	for i := range stateMappings {
		if v, ok := planned[key(stateMappings[i])]; ok {
			*version(&stateMappings[i]) = v
		}
		elements[i] = value(stateMappings[i])
	}
	set, diags := build(stateSet.ElementType(ctx), elements)
	diagnostics.Append(diags...)
	if diagnostics.HasError() {
		return stateSet
	}
	return set
}
