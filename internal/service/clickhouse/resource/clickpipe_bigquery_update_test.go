package resource

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

func bigQueryTestMapping(table string) models.ClickPipeBigQueryTableMappingModel {
	return models.ClickPipeBigQueryTableMappingModel{
		SourceDatasetName:       types.StringValue("dataset"),
		SourceTable:             types.StringValue(table),
		TargetTable:             types.StringValue(table),
		ExcludedColumns:         types.SetNull(types.StringType),
		UseCustomSortingKey:     types.BoolValue(false),
		SortingKeys:             types.ListNull(types.StringType),
		TableEngine:             types.StringValue(api.ClickPipeTableEngineReplacingMergeTree),
		QueryCDCWatermarkColumn: types.StringValue("updated_at"),
		EventsFunction:          types.StringNull(),
		ResyncVersion:           types.Int64Null(),
	}
}

// bigQueryUpdateModel is a running query-based BigQuery CDC pipe with the given mappings.
func bigQueryUpdateModel(mappings ...models.ClickPipeBigQueryTableMappingModel) models.ClickPipeResourceModel {
	settings := bigQuerySettings(api.ClickPipeReplicationModeCDC)
	settings.ReplicationMethod = types.StringValue(api.ClickPipeBigQueryReplicationMethodQueryBased)
	settings.SyncIntervalSeconds = types.Int64Value(60)
	settings.QueryCDCPullSyncParallelism = types.Int64Value(4)
	settings.SyncDelaySeconds = types.Int64Value(60)
	settings.PullWindowSizeSeconds = types.Int64Value(86400)
	return bigQueryModelWith(settings, mappings...)
}

func bigQueryModelWith(settings models.ClickPipeBigQuerySettingsModel, mappings ...models.ClickPipeBigQueryTableMappingModel) models.ClickPipeResourceModel {
	m := buildBigQueryCDCPlan(settings)
	values := make([]attr.Value, len(mappings))
	for i, mapping := range mappings {
		values[i] = mapping.ObjectValue()
	}
	m = withBigQuerySource(m, func(bq *models.ClickPipeBigQuerySourceModel) {
		bq.TableMappings = types.ListValueMust(models.ClickPipeBigQueryTableMappingModel{}.ObjectType(), values)
	})
	m.State = types.StringValue(api.ClickPipeRunningState)
	m.Stopped = types.BoolValue(false)
	m.TriggerResync = types.BoolNull()
	m.Destination = getPostgresInitialState().Destination
	return m
}

func withBigQuerySource(m models.ClickPipeResourceModel, edit func(*models.ClickPipeBigQuerySourceModel)) models.ClickPipeResourceModel {
	var src models.ClickPipeSourceModel
	src.Kafka = types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes)
	if !m.Source.IsNull() {
		m.Source.As(context.Background(), &src, basetypes.ObjectAsOptions{})
	}
	var bq models.ClickPipeBigQuerySourceModel
	src.BigQuery.As(context.Background(), &bq, basetypes.ObjectAsOptions{})
	edit(&bq)
	src.BigQuery = bq.ObjectValue()
	m.Source = src.ObjectValue()
	return m
}

func withBigQuerySettings(m models.ClickPipeResourceModel, edit func(*models.ClickPipeBigQuerySettingsModel)) models.ClickPipeResourceModel {
	return withBigQuerySource(m, func(bq *models.ClickPipeBigQuerySourceModel) {
		var settings models.ClickPipeBigQuerySettingsModel
		bq.Settings.As(context.Background(), &settings, basetypes.ObjectAsOptions{})
		edit(&settings)
		bq.Settings = settings.ObjectValue()
	})
}

