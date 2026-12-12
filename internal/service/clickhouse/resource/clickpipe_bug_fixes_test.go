package resource

import (
	"context"
	"maps"
	"strings"
	"testing"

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

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

func int64Ptr(i int64) *int64 { return &i }

func TestClickPipeResource_syncClickPipeState_KafkaSchemaRegistryImport(t *testing.T) {
	ctx := context.Background()

	state := models.ClickPipeResourceModel{
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("test-service-id"),
		Source:    types.ObjectNull(models.ClickPipeSourceModel{}.ObjectType().AttrTypes),
	}

	mc := minimock.NewController(t)
	apiClientMock := api.NewClientMock(mc).
		GetClickPipeMock.
		Expect(ctx, state.ServiceID.ValueString(), state.ID.ValueString()).
		Return(&api.ClickPipe{
			ID:    "test-pipe-id",
			Name:  "test-pipe",
			State: "Running",
			Source: api.ClickPipeSource{
				Kafka: &api.ClickPipeKafkaSource{
					Type:           "confluent",
					Format:         "Protobuf",
					Brokers:        "broker:9092",
					Topics:         "test-topic",
					Authentication: "PLAIN",
					SchemaRegistry: &api.ClickPipeKafkaSchemaRegistry{
						URL:            "https://schema-registry.example/schemas/ids/1",
						Authentication: "PLAIN",
					},
				},
			},
			Destination: api.ClickPipeDestination{Database: "default"},
		}, nil)

	r := &ClickPipeResource{client: apiClientMock}

	err := r.syncClickPipeState(ctx, &state)
	assert.NoError(t, err)

	var sourceModel models.ClickPipeSourceModel
	state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{})
	var kafkaModel models.ClickPipeKafkaSourceModel
	sourceModel.Kafka.As(ctx, &kafkaModel, basetypes.ObjectAsOptions{})
	assert.False(t, kafkaModel.SchemaRegistry.IsNull(), "schema_registry should be populated after sync")
	var srModel models.ClickPipeKafkaSchemaRegistryModel
	kafkaModel.SchemaRegistry.As(ctx, &srModel, basetypes.ObjectAsOptions{})
	assert.Equal(t, "https://schema-registry.example/schemas/ids/1", srModel.URL.ValueString())
	assert.Equal(t, "PLAIN", srModel.Authentication.ValueString())
	assert.True(t, srModel.Credentials.IsNull(), "credentials should be a typed null (not present in API response)")
}

// ============================================================================
// Issue #528 — Postgres/MySQL credentials become "undefined" when
// lifecycle.ignore_changes hides them during update.
//
// Fix: extractSourceFromPlan now treats a null/unknown credentials block as
// "omit credentials from the PATCH" instead of serializing empty strings that
// the API rejects as the literal text "undefined".
// ============================================================================

// buildPostgresPlanWithCredentials returns a minimal Postgres-source plan model.
// Pass any credentials Object (null, unknown, or populated) to exercise the
// extractSourceFromPlan branches that the issue-#528 fix introduced.
func buildPostgresPlanWithCredentials(credentials types.Object) models.ClickPipeResourceModel {
	settingsAttrs := map[string]attr.Value{
		"replication_mode":                   types.StringValue("cdc"),
		"sync_interval_seconds":              types.Int64Null(),
		"pull_batch_size":                    types.Int64Null(),
		"publication_name":                   types.StringNull(),
		"replication_slot_name":              types.StringNull(),
		"allow_nullable_columns":             types.BoolNull(),
		"use_json_native_format":             types.BoolNull(),
		"initial_load_parallelism":           types.Int64Null(),
		"snapshot_num_rows_per_partition":    types.Int64Null(),
		"snapshot_number_of_parallel_tables": types.Int64Null(),
		"enable_failover_slots":              types.BoolNull(),
		"delete_on_merge":                    types.BoolNull(),
	}
	tableMappingAttrs := map[string]attr.Value{
		"source_schema_name":     types.StringValue("public"),
		"source_table":           types.StringValue("users"),
		"target_table":           types.StringValue("users"),
		"excluded_columns":       types.SetNull(types.StringType),
		"use_custom_sorting_key": types.BoolNull(),
		"sorting_keys":           types.ListNull(types.StringType),
		"table_engine":           types.StringNull(),
		"partition_key":          types.StringNull(),
		"partition_by_expr":      types.StringNull(),
		"resync_version":         types.Int64Null(),
	}
	pgAttrs := map[string]attr.Value{
		"ssh_key_resource_id":    types.StringNull(),
		"type":                   types.StringValue("postgres"),
		"host":                   types.StringValue("postgres.example.com"),
		"port":                   types.Int64Value(5432),
		"database":               types.StringValue("mydb"),
		"authentication":         types.StringNull(),
		"iam_role":               types.StringNull(),
		"tls_host":               types.StringNull(),
		"ca_certificate":         types.StringNull(),
		"disable_tls":            types.BoolNull(),
		"skip_cert_verification": types.BoolNull(),
		"credentials":            credentials,
		"settings":               types.ObjectValueMust(models.ClickPipePostgresSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
		"table_mappings": types.SetValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType(), []attr.Value{
			types.ObjectValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType().AttrTypes, tableMappingAttrs),
		}),
	}
	sourceModel := models.ClickPipeSourceModel{
		Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
		ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
		Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
		PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
		Postgres:      types.ObjectValueMust(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes, pgAttrs),
		MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
		BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
		MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
	}
	return models.ClickPipeResourceModel{
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-pg-pipe"),
		Source:    sourceModel.ObjectValue(),
	}
}

