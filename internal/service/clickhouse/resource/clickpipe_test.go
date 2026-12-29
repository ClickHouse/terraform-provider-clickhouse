package resource

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

func TestGetSourceType(t *testing.T) {
	kafkaTypes := models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes
	objectStorageTypes := models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes
	kinesisTypes := models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes
	postgresTypes := models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes
	mysqlTypes := models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes
	bigqueryTypes := models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes
	mongodbTypes := models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes
	pubsubTypes := models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes

	nullSource := models.ClickPipeSourceModel{
		Kafka:         types.ObjectNull(kafkaTypes),
		ObjectStorage: types.ObjectNull(objectStorageTypes),
		Kinesis:       types.ObjectNull(kinesisTypes),
		PubSub:        types.ObjectNull(pubsubTypes),
		Postgres:      types.ObjectNull(postgresTypes),
		MySQL:         types.ObjectNull(mysqlTypes),
		BigQuery:      types.ObjectNull(bigqueryTypes),
		MongoDB:       types.ObjectNull(mongodbTypes),
	}

	tests := []struct {
		name         string
		sourceModel  models.ClickPipeSourceModel
		expectedType SourceType
	}{
		{
			name: "Kafka source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.Kafka = types.ObjectUnknown(kafkaTypes)
				return s
			}(),
			expectedType: SourceTypeKafka,
		},
		{
			name: "ObjectStorage source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.ObjectStorage = types.ObjectUnknown(objectStorageTypes)
				return s
			}(),
			expectedType: SourceTypeObjectStorage,
		},
		{
			name: "Kinesis source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.Kinesis = types.ObjectUnknown(kinesisTypes)
				return s
			}(),
			expectedType: SourceTypeKinesis,
		},
		{
			name: "PubSub source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.PubSub = types.ObjectUnknown(pubsubTypes)
				return s
			}(),
			expectedType: SourceTypePubSub,
		},
		{
			name: "Postgres source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.Postgres = types.ObjectUnknown(postgresTypes)
				return s
			}(),
			expectedType: SourceTypePostgres,
		},
		{
			name: "MongoDB source",
			sourceModel: func() models.ClickPipeSourceModel {
				s := nullSource
				s.MongoDB = types.ObjectUnknown(mongodbTypes)
				return s
			}(),
			expectedType: SourceTypeMongoDB,
		},
		{
			name:         "Unknown source (all null)",
			sourceModel:  nullSource,
			expectedType: SourceTypeUnknown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getSourceType(tt.sourceModel)
			assert.Equal(t, tt.expectedType, result)
		})
	}
}

func TestClickPipeResource_ModifyPlan_RejectsCreateStoppedDatabasePipe(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)

	model := postgresPlanWithTableDefinition(false)
	model.Stopped = types.BoolValue(true)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("encoding plan: %v", diags.Errors())
	}
	req := resource.ModifyPlanRequest{
		State:  tfsdk.State{Schema: schemaResp.Schema},
		Plan:   plan,
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw},
	}
	resp := &resource.ModifyPlanResponse{Plan: plan}
	r.ModifyPlan(ctx, req, resp)

	assert.True(t, errorDetailContains(resp.Diagnostics, "Database ClickPipes must be created running."),
		"got diagnostics: %v", resp.Diagnostics.Errors())
}

func TestClickPipeResource_syncClickPipeState_Postgres(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name         string
		state        models.ClickPipeResourceModel
		response     *api.ClickPipe
		responseErr  error
		desiredState models.ClickPipeResourceModel
		wantErr      bool
	}{
		{
			name:  "Syncs Postgres source with all settings",
			state: getPostgresInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					Postgres: &api.ClickPipePostgresSource{
						Host:     "postgres.example.com",
						Port:     5432,
						Database: "mydb",
						Settings: &api.ClickPipePostgresSettings{
							ReplicationMode:      "cdc",
							SyncIntervalSeconds:  intPtr(60),
							PullBatchSize:        intPtr(1000),
							PublicationName:      strPtr("my_publication"),
							AllowNullableColumns: boolPtr(true),
						},
						Mappings: []api.ClickPipePostgresTableMapping{
							{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
								TableEngine:      strPtr("ReplacingMergeTree"),
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
				},
			},
			desiredState: getPostgresDesiredState("test-pipe", "running"),
			wantErr:      false,
		},
		{
			name:  "Preserves null values for optional Postgres settings",
			state: getPostgresInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					Postgres: &api.ClickPipePostgresSource{
						Host:     "postgres.example.com",
						Port:     5432,
						Database: "mydb",
						Settings: &api.ClickPipePostgresSettings{
							ReplicationMode: "cdc",
							// Optional fields not set - API may return empty/defaults
							PublicationName:     nil,
							ReplicationSlotName: nil,
							EnableFailoverSlots: nil,
						},
						Mappings: []api.ClickPipePostgresTableMapping{
							{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
								TableEngine:      nil, // Not set
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
				},
			},
			desiredState: getPostgresDesiredState("test-pipe", "running"),
			wantErr:      false,
		},
		{
			name:  "Preserves null destination fields for Postgres CDC",
			state: getPostgresInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					Postgres: &api.ClickPipePostgresSource{
						Host:     "postgres.example.com",
						Port:     5432,
						Database: "mydb",
						Settings: &api.ClickPipePostgresSettings{
							ReplicationMode: "cdc",
						},
						Mappings: []api.ClickPipePostgresTableMapping{
							{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
					// API doesn't return these for Postgres CDC
					Table:        nil,
					ManagedTable: nil,
					Columns:      nil,
				},
			},
			desiredState: getPostgresDesiredState("test-pipe", "running"),
			wantErr:      false,
		},
		{
			name:  "Updates sync_interval_seconds when API returns new value",
			state: getPostgresInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					Postgres: &api.ClickPipePostgresSource{
						Host:     "postgres.example.com",
						Port:     5432,
						Database: "mydb",
						Settings: &api.ClickPipePostgresSettings{
							ReplicationMode:     "cdc",
							SyncIntervalSeconds: intPtr(120), // Changed from null to 120
						},
						Mappings: []api.ClickPipePostgresTableMapping{
							{
								SourceSchemaName: "public",
								SourceTable:      "users",
								TargetTable:      "users",
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
				},
			},
			desiredState: getPostgresDesiredState("test-pipe", "running"),
			wantErr:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)

			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(context.Background(), tt.state.ServiceID.ValueString(), tt.state.ID.ValueString()).
				Return(tt.response, tt.responseErr)

			resource := &ClickPipeResource{
				client: apiClientMock,
			}

			err := resource.syncClickPipeState(ctx, &tt.state)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)

				// Validate key fields
				assert.Equal(t, tt.desiredState.ID.ValueString(), tt.state.ID.ValueString())
				assert.Equal(t, tt.desiredState.Name.ValueString(), tt.state.Name.ValueString())
				assert.Equal(t, tt.desiredState.State.ValueString(), tt.state.State.ValueString())

				// Validate source is synced
				assert.False(t, tt.state.Source.IsNull())

				// Validate destination preserves null values for Postgres
				var destModel models.ClickPipeDestinationModel
				tt.state.Destination.As(ctx, &destModel, basetypes.ObjectAsOptions{})
				assert.True(t, destModel.Table.IsNull(), "table should remain null for Postgres CDC")
				assert.Equal(t, types.BoolValue(true), destModel.ManagedTable, "managed_table should default to true for Postgres CDC when unset in state (issue #543)")

				// Validate credentials are preserved from state (not returned by API)
				var sourceModel models.ClickPipeSourceModel
				tt.state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{})
				var postgresModel models.ClickPipePostgresSourceModel
				sourceModel.Postgres.As(ctx, &postgresModel, basetypes.ObjectAsOptions{})
				assert.False(t, postgresModel.Credentials.IsNull(), "credentials should be preserved from state")
			}
		})
	}
}