func bigQueryAPIPipe(state string, tables ...string) *api.ClickPipe {
	intPtr := func(v int) *int { return &v }
	strPtr := func(v string) *string { return &v }
	mappings := make([]api.ClickPipeBigQueryTableMapping, len(tables))
	for i, table := range tables {
		mappings[i] = api.ClickPipeBigQueryTableMapping{
			SourceDatasetName:       "dataset",
			SourceTable:             table,
			TargetTable:             table,
			UseCustomSortingKey:     func() *bool { v := false; return &v }(),
			TableEngine:             strPtr(api.ClickPipeTableEngineReplacingMergeTree),
			QueryCDCWatermarkColumn: strPtr("updated_at"),
		}
	}
	return &api.ClickPipe{
		ID:    "test-pipe-id",
		Name:  "test-bigquery",
		State: state,
		Source: api.ClickPipeSource{
			BigQuery: &api.ClickPipeBigQuerySource{
				SnapshotStagingPath: "gs://staging-bucket/clickpipes/",
				Authentication:      api.ClickPipeAuthenticationServiceAccount,
				Settings: api.ClickPipeBigQuerySettings{
					ReplicationMode:                api.ClickPipeReplicationModeCDC,
					ReplicationMethod:              strPtr(api.ClickPipeBigQueryReplicationMethodQueryBased),
					SyncIntervalSeconds:            intPtr(60),
					QueryCDCPullSyncParallelism:    intPtr(4),
					SyncDelaySeconds:               intPtr(60),
					PullWindowSizeSeconds:          intPtr(86400),
					AllowNullableColumns:           func() *bool { v := false; return &v }(),
					InitialLoadParallelism:         intPtr(4),
					SnapshotNumRowsPerPartition:    intPtr(100_000),
					SnapshotNumberOfParallelTables: intPtr(1),
				},
				Mappings: mappings,
			},
		},
		Destination: api.ClickPipeDestination{Database: "default"},
	}
}