func TestExtractSourceFromPlan_PostgresIgnoreChangesCredentials(t *testing.T) {
	// Regression scenarios for issue #528 — when ignore_changes = [credentials]
	// is in play, an update to an unrelated field (e.g. table_mappings) must NOT
	// send credentials in the PATCH body. The pre-fix provider serialized
	// credentials.username/password as "undefined", which the API rejects with 400.
	ctx := context.Background()
	resource := &ClickPipeResource{}
	credentialsType := models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes

	t.Run("null credentials block omits credentials from API source", func(t *testing.T) {
		plan := buildPostgresPlanWithCredentials(types.ObjectNull(credentialsType))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError(), "credential-shape validation must be skipped when block is null: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Postgres)
		assert.Nil(t, source.Postgres.Credentials, "credentials must be nil so JSON serialization omits the field entirely (issue #528)")
	})

	t.Run("unknown credentials block omits credentials from API source", func(t *testing.T) {
		plan := buildPostgresPlanWithCredentials(types.ObjectUnknown(credentialsType))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError(), "validation must be skipped when credentials are unknown: %v", diagnostics.Errors())
		assert.NotNil(t, source.Postgres)
		assert.Nil(t, source.Postgres.Credentials, "credentials must be nil when block is unknown")
	})

	t.Run("empty username inside credentials block omits credentials from API source", func(t *testing.T) {
		// Defensive: a state corruption could leave the block populated but with
		// blank values. The fix guards against `Username == ""` so we never send
		// the literal "undefined" to the API.
		emptyCreds := types.ObjectValueMust(credentialsType, map[string]attr.Value{
			"username":            types.StringValue(""),
			"password":            types.StringNull(),
			"password_wo":         types.StringNull(),
			"password_wo_version": types.Int64Null(),
		})
		plan := buildPostgresPlanWithCredentials(emptyCreds)
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.NotNil(t, source.Postgres)
		assert.Nil(t, source.Postgres.Credentials, "credentials must be omitted when username is the empty string")
	})

	t.Run("populated credentials forwarded normally (control)", func(t *testing.T) {
		validCreds := types.ObjectValueMust(credentialsType, map[string]attr.Value{
			"username":            types.StringValue("alice"),
			"password":            types.StringValue("secret"),
			"password_wo":         types.StringNull(),
			"password_wo_version": types.Int64Null(),
		})
		plan := buildPostgresPlanWithCredentials(validCreds)
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError())
		assert.NotNil(t, source.Postgres.Credentials)
		assert.Equal(t, "alice", source.Postgres.Credentials.Username)
		assert.Equal(t, "secret", source.Postgres.Credentials.Password)
	})
}

// buildMySQLPlanWithCredentials returns a minimal MySQL-source plan model.
func buildMySQLPlanWithCredentials(credentials types.Object) models.ClickPipeResourceModel {
	settingsAttrs := map[string]attr.Value{
		"replication_mode":                   types.StringValue("cdc"),
		"sync_interval_seconds":              types.Int64Null(),
		"pull_batch_size":                    types.Int64Null(),
		"replication_mechanism":              types.StringNull(),
		"use_compression":                    types.BoolNull(),
		"allow_nullable_columns":             types.BoolNull(),
		"use_json_native_format":             types.BoolNull(),
		"initial_load_parallelism":           types.Int64Null(),
		"snapshot_num_rows_per_partition":    types.Int64Null(),
		"snapshot_number_of_parallel_tables": types.Int64Null(),
		"delete_on_merge":                    types.BoolNull(),
	}
	tableMappingAttrs := map[string]attr.Value{
		"source_schema_name":     types.StringValue("public"),
		"source_table":           types.StringValue("users"),
		"target_table":           types.StringValue("users"),
		"excluded_columns":       types.SetNull(types.StringType),
		"use_custom_sorting_key": types.BoolNull(),
		"sorting_keys":           types.ListNull(types.StringType),
		"table_engine":           types.StringNull(),
		"partition_key":          types.StringNull(),
		"partition_by_expr":      types.StringNull(),
		"resync_version":         types.Int64Null(),
	}
	mysqlAttrs := map[string]attr.Value{
		"ssh_key_resource_id":    types.StringNull(),
		"type":                   types.StringValue("mysql"),
		"host":                   types.StringValue("mysql.example.com"),
		"port":                   types.Int64Value(3306),
		"authentication":         types.StringNull(),
		"iam_role":               types.StringNull(),
		"tls_host":               types.StringNull(),
		"ca_certificate":         types.StringNull(),
		"disable_tls":            types.BoolNull(),
		"skip_cert_verification": types.BoolNull(),
		"server_id":              types.Int64Null(),
		"credentials":            credentials,
		"settings":               types.ObjectValueMust(models.ClickPipeMySQLSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
		"table_mappings": types.SetValueMust(models.ClickPipeMySQLTableMappingModel{}.ObjectType(), []attr.Value{
			types.ObjectValueMust(models.ClickPipeMySQLTableMappingModel{}.ObjectType().AttrTypes, tableMappingAttrs),
		}),
	}
	sourceModel := models.ClickPipeSourceModel{
		Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
		ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
		Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
		PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
		Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
		MySQL:         types.ObjectValueMust(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes, mysqlAttrs),
		BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
		MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
	}
	return models.ClickPipeResourceModel{
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-mysql-pipe"),
		Source:    sourceModel.ObjectValue(),
	}
}

func TestExtractSourceFromPlan_MySQLIgnoreChangesCredentials(t *testing.T) {
	// Mirror of the Postgres scenarios above. The MySQL extractSourceFromPlan
	// branch received the same #528 fix.
	ctx := context.Background()
	resource := &ClickPipeResource{}
	credentialsType := models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes

	t.Run("null credentials block omits credentials from API source", func(t *testing.T) {
		plan := buildMySQLPlanWithCredentials(types.ObjectNull(credentialsType))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError(), "validation must be skipped when block is null: %v", diagnostics.Errors())
		assert.NotNil(t, source.MySQL)
		assert.Nil(t, source.MySQL.Credentials, "credentials must be nil so JSON serialization omits the field (issue #528)")
	})

	t.Run("unknown credentials block omits credentials from API source", func(t *testing.T) {
		plan := buildMySQLPlanWithCredentials(types.ObjectUnknown(credentialsType))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError())
		assert.Nil(t, source.MySQL.Credentials)
	})

	t.Run("populated credentials forwarded normally (control)", func(t *testing.T) {
		validCreds := types.ObjectValueMust(credentialsType, map[string]attr.Value{
			"username":            types.StringValue("bob"),
			"password":            types.StringValue("hunter2"),
			"password_wo":         types.StringNull(),
			"password_wo_version": types.Int64Null(),
		})
		plan := buildMySQLPlanWithCredentials(validCreds)
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, true)

		assert.False(t, diagnostics.HasError())
		assert.NotNil(t, source.MySQL.Credentials)
		assert.Equal(t, "bob", source.MySQL.Credentials.Username)
		assert.Equal(t, "hunter2", source.MySQL.Credentials.Password)
	})
}

// ============================================================================
// Issue #513 — Provider produces inconsistent result after apply when
// scaling.replica_cpu_millicores / replica_memory_gb come back as 0 from the
// API immediately after a create or scaling PATCH (transient propagation
// delay before the API surfaces the real values).
//
// Fix: syncClickPipeState rejects sub-threshold API values (cpu < 125, mem <
// 0.5) and falls back to the prior planned values in state.
// ============================================================================

// getPostgresStateWithScaling extends the Postgres initial state helper with a
// `scaling` block. Scaling logic in syncClickPipeState is source-agnostic, so
// reusing the Postgres fixture keeps the test compact.
func getPostgresStateWithScaling(replicas int64, cpu int64, mem float64) models.ClickPipeResourceModel {
	state := getPostgresInitialState()
	state.Scaling = types.ObjectValueMust(models.ClickPipeScalingModel{}.ObjectType().AttrTypes, map[string]attr.Value{
		"replicas":               types.Int64Value(replicas),
		"replica_cpu_millicores": types.Int64Value(cpu),
		"replica_memory_gb":      types.Float64Value(mem),
	})
	return state
}