// TestClickPipeResource_syncClickPipeState_PreservesManagedTable is a regression test for issue
// #543. managed_table is not applicable to DB pipes: it is never sent to or returned by the API
// (tables are managed per-mapping via table_mappings). syncClickPipeState must therefore preserve
// whatever value the user configured in state rather than forcing it to a fixed value. Forcing it
// to false (a previous revision) broke Terraform's plan-consistency check whenever a user
// explicitly set managed_table = true on a Postgres CDC pipe.
func TestClickPipeResource_syncClickPipeState_PreservesManagedTable(t *testing.T) {
	ctx := context.Background()

	// The API never returns managedTable for DB pipes, so the synced value must come from state.
	postgresResponse := func() *api.ClickPipe {
		return &api.ClickPipe{
			ID:    "test-pipe-id",
			Name:  "test-pipe",
			State: "running",
			Source: api.ClickPipeSource{
				Postgres: &api.ClickPipePostgresSource{
					Host:     "postgres.example.com",
					Port:     5432,
					Database: "mydb",
					Settings: &api.ClickPipePostgresSettings{ReplicationMode: "cdc"},
					Mappings: []api.ClickPipePostgresTableMapping{
						{SourceSchemaName: "public", SourceTable: "users", TargetTable: "users"},
					},
				},
			},
			Destination: api.ClickPipeDestination{Database: "default", ManagedTable: nil},
		}
	}

	stateWithManagedTable := func(v attr.Value) models.ClickPipeResourceModel {
		state := getPostgresInitialState()
		state.Destination = types.ObjectValueMust(
			models.ClickPipeDestinationModel{}.ObjectType().AttrTypes,
			map[string]attr.Value{
				"database":         types.StringValue("default"),
				"table":            types.StringNull(),
				"managed_table":    v,
				"table_definition": types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes),
				"columns":          types.ListNull(models.ClickPipeDestinationColumnModel{}.ObjectType()),
				"roles":            types.ListNull(types.StringType),
			},
		)
		return state
	}

	tests := []struct {
		name     string
		input    attr.Value
		expected types.Bool
	}{
		{name: "explicit true is preserved", input: types.BoolValue(true), expected: types.BoolValue(true)},
		{name: "explicit false is preserved", input: types.BoolValue(false), expected: types.BoolValue(false)},
		{name: "null defaults to true on import", input: types.BoolNull(), expected: types.BoolValue(true)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			state := stateWithManagedTable(tt.input)

			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(context.Background(), state.ServiceID.ValueString(), state.ID.ValueString()).
				Return(postgresResponse(), nil)

			resource := &ClickPipeResource{client: apiClientMock}

			err := resource.syncClickPipeState(ctx, &state)
			assert.NoError(t, err)

			var destModel models.ClickPipeDestinationModel
			state.Destination.As(ctx, &destModel, basetypes.ObjectAsOptions{})
			assert.Equal(t, tt.expected, destModel.ManagedTable,
				"managed_table must be preserved from state for DB pipes (issue #543)")
		})
	}
}

// getPostgresInitialState returns a ClickPipeResourceModel with Postgres source in provisioning state
func getPostgresInitialState() models.ClickPipeResourceModel {
	return models.ClickPipeResourceModel{
		Timeouts:  clickPipeTimeouts("", ""),
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-pipe"),
		State:     types.StringValue("provisioning"),
		Source: models.ClickPipeSourceModel{
			Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
			Postgres: types.ObjectValueMust(
				models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes,
				map[string]attr.Value{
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
					"credentials": types.ObjectValueMust(
						models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes,
						map[string]attr.Value{
							"username":            types.StringValue("user"),
							"password":            types.StringValue("pass"),
							"password_wo":         types.StringNull(),
							"password_wo_version": types.Int64Null(),
						},
					),
					"settings": types.ObjectValueMust(
						models.ClickPipePostgresSettingsModel{}.ObjectType().AttrTypes,
						map[string]attr.Value{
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
						},
					),
					"table_mappings": types.SetValueMust(
						models.ClickPipePostgresTableMappingModel{}.ObjectType(),
						[]attr.Value{
							types.ObjectValueMust(
								models.ClickPipePostgresTableMappingModel{}.ObjectType().AttrTypes,
								map[string]attr.Value{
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
								},
							),
						},
					),
				},
			),
		}.ObjectValue(),
		Destination: types.ObjectValueMust(
			models.ClickPipeDestinationModel{}.ObjectType().AttrTypes,
			map[string]attr.Value{
				"database":         types.StringValue("default"),
				"table":            types.StringNull(),
				"managed_table":    types.BoolNull(),
				"table_definition": types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes),
				"columns":          types.ListNull(models.ClickPipeDestinationColumnModel{}.ObjectType()),
				"roles":            types.ListNull(types.StringType),
			},
		),
	}
}

// getPostgresDesiredState returns the expected state after syncing with the given name and state
func getPostgresDesiredState(name, state string) models.ClickPipeResourceModel {
	desiredState := getPostgresInitialState()
	desiredState.Name = types.StringValue(name)
	desiredState.State = types.StringValue(state)
	return desiredState
}

// Helper functions
func intPtr(i int) *int {
	return &i
}

func strPtr(s string) *string {
	return &s
}

func boolPtr(b bool) *bool {
	return &b
}

func buildKafkaMutualTLSPlan(certificate, privateKey types.String) models.ClickPipeResourceModel {
	credAttrs := map[string]attr.Value{
		"username":            types.StringNull(),
		"password":            types.StringNull(),
		"password_wo":         types.StringNull(),
		"password_wo_version": types.Int64Null(),
		"access_key_id":       types.StringNull(),
		"secret_key":          types.StringNull(),
		"connection_string":   types.StringNull(),
		"certificate":         certificate,
		"private_key":         privateKey,
	}

	kafkaAttrs := map[string]attr.Value{
		"ssh_key_resource_id":          types.StringNull(),
		"type":                         types.StringValue("kafka"),
		"format":                       types.StringValue("JSONEachRow"),
		"brokers":                      types.StringValue("broker:9092"),
		"topics":                       types.StringValue("test-topic"),
		"consumer_group":               types.StringNull(),
		"offset":                       types.ObjectNull(models.ClickPipeKafkaOffsetModel{}.ObjectType().AttrTypes),
		"schema_registry":              types.ObjectNull(models.ClickPipeKafkaSchemaRegistryModel{}.ObjectType().AttrTypes),
		"protobuf_schema":              types.StringNull(),
		"authentication":               types.StringValue("MUTUAL_TLS"),
		"credentials":                  types.ObjectValueMust(models.ClickPipeKafkaSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
		"iam_role":                     types.StringNull(),
		"ca_certificate":               types.StringNull(),
		"reverse_private_endpoint_ids": types.ListNull(types.StringType),
		"exactly_once":                 types.BoolNull(),
		"tombstone_mode":               types.StringNull(),
	}

	sourceModel := models.ClickPipeSourceModel{
		Kafka:         types.ObjectValueMust(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes, kafkaAttrs),
		ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
		Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
		PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
		Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
		MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
		BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
		MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
	}

	return models.ClickPipeResourceModel{
		Timeouts:  clickPipeTimeouts("", ""),
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-mtls-pipe"),
		Source:    sourceModel.ObjectValue(),
	}
}

func TestExtractSourceFromPlan_KafkaMutualTLS(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("success: both certificate and private_key provided", func(t *testing.T) {
		plan := buildKafkaMutualTLSPlan(
			types.StringValue("-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----"),
			types.StringValue("-----BEGIN PRIVATE KEY-----\ntest\n-----END PRIVATE KEY-----"),
		)

		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Kafka)
		assert.NotNil(t, source.Kafka.Credentials)
		assert.Equal(t, "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----", *source.Kafka.Credentials.Certificate)
		assert.Equal(t, "-----BEGIN PRIVATE KEY-----\ntest\n-----END PRIVATE KEY-----", *source.Kafka.Credentials.PrivateKey)
		assert.Nil(t, source.Kafka.Credentials.ClickPipeSourceCredentials, "SASL credentials should not be set")
		assert.Nil(t, source.Kafka.Credentials.ClickPipeSourceAccessKey, "access key credentials should not be set")
		assert.Nil(t, source.Kafka.Credentials.ConnectionString, "connection string should not be set")
	})

	t.Run("failure: only certificate provided without private_key", func(t *testing.T) {
		plan := buildKafkaMutualTLSPlan(
			types.StringValue("-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----"),
			types.StringNull(),
		)

		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.True(t, diagnostics.HasError(), "expected error when private_key is missing")
		assert.Nil(t, source)
	})

	t.Run("failure: only private_key provided without certificate", func(t *testing.T) {
		plan := buildKafkaMutualTLSPlan(
			types.StringNull(),
			types.StringValue("-----BEGIN PRIVATE KEY-----\ntest\n-----END PRIVATE KEY-----"),
		)

		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.True(t, diagnostics.HasError(), "expected error when certificate is missing")
		assert.Nil(t, source)
	})
}

func buildObjectStoragePlan(skipInitialLoad types.Bool, startAfter types.String) models.ClickPipeResourceModel {
	objectStorageAttrs := map[string]attr.Value{
		"type":                 types.StringValue(api.ClickPipeObjectStorageS3Type),
		"format":               types.StringValue("JSONEachRow"),
		"url":                  types.StringValue("https://test-bucket.s3.us-east-1.amazonaws.com/data/*.json"),
		"delimiter":            types.StringNull(),
		"skip_first_lines":     types.Int64Null(),
		"compression":          types.StringNull(),
		"is_continuous":        types.BoolValue(true),
		"queue_url":            types.StringValue("https://sqs.us-east-1.amazonaws.com/123456789012/MyQueue"),
		"skip_initial_load":    skipInitialLoad,
		"start_after":          startAfter,
		"authentication":       types.StringValue(api.ClickPipeAuthenticationIAMUser),
		"access_key":           types.ObjectNull(models.ClickPipeSourceAccessKeyModel{}.ObjectType().AttrTypes),
		"iam_role":             types.StringNull(),
		"service_account_key":  types.StringNull(),
		"connection_string":    types.StringNull(),
		"path":                 types.StringNull(),
		"azure_container_name": types.StringNull(),
	}

	sourceModel := models.ClickPipeSourceModel{
		Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
		ObjectStorage: types.ObjectValueMust(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes, objectStorageAttrs),
		Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
		PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
		Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
		MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
		BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
		MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
	}

	return models.ClickPipeResourceModel{
		Timeouts:      clickPipeTimeouts("", ""),
		ID:            types.StringValue("test-pipe-id"),
		ServiceID:     types.StringValue("service-123"),
		Name:          types.StringValue("test-object-storage-pipe"),
		Scaling:       types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes),
		State:         types.StringValue("Running"),
		Stopped:       types.BoolValue(false),
		Source:        sourceModel.ObjectValue(),
		Destination:   buildObjectStorageDestination().ObjectValue(),
		FieldMappings: types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType()),
		Settings:      types.DynamicNull(),
		TriggerResync: types.BoolNull(),
	}
}