func TestClickPipeResource_ModifyPlan_BigQueryUpdate(t *testing.T) {
	ctx := context.Background()
	warningContains := func(diags diag.Diagnostics, substr string) bool {
		for _, d := range diags.Warnings() {
			if strings.Contains(d.Detail(), substr) {
				return true
			}
		}
		return false
	}
	versioned := func(table string, version int64) models.ClickPipeBigQueryTableMappingModel {
		m := bigQueryTestMapping(table)
		m.ResyncVersion = types.Int64Value(version)
		return m
	}

	tests := []struct {
		name        string
		build       func() (state, plan models.ClickPipeResourceModel)
		wantError   string
		wantWarning string
	}{
		{
			name: "adding and removing tables is allowed",
			build: func() (state, plan models.ClickPipeResourceModel) {
				return bigQueryUpdateModel(bigQueryTestMapping("users"), bigQueryTestMapping("orders")),
					bigQueryUpdateModel(bigQueryTestMapping("events"), bigQueryTestMapping("users"))
			},
		},
		{
			name: "settings change is allowed",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryUpdateModel(bigQueryTestMapping("users"))
				plan = withBigQuerySettings(state, func(s *models.ClickPipeBigQuerySettingsModel) {
					s.SyncIntervalSeconds = types.Int64Value(300)
				})
				return state, plan
			},
		},
		{
			name: "mapping change without a resync_version change is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				changed := versioned("users", 1)
				changed.QueryCDCWatermarkColumn = types.StringValue("modified_at")
				return bigQueryUpdateModel(versioned("users", 1)), bigQueryUpdateModel(changed)
			},
			wantError: "Cannot modify query_cdc_watermark_column for existing table mapping 'dataset.users'. Change its resync_version",
		},
		{
			name: "mapping change with a resync_version change warns",
			build: func() (state, plan models.ClickPipeResourceModel) {
				changed := versioned("users", 2)
				changed.ExcludedColumns = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("email")})
				return bigQueryUpdateModel(versioned("users", 1)), bigQueryUpdateModel(changed)
			},
			wantWarning: "resync_version changed for table mapping 'dataset.users'",
		},
		{
			name: "target_table change is rejected even on resync",
			build: func() (state, plan models.ClickPipeResourceModel) {
				changed := versioned("users", 2)
				changed.TargetTable = types.StringValue("users_v2")
				return bigQueryUpdateModel(versioned("users", 1)), bigQueryUpdateModel(changed)
			},
			wantError: "Cannot modify target_table for existing table mapping 'dataset.users'",
		},
		{
			name: "resync of a stopped pipe is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryUpdateModel(versioned("users", 1))
				plan = bigQueryUpdateModel(versioned("users", 2))
				state.Stopped = types.BoolValue(true)
				plan.Stopped = types.BoolValue(true)
				return state, plan
			},
			wantError: "Cannot resync table mapping 'dataset.users' while the pipe is stopped",
		},
		{
			name: "removing every table is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				return bigQueryUpdateModel(bigQueryTestMapping("users")), bigQueryUpdateModel()
			},
			wantError: "BigQuery CDC pipes require at least one table mapping.",
		},
		{
			name: "snapshot_staging_path change is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryUpdateModel(bigQueryTestMapping("users"))
				plan = withBigQuerySource(state, func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.SnapshotStagingPath = types.StringValue("gs://other-bucket/")
				})
				return state, plan
			},
			wantError: "snapshot_staging_path of a BigQuery ClickPipe cannot be changed in place",
		},
		{
			name: "credentials change is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryUpdateModel(bigQueryTestMapping("users"))
				plan = withBigQuerySource(state, func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.Credentials = models.ClickPipeServiceAccountModel{ServiceAccountFile: types.StringValue("rotated-key")}.ObjectValue()
				})
				return state, plan
			},
			wantError: "credentials of a BigQuery ClickPipe cannot be changed in place",
		},
		{
			// The API does not return credentials, so state holds none after an import.
			name: "credentials set over a state without them are allowed",
			build: func() (state, plan models.ClickPipeResourceModel) {
				plan = bigQueryUpdateModel(bigQueryTestMapping("users"))
				state = withBigQuerySource(plan, func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.Credentials = types.ObjectNull(models.ClickPipeServiceAccountModel{}.ObjectType().AttrTypes)
				})
				return state, plan
			},
		},
		{
			// replication_method forces a replacement, which may change anything.
			name: "changes are not checked when the pipe is replaced",
			build: func() (state, plan models.ClickPipeResourceModel) {
				changed := bigQueryTestMapping("users")
				changed.QueryCDCWatermarkColumn = types.StringNull()
				changed.EventsFunction = types.StringValue("APPENDS")
				state = bigQueryUpdateModel(bigQueryTestMapping("users"))
				plan = withBigQuerySettings(bigQueryUpdateModel(changed), func(s *models.ClickPipeBigQuerySettingsModel) {
					s.ReplicationMethod = types.StringValue(api.ClickPipeBigQueryReplicationMethodEventsBased)
				})
				return state, plan
			},
		},
		{
			name: "snapshot pipes with changed mappings are not checked, as they are replaced",
			build: func() (state, plan models.ClickPipeResourceModel) {
				snapshot := bigQuerySettings(api.ClickPipeReplicationModeSnapshot)
				changed := bigQueryTestMapping("users")
				changed.QueryCDCWatermarkColumn = types.StringNull()
				changed.TargetTable = types.StringValue("users_v2")
				unchanged := bigQueryTestMapping("users")
				unchanged.QueryCDCWatermarkColumn = types.StringNull()
				state = bigQueryModelWith(snapshot, unchanged)
				plan = withBigQuerySource(bigQueryModelWith(snapshot, changed), func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.SnapshotStagingPath = types.StringValue("gs://other-bucket/")
				})
				return state, plan
			},
		},
		{
			name: "snapshot_staging_path change of a snapshot pipe is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryModelWith(bigQuerySettings(api.ClickPipeReplicationModeSnapshot), bigQueryTestMapping("users"))
				plan = withBigQuerySource(state, func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.SnapshotStagingPath = types.StringValue("gs://other-bucket/")
				})
				return state, plan
			},
			wantError: "snapshot_staging_path of a BigQuery ClickPipe cannot be changed in place",
		},
		{
			name: "credentials change of a snapshot pipe is rejected",
			build: func() (state, plan models.ClickPipeResourceModel) {
				state = bigQueryModelWith(bigQuerySettings(api.ClickPipeReplicationModeSnapshot), bigQueryTestMapping("users"))
				plan = withBigQuerySource(state, func(bq *models.ClickPipeBigQuerySourceModel) {
					bq.Credentials = models.ClickPipeServiceAccountModel{ServiceAccountFile: types.StringValue("rotated-key")}.ObjectValue()
				})
				return state, plan
			},
			wantError: "credentials of a BigQuery ClickPipe cannot be changed in place",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, plan := tt.build()

			diags := driveClickPipeModifyPlan(ctx, t, state, plan)

			if tt.wantError != "" {
				assert.True(t, errorDetailContains(diags, tt.wantError), "got: %v", diags.Errors())
			} else {
				assert.False(t, diags.HasError(), "got: %v", diags.Errors())
			}
			if tt.wantWarning != "" {
				assert.True(t, warningContains(diags, tt.wantWarning), "got: %v", diags.Warnings())
			}
		})
	}
}