func TestClickPipeResource_syncClickPipeState_ScalingPropagation(t *testing.T) {
	// Regression scenarios for issue #513. Building blocks:
	//   - prior state always carries cpu=125, mem=0.5 (the user's valid plan values)
	//   - response.Scaling varies (0 = transient/un-propagated, 125/0.5 = settled)
	//   - assertion: the state after sync reflects the user's planned values whenever
	//     the API value is sub-threshold; the API value is used only when valid.
	ctx := context.Background()

	tests := []struct {
		name          string
		state         models.ClickPipeResourceModel
		responseCpu   interface{} // value to put into ClickPipeScaling.ReplicaCpuMillicores
		responseMem   interface{} // value to put into ClickPipeScaling.ReplicaMemoryGb
		expectedCpu   int64
		expectedMem   float64
		preservedNote string
	}{
		{
			name:          "valid scaling from API is used as-is (control)",
			state:         getPostgresStateWithScaling(2, 125, 0.5),
			responseCpu:   float64(250),
			responseMem:   float64(1.0),
			expectedCpu:   250,
			expectedMem:   1.0,
			preservedNote: "API supplied valid values; sync should adopt them",
		},
		{
			name:          "transient zero CPU falls back to prior planned value",
			state:         getPostgresStateWithScaling(2, 125, 0.5),
			responseCpu:   float64(0),
			responseMem:   float64(0.5),
			expectedCpu:   125,
			expectedMem:   0.5,
			preservedNote: "CPU < 125 threshold → preserve prior; memory at threshold → adopt",
		},
		{
			name:          "transient zero memory falls back to prior planned value",
			state:         getPostgresStateWithScaling(2, 125, 0.5),
			responseCpu:   float64(125),
			responseMem:   float64(0),
			expectedCpu:   125,
			expectedMem:   0.5,
			preservedNote: "CPU at threshold → adopt; memory < 0.5 threshold → preserve prior",
		},
		{
			name:          "both transient zeros fall back to prior values (#513 main repro)",
			state:         getPostgresStateWithScaling(2, 125, 0.5),
			responseCpu:   float64(0),
			responseMem:   float64(0),
			expectedCpu:   125,
			expectedMem:   0.5,
			preservedNote: "matches the exact symptom in issue #513",
		},
		{
			name:          "below-threshold non-zero values still fall back",
			state:         getPostgresStateWithScaling(2, 125, 0.5),
			responseCpu:   float64(124),
			responseMem:   float64(0.4),
			expectedCpu:   125,
			expectedMem:   0.5,
			preservedNote: "guard is strictly ≥125 / ≥0.5; just-under should still preserve",
		},
		{
			name:          "boundary threshold values are adopted (not preserved)",
			state:         getPostgresStateWithScaling(2, 200, 0.7),
			responseCpu:   float64(125),
			responseMem:   float64(0.5),
			expectedCpu:   125,
			expectedMem:   0.5,
			preservedNote: "values exactly at threshold are valid; prior should NOT win",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(context.Background(), tt.state.ServiceID.ValueString(), tt.state.ID.ValueString()).
				Return(&api.ClickPipe{
					ID:    "test-pipe-id",
					Name:  "test-pipe",
					State: "running",
					Source: api.ClickPipeSource{
						Postgres: &api.ClickPipePostgresSource{
							Host:     "postgres.example.com",
							Port:     5432,
							Database: "mydb",
							Settings: &api.ClickPipePostgresSettings{ReplicationMode: "cdc"},
							Mappings: []api.ClickPipePostgresTableMapping{{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
							}},
						},
					},
					Destination: api.ClickPipeDestination{Database: "default"},
					Scaling: &api.ClickPipeScaling{
						Replicas:             int64Ptr(2),
						ReplicaCpuMillicores: tt.responseCpu,
						ReplicaMemoryGb:      tt.responseMem,
					},
				}, nil)

			resource := &ClickPipeResource{client: apiClientMock}

			err := resource.syncClickPipeState(ctx, &tt.state)
			assert.NoError(t, err)

			var scalingModel models.ClickPipeScalingModel
			tt.state.Scaling.As(ctx, &scalingModel, basetypes.ObjectAsOptions{})

			assert.Equal(t, tt.expectedCpu, scalingModel.ReplicaCpuMillicores.ValueInt64(),
				"CPU millicores expectation — %s", tt.preservedNote)
			assert.Equal(t, tt.expectedMem, scalingModel.ReplicaMemoryGb.ValueFloat64(),
				"Memory GB expectation — %s", tt.preservedNote)
		})
	}
}

// TestClickPipeResource_syncClickPipeState_ReplicasPropagation covers the same
// transient-propagation guard as the CPU/memory cases above, applied to
// `replicas`. Issue #513 only surfaced cpu/memory going to 0, but a nil or 0
// replicas reading from the API would trip the identical consistency check, so
// the fallback is mirrored defensively.
func TestClickPipeResource_syncClickPipeState_ReplicasPropagation(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name             string
		responseReplicas *int64
		expectedReplicas int64
		note             string
	}{
		{
			name:             "valid replicas from API is used as-is (control)",
			responseReplicas: int64Ptr(3),
			expectedReplicas: 3,
			note:             "API supplied a valid replica count; sync should adopt it",
		},
		{
			name:             "transient zero replicas falls back to prior planned value",
			responseReplicas: int64Ptr(0),
			expectedReplicas: 2,
			note:             "replicas < 1 → not propagated yet → preserve prior",
		},
		{
			name:             "nil replicas falls back to prior planned value",
			responseReplicas: nil,
			expectedReplicas: 2,
			note:             "missing replicas in response → preserve prior",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := getPostgresStateWithScaling(2, 125, 0.5)

			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(context.Background(), state.ServiceID.ValueString(), state.ID.ValueString()).
				Return(&api.ClickPipe{
					ID:    "test-pipe-id",
					Name:  "test-pipe",
					State: "running",
					Source: api.ClickPipeSource{
						Postgres: &api.ClickPipePostgresSource{
							Host:     "postgres.example.com",
							Port:     5432,
							Database: "mydb",
							Settings: &api.ClickPipePostgresSettings{ReplicationMode: "cdc"},
							Mappings: []api.ClickPipePostgresTableMapping{{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
							}},
						},
					},
					Destination: api.ClickPipeDestination{Database: "default"},
					Scaling: &api.ClickPipeScaling{
						Replicas:             tt.responseReplicas,
						ReplicaCpuMillicores: float64(125),
						ReplicaMemoryGb:      float64(0.5),
					},
				}, nil)

			resource := &ClickPipeResource{client: apiClientMock}

			err := resource.syncClickPipeState(ctx, &state)
			assert.NoError(t, err)

			var scalingModel models.ClickPipeScalingModel
			state.Scaling.As(ctx, &scalingModel, basetypes.ObjectAsOptions{})

			assert.Equal(t, tt.expectedReplicas, scalingModel.Replicas.ValueInt64(), tt.note)
		})
	}
}