// withObjectStorageAttrs returns a copy of model with the given source.object_storage attributes replaced.
func withObjectStorageAttrs(t *testing.T, model models.ClickPipeResourceModel, overrides map[string]attr.Value) models.ClickPipeResourceModel {
	t.Helper()
	ctx := context.Background()

	var sourceModel models.ClickPipeSourceModel
	require.False(t, model.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())

	objectStorageAttrs := sourceModel.ObjectStorage.Attributes()
	for name, value := range overrides {
		objectStorageAttrs[name] = value
	}
	sourceModel.ObjectStorage = types.ObjectValueMust(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes, objectStorageAttrs)
	model.Source = sourceModel.ObjectValue()
	return model
}

func buildObjectStorageDestination() models.ClickPipeDestinationModel {
	return models.ClickPipeDestinationModel{
		Database:        types.StringValue("default"),
		Table:           types.StringValue("data"),
		ManagedTable:    types.BoolValue(true),
		TableDefinition: types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes),
		Columns: types.ListValueMust(
			models.ClickPipeDestinationColumnModel{}.ObjectType(),
			[]attr.Value{
				types.ObjectValueMust(
					models.ClickPipeDestinationColumnModel{}.ObjectType().AttrTypes,
					map[string]attr.Value{
						"name": types.StringValue("id"),
						"type": types.StringValue("Int32"),
					},
				),
			},
		),
		Roles: types.ListNull(types.StringType),
	}
}

func TestExtractSourceFromPlan_ObjectStorageInitialLoadOptions(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("sets skip_initial_load and omits start_after when true", func(t *testing.T) {
		plan := buildObjectStoragePlan(types.BoolValue(true), types.StringValue("events/2026-06-01/"))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.ObjectStorage)
		assert.NotNil(t, source.ObjectStorage.SkipInitialLoad)
		assert.True(t, *source.ObjectStorage.SkipInitialLoad)
		assert.Nil(t, source.ObjectStorage.StartAfter)
	})

	t.Run("sets start_after when skip_initial_load is false", func(t *testing.T) {
		plan := buildObjectStoragePlan(types.BoolValue(false), types.StringValue("events/2026-06-01/"))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.ObjectStorage)
		assert.NotNil(t, source.ObjectStorage.SkipInitialLoad)
		assert.False(t, *source.ObjectStorage.SkipInitialLoad)
		assert.NotNil(t, source.ObjectStorage.StartAfter)
		assert.Equal(t, "events/2026-06-01/", *source.ObjectStorage.StartAfter)
	})

	t.Run("omits skip_initial_load when unset", func(t *testing.T) {
		plan := buildObjectStoragePlan(types.BoolNull(), types.StringNull())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.ObjectStorage)
		assert.Nil(t, source.ObjectStorage.SkipInitialLoad)
		assert.Nil(t, source.ObjectStorage.StartAfter)
	})
}

func TestExtractSourceFromPlan_ObjectStorageSkipFirstLines(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	tests := []struct {
		name     string
		value    types.Int64
		isUpdate bool
		expected *int64
	}{
		{name: "create forwards the value", value: types.Int64Value(3), expected: int64Ptr(3)},
		{name: "create forwards zero", value: types.Int64Value(0), expected: int64Ptr(0)},
		{name: "create omits it when unset", value: types.Int64Null(), expected: nil},
		{name: "update resends the stored value", value: types.Int64Value(3), isUpdate: true, expected: int64Ptr(3)},
		{name: "update omits it when unset", value: types.Int64Null(), isUpdate: true, expected: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := withObjectStorageAttrs(t, buildObjectStoragePlan(types.BoolNull(), types.StringNull()), map[string]attr.Value{
				"format":           types.StringValue(api.ClickPipeTabSeparatedFormat),
				"skip_first_lines": tt.value,
			})
			diagnostics := diag.Diagnostics{}
			source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, tt.isUpdate)

			require.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
			require.NotNil(t, source.ObjectStorage)
			assert.Equal(t, tt.expected, source.ObjectStorage.SkipFirstLines)
		})
	}
}

// DigitalOcean Spaces, Cloudflare R2 and OVH Object Storage are S3-compatible: like S3 they
// are addressed by url and authenticate with an access key.
func TestExtractSourceFromPlan_ObjectStorageS3CompatibleTypes(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	tests := []struct {
		storageType string
		url         string
	}{
		{storageType: api.ClickPipeObjectStorageDOSpacesType, url: "https://test-bucket.nyc3.digitaloceanspaces.com/data/*.json"},
		{storageType: api.ClickPipeObjectStorageCloudflareR2Type, url: "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/test-bucket/data/*.json"},
		{storageType: api.ClickPipeObjectStorageOVHType, url: "https://s3.gra.io.cloud.ovh.net/test-bucket/data/*.json"},
	}

	for _, tt := range tests {
		t.Run(tt.storageType, func(t *testing.T) {
			plan := withObjectStorageAttrs(t, buildObjectStoragePlan(types.BoolNull(), types.StringNull()), map[string]attr.Value{
				"type":          types.StringValue(tt.storageType),
				"url":           types.StringValue(tt.url),
				"is_continuous": types.BoolValue(false),
				"queue_url":     types.StringNull(),
				"access_key": models.ClickPipeSourceAccessKeyModel{
					AccessKeyID: types.StringValue("access-key-id"),
					SecretKey:   types.StringValue("secret-key"),
				}.ObjectValue(),
			})
			diagnostics := diag.Diagnostics{}
			source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

			require.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
			assert.Equal(t, &api.ClickPipeObjectStorageSource{
				Type:           tt.storageType,
				Format:         "JSONEachRow",
				URL:            tt.url,
				Authentication: strPtr(api.ClickPipeAuthenticationIAMUser),
				AccessKey:      &api.ClickPipeSourceAccessKey{AccessKeyID: "access-key-id", SecretKey: "secret-key"},
			}, source.ObjectStorage)
		})

		t.Run(tt.storageType+" requires url", func(t *testing.T) {
			plan := withObjectStorageAttrs(t, buildObjectStoragePlan(types.BoolNull(), types.StringNull()), map[string]attr.Value{
				"type": types.StringValue(tt.storageType),
				"url":  types.StringNull(),
			})
			diagnostics := diag.Diagnostics{}
			source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

			assert.True(t, diagnostics.HasError(), "expected an error when url is missing")
			assert.Nil(t, source)
		})
	}
}