// table_mappings only force a replacement in snapshot replication mode.
func TestClickPipeResource_BigQueryTableMappingsReplaceOnlyInSnapshotMode(t *testing.T) {
	ctx := context.Background()
	schemaResponse := &resource.SchemaResponse{}
	(&ClickPipeResource{}).Schema(ctx, resource.SchemaRequest{}, schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError())
	source := schemaResponse.Schema.Attributes["source"].(schema.SingleNestedAttribute)
	tableMappings := source.Attributes["bigquery"].(schema.SingleNestedAttribute).Attributes["table_mappings"].(schema.ListNestedAttribute)

	for mode, wantReplace := range map[string]bool{
		api.ClickPipeReplicationModeCDC:      false,
		api.ClickPipeReplicationModeCDCOnly:  false,
		api.ClickPipeReplicationModeSnapshot: true,
	} {
		t.Run(mode, func(t *testing.T) {
			model := bigQueryModelWith(bigQuerySettings(mode), bigQueryTestMapping("users"), bigQueryTestMapping("orders"))
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			require.False(t, plan.Set(ctx, &model).HasError())
			state := tfsdk.State{Schema: schemaResponse.Schema, Raw: plan.Raw}

			mappingsPath := path.Root("source").AtName("bigquery").AtName("table_mappings")
			var planned types.List
			require.False(t, plan.GetAttribute(ctx, mappingsPath, &planned).HasError())
			prior := types.ListValueMust(models.ClickPipeBigQueryTableMappingModel{}.ObjectType(), []attr.Value{bigQueryTestMapping("users").ObjectValue()})

			req := planmodifier.ListRequest{Path: mappingsPath, Plan: plan, State: state, PlanValue: planned, StateValue: prior, ConfigValue: planned}
			resp := &planmodifier.ListResponse{PlanValue: planned}
			for _, modifier := range tableMappings.PlanModifiers {
				modifier.PlanModifyList(ctx, req, resp)
			}
			require.False(t, resp.Diagnostics.HasError(), "got: %v", resp.Diagnostics.Errors())
			assert.Equal(t, wantReplace, resp.RequiresReplace)
		})
	}
}