// ============================================================================
// Pause/Paused state recognition — supporting the issue #529 fix.
//
// CDC pipes (Postgres / MySQL / MongoDB) settle in `Paused`, not `Stopped`,
// when paused via the API. getStateCheckFunc must accept both terminal states
// when stopped=true, otherwise the Update flow's wait loop times out and
// surfaces a spurious "didn't reach desired state" warning.
// ============================================================================

func TestGetStateCheckFunc_AcceptsPausedAndStopped(t *testing.T) {
	resource := &ClickPipeResource{}

	// Minimal plan: only `stopped` matters for the early-return branch of
	// getStateCheckFunc. Source can be entirely null.
	plan := models.ClickPipeResourceModel{
		Stopped: types.BoolValue(true),
		Source: models.ClickPipeSourceModel{
			Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
		}.ObjectValue(),
	}

	checker := resource.getStateCheckFunc(context.Background(), plan)

	assert.True(t, checker(api.ClickPipeStoppedState), "streaming pipes settle in Stopped — must be accepted")
	assert.True(t, checker(api.ClickPipePausedState), "CDC pipes settle in Paused — must be accepted")
	assert.False(t, checker(api.ClickPipeRunningState), "Running must NOT match when stopped=true")
	assert.False(t, checker(api.ClickPipeSnapShotState), "Snapshot is transient, not terminal")
	assert.False(t, checker(api.ClickPipeProvisioningState), "Provisioning is transient, not terminal")
}

// Issue #558 — reordering excluded_columns (now a Set, was an ordered List) must not trip the "table mappings are immutable" ModifyPlan guard.

// postgresPlanWithExcludedColumns clones the complete Postgres fixture and
// overrides the single table mapping's excluded_columns (as a Set) and
// target_table. Everything else is identical between the state and plan we build
// from it, so ModifyPlan sees no change other than what the test varies.
func postgresPlanWithExcludedColumns(ctx context.Context, excludedColumns []string, targetTable string) models.ClickPipeResourceModel {
	state := getPostgresInitialState()

	// getPostgresInitialState leaves these complex-typed fields as zero values,
	// which carry no element/attribute types. tfsdk.State.Set rejects that, so
	// fill them with correctly-typed nulls before encoding against the schema.
	state.Scaling = types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes)
	state.FieldMappings = types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType())
	state.Settings = types.DynamicNull()
	state.Stopped = types.BoolNull()
	state.TriggerResync = types.BoolNull()

	excludedVals := make([]attr.Value, len(excludedColumns))
	for i, c := range excludedColumns {
		excludedVals[i] = types.StringValue(c)
	}
	mappingAttrs := map[string]attr.Value{
		"source_schema_name":     types.StringValue("public"),
		"source_table":           types.StringValue("users"),
		"target_table":           types.StringValue(targetTable),
		"excluded_columns":       types.SetValueMust(types.StringType, excludedVals),
		"use_custom_sorting_key": types.BoolNull(),
		"sorting_keys":           types.ListNull(types.StringType), // sorting_keys stays an ordered List
		"table_engine":           types.StringNull(),
		"partition_key":          types.StringNull(),
		"partition_by_expr":      types.StringNull(),
		"resync_version":         types.Int64Null(),
	}

	var src models.ClickPipeSourceModel
	state.Source.As(ctx, &src, basetypes.ObjectAsOptions{})
	var pg models.ClickPipePostgresSourceModel
	src.Postgres.As(ctx, &pg, basetypes.ObjectAsOptions{})
	pg.TableMappings = types.SetValueMust(
		models.ClickPipePostgresTableMappingModel{}.ObjectType(),
		[]attr.Value{
			types.ObjectValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType().AttrTypes, mappingAttrs),
		},
	)
	src.Postgres = pg.ObjectValue()
	state.Source = src.ObjectValue()
	return state
}

// driveClickPipeModifyPlan encodes the given state/plan models against the
// resource schema and drives ModifyPlan for an update (non-null state + plan),
// returning the resulting diagnostics.
func driveClickPipeModifyPlan(ctx context.Context, t *testing.T, stateModel, planModel models.ClickPipeResourceModel) diag.Diagnostics {
	t.Helper()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	stateVal := tfsdk.State{Schema: sch}
	if d := stateVal.Set(ctx, &stateModel); d.HasError() {
		t.Fatalf("encoding prior state failed: %v", d.Errors())
	}
	planVal := tfsdk.Plan{Schema: sch}
	if d := planVal.Set(ctx, &planModel); d.HasError() {
		t.Fatalf("encoding plan failed: %v", d.Errors())
	}
	req := resource.ModifyPlanRequest{
		State:  stateVal,
		Plan:   planVal,
		Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
	}
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
	r.ModifyPlan(ctx, req, resp)
	return resp.Diagnostics
}

// errorDetailContains reports whether any error diagnostic's detail contains
// substr. Tests assert on the specific immutability message rather than
// HasError() so they are robust against unrelated ModifyPlan diagnostics.
func errorDetailContains(diags diag.Diagnostics, substr string) bool {
	for _, d := range diags.Errors() {
		if strings.Contains(d.Detail(), substr) {
			return true
		}
	}
	return false
}

func TestClickPipeResource_ModifyPlan_ExcludedColumnsReorder_Issue558(t *testing.T) {
	ctx := context.Background()

	run := func(t *testing.T, stateModel, planModel models.ClickPipeResourceModel) diag.Diagnostics {
		return driveClickPipeModifyPlan(ctx, t, stateModel, planModel)
	}
	detailContains := errorDetailContains

	t.Run("reordered excluded_columns is not a forbidden modification", func(t *testing.T) {
		// state = order a refresh wrote (API order); plan = config order. Same set.
		state := postgresPlanWithExcludedColumns(ctx, []string{"status", "status_source", "created_at", "updated_at"}, "users")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"updated_at", "created_at", "status", "status_source"}, "users")

		diags := run(t, state, plan)

		assert.False(t, detailContains(diags, "Cannot modify excluded_columns"),
			"#558: reordering excluded_columns must NOT be flagged as a mapping modification; got: %v", diags.Errors())
	})

	t.Run("changing target_table is still rejected (guard intact)", func(t *testing.T) {
		// Control: the immutability guard must still fire on a genuine change.
		state := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users_renamed")

		diags := run(t, state, plan)

		assert.True(t, detailContains(diags, "Cannot modify target_table"),
			"a real target_table change on an existing mapping must still be rejected; got: %v", diags.Errors())
	})
}