func TestClickPipeResource_syncClickPipeState_ObjectStorage(t *testing.T) {
	ctx := context.Background()

	azureState := map[string]attr.Value{
		"type":                 types.StringValue(api.ClickPipeObjectStorageAzureBlobType),
		"url":                  types.StringNull(),
		"is_continuous":        types.BoolValue(false),
		"queue_url":            types.StringNull(),
		"authentication":       types.StringValue(api.ClickPipeAuthenticationConnectionString),
		"connection_string":    types.StringValue("DefaultEndpointsProtocol=https;AccountName=test;AccountKey=key"),
		"path":                 types.StringValue("data/*.json"),
		"azure_container_name": types.StringValue("container"),
	}

	tests := []struct {
		name string
		// stateSource replaces attributes of the prior source.object_storage; nil is a freshly
		// imported pipe, for which nothing is known about the source yet.
		stateSource                map[string]attr.Value
		apiSource                  api.ClickPipeObjectStorageSource
		expectedSkipFirstLines     types.Int64
		expectedPath               types.String
		expectedAzureContainerName types.String
	}{
		{
			name: "azureblobstorage import takes path and container from the API",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:               api.ClickPipeObjectStorageAzureBlobType,
				Format:             "JSONEachRow",
				Path:               strPtr("data/*.json"),
				AzureContainerName: strPtr("container"),
			},
			expectedSkipFirstLines:     types.Int64Null(),
			expectedPath:               types.StringValue("data/*.json"),
			expectedAzureContainerName: types.StringValue("container"),
		},
		{
			name:        "azureblobstorage path and container changed outside Terraform are read from the API",
			stateSource: azureState,
			apiSource: api.ClickPipeObjectStorageSource{
				Type:               api.ClickPipeObjectStorageAzureBlobType,
				Format:             "JSONEachRow",
				Authentication:     strPtr(api.ClickPipeAuthenticationConnectionString),
				Path:               strPtr("other/*.json"),
				AzureContainerName: strPtr("other-container"),
			},
			expectedSkipFirstLines:     types.Int64Null(),
			expectedPath:               types.StringValue("other/*.json"),
			expectedAzureContainerName: types.StringValue("other-container"),
		},
		{
			name:        "azureblobstorage path and container omitted by the API are kept from state",
			stateSource: azureState,
			apiSource: api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageAzureBlobType,
				Format:         "JSONEachRow",
				Authentication: strPtr(api.ClickPipeAuthenticationConnectionString),
			},
			expectedSkipFirstLines:     types.Int64Null(),
			expectedPath:               types.StringValue("data/*.json"),
			expectedAzureContainerName: types.StringValue("container"),
		},
		{
			name: "skip_first_lines returned by the API is read back",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageS3Type,
				Format:         api.ClickPipeTabSeparatedFormat,
				URL:            "https://test-bucket.s3.us-east-1.amazonaws.com/data/*.tsv",
				SkipFirstLines: int64Ptr(2),
			},
			expectedSkipFirstLines: types.Int64Value(2),
		},
		{
			name: "skip_first_lines omitted by the API stays null",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:   api.ClickPipeObjectStorageS3Type,
				Format: api.ClickPipeTabSeparatedFormat,
				URL:    "https://test-bucket.s3.us-east-1.amazonaws.com/data/*.tsv",
			},
			expectedSkipFirstLines: types.Int64Null(),
		},
		{
			name: "dospaces takes url and authentication from the API",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageDOSpacesType,
				Format:         "JSONEachRow",
				URL:            "https://test-bucket.nyc3.digitaloceanspaces.com/data/*.json",
				Authentication: strPtr(api.ClickPipeAuthenticationIAMUser),
			},
			expectedSkipFirstLines: types.Int64Null(),
		},
		{
			name: "cloudflarer2 takes url and authentication from the API",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageCloudflareR2Type,
				Format:         "JSONEachRow",
				URL:            "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/test-bucket/data/*.json",
				Authentication: strPtr(api.ClickPipeAuthenticationIAMUser),
			},
			expectedSkipFirstLines: types.Int64Null(),
		},
		{
			name: "public cloudflarer2 is read back without authentication",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:   api.ClickPipeObjectStorageCloudflareR2Type,
				Format: "JSONEachRow",
				URL:    "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com/test-bucket/data/*.json",
			},
			expectedSkipFirstLines: types.Int64Null(),
		},
		{
			name: "ovhobjectstorage takes url and authentication from the API",
			apiSource: api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageOVHType,
				Format:         "JSONEachRow",
				URL:            "https://s3.gra.io.cloud.ovh.net/test-bucket/data/*.json",
				Authentication: strPtr(api.ClickPipeAuthenticationIAMUser),
			},
			expectedSkipFirstLines: types.Int64Null(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := buildObjectStoragePlan(types.BoolNull(), types.StringNull())
			if tt.stateSource == nil {
				state.Source = types.ObjectNull(models.ClickPipeSourceModel{}.ObjectType().AttrTypes)
			} else {
				state = withObjectStorageAttrs(t, state, tt.stateSource)
			}

			apiSource := tt.apiSource
			client := api.NewClientMock(minimock.NewController(t)).
				GetClickPipeMock.
				Expect(ctx, "service-123", "test-pipe-id").
				Return(&api.ClickPipe{
					ID:     "test-pipe-id",
					Name:   "test-object-storage-pipe",
					State:  api.ClickPipeRunningState,
					Source: api.ClickPipeSource{ObjectStorage: &apiSource},
					Destination: api.ClickPipeDestination{
						Database:     "default",
						Table:        strPtr("data"),
						ManagedTable: boolPtr(true),
						Columns:      []api.ClickPipeDestinationColumn{{Name: "id", Type: "Int32"}},
					},
				}, nil)

			require.NoError(t, (&ClickPipeResource{client: client}).syncClickPipeState(ctx, &state))

			var sourceModel models.ClickPipeSourceModel
			require.False(t, state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())
			var objectStorageModel models.ClickPipeObjectStorageSourceModel
			require.False(t, sourceModel.ObjectStorage.As(ctx, &objectStorageModel, basetypes.ObjectAsOptions{}).HasError())

			assert.Equal(t, types.StringValue(tt.apiSource.Type), objectStorageModel.Type)
			assert.Equal(t, tt.apiSource.URL, objectStorageModel.URL.ValueString())
			assert.Equal(t, types.StringPointerValue(tt.apiSource.Authentication), objectStorageModel.Authentication)
			assert.Equal(t, tt.expectedSkipFirstLines, objectStorageModel.SkipFirstLines)
			assert.Equal(t, tt.expectedPath, objectStorageModel.Path)
			assert.Equal(t, tt.expectedAzureContainerName, objectStorageModel.AzureContainerName)
		})
	}
}

func TestClickPipeResource_ModifyPlan_ObjectStorageValidation(t *testing.T) {
	ctx := context.Background()
	resourceUnderTest := &ClickPipeResource{}

	schemaResp := &resource.SchemaResponse{}
	resourceUnderTest.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	sch := schemaResp.Schema

	run := func(t *testing.T, planModel models.ClickPipeResourceModel) diag.Diagnostics {
		t.Helper()

		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &planModel); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}

		req := resource.ModifyPlanRequest{
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		resourceUnderTest.ModifyPlan(ctx, req, resp)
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

	t.Run("skip_initial_load requires queue_url", func(t *testing.T) {
		plan := buildObjectStoragePlan(types.BoolValue(true), types.StringNull())
		var sourceModel models.ClickPipeSourceModel
		diags := plan.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{})
		assert.False(t, diags.HasError(), "expected no source decode errors, got: %v", diags.Errors())

		var objectStorageModel models.ClickPipeObjectStorageSourceModel
		diags = sourceModel.ObjectStorage.As(ctx, &objectStorageModel, basetypes.ObjectAsOptions{})
		assert.False(t, diags.HasError(), "expected no object storage decode errors, got: %v", diags.Errors())
		objectStorageModel.QueueURL = types.StringNull()
		sourceModel.ObjectStorage = objectStorageModel.ObjectValue()
		plan.Source = sourceModel.ObjectValue()

		diags = run(t, plan)

		assert.True(t, detailContains(diags, "queue_url is required when skip_initial_load is true"), "expected queue_url validation diagnostic, got: %v", diags.Errors())
	})

	t.Run("skip_initial_load cannot be combined with start_after", func(t *testing.T) {
		plan := buildObjectStoragePlan(types.BoolValue(true), types.StringValue("events/2026-06-01/"))

		diags := run(t, plan)

		assert.True(t, detailContains(diags, "start_after cannot be provided when skip_initial_load is true"), "expected start_after validation diagnostic, got: %v", diags.Errors())
	})

	withoutQueue := map[string]attr.Value{
		"is_continuous": types.BoolValue(false),
		"queue_url":     types.StringNull(),
	}
	withAttrs := func(overrides map[string]attr.Value) map[string]attr.Value {
		attrs := maps.Clone(withoutQueue)
		maps.Copy(attrs, overrides)
		return attrs
	}

	tests := []struct {
		name string
		// attrs replaces attributes of an S3 pipe with IAM_USER authentication and no queue.
		attrs map[string]attr.Value
		// expectedError is the detail of the expected error; a valid plan has none.
		expectedError string
	}{
		{
			name: "skip_first_lines is accepted with TabSeparated",
			attrs: withAttrs(map[string]attr.Value{
				"format":           types.StringValue("TabSeparated"),
				"skip_first_lines": types.Int64Value(1),
			}),
		},
		{
			name: "skip_first_lines is accepted with TabSeparatedWithNames",
			attrs: withAttrs(map[string]attr.Value{
				"format":           types.StringValue("TabSeparatedWithNames"),
				"skip_first_lines": types.Int64Value(1),
			}),
		},
		{
			name: "skip_first_lines is rejected with CSV",
			attrs: withAttrs(map[string]attr.Value{
				"format":           types.StringValue("CSV"),
				"skip_first_lines": types.Int64Value(1),
			}),
			expectedError: `skip_first_lines is only supported for the TabSeparated and TabSeparatedWithNames formats, got format "CSV"`,
		},
		{
			name: "skip_first_lines zero is rejected with JSONEachRow",
			attrs: withAttrs(map[string]attr.Value{
				"format":           types.StringValue("JSONEachRow"),
				"skip_first_lines": types.Int64Value(0),
			}),
			expectedError: `skip_first_lines is only supported for the TabSeparated and TabSeparatedWithNames formats, got format "JSONEachRow"`,
		},
		{
			name: "delimiter is accepted with a format that ignores it",
			attrs: withAttrs(map[string]attr.Value{
				"format":    types.StringValue("JSONEachRow"),
				"delimiter": types.StringValue(";"),
			}),
		},
		{
			name:  "dospaces accepts IAM_USER",
			attrs: withAttrs(map[string]attr.Value{"type": types.StringValue("dospaces")}),
		},
		{
			name:  "cloudflarer2 accepts IAM_USER",
			attrs: withAttrs(map[string]attr.Value{"type": types.StringValue("cloudflarer2")}),
		},
		{
			name:  "ovhobjectstorage accepts IAM_USER",
			attrs: withAttrs(map[string]attr.Value{"type": types.StringValue("ovhobjectstorage")}),
		},
		{
			name: "cloudflarer2 accepts no authentication",
			attrs: withAttrs(map[string]attr.Value{
				"type":           types.StringValue("cloudflarer2"),
				"authentication": types.StringNull(),
			}),
		},
		{
			name: "s3 accepts IAM_ROLE",
			attrs: withAttrs(map[string]attr.Value{
				"authentication": types.StringValue("IAM_ROLE"),
			}),
		},
		{
			name: "gcs rejects IAM_ROLE",
			attrs: withAttrs(map[string]attr.Value{
				"type":           types.StringValue("gcs"),
				"authentication": types.StringValue("IAM_ROLE"),
			}),
			expectedError: "IAM_ROLE authentication is not supported for gcs object storage",
		},
		{
			name: "dospaces rejects IAM_ROLE",
			attrs: withAttrs(map[string]attr.Value{
				"type":           types.StringValue("dospaces"),
				"authentication": types.StringValue("IAM_ROLE"),
			}),
			expectedError: "IAM_ROLE authentication is not supported for dospaces object storage",
		},
		{
			name: "cloudflarer2 rejects IAM_ROLE",
			attrs: withAttrs(map[string]attr.Value{
				"type":           types.StringValue("cloudflarer2"),
				"authentication": types.StringValue("IAM_ROLE"),
			}),
			expectedError: "IAM_ROLE authentication is not supported for cloudflarer2 object storage",
		},
		{
			name: "ovhobjectstorage rejects IAM_ROLE",
			attrs: withAttrs(map[string]attr.Value{
				"type":           types.StringValue("ovhobjectstorage"),
				"authentication": types.StringValue("IAM_ROLE"),
			}),
			expectedError: "IAM_ROLE authentication is not supported for ovhobjectstorage object storage",
		},
		{
			name: "cloudflarer2 rejects SERVICE_ACCOUNT",
			attrs: withAttrs(map[string]attr.Value{
				"type":                types.StringValue("cloudflarer2"),
				"authentication":      types.StringValue("SERVICE_ACCOUNT"),
				"service_account_key": types.StringValue("a2V5"),
			}),
			expectedError: "SERVICE_ACCOUNT authentication is only supported for GCS object storage",
		},
		{
			name:          "dospaces rejects queue_url",
			attrs:         map[string]attr.Value{"type": types.StringValue("dospaces")},
			expectedError: "queue_url is only supported for S3 and GCS object storage",
		},
		{
			name:          "cloudflarer2 rejects queue_url",
			attrs:         map[string]attr.Value{"type": types.StringValue("cloudflarer2")},
			expectedError: "queue_url is only supported for S3 and GCS object storage",
		},
		{
			name:          "ovhobjectstorage rejects queue_url",
			attrs:         map[string]attr.Value{"type": types.StringValue("ovhobjectstorage")},
			expectedError: "queue_url is only supported for S3 and GCS object storage",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := withObjectStorageAttrs(t, buildObjectStoragePlan(types.BoolNull(), types.StringNull()), tt.attrs)

			diags := run(t, plan)

			if tt.expectedError == "" {
				assert.False(t, diags.HasError(), "expected a valid plan, got: %v", diags.Errors())
				return
			}
			assert.True(t, detailContains(diags, tt.expectedError), "expected %q, got: %v", tt.expectedError, diags.Errors())
		})
	}
}