// A BigQuery edit pauses the pipe and PATCHes only the changed CDC settings
// and the table mapping deltas: the API rejects the other fields.
func TestClickPipeResource_Update_BigQuery(t *testing.T) {
	ctx := context.Background()

	resynced := bigQueryTestMapping("users")
	resynced.ResyncVersion = types.Int64Value(1)
	state := bigQueryUpdateModel(resynced, bigQueryTestMapping("orders"))
	resynced.ResyncVersion = types.Int64Value(2)
	resynced.SortingKeys = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("id")})
	resynced.UseCustomSortingKey = types.BoolValue(true)
	plan := withBigQuerySettings(bigQueryUpdateModel(bigQueryTestMapping("events"), resynced), func(s *models.ClickPipeBigQuerySettingsModel) {
		s.SyncIntervalSeconds = types.Int64Value(300)
	})
	apiPipe := bigQueryAPIPipe(api.ClickPipeRunningState, "users", "events")

	mock, calls := pauseEditClientMock(minimock.NewController(t), apiPipe, nil)
	var captured api.ClickPipeUpdate
	mock.UpdateClickPipeMock.Set(func(_ context.Context, _, _ string, update api.ClickPipeUpdate) (*api.ClickPipe, error) {
		*calls = append(*calls, "update")
		captured = update
		paused := *apiPipe
		paused.State = api.ClickPipePausedState
		return &paused, nil
	})
	expectSyncRead(mock, calls, apiPipe)

	resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "update must succeed: %v", resp.Diagnostics.Errors())
	assert.Equal(t, []string{"state:" + api.ClickPipeStateStop, "wait", "update", "state:" + api.ClickPipeStateStart, "wait", "get"}, *calls,
		"the pipe must be paused for the edit and resumed after it")

	body, err := json.Marshal(captured)
	require.NoError(t, err)
	assert.JSONEq(t, `{"source":{"bigquery":{
		"settings":{"syncIntervalSeconds":300},
		"tableMappingsToAdd":[{"sourceDatasetName":"dataset","sourceTable":"events","targetTable":"events","useCustomSortingKey":false,"tableEngine":"ReplacingMergeTree","queryCdcWatermarkColumn":"updated_at"}],
		"tableMappingsToRemove":[{"sourceDatasetName":"dataset","sourceTable":"orders"}],
		"tableMappingsToResync":[{"sourceDatasetName":"dataset","sourceTable":"users","targetTable":"users","useCustomSortingKey":true,"sortingKeys":["id"],"tableEngine":"ReplacingMergeTree","queryCdcWatermarkColumn":"updated_at"}]
	}}}`, string(body))

	// State follows the configured order, not the API's, and keeps resync_version.
	var saved models.ClickPipeResourceModel
	require.False(t, resp.State.Get(ctx, &saved).HasError())
	var src models.ClickPipeSourceModel
	require.False(t, saved.Source.As(ctx, &src, basetypes.ObjectAsOptions{}).HasError())
	var bq models.ClickPipeBigQuerySourceModel
	require.False(t, src.BigQuery.As(ctx, &bq, basetypes.ObjectAsOptions{}).HasError())
	var mappings []models.ClickPipeBigQueryTableMappingModel
	require.False(t, bq.TableMappings.ElementsAs(ctx, &mappings, false).HasError())
	require.Len(t, mappings, 2)
	assert.Equal(t, "events", mappings[0].SourceTable.ValueString())
	assert.Equal(t, "users", mappings[1].SourceTable.ValueString())
	assert.Equal(t, types.Int64Value(2), mappings[1].ResyncVersion)
}