// setPostgresMappingAttr rebuilds the model's single Postgres table mapping with
// one attribute replaced.
func setPostgresMappingAttr(ctx context.Context, t *testing.T, m *models.ClickPipeResourceModel, field string, v attr.Value) {
	t.Helper()
	var src models.ClickPipeSourceModel
	if d := m.Source.As(ctx, &src, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("decoding source failed: %v", d.Errors())
	}
	var pg models.ClickPipePostgresSourceModel
	if d := src.Postgres.As(ctx, &pg, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("decoding postgres source failed: %v", d.Errors())
	}

	elems := pg.TableMappings.Elements()
	if len(elems) != 1 {
		t.Fatalf("fixture must have exactly one table mapping, got %d", len(elems))
	}
	attrs := maps.Clone(elems[0].(types.Object).Attributes())
	attrs[field] = v
	pg.TableMappings = types.SetValueMust(
		models.ClickPipePostgresTableMappingModel{}.ObjectType(),
		[]attr.Value{types.ObjectValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType().AttrTypes, attrs)},
	)
	src.Postgres = pg.ObjectValue()
	m.Source = src.ObjectValue()
}

// Issue #648 — table_engine, partition_key, and partition_by_expr were missing
// from ModifyPlan's mapping-immutability checklist, so changing one on an
// existing mapping slipped past the plan and silently no-op'd in Update. The
// API rejects add+remove of the same source table in one PATCH by design
// (a re-add would re-snapshot into the populated destination table), so there
// is no in-place edit to fall back on: the plan-time error is the contract.
func TestClickPipeResource_ModifyPlan_MappingValueFieldsImmutable_Issue648(t *testing.T) {
	ctx := context.Background()

	valueFields := map[string]attr.Value{
		"table_engine":      types.StringValue("Null"),
		"partition_key":     types.StringValue("id"),
		"partition_by_expr": types.StringValue("toYYYYMM(created_at)"),
	}
	for field, newValue := range valueFields {
		t.Run("changing "+field+" is rejected at plan time", func(t *testing.T) {
			state := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
			plan := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
			setPostgresMappingAttr(ctx, t, &plan, field, newValue)

			diags := driveClickPipeModifyPlan(ctx, t, state, plan)

			assert.True(t, errorDetailContains(diags, "Cannot modify "+field),
				"a %s change on an existing mapping must be rejected at plan time; got: %v", field, diags.Errors())
		})
	}

	t.Run("identical value fields do not trip the guard", func(t *testing.T) {
		state := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		setPostgresMappingAttr(ctx, t, &state, "partition_by_expr", types.StringValue("toYYYYMM(created_at)"))
		setPostgresMappingAttr(ctx, t, &plan, "partition_by_expr", types.StringValue("toYYYYMM(created_at)"))

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.False(t, errorDetailContains(diags, "Cannot modify"),
			"an unchanged mapping must not be flagged; got: %v", diags.Errors())
	})
}

// mysqlPlanForModifyPlan completes the minimal MySQL fixture so it encodes
// cleanly against the resource schema for ModifyPlan (state and plan alike):
// buildMySQLPlanWithCredentials leaves the complex-typed fields as zero values,
// which carry no element/attribute types and are rejected by tfsdk.State.Set.
func mysqlPlanForModifyPlan() models.ClickPipeResourceModel {
	credentials := types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, map[string]attr.Value{
		"username":            types.StringValue("user"),
		"password":            types.StringValue("pass"),
		"password_wo":         types.StringNull(),
		"password_wo_version": types.Int64Null(),
	})
	m := buildMySQLPlanWithCredentials(credentials)

	m.State = types.StringValue("provisioning")
	m.Scaling = types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes)
	m.FieldMappings = types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType())
	m.Settings = types.DynamicNull()
	m.Stopped = types.BoolNull()
	m.TriggerResync = types.BoolNull()
	m.Destination = types.ObjectValueMust(
		models.ClickPipeDestinationModel{}.ObjectType().AttrTypes,
		map[string]attr.Value{
			"database":         types.StringValue("default"),
			"table":            types.StringNull(),
			"managed_table":    types.BoolNull(),
			"table_definition": types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes),
			"columns":          types.ListNull(models.ClickPipeDestinationColumnModel{}.ObjectType()),
			"roles":            types.ListNull(types.StringType),
		},
	)
	return m
}

// setMySQLMappingAttr rebuilds the model's single MySQL table mapping with one
// attribute replaced.
func setMySQLMappingAttr(ctx context.Context, t *testing.T, m *models.ClickPipeResourceModel, field string, v attr.Value) {
	t.Helper()
	var src models.ClickPipeSourceModel
	if d := m.Source.As(ctx, &src, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("decoding source failed: %v", d.Errors())
	}
	var mysql models.ClickPipeMySQLSourceModel
	if d := src.MySQL.As(ctx, &mysql, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("decoding mysql source failed: %v", d.Errors())
	}

	elems := mysql.TableMappings.Elements()
	if len(elems) != 1 {
		t.Fatalf("fixture must have exactly one table mapping, got %d", len(elems))
	}
	attrs := maps.Clone(elems[0].(types.Object).Attributes())
	attrs[field] = v
	mysql.TableMappings = types.SetValueMust(
		models.ClickPipeMySQLTableMappingModel{}.ObjectType(),
		[]attr.Value{types.ObjectValueMust(models.ClickPipeMySQLTableMappingModel{}.ObjectType().AttrTypes, attrs)},
	)
	src.MySQL = mysql.ObjectValue()
	m.Source = src.ObjectValue()
}

// MySQL mirror of the Postgres Issue #648 coverage, extended with
// partition_by_expr (added to the API by control-plane#38962): table_engine,
// partition_key, and partition_by_expr on an existing mapping cannot be edited
// in place — the API rejects add+remove of the same source table in one PATCH,
// so the plan-time error is the contract.
func TestClickPipeResource_ModifyPlan_MySQLMappingValueFieldsImmutable(t *testing.T) {
	ctx := context.Background()

	valueFields := map[string]attr.Value{
		"table_engine":      types.StringValue("Null"),
		"partition_key":     types.StringValue("id"),
		"partition_by_expr": types.StringValue("toYYYYMM(created_at)"),
	}
	for field, newValue := range valueFields {
		t.Run("changing "+field+" is rejected at plan time", func(t *testing.T) {
			state := mysqlPlanForModifyPlan()
			plan := mysqlPlanForModifyPlan()
			setMySQLMappingAttr(ctx, t, &plan, field, newValue)

			diags := driveClickPipeModifyPlan(ctx, t, state, plan)

			assert.True(t, errorDetailContains(diags, "Cannot modify "+field),
				"a %s change on an existing mapping must be rejected at plan time; got: %v", field, diags.Errors())
		})
	}

	t.Run("identical value fields do not trip the guard", func(t *testing.T) {
		state := mysqlPlanForModifyPlan()
		plan := mysqlPlanForModifyPlan()
		setMySQLMappingAttr(ctx, t, &state, "partition_by_expr", types.StringValue("toYYYYMM(created_at)"))
		setMySQLMappingAttr(ctx, t, &plan, "partition_by_expr", types.StringValue("toYYYYMM(created_at)"))

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.False(t, errorDetailContains(diags, "Cannot modify"),
			"an unchanged mapping must not be flagged; got: %v", diags.Errors())
	})
}