// buildPostgresCredentialsPlan returns plan/config models for Postgres; password_wo is stripped from plan, password_wo_version is preserved (it's not write-only).
func buildPostgresCredentialsPlan(password, passwordWO types.String, passwordWOVersion types.Int64) (plan, config models.ClickPipeResourceModel) {
	build := func(pw, pwWO types.String) models.ClickPipeResourceModel {
		credAttrs := map[string]attr.Value{
			"username":            types.StringValue("user"),
			"password":            pw,
			"password_wo":         pwWO,
			"password_wo_version": passwordWOVersion,
		}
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
			"credentials":            types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
			"settings":               types.ObjectValueMust(models.ClickPipePostgresSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
			"table_mappings":         types.SetValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType(), []attr.Value{}),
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
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Name:      types.StringValue("test-pg-pipe"),
			Source:    sourceModel.ObjectValue(),
		}
	}
	// Plan never sees password_wo — the framework strips it before the provider receives plan.
	plan = build(password, types.StringNull())
	config = build(password, passwordWO)
	return plan, config
}

func TestExtractSourceFromPlan_PostgresWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("write-only password from config wins over null plan password", func(t *testing.T) {
		plan, config := buildPostgresCredentialsPlan(types.StringNull(), types.StringValue("wo-secret"), types.Int64Value(1))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Postgres)
		assert.NotNil(t, source.Postgres.Credentials)
		assert.Equal(t, "wo-secret", source.Postgres.Credentials.Password)
	})

	t.Run("legacy password used when no write-only set", func(t *testing.T) {
		plan, config := buildPostgresCredentialsPlan(types.StringValue("legacy-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "legacy-pass", source.Postgres.Credentials.Password)
	})

	t.Run("nil config falls back to plan password", func(t *testing.T) {
		plan, _ := buildPostgresCredentialsPlan(types.StringValue("plan-only-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "plan-only-pass", source.Postgres.Credentials.Password)
	})

	t.Run("missing password and password_wo errors for basic auth", func(t *testing.T) {
		plan, config := buildPostgresCredentialsPlan(types.StringNull(), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.True(t, diagnostics.HasError(), "expected error when no password supplied for basic auth")
		_ = source
	})
}

// buildPostgresIAMRolePlan returns plan/config models for Postgres with the given authentication
// and iam_role values, and a null password (IAM_ROLE authentication doesn't require one).
func buildPostgresIAMRolePlan(authentication, iamRole types.String) (plan, config models.ClickPipeResourceModel) {
	credAttrs := map[string]attr.Value{
		"username":            types.StringValue("user"),
		"password":            types.StringNull(),
		"password_wo":         types.StringNull(),
		"password_wo_version": types.Int64Null(),
	}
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
	pgAttrs := map[string]attr.Value{
		"ssh_key_resource_id":    types.StringNull(),
		"type":                   types.StringValue("aurorapostgres"),
		"host":                   types.StringValue("postgres.example.com"),
		"port":                   types.Int64Value(5432),
		"database":               types.StringValue("mydb"),
		"authentication":         authentication,
		"iam_role":               iamRole,
		"tls_host":               types.StringNull(),
		"ca_certificate":         types.StringNull(),
		"disable_tls":            types.BoolNull(),
		"skip_cert_verification": types.BoolNull(),
		"credentials":            types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
		"settings":               types.ObjectValueMust(models.ClickPipePostgresSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
		"table_mappings":         types.SetValueMust(models.ClickPipePostgresTableMappingModel{}.ObjectType(), []attr.Value{}),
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
	model := models.ClickPipeResourceModel{
		Timeouts:  clickPipeTimeouts("", ""),
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-pg-pipe"),
		Source:    sourceModel.ObjectValue(),
	}
	return model, model
}

// TestExtractSourceFromPlan_PostgresIAMRoleAuthentication guards against regressing issue #639,
// where the provider sent the API the lowercase "iam_role" it validated instead of the
// uppercase "IAM_ROLE" the ClickPipes API actually accepts for Postgres sources.
func TestExtractSourceFromPlan_PostgresIAMRoleAuthentication(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("IAM_ROLE authentication with iam_role set succeeds and is passed through verbatim", func(t *testing.T) {
		plan, config := buildPostgresIAMRolePlan(types.StringValue(api.ClickPipeAuthenticationIAMRole), types.StringValue("arn:aws:iam::123456789012:role/MyRole"))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Postgres)
		assert.NotNil(t, source.Postgres.Authentication)
		assert.Equal(t, api.ClickPipeAuthenticationIAMRole, *source.Postgres.Authentication)
		assert.NotNil(t, source.Postgres.IAMRole)
		assert.Equal(t, "arn:aws:iam::123456789012:role/MyRole", *source.Postgres.IAMRole)
	})

	t.Run("IAM_ROLE authentication without iam_role errors", func(t *testing.T) {
		plan, config := buildPostgresIAMRolePlan(types.StringValue(api.ClickPipeAuthenticationIAMRole), types.StringNull())
		diagnostics := diag.Diagnostics{}
		resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.True(t, diagnostics.HasError(), "expected error when iam_role is unset for IAM_ROLE auth")
	})

	assert.Equal(t, []string{clickPipeAuthBasic, api.ClickPipeAuthenticationIAMRole, api.ClickPipeAuthenticationServiceAccountWorkloadIdentity}, api.ClickPipePostgresAuthenticationMethods,
		"Postgres authentication enum must match the ClickPipes API contract, not the schema's old lowercase iam_role")
}

// buildKafkaCredentialsPlan returns plan/config models for PLAIN-authenticated Kafka; see buildPostgresCredentialsPlan for the plan-vs-config asymmetry.
func buildKafkaCredentialsPlan(password, passwordWO types.String, passwordWOVersion types.Int64) (plan, config models.ClickPipeResourceModel) {
	build := func(pw, pwWO types.String) models.ClickPipeResourceModel {
		credAttrs := map[string]attr.Value{
			"username":            types.StringValue("kuser"),
			"password":            pw,
			"password_wo":         pwWO,
			"password_wo_version": passwordWOVersion,
			"access_key_id":       types.StringNull(),
			"secret_key":          types.StringNull(),
			"connection_string":   types.StringNull(),
			"certificate":         types.StringNull(),
			"private_key":         types.StringNull(),
		}
		kafkaAttrs := map[string]attr.Value{
			"ssh_key_resource_id":          types.StringNull(),
			"type":                         types.StringValue("kafka"),
			"format":                       types.StringValue("JSONEachRow"),
			"brokers":                      types.StringValue("broker:9092"),
			"topics":                       types.StringValue("test-topic"),
			"consumer_group":               types.StringNull(),
			"offset":                       types.ObjectNull(models.ClickPipeKafkaOffsetModel{}.ObjectType().AttrTypes),
			"schema_registry":              types.ObjectNull(models.ClickPipeKafkaSchemaRegistryModel{}.ObjectType().AttrTypes),
			"protobuf_schema":              types.StringNull(),
			"authentication":               types.StringValue("PLAIN"),
			"credentials":                  types.ObjectValueMust(models.ClickPipeKafkaSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
			"iam_role":                     types.StringNull(),
			"ca_certificate":               types.StringNull(),
			"reverse_private_endpoint_ids": types.ListNull(types.StringType),
			"exactly_once":                 types.BoolNull(),
			"tombstone_mode":               types.StringNull(),
		}
		sourceModel := models.ClickPipeSourceModel{
			Kafka:         types.ObjectValueMust(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes, kafkaAttrs),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
		}
		return models.ClickPipeResourceModel{
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Name:      types.StringValue("test-kafka-pipe"),
			Source:    sourceModel.ObjectValue(),
		}
	}
	plan = build(password, types.StringNull())
	config = build(password, passwordWO)
	return plan, config
}

func TestExtractSourceFromPlan_KafkaWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("write-only password from config wins over null plan password", func(t *testing.T) {
		plan, config := buildKafkaCredentialsPlan(types.StringNull(), types.StringValue("wo-kafka-secret"), types.Int64Value(1))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Kafka)
		assert.NotNil(t, source.Kafka.Credentials)
		assert.NotNil(t, source.Kafka.Credentials.ClickPipeSourceCredentials)
		assert.Equal(t, "wo-kafka-secret", source.Kafka.Credentials.Password)
	})

	t.Run("legacy password used when no write-only set", func(t *testing.T) {
		plan, config := buildKafkaCredentialsPlan(types.StringValue("legacy-kafka-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "legacy-kafka-pass", source.Kafka.Credentials.Password)
	})

	t.Run("nil config falls back to plan password", func(t *testing.T) {
		plan, _ := buildKafkaCredentialsPlan(types.StringValue("plan-only-kafka"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "plan-only-kafka", source.Kafka.Credentials.Password)
	})
}

// buildKafkaSchemaRegistryCredentialsPlan returns plan/config models exercising the Schema Registry overlay path; main Kafka creds use a fixed legacy password.
func buildKafkaSchemaRegistryCredentialsPlan(password, passwordWO types.String, passwordWOVersion types.Int64) (plan, config models.ClickPipeResourceModel) {
	build := func(pw, pwWO types.String) models.ClickPipeResourceModel {
		mainCredAttrs := map[string]attr.Value{
			"username":            types.StringValue("kuser"),
			"password":            types.StringValue("main-pass"),
			"password_wo":         types.StringNull(),
			"password_wo_version": types.Int64Null(),
			"access_key_id":       types.StringNull(),
			"secret_key":          types.StringNull(),
			"connection_string":   types.StringNull(),
			"certificate":         types.StringNull(),
			"private_key":         types.StringNull(),
		}
		srCredAttrs := map[string]attr.Value{
			"username":            types.StringValue("sruser"),
			"password":            pw,
			"password_wo":         pwWO,
			"password_wo_version": passwordWOVersion,
		}
		srAttrs := map[string]attr.Value{
			"url":            types.StringValue("https://schema-registry.example.com"),
			"authentication": types.StringValue("PLAIN"),
			"credentials":    types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, srCredAttrs),
			"type":           types.StringValue(api.ClickPipeKafkaSchemaRegistryTypeConfluent),
			"glue":           types.ObjectNull(models.ClickPipeKafkaGlueSchemaRegistryModel{}.ObjectType().AttrTypes),
		}
		kafkaAttrs := map[string]attr.Value{
			"ssh_key_resource_id":          types.StringNull(),
			"type":                         types.StringValue("kafka"),
			"format":                       types.StringValue("AvroConfluent"),
			"brokers":                      types.StringValue("broker:9092"),
			"topics":                       types.StringValue("test-topic"),
			"consumer_group":               types.StringNull(),
			"offset":                       types.ObjectNull(models.ClickPipeKafkaOffsetModel{}.ObjectType().AttrTypes),
			"schema_registry":              types.ObjectValueMust(models.ClickPipeKafkaSchemaRegistryModel{}.ObjectType().AttrTypes, srAttrs),
			"protobuf_schema":              types.StringNull(),
			"authentication":               types.StringValue("PLAIN"),
			"credentials":                  types.ObjectValueMust(models.ClickPipeKafkaSourceCredentialsModel{}.ObjectType().AttrTypes, mainCredAttrs),
			"iam_role":                     types.StringNull(),
			"ca_certificate":               types.StringNull(),
			"reverse_private_endpoint_ids": types.ListNull(types.StringType),
			"exactly_once":                 types.BoolNull(),
			"tombstone_mode":               types.StringNull(),
		}
		sourceModel := models.ClickPipeSourceModel{
			Kafka:         types.ObjectValueMust(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes, kafkaAttrs),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB:       types.ObjectNull(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes),
		}
		return models.ClickPipeResourceModel{
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Name:      types.StringValue("test-kafka-sr-pipe"),
			Source:    sourceModel.ObjectValue(),
		}
	}
	plan = build(password, types.StringNull())
	config = build(password, passwordWO)
	return plan, config
}

func TestExtractSourceFromPlan_KafkaSchemaRegistryWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("write-only schema registry password from config wins over null plan password", func(t *testing.T) {
		plan, config := buildKafkaSchemaRegistryCredentialsPlan(types.StringNull(), types.StringValue("wo-sr-secret"), types.Int64Value(1))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.Kafka)
		assert.NotNil(t, source.Kafka.SchemaRegistry)
		assert.NotNil(t, source.Kafka.SchemaRegistry.Credentials)
		assert.Equal(t, "wo-sr-secret", source.Kafka.SchemaRegistry.Credentials.Password)
		// Main Kafka credentials should not be affected by SR overlay.
		assert.Equal(t, "main-pass", source.Kafka.Credentials.Password)
	})

	t.Run("legacy schema registry password used when no write-only set", func(t *testing.T) {
		plan, config := buildKafkaSchemaRegistryCredentialsPlan(types.StringValue("legacy-sr-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "legacy-sr-pass", source.Kafka.SchemaRegistry.Credentials.Password)
	})

	t.Run("nil config falls back to plan schema registry password", func(t *testing.T) {
		plan, _ := buildKafkaSchemaRegistryCredentialsPlan(types.StringValue("plan-only-sr"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "plan-only-sr", source.Kafka.SchemaRegistry.Credentials.Password)
	})
}

// buildMySQLCredentialsPlan returns plan/config models for a basic-auth MySQL source.
func buildMySQLCredentialsPlan(password, passwordWO types.String, passwordWOVersion types.Int64) (plan, config models.ClickPipeResourceModel) {
	build := func(pw, pwWO types.String) models.ClickPipeResourceModel {
		credAttrs := map[string]attr.Value{
			"username":            types.StringValue("user"),
			"password":            pw,
			"password_wo":         pwWO,
			"password_wo_version": passwordWOVersion,
		}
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
			"credentials":            types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
			"settings":               types.ObjectValueMust(models.ClickPipeMySQLSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
			"table_mappings":         types.SetValueMust(models.ClickPipeMySQLTableMappingModel{}.ObjectType(), []attr.Value{}),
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
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Name:      types.StringValue("test-mysql-pipe"),
			Source:    sourceModel.ObjectValue(),
		}
	}
	plan = build(password, types.StringNull())
	config = build(password, passwordWO)
	return plan, config
}

func TestExtractSourceFromPlan_MySQLWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("write-only password from config wins over null plan password", func(t *testing.T) {
		plan, config := buildMySQLCredentialsPlan(types.StringNull(), types.StringValue("wo-mysql-secret"), types.Int64Value(1))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.MySQL)
		assert.NotNil(t, source.MySQL.Credentials)
		assert.Equal(t, "wo-mysql-secret", source.MySQL.Credentials.Password)
	})

	t.Run("legacy password used when no write-only set", func(t *testing.T) {
		plan, config := buildMySQLCredentialsPlan(types.StringValue("legacy-mysql-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "legacy-mysql-pass", source.MySQL.Credentials.Password)
	})

	t.Run("missing password and password_wo errors for basic auth", func(t *testing.T) {
		plan, config := buildMySQLCredentialsPlan(types.StringNull(), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.True(t, diagnostics.HasError(), "expected error when no password supplied for basic auth")
		_ = source
	})
}

// buildMongoDBCredentialsPlan returns plan/config models for a MongoDB source.
func buildMongoDBCredentialsPlan(password, passwordWO types.String, passwordWOVersion types.Int64) (plan, config models.ClickPipeResourceModel) {
	build := func(pw, pwWO types.String) models.ClickPipeResourceModel {
		credAttrs := map[string]attr.Value{
			"username":            types.StringValue("user"),
			"password":            pw,
			"password_wo":         pwWO,
			"password_wo_version": passwordWOVersion,
		}
		settingsAttrs := map[string]attr.Value{
			"replication_mode":                   types.StringValue("cdc"),
			"sync_interval_seconds":              types.Int64Null(),
			"pull_batch_size":                    types.Int64Null(),
			"initial_load_parallelism":           types.Int64Null(),
			"snapshot_num_rows_per_partition":    types.Int64Null(),
			"snapshot_number_of_parallel_tables": types.Int64Null(),
			"delete_on_merge":                    types.BoolNull(),
			"use_json_native_format":             types.BoolNull(),
		}
		mongoAttrs := map[string]attr.Value{
			"ssh_key_resource_id":    types.StringNull(),
			"uri":                    types.StringValue("mongodb+srv://cluster0.example.mongodb.net/mydb"),
			"read_preference":        types.StringValue("secondaryPreferred"),
			"tls_host":               types.StringNull(),
			"ca_certificate":         types.StringNull(),
			"disable_tls":            types.BoolNull(),
			"skip_cert_verification": types.BoolNull(),
			"credentials":            types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, credAttrs),
			"settings":               types.ObjectValueMust(models.ClickPipeMongoDBSettingsModel{}.ObjectType().AttrTypes, settingsAttrs),
			"table_mappings":         types.SetValueMust(models.ClickPipeMongoDBTableMappingModel{}.ObjectType(), []attr.Value{}),
		}
		sourceModel := models.ClickPipeSourceModel{
			Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB:       types.ObjectValueMust(models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes, mongoAttrs),
		}
		return models.ClickPipeResourceModel{
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Name:      types.StringValue("test-mongodb-pipe"),
			Source:    sourceModel.ObjectValue(),
		}
	}
	plan = build(password, types.StringNull())
	config = build(password, passwordWO)
	return plan, config
}

func TestExtractSourceFromPlan_MongoDBWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	resource := &ClickPipeResource{}

	t.Run("write-only password from config wins over null plan password", func(t *testing.T) {
		plan, config := buildMongoDBCredentialsPlan(types.StringNull(), types.StringValue("wo-mongo-secret"), types.Int64Value(1))
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.NotNil(t, source)
		assert.NotNil(t, source.MongoDB)
		assert.NotNil(t, source.MongoDB.Credentials)
		assert.Equal(t, "wo-mongo-secret", source.MongoDB.Credentials.Password)
	})

	t.Run("legacy password used when no write-only set", func(t *testing.T) {
		plan, config := buildMongoDBCredentialsPlan(types.StringValue("legacy-mongo-pass"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, &config, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "legacy-mongo-pass", source.MongoDB.Credentials.Password)
	})

	t.Run("nil config falls back to plan password", func(t *testing.T) {
		plan, _ := buildMongoDBCredentialsPlan(types.StringValue("plan-only-mongo"), types.StringNull(), types.Int64Null())
		diagnostics := diag.Diagnostics{}
		source := resource.extractSourceFromPlan(ctx, &diagnostics, plan, nil, false)

		assert.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
		assert.Equal(t, "plan-only-mongo", source.MongoDB.Credentials.Password)
	})
}

// buildCredentialsObject constructs a credentials object for credential-change detection tests.
func buildCredentialsObject(username, password, passwordWO types.String, passwordWOVersion types.Int64) types.Object {
	return types.ObjectValueMust(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes, map[string]attr.Value{
		"username":            username,
		"password":            password,
		"password_wo":         passwordWO,
		"password_wo_version": passwordWOVersion,
	})
}

func TestCredentialsObjectChanged(t *testing.T) {
	// Verifies the Update flow's PATCH-prune decision, especially that `password_wo_version` bumps register as changes.
	t.Run("unchanged credentials are not flagged as changed", func(t *testing.T) {
		plan := buildCredentialsObject(types.StringValue("user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		state := buildCredentialsObject(types.StringValue("user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		assert.False(t, credentialsObjectChanged(plan, state), "identical plan and state should not be detected as changed")
	})

	t.Run("password change is detected", func(t *testing.T) {
		plan := buildCredentialsObject(types.StringValue("user"), types.StringValue("new-pass"), types.StringNull(), types.Int64Null())
		state := buildCredentialsObject(types.StringValue("user"), types.StringValue("old-pass"), types.StringNull(), types.Int64Null())
		assert.True(t, credentialsObjectChanged(plan, state), "password change should be detected so PATCH re-sends credentials")
	})

	t.Run("username change is detected", func(t *testing.T) {
		plan := buildCredentialsObject(types.StringValue("new-user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		state := buildCredentialsObject(types.StringValue("old-user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		assert.True(t, credentialsObjectChanged(plan, state), "username change should be detected")
	})

	t.Run("password_wo_version bump is detected (rotation trigger)", func(t *testing.T) {
		// Write-only rotation: only the version field changes; password_wo is stripped in plan.
		plan := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(2))
		state := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		assert.True(t, credentialsObjectChanged(plan, state), "version bump should be detected so the rotated password is sent in PATCH")
	})

	t.Run("password_wo_version unchanged on write-only path is not flagged", func(t *testing.T) {
		// Same version, both passwords null in plan/state (write-only path with no rotation).
		plan := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		state := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		assert.False(t, credentialsObjectChanged(plan, state), "no-op apply with stable version should omit credentials from PATCH")
	})

	t.Run("password_wo populated in plan but null in state at same version is not flagged", func(t *testing.T) {
		// Real framework behavior: write-only attrs ride along in req.Plan from config but are nulled in req.State.
		// Without excluding password_wo, every plan after the first apply spuriously detects a credentials change.
		plan := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringValue("secret"), types.Int64Value(1))
		state := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		assert.False(t, credentialsObjectChanged(plan, state), "plan-side password_wo with stable version must not trigger PATCH")
	})

	t.Run("password_wo populated in plan with version bump is flagged", func(t *testing.T) {
		// Rotation path: user bumps version AND the framework still surfaces password_wo in plan.
		plan := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringValue("new-secret"), types.Int64Value(2))
		state := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		assert.True(t, credentialsObjectChanged(plan, state), "version bump must trigger PATCH even with password_wo present in plan")
	})

	t.Run("migration from legacy password to write-only is detected", func(t *testing.T) {
		// State was created with legacy `password`; user is now switching to password_wo.
		plan := buildCredentialsObject(types.StringValue("user"), types.StringNull(), types.StringNull(), types.Int64Value(1))
		state := buildCredentialsObject(types.StringValue("user"), types.StringValue("legacy-pass"), types.StringNull(), types.Int64Null())
		assert.True(t, credentialsObjectChanged(plan, state), "switching from legacy password to password_wo should re-send credentials")
	})

	// Robustness guards (PR #532 review comment): Unknown objects and older-schema
	// state must not panic and must err on the side of "changed".
	t.Run("unknown plan credentials are treated as changed", func(t *testing.T) {
		plan := types.ObjectUnknown(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes)
		state := buildCredentialsObject(types.StringValue("user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		assert.True(t, credentialsObjectChanged(plan, state), "unknown plan credentials cannot be proven equal — treat as changed")
	})

	t.Run("unknown state credentials are treated as changed", func(t *testing.T) {
		plan := buildCredentialsObject(types.StringValue("user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		state := types.ObjectUnknown(models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes)
		assert.True(t, credentialsObjectChanged(plan, state), "unknown state credentials cannot be proven equal — treat as changed")
	})

	t.Run("older-schema state missing password_wo_version does not panic and is treated as changed", func(t *testing.T) {
		// Simulate state produced before password_wo_version existed: a credentials object
		// whose attribute set lacks the newer key. A direct stateAttrs[name] index would
		// previously yield a nil value and panic on .Equal().
		plan := buildCredentialsObject(types.StringValue("user"), types.StringValue("pass"), types.StringNull(), types.Int64Null())
		legacyState := types.ObjectValueMust(
			map[string]attr.Type{
				"username": types.StringType,
				"password": types.StringType,
				// password_wo and password_wo_version intentionally absent (older schema)
			},
			map[string]attr.Value{
				"username": types.StringValue("user"),
				"password": types.StringValue("pass"),
			},
		)
		assert.NotPanics(t, func() {
			assert.True(t, credentialsObjectChanged(plan, legacyState), "missing newer attribute means schema changed — treat as changed")
		})
	})
}

func TestClickPipeResource_syncClickPipeState_MongoDB(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name                       string
		state                      models.ClickPipeResourceModel
		response                   *api.ClickPipe
		responseErr                error
		wantErr                    bool
		wantInitialLoadParallelism types.Int64
	}{
		{
			name:  "Syncs MongoDB source with all settings",
			state: getMongoDBInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					MongoDB: &api.ClickPipeMongoDBSource{
						URI:            "mongodb+srv://cluster0.example.mongodb.net/mydb",
						ReadPreference: "secondaryPreferred",
						Settings: &api.ClickPipeMongoDBSettings{
							ReplicationMode:                "cdc",
							SyncIntervalSeconds:            intPtr(30),
							PullBatchSize:                  intPtr(500),
							InitialLoadParallelism:         intPtr(4),
							SnapshotNumRowsPerPartition:    intPtr(100000),
							SnapshotNumberOfParallelTables: intPtr(2),
							DeleteOnMerge:                  boolPtr(true),
							UseJsonNativeFormat:            boolPtr(true),
						},
						Mappings: []api.ClickPipeMongoDBTableMapping{
							{
								SourceDatabaseName: "mydb",
								SourceCollection:   "users",
								TargetTable:        "mydb_users",
								TableEngine:        strPtr("ReplacingMergeTree"),
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
				},
			},
			wantErr:                    false,
			wantInitialLoadParallelism: types.Int64Value(4),
		},
		{
			name:  "Preserves null values for optional MongoDB settings",
			state: getMongoDBInitialState(),
			response: &api.ClickPipe{
				ID:    "test-pipe-id",
				Name:  "test-pipe",
				State: "running",
				Source: api.ClickPipeSource{
					MongoDB: &api.ClickPipeMongoDBSource{
						URI:            "mongodb+srv://cluster0.example.mongodb.net/mydb",
						ReadPreference: "secondaryPreferred",
						Settings: &api.ClickPipeMongoDBSettings{
							ReplicationMode: "cdc",
						},
						Mappings: []api.ClickPipeMongoDBTableMapping{
							{
								SourceDatabaseName: "mydb",
								SourceCollection:   "users",
								TargetTable:        "mydb_users",
							},
						},
					},
				},
				Destination: api.ClickPipeDestination{
					Database: "default",
				},
			},
			wantErr:                    false,
			wantInitialLoadParallelism: types.Int64Null(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)

			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(context.Background(), tt.state.ServiceID.ValueString(), tt.state.ID.ValueString()).
				Return(tt.response, tt.responseErr)

			resource := &ClickPipeResource{
				client: apiClientMock,
			}

			err := resource.syncClickPipeState(ctx, &tt.state)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)

				assert.Equal(t, "test-pipe-id", tt.state.ID.ValueString())
				assert.Equal(t, "test-pipe", tt.state.Name.ValueString())
				assert.Equal(t, "running", tt.state.State.ValueString())

				assert.False(t, tt.state.Source.IsNull())

				// Validate destination preserves null values for MongoDB CDC
				var destModel models.ClickPipeDestinationModel
				tt.state.Destination.As(ctx, &destModel, basetypes.ObjectAsOptions{})
				assert.True(t, destModel.Table.IsNull(), "table should remain null for MongoDB CDC")
				assert.Equal(t, types.BoolValue(true), destModel.ManagedTable, "managed_table should default to true for MongoDB CDC when unset in state (issue #543)")

				// Validate credentials are preserved from state
				var sourceModel models.ClickPipeSourceModel
				tt.state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{})
				var mongodbModel models.ClickPipeMongoDBSourceModel
				sourceModel.MongoDB.As(ctx, &mongodbModel, basetypes.ObjectAsOptions{})
				assert.False(t, mongodbModel.Credentials.IsNull(), "credentials should be preserved from state")

				// Validate initial_load_parallelism is read back from the API (or kept null when absent)
				var settingsModel models.ClickPipeMongoDBSettingsModel
				mongodbModel.Settings.As(ctx, &settingsModel, basetypes.ObjectAsOptions{})
				assert.Equal(t, tt.wantInitialLoadParallelism, settingsModel.InitialLoadParallelism)
			}
		})
	}
}

func getMongoDBInitialState() models.ClickPipeResourceModel {
	return models.ClickPipeResourceModel{
		Timeouts:  clickPipeTimeouts("", ""),
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Name:      types.StringValue("test-pipe"),
		State:     types.StringValue("provisioning"),
		Source: models.ClickPipeSourceModel{
			Kafka:         types.ObjectNull(models.ClickPipeKafkaSourceModel{}.ObjectType().AttrTypes),
			ObjectStorage: types.ObjectNull(models.ClickPipeObjectStorageSourceModel{}.ObjectType().AttrTypes),
			Kinesis:       types.ObjectNull(models.ClickPipeKinesisSourceModel{}.ObjectType().AttrTypes),
			PubSub:        types.ObjectNull(models.ClickPipePubSubSourceModel{}.ObjectType().AttrTypes),
			Postgres:      types.ObjectNull(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes),
			MySQL:         types.ObjectNull(models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes),
			BigQuery:      types.ObjectNull(models.ClickPipeBigQuerySourceModel{}.ObjectType().AttrTypes),
			MongoDB: types.ObjectValueMust(
				models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes,
				map[string]attr.Value{
					"ssh_key_resource_id":    types.StringNull(),
					"uri":                    types.StringValue("mongodb+srv://cluster0.example.mongodb.net/mydb"),
					"read_preference":        types.StringValue("secondaryPreferred"),
					"tls_host":               types.StringNull(),
					"ca_certificate":         types.StringNull(),
					"disable_tls":            types.BoolValue(false),
					"skip_cert_verification": types.BoolValue(false),
					"credentials": types.ObjectValueMust(
						models.ClickPipeSourceCredentialsModel{}.ObjectType().AttrTypes,
						map[string]attr.Value{
							"username":            types.StringValue("user"),
							"password":            types.StringValue("pass"),
							"password_wo":         types.StringNull(),
							"password_wo_version": types.Int64Null(),
						},
					),
					"settings": types.ObjectValueMust(
						models.ClickPipeMongoDBSettingsModel{}.ObjectType().AttrTypes,
						map[string]attr.Value{
							"replication_mode":                   types.StringValue("cdc"),
							"sync_interval_seconds":              types.Int64Null(),
							"pull_batch_size":                    types.Int64Null(),
							"initial_load_parallelism":           types.Int64Null(),
							"snapshot_num_rows_per_partition":    types.Int64Null(),
							"snapshot_number_of_parallel_tables": types.Int64Null(),
							"delete_on_merge":                    types.BoolNull(),
							"use_json_native_format":             types.BoolNull(),
						},
					),
					"table_mappings": types.SetValueMust(
						models.ClickPipeMongoDBTableMappingModel{}.ObjectType(),
						[]attr.Value{
							types.ObjectValueMust(
								models.ClickPipeMongoDBTableMappingModel{}.ObjectType().AttrTypes,
								map[string]attr.Value{
									"source_database_name":      types.StringValue("mydb"),
									"source_collection":         types.StringValue("users"),
									"target_table":              types.StringValue("mydb_users"),
									"table_engine":              types.StringNull(),
									"persist_deleted_documents": types.BoolNull(),
									"structured_ingestion":      types.ObjectNull(models.ClickPipeMongoDBStructuredIngestionModel{}.ObjectType().AttrTypes),
									"resync_version":            types.Int64Null(),
								},
							),
						},
					),
				},
			),
		}.ObjectValue(),
		Destination: types.ObjectValueMust(
			models.ClickPipeDestinationModel{}.ObjectType().AttrTypes,
			map[string]attr.Value{
				"database":         types.StringValue("default"),
				"table":            types.StringNull(),
				"managed_table":    types.BoolNull(),
				"table_definition": types.ObjectNull(models.ClickPipeDestinationTableDefinitionModel{}.ObjectType().AttrTypes),
				"columns":          types.ListNull(models.ClickPipeDestinationColumnModel{}.ObjectType()),
				"roles":            types.ListNull(types.StringType),
			},
		),
	}
}