// Plan changes that mean nothing to the API must neither pause the pipe nor
// send a PATCH: only the final wait and read are armed on the mock, and
// minimock fails on any other call.
func TestClickPipeResource_Update_BigQueryNoOpSendsNothing(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name  string
		build func() (state, plan models.ClickPipeResourceModel)
	}{
		{
			name: "resync_version removed",
			build: func() (state, plan models.ClickPipeResourceModel) {
				versioned := bigQueryTestMapping("users")
				versioned.ResyncVersion = types.Int64Value(1)
				return bigQueryUpdateModel(versioned), bigQueryUpdateModel(bigQueryTestMapping("users"))
			},
		},
		{
			name: "mappings reordered",
			build: func() (state, plan models.ClickPipeResourceModel) {
				return bigQueryUpdateModel(bigQueryTestMapping("users"), bigQueryTestMapping("orders")),
					bigQueryUpdateModel(bigQueryTestMapping("orders"), bigQueryTestMapping("users"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state, plan := tt.build()
			apiPipe := bigQueryAPIPipe(api.ClickPipeRunningState, "users", "orders")

			mock := api.NewClientMock(minimock.NewController(t))
			mock.WaitForClickPipeStateMock.Set(func(_ context.Context, _, _ string, _ func(string) bool, _ time.Duration) (*api.ClickPipe, error) {
				return apiPipe, nil
			})
			mock.GetClickPipeMock.Return(apiPipe, nil)

			resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
			require.False(t, resp.Diagnostics.HasError(), "update must succeed: %v", resp.Diagnostics.Errors())
		})
	}
}

func TestOrderBigQueryMappingsByState(t *testing.T) {
	apiMappings := bigQueryAPIPipe(api.ClickPipeRunningState, "a", "b", "c", "d").Source.BigQuery.Mappings
	stateMappings := []models.ClickPipeBigQueryTableMappingModel{bigQueryTestMapping("c"), bigQueryTestMapping("x"), bigQueryTestMapping("a")}

	var got []string
	for _, m := range orderBigQueryMappingsByState(apiMappings, stateMappings) {
		got = append(got, m.SourceTable)
	}
	assert.Equal(t, []string{"c", "a", "b", "d"}, got)
}

// An unconfigured sync_interval_seconds is null while sync_cron is set, goes
// back to the default once sync_cron is removed, and otherwise keeps its state.
func TestBigQuerySyncIntervalPlanModifier(t *testing.T) {
	ctx := context.Background()
	schemaResponse := &resource.SchemaResponse{}
	(&ClickPipeResource{}).Schema(ctx, resource.SchemaRequest{}, schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError())
	sch := schemaResponse.Schema
	intervalPath := path.Root("source").AtName("bigquery").AtName("settings").AtName("sync_interval_seconds")
	attribute := sch.Attributes["source"].(schema.SingleNestedAttribute).Attributes["bigquery"].(schema.SingleNestedAttribute).
		Attributes["settings"].(schema.SingleNestedAttribute).Attributes["sync_interval_seconds"].(schema.Int64Attribute)

	ptr := func(m models.ClickPipeResourceModel) *models.ClickPipeResourceModel { return &m }
	settingsWith := func(interval types.Int64, cron types.String) models.ClickPipeResourceModel {
		return withBigQuerySettings(bigQueryUpdateModel(bigQueryTestMapping("users")), func(s *models.ClickPipeBigQuerySettingsModel) {
			s.SyncIntervalSeconds = interval
			s.SyncCron = cron
		})
	}

	tests := []struct {
		name           string
		state          *models.ClickPipeResourceModel
		configInterval types.Int64
		configCron     types.String
		want           types.Int64
	}{
		{name: "create with sync_cron is null", configInterval: types.Int64Null(), configCron: types.StringValue("@hourly"), want: types.Int64Null()},
		{name: "create without either is unknown", configInterval: types.Int64Null(), configCron: types.StringNull(), want: types.Int64Unknown()},
		{name: "configured interval is kept", state: ptr(settingsWith(types.Int64Value(60), types.StringNull())), configInterval: types.Int64Value(300), configCron: types.StringNull(), want: types.Int64Value(300)},
		{name: "switching to sync_cron is null", state: ptr(settingsWith(types.Int64Value(60), types.StringNull())), configInterval: types.Int64Null(), configCron: types.StringValue("@hourly"), want: types.Int64Null()},
		{name: "removing sync_cron is the default", state: ptr(settingsWith(types.Int64Null(), types.StringValue("@hourly"))), configInterval: types.Int64Null(), configCron: types.StringNull(), want: types.Int64Value(bigQueryDefaultSyncIntervalSeconds)},
		{name: "unrelated change keeps the state value", state: ptr(settingsWith(types.Int64Value(120), types.StringNull())), configInterval: types.Int64Null(), configCron: types.StringNull(), want: types.Int64Value(120)},
		{name: "unrelated change keeps a null state value", state: ptr(settingsWith(types.Int64Null(), types.StringNull())), configInterval: types.Int64Null(), configCron: types.StringNull(), want: types.Int64Null()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			configModel := settingsWith(tt.configInterval, tt.configCron)
			config := tfsdk.Plan{Schema: sch}
			require.False(t, config.Set(ctx, &configModel).HasError())
			state := tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
			stateValue := types.Int64Null()
			if tt.state != nil {
				require.False(t, state.Set(ctx, tt.state).HasError())
				require.False(t, state.GetAttribute(ctx, intervalPath, &stateValue).HasError())
			}

			planValue := tt.configInterval
			if planValue.IsNull() {
				planValue = types.Int64Unknown()
			}
			req := planmodifier.Int64Request{
				Path:        intervalPath,
				Config:      tfsdk.Config{Schema: sch, Raw: config.Raw},
				Plan:        config,
				State:       state,
				ConfigValue: tt.configInterval,
				PlanValue:   planValue,
				StateValue:  stateValue,
			}
			resp := &planmodifier.Int64Response{PlanValue: req.PlanValue}
			for _, modifier := range attribute.PlanModifiers {
				modifier.PlanModifyInt64(ctx, req, resp)
			}
			require.False(t, resp.Diagnostics.HasError(), "got: %v", resp.Diagnostics.Errors())
			assert.Equal(t, tt.want, resp.PlanValue)
		})
	}
}