// partition_by_expr must survive the model→API conversion shared by the create
// (extractSourceFromPlan) and update (tableMappingsToAdd/Remove) payloads.
func TestConvertMySQLTableMappingModelToAPI_PartitionByExpr(t *testing.T) {
	ctx := context.Background()
	diagnostics := diag.Diagnostics{}

	mapping := convertMySQLTableMappingModelToAPI(ctx, &diagnostics, models.ClickPipeMySQLTableMappingModel{
		SourceSchemaName:    types.StringValue("demo"),
		SourceTable:         types.StringValue("events"),
		TargetTable:         types.StringValue("events"),
		ExcludedColumns:     types.SetNull(types.StringType),
		UseCustomSortingKey: types.BoolNull(),
		SortingKeys:         types.ListNull(types.StringType),
		TableEngine:         types.StringNull(),
		PartitionKey:        types.StringNull(),
		PartitionByExpr:     types.StringValue("toYYYYMM(created_at)"),
	})

	assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
	if assert.NotNil(t, mapping.PartitionByExpr) {
		assert.Equal(t, "toYYYYMM(created_at)", *mapping.PartitionByExpr)
	}
	// null model fields must stay omitted so the API doesn't see blanked-out values
	assert.Nil(t, mapping.PartitionKey)
	assert.Nil(t, mapping.TableEngine)
}

// Issue #571 — ModifyPlan must reject destination.table_definition on a CDC pipe (it caused "inconsistent result after apply"), and must not fire when it's omitted.

// postgresPlanWithTableDefinition clones the Postgres fixture, optionally adding a minimal destination.table_definition (MergeTree).
func postgresPlanWithTableDefinition(withTableDef bool) models.ClickPipeResourceModel {
	plan := getPostgresInitialState()

	plan.Scaling = types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes)
	plan.FieldMappings = types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType())
	plan.Settings = types.DynamicNull()
	plan.Stopped = types.BoolValue(false)
	plan.TriggerResync = types.BoolNull()

	tableDef := types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes)
	if withTableDef {
		tableDef = models.ClickPipeDestinationTableDefinitionModel{
			Engine: models.ClickPipeDestinationTableEngineModel{
				Type:            types.StringValue("MergeTree"),
				VersionColumnID: types.StringNull(),
				ColumnIDs:       types.ListNull(types.StringType),
			}.ObjectValue(),
			SortingKey:  types.ListValueMust(types.StringType, []attr.Value{}),
			PartitionBy: types.StringNull(),
			PrimaryKey:  types.StringNull(),
			TTL:         types.StringNull(),
		}.ObjectValue()
	}

	plan.Destination = models.ClickPipeDestinationModel{
		Database:        types.StringValue("default"),
		Table:           types.StringNull(),
		ManagedTable:    types.BoolNull(),
		TableDefinition: tableDef,
		Columns:         types.ListNull(models.ClickPipeDestinationColumnModel{}.ObjectType()),
		Roles:           types.ListNull(types.StringType),
	}.ObjectValue()

	return plan
}

func TestClickPipeResource_ModifyPlan_RejectsTableDefinitionForCDC_Issue571(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	// runCreate drives ModifyPlan for a create (null prior state) and returns the diagnostics.
	runCreate := func(t *testing.T, planModel models.ClickPipeResourceModel) diag.Diagnostics {
		t.Helper()
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &planModel); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  tfsdk.State{Schema: sch}, // null Raw => create
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)
		return resp.Diagnostics
	}

	detailContains := func(diags diag.Diagnostics, substr string) bool {
		for _, d := range diags.Errors() {
			if strings.Contains(d.Detail(), substr) {
				return true
			}
		}
		return false
	}

	t.Run("table_definition on a CDC pipe is rejected at plan time", func(t *testing.T) {
		diags := runCreate(t, postgresPlanWithTableDefinition(true))

		assert.True(t, detailContains(diags, "destination.table_definition cannot be used"),
			"#571: a table_definition on a Postgres CDC pipe must be rejected at plan time; got: %v", diags.Errors())
	})

	t.Run("omitting table_definition on a CDC pipe is allowed", func(t *testing.T) {
		// Control: the guard must not over-fire when table_definition is absent.
		diags := runCreate(t, postgresPlanWithTableDefinition(false))

		assert.False(t, detailContains(diags, "destination.table_definition cannot be used"),
			"a Postgres CDC pipe without table_definition must not be rejected; got: %v", diags.Errors())
	})
}

// Issue #575: version_column_id is optional for ReplacingMergeTree. When it
// is omitted, ClickHouse uses the most recently inserted row during merges.
func TestClickPipeResource_ModifyPlan_ReplacingMergeTreeAllowsMissingVersionColumnID_Issue575(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	plan := buildObjectStoragePlan(types.BoolValue(false), types.StringNull())
	destination := buildObjectStorageDestination()
	destination.TableDefinition = models.ClickPipeDestinationTableDefinitionModel{
		Engine: models.ClickPipeDestinationTableEngineModel{
			Type:            types.StringValue(ClickPipeEngineReplacingMergeTree),
			VersionColumnID: types.StringNull(),
			ColumnIDs:       types.ListNull(types.StringType),
		}.ObjectValue(),
		SortingKey:  types.ListValueMust(types.StringType, []attr.Value{types.StringValue("id")}),
		PartitionBy: types.StringNull(),
		PrimaryKey:  types.StringNull(),
	}.ObjectValue()
	plan.Destination = destination.ObjectValue()

	planVal := tfsdk.Plan{Schema: sch}
	if d := planVal.Set(ctx, &plan); d.HasError() {
		t.Fatalf("encoding plan failed: %v", d.Errors())
	}

	req := resource.ModifyPlanRequest{
		State:  tfsdk.State{Schema: sch}, // null Raw => create
		Plan:   planVal,
		Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
	}
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
	r.ModifyPlan(ctx, req, resp)

	assert.False(t, resp.Diagnostics.HasError(), "ReplacingMergeTree without version_column_id should be valid: %v", resp.Diagnostics.Errors())
}

// Kafka soft deletes write ReplacingMergeTree's is_deleted column, which ClickHouse
// only accepts together with a version column, so version_column_id stays required.
func TestClickPipeResource_ModifyPlan_ReplacingMergeTreeVersionColumnIDWithKafkaSoftDelete(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	const softDeleteError = "version_column_id is required for ReplacingMergeTree engine when Kafka tombstone_mode is soft_delete"

	tests := []struct {
		name            string
		tombstoneMode   types.String
		versionColumnID types.String
		wantError       bool
	}{
		{name: "soft delete without version column", tombstoneMode: types.StringValue(api.ClickPipeKafkaTombstoneModeSoftDelete), versionColumnID: types.StringNull(), wantError: true},
		{name: "soft delete with version column", tombstoneMode: types.StringValue(api.ClickPipeKafkaTombstoneModeSoftDelete), versionColumnID: types.StringValue("updated_at")},
		{name: "no tombstone mode without version column", tombstoneMode: types.StringNull(), versionColumnID: types.StringNull()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := buildKafkaDeliveryPlan(types.BoolNull(), tt.tombstoneMode)
			destination := buildObjectStorageDestination()
			destination.Columns = types.ListValueMust(
				models.ClickPipeDestinationColumnModel{}.ObjectType(),
				[]attr.Value{
					models.ClickPipeDestinationColumnModel{Name: types.StringValue("id"), Type: types.StringValue("Int32")}.ObjectValue(),
					models.ClickPipeDestinationColumnModel{Name: types.StringValue("updated_at"), Type: types.StringValue("DateTime")}.ObjectValue(),
				},
			)
			destination.TableDefinition = models.ClickPipeDestinationTableDefinitionModel{
				Engine: models.ClickPipeDestinationTableEngineModel{
					Type:            types.StringValue(ClickPipeEngineReplacingMergeTree),
					VersionColumnID: tt.versionColumnID,
					ColumnIDs:       types.ListNull(types.StringType),
				}.ObjectValue(),
				SortingKey:  types.ListValueMust(types.StringType, []attr.Value{types.StringValue("id")}),
				PartitionBy: types.StringNull(),
				PrimaryKey:  types.StringNull(),
			}.ObjectValue()
			plan.Destination = destination.ObjectValue()

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan failed: %v", d.Errors())
			}

			req := resource.ModifyPlanRequest{
				State:  tfsdk.State{Schema: sch}, // null Raw => create
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
			r.ModifyPlan(ctx, req, resp)

			if !tt.wantError {
				assert.False(t, resp.Diagnostics.HasError(), "expected a valid plan: %v", resp.Diagnostics.Errors())
				return
			}
			if assert.True(t, resp.Diagnostics.HasError(), "expected a plan error") {
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), softDeleteError)
			}
		})
	}
}

func TestClickPipeResource_ConfigValidators_RejectCDCScaling(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	runValidateConfig := func(t *testing.T, configModel models.ClickPipeResourceModel) diag.Diagnostics {
		t.Helper()
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &configModel); d.HasError() {
			t.Fatalf("encoding config failed: %v", d.Errors())
		}
		configVal := tfsdk.Config{Schema: sch, Raw: planVal.Raw}

		var diags diag.Diagnostics
		for _, validator := range r.ConfigValidators(ctx) {
			resp := &resource.ValidateConfigResponse{}
			validator.ValidateResource(ctx, resource.ValidateConfigRequest{Config: configVal}, resp)
			diags.Append(resp.Diagnostics...)
		}
		return diags
	}
	detailContains := func(diags diag.Diagnostics, substr string) bool {
		for _, d := range diags.Errors() {
			if strings.Contains(d.Detail(), substr) {
				return true
			}
		}
		return false
	}

	postgresConfig := getPostgresInitialState()
	postgresConfig.Scaling = types.ObjectValueMust(models.ClickPipeScalingModel{}.ObjectType().AttrTypes, map[string]attr.Value{
		"replicas":               types.Int64Value(2),
		"replica_cpu_millicores": types.Int64Null(),
		"replica_memory_gb":      types.Float64Null(),
	})
	postgresConfig.FieldMappings = types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType())
	postgresConfig.Settings = types.DynamicNull()
	postgresConfig.Stopped = types.BoolNull()
	postgresConfig.TriggerResync = types.BoolNull()

	diags := runValidateConfig(t, postgresConfig)
	assert.True(t, detailContains(diags, "scaling cannot be configured on clickhouse_clickpipe for Postgres, MySQL, or MongoDB CDC sources"),
		"CDC scaling must be rejected before create; got: %v", diags.Errors())

	postgresConfig.Scaling = types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes)
	diags = runValidateConfig(t, postgresConfig)
	assert.False(t, detailContains(diags, "scaling cannot be configured on clickhouse_clickpipe"),
		"Postgres CDC without clickpipe scaling must remain valid; got: %v", diags.Errors())
}

// Issue #595 — an update plan that differs from prior state only because the
// framework marked the computed `state` attribute Unknown must collapse back to a
// no-op, while a plan with a real change must keep `state` Unknown (the #529
// consistency-check protection).

func TestClickPipeResource_ModifyPlan_StateOnNoOpPlan_Issue595(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	// run drives ModifyPlan for an update (non-null state + plan) and returns the
	// planned `state` attribute.
	run := func(t *testing.T, stateModel, planModel models.ClickPipeResourceModel) types.String {
		t.Helper()
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &stateModel); d.HasError() {
			t.Fatalf("encoding prior state failed: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &planModel); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal,
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("ModifyPlan returned errors: %v", resp.Diagnostics.Errors())
		}
		var planned types.String
		if d := resp.Plan.GetAttribute(ctx, path.Root("state"), &planned); d.HasError() {
			t.Fatalf("reading planned state failed: %v", d.Errors())
		}
		return planned
	}

	t.Run("no-op plan restores the prior state value", func(t *testing.T) {
		prior := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		prior.State = types.StringValue("Running")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		plan.State = types.StringUnknown() // as the framework leaves it before ModifyPlan runs

		planned := run(t, prior, plan)

		assert.True(t, planned.Equal(types.StringValue("Running")),
			"#595: a plan with no other changes must keep the prior state value, got %v", planned)
	})

	t.Run("real update keeps state Unknown", func(t *testing.T) {
		prior := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		prior.State = types.StringValue("Running")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"status"}, "users")
		plan.State = types.StringUnknown()
		plan.Name = types.StringValue("renamed-pipe")

		planned := run(t, prior, plan)

		assert.True(t, planned.IsUnknown(),
			"an update may settle in a transient state, so the planned state must stay Unknown, got %v", planned)
	})
}