// Setting sync_cron sends only syncCron; removing it sends the default
// syncIntervalSeconds, which is what clears the schedule.
func TestBigQuerySourceUpdate_SyncCron(t *testing.T) {
	ctx := context.Background()
	withSchedule := func(interval types.Int64, cron types.String) types.Object {
		m := withBigQuerySettings(bigQueryUpdateModel(bigQueryTestMapping("users")), func(s *models.ClickPipeBigQuerySettingsModel) {
			s.SyncIntervalSeconds = interval
			s.SyncCron = cron
		})
		var src models.ClickPipeSourceModel
		require.False(t, m.Source.As(ctx, &src, basetypes.ObjectAsOptions{}).HasError())
		return src.BigQuery
	}
	interval := withSchedule(types.Int64Value(60), types.StringNull())
	hourly := withSchedule(types.Int64Null(), types.StringValue("@hourly"))
	daily := withSchedule(types.Int64Null(), types.StringValue("@daily"))
	defaultInterval := withSchedule(types.Int64Value(bigQueryDefaultSyncIntervalSeconds), types.StringNull())

	tests := []struct {
		name        string
		state, plan types.Object
		want        string
	}{
		{name: "interval to cron", state: interval, plan: hourly, want: `{"syncCron":"@hourly"}`},
		{name: "cron to cron", state: hourly, plan: daily, want: `{"syncCron":"@daily"}`},
		{name: "cron removed", state: hourly, plan: defaultInterval, want: `{"syncIntervalSeconds":60}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diagnostics diag.Diagnostics
			update := bigQuerySourceUpdate(ctx, &diagnostics, tt.plan, tt.state)
			require.False(t, diagnostics.HasError(), "got: %v", diagnostics.Errors())
			require.NotNil(t, update)
			body, err := json.Marshal(update.Settings)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(body))
		})
	}
}

func TestClickPipeResource_syncClickPipeState_BigQuerySyncCron(t *testing.T) {
	ctx := context.Background()
	state := bigQueryUpdateModel(bigQueryTestMapping("users"))
	apiPipe := bigQueryAPIPipe(api.ClickPipeRunningState, "users")
	cron := "0 * * * *"
	apiPipe.Source.BigQuery.Settings.SyncCron = &cron
	apiPipe.Source.BigQuery.Settings.SyncIntervalSeconds = nil

	mock := api.NewClientMock(minimock.NewController(t))
	mock.GetClickPipeMock.Return(apiPipe, nil)
	require.NoError(t, (&ClickPipeResource{client: mock}).syncClickPipeState(ctx, &state))

	var src models.ClickPipeSourceModel
	require.False(t, state.Source.As(ctx, &src, basetypes.ObjectAsOptions{}).HasError())
	var bq models.ClickPipeBigQuerySourceModel
	require.False(t, src.BigQuery.As(ctx, &bq, basetypes.ObjectAsOptions{}).HasError())
	var settings models.ClickPipeBigQuerySettingsModel
	require.False(t, bq.Settings.As(ctx, &settings, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, types.StringValue(cron), settings.SyncCron)
	assert.True(t, settings.SyncIntervalSeconds.IsNull())
}