// Issue #696 — the CDC cleanup note fired on every plan for every CDC pipe,
// including plans with no changes at all, where there is nothing to act on.
func TestClickPipeResource_ModifyPlan_CDCCleanupNoteOnlyWhenChanging_Issue696(t *testing.T) {
	ctx := context.Background()

	hasCleanupNote := func(diags diag.Diagnostics) bool {
		for _, d := range diags.Warnings() {
			if d.Summary() == "Note about CDC table cleanup" {
				return true
			}
		}
		return false
	}

	t.Run("no-change plan does not warn", func(t *testing.T) {
		state := mysqlPlanForModifyPlan()
		plan := mysqlPlanForModifyPlan()

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.False(t, hasCleanupNote(diags),
			"an unchanged CDC pipe has no tables to clean up; got: %v", diags)
	})

	t.Run("changed plan still warns", func(t *testing.T) {
		state := mysqlPlanForModifyPlan()
		plan := mysqlPlanForModifyPlan()
		plan.Name = types.StringValue("renamed-pipe")

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.True(t, hasCleanupNote(diags),
			"a changing CDC pipe may be replaced, so the note must survive; got: %v", diags)
	})

	// The framework marks `state` Unknown whenever the proposed plan differs
	// from prior state, even when ModifyPlan's repairs resolve the difference.
	// The gate reads the repaired plan, so this still has to count as a no-op.
	t.Run("plan repaired back to a no-op does not warn", func(t *testing.T) {
		state := mysqlPlanForModifyPlan()
		plan := mysqlPlanForModifyPlan()
		plan.State = types.StringUnknown()

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.False(t, hasCleanupNote(diags),
			"a repaired no-op has no tables to clean up; got: %v", diags)
	})

	// Postgres is the source the issue was reported against, and isCDCPipe
	// tests each source type separately.
	t.Run("postgres no-change plan does not warn", func(t *testing.T) {
		state := postgresPlanWithExcludedColumns(ctx, []string{"ssn"}, "users")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"ssn"}, "users")

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.False(t, hasCleanupNote(diags),
			"an unchanged Postgres CDC pipe has no tables to clean up; got: %v", diags)
	})

	t.Run("postgres changed plan still warns", func(t *testing.T) {
		state := postgresPlanWithExcludedColumns(ctx, []string{"ssn"}, "users")
		plan := postgresPlanWithExcludedColumns(ctx, []string{"ssn"}, "users")
		plan.Name = types.StringValue("renamed-pipe")

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		assert.True(t, hasCleanupNote(diags),
			"a changing Postgres CDC pipe may be replaced, so the note must survive; got: %v", diags)
	})
}

func kafkaPlanWithReplacingMergeTree(versionColumnID types.String, sortingKey []string) models.ClickPipeResourceModel {
	plan := kafkaUpdateModel(types.StringNull(), "main-pass")

	sortingKeyValues := make([]attr.Value, len(sortingKey))
	for i, key := range sortingKey {
		sortingKeyValues[i] = types.StringValue(key)
	}

	plan.Destination = models.ClickPipeDestinationModel{
		Database:     types.StringValue("default"),
		Table:        types.StringValue("events"),
		ManagedTable: types.BoolValue(true),
		TableDefinition: models.ClickPipeDestinationTableDefinitionModel{
			Engine: models.ClickPipeDestinationTableEngineModel{
				Type:            types.StringValue(ClickPipeEngineReplacingMergeTree),
				VersionColumnID: versionColumnID,
				ColumnIDs:       types.ListNull(types.StringType),
			}.ObjectValue(),
			SortingKey:  types.ListValueMust(types.StringType, sortingKeyValues),
			PartitionBy: types.StringNull(),
			PrimaryKey:  types.StringNull(),
			TTL:         types.StringNull(),
		}.ObjectValue(),
		Columns: types.ListValueMust(models.ClickPipeDestinationColumnModel{}.ObjectType(), []attr.Value{
			models.ClickPipeDestinationColumnModel{Name: types.StringValue("id"), Type: types.StringValue("String")}.ObjectValue(),
			models.ClickPipeDestinationColumnModel{Name: types.StringValue("version"), Type: types.StringValue("UInt64")}.ObjectValue(),
		}),
		Roles: types.ListNull(types.StringType),
	}.ObjectValue()

	return plan
}

func TestClickPipeResource_ModifyPlan_ImportedReplacingMergeTree(t *testing.T) {
	ctx := context.Background()

	t.Run("unchanged table_definition from import is not validated", func(t *testing.T) {
		imported := kafkaPlanWithReplacingMergeTree(types.StringNull(), nil)

		diags := driveClickPipeModifyPlan(ctx, t, imported, imported)

		assert.False(t, errorDetailContains(diags, "version_column_id is required"), "got: %v", diags.Errors())
		assert.False(t, errorDetailContains(diags, "sorting_key is required"), "got: %v", diags.Errors())
	})

	t.Run("changed table_definition is still validated", func(t *testing.T) {
		state := kafkaPlanWithReplacingMergeTree(types.StringValue("version"), []string{"id"})
		plan := kafkaPlanWithReplacingMergeTree(types.StringNull(), nil)

		diags := driveClickPipeModifyPlan(ctx, t, state, plan)

		// version_column_id is optional for ReplacingMergeTree (issue #575); sorting_key is still required.
		assert.False(t, errorDetailContains(diags, "version_column_id is required"), "got: %v", diags.Errors())
		assert.True(t, errorDetailContains(diags, "sorting_key is required"), "got: %v", diags.Errors())
	})

	t.Run("create is still validated", func(t *testing.T) {
		r := &ClickPipeResource{}
		schemaResp := &resource.SchemaResponse{}
		r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
		sch := schemaResp.Schema

		planModel := kafkaPlanWithReplacingMergeTree(types.StringNull(), nil)
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &planModel); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  tfsdk.State{Schema: sch},
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)

		assert.False(t, errorDetailContains(resp.Diagnostics, "version_column_id is required"), "got: %v", resp.Diagnostics.Errors())
		assert.True(t, errorDetailContains(resp.Diagnostics, "sorting_key is required"), "got: %v", resp.Diagnostics.Errors())
	})
}

func TestClickPipeResource_Schema_SortingKeyFollowsState(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

	destination := schemaResp.Schema.Attributes["destination"].(schema.SingleNestedAttribute)
	tableDefinition := destination.Attributes["table_definition"].(schema.SingleNestedAttribute)
	sortingKey := tableDefinition.Attributes["sorting_key"].(schema.ListAttribute)

	assert.Nil(t, sortingKey.Default, "a default would override the state value when sorting_key is omitted")

	stateValue := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("id")})
	planValue := types.ListUnknown(types.StringType)
	for _, modifier := range sortingKey.PlanModifiers {
		req := planmodifier.ListRequest{
			State:       tfsdk.State{Raw: tftypes.NewValue(tftypes.Bool, true)},
			Plan:        tfsdk.Plan{Raw: tftypes.NewValue(tftypes.Bool, true)},
			StateValue:  stateValue,
			PlanValue:   planValue,
			ConfigValue: types.ListNull(types.StringType),
		}
		resp := &planmodifier.ListResponse{PlanValue: planValue}
		modifier.PlanModifyList(ctx, req, resp)
		planValue = resp.PlanValue
	}

	assert.True(t, planValue.Equal(stateValue), "omitted sorting_key must plan as the state value, got %v", planValue)
}
