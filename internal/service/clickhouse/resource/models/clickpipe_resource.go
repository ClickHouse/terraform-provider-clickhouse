package models

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type ClickPipeScalingModel struct {
	Replicas             types.Int64   `tfsdk:"replicas"`
	ReplicaCpuMillicores types.Int64   `tfsdk:"replica_cpu_millicores"`
	ReplicaMemoryGb      types.Float64 `tfsdk:"replica_memory_gb"`
}

func (m ClickPipeScalingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"replicas":               types.Int64Type,
			"replica_cpu_millicores": types.Int64Type,
			"replica_memory_gb":      types.Float64Type,
		},
	}
}

func (m ClickPipeScalingModel) ObjectValue() types.Object {
	objValue, _ := types.ObjectValue(m.ObjectType().AttrTypes, map[string]attr.Value{
		"replicas":               m.Replicas,
		"replica_cpu_millicores": m.ReplicaCpuMillicores,
		"replica_memory_gb":      m.ReplicaMemoryGb,
	})
	return objValue
}

type ClickPipeKafkaOffsetModel struct {
	Strategy  types.String `tfsdk:"strategy"`
	Timestamp types.String `tfsdk:"timestamp"`
}

func (m ClickPipeKafkaOffsetModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"strategy":  types.StringType,
			"timestamp": types.StringType,
		},
	}
}

func (m ClickPipeKafkaOffsetModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"strategy":  m.Strategy,
		"timestamp": m.Timestamp,
	})
}

type ClickPipeKafkaGlueSchemaRegistryModel struct {
	Region       types.String `tfsdk:"region"`
	RegistryName types.String `tfsdk:"registry_name"`
	RoleArn      types.String `tfsdk:"role_arn"`
}

func (m ClickPipeKafkaGlueSchemaRegistryModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"region":        types.StringType,
			"registry_name": types.StringType,
			"role_arn":      types.StringType,
		},
	}
}

func (m ClickPipeKafkaGlueSchemaRegistryModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"region":        m.Region,
		"registry_name": m.RegistryName,
		"role_arn":      m.RoleArn,
	})
}

type ClickPipeKafkaSchemaRegistryModel struct {
	Type           types.String `tfsdk:"type"`
	URL            types.String `tfsdk:"url"`
	Authentication types.String `tfsdk:"authentication"`
	Credentials    types.Object `tfsdk:"credentials"`
	Glue           types.Object `tfsdk:"glue"`
}

func (m ClickPipeKafkaSchemaRegistryModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":           types.StringType,
			"url":            types.StringType,
			"authentication": types.StringType,
			"credentials":    ClickPipeSourceCredentialsModel{}.ObjectType(),
			"glue":           ClickPipeKafkaGlueSchemaRegistryModel{}.ObjectType(),
		},
	}
}

func (m ClickPipeKafkaSchemaRegistryModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":           m.Type,
		"url":            m.URL,
		"authentication": m.Authentication,
		"credentials":    m.Credentials,
		"glue":           m.Glue,
	})
}

type ClickPipeSourceCredentialsModel struct {
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
}

func (m ClickPipeSourceCredentialsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"username":            types.StringType,
			"password":            types.StringType,
			"password_wo":         types.StringType,
			"password_wo_version": types.Int64Type,
		},
	}
}

func (m ClickPipeSourceCredentialsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"username":            m.Username,
		"password":            m.Password,
		"password_wo":         m.PasswordWO,
		"password_wo_version": m.PasswordWOVersion,
	})
}

type ClickPipeSourceAccessKeyModel struct {
	AccessKeyID types.String `tfsdk:"access_key_id"`
	SecretKey   types.String `tfsdk:"secret_key"`
}

func (m ClickPipeSourceAccessKeyModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"access_key_id": types.StringType,
			"secret_key":    types.StringType,
		},
	}
}

func (m ClickPipeSourceAccessKeyModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"access_key_id": m.AccessKeyID,
		"secret_key":    m.SecretKey,
	})
}

type ClickPipeKafkaSourceCredentialsModel struct {
	// PLAIN and SCRAM
	ClickPipeSourceCredentialsModel

	// AWS IAM user credentials
	ClickPipeSourceAccessKeyModel

	// Azure EventHub connection string
	ConnectionString types.String `tfsdk:"connection_string"`

	// MutualTLS credentials
	Certificate types.String `tfsdk:"certificate"`
	PrivateKey  types.String `tfsdk:"private_key"`
}

func (m ClickPipeKafkaSourceCredentialsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"username":            types.StringType,
			"password":            types.StringType,
			"password_wo":         types.StringType,
			"password_wo_version": types.Int64Type,
			"access_key_id":       types.StringType,
			"secret_key":          types.StringType,
			"connection_string":   types.StringType,
			"certificate":         types.StringType,
			"private_key":         types.StringType,
		},
	}
}

func (m ClickPipeKafkaSourceCredentialsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"username":            m.Username,
		"password":            m.Password,
		"password_wo":         m.PasswordWO,
		"password_wo_version": m.PasswordWOVersion,
		"access_key_id":       m.AccessKeyID,
		"secret_key":          m.SecretKey,
		"connection_string":   m.ConnectionString,
		"certificate":         m.Certificate,
		"private_key":         m.PrivateKey,
	})
}

type ClickPipeKafkaSourceModel struct {
	Type           types.String `tfsdk:"type"`
	Format         types.String `tfsdk:"format"`
	ProtobufSchema types.String `tfsdk:"protobuf_schema"`

	Brokers types.String `tfsdk:"brokers"`
	Topics  types.String `tfsdk:"topics"`

	ConsumerGroup types.String `tfsdk:"consumer_group"`

	Offset         types.Object `tfsdk:"offset"`
	SchemaRegistry types.Object `tfsdk:"schema_registry"`

	Authentication types.String `tfsdk:"authentication"`
	Credentials    types.Object `tfsdk:"credentials"`
	IAMRole        types.String `tfsdk:"iam_role"`
	CACertificate  types.String `tfsdk:"ca_certificate"`

	ReversePrivateEndpointIDs types.List `tfsdk:"reverse_private_endpoint_ids"`

	ExactlyOnce   types.Bool   `tfsdk:"exactly_once"`
	TombstoneMode types.String `tfsdk:"tombstone_mode"`

	SSHKeyResourceID types.String `tfsdk:"ssh_key_resource_id"`
}

func (m ClickPipeKafkaSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":                         types.StringType,
			"format":                       types.StringType,
			"protobuf_schema":              types.StringType,
			"brokers":                      types.StringType,
			"topics":                       types.StringType,
			"consumer_group":               types.StringType,
			"offset":                       ClickPipeKafkaOffsetModel{}.ObjectType(),
			"schema_registry":              ClickPipeKafkaSchemaRegistryModel{}.ObjectType(),
			"authentication":               types.StringType,
			"credentials":                  ClickPipeKafkaSourceCredentialsModel{}.ObjectType(),
			"iam_role":                     types.StringType,
			"ca_certificate":               types.StringType,
			"reverse_private_endpoint_ids": types.ListType{ElemType: types.StringType},
			"exactly_once":                 types.BoolType,
			"tombstone_mode":               types.StringType,
			"ssh_key_resource_id":          types.StringType,
		},
	}
}

func (m ClickPipeKafkaSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":                         m.Type,
		"format":                       m.Format,
		"protobuf_schema":              m.ProtobufSchema,
		"brokers":                      m.Brokers,
		"topics":                       m.Topics,
		"consumer_group":               m.ConsumerGroup,
		"offset":                       m.Offset,
		"schema_registry":              m.SchemaRegistry,
		"authentication":               m.Authentication,
		"credentials":                  m.Credentials,
		"iam_role":                     m.IAMRole,
		"ca_certificate":               m.CACertificate,
		"reverse_private_endpoint_ids": m.ReversePrivateEndpointIDs,
		"exactly_once":                 m.ExactlyOnce,
		"tombstone_mode":               m.TombstoneMode,
		"ssh_key_resource_id":          m.SSHKeyResourceID,
	})
}

type ClickPipeKinesisSchemaRegistryModel struct {
	Type             types.String `tfsdk:"type"`
	GlueRegion       types.String `tfsdk:"glue_region"`
	GlueRegistryName types.String `tfsdk:"glue_registry_name"`
	GlueRoleArn      types.String `tfsdk:"glue_role_arn"`
}

func (m ClickPipeKinesisSchemaRegistryModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":               types.StringType,
			"glue_region":        types.StringType,
			"glue_registry_name": types.StringType,
			"glue_role_arn":      types.StringType,
		},
	}
}

func (m ClickPipeKinesisSchemaRegistryModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":               m.Type,
		"glue_region":        m.GlueRegion,
		"glue_registry_name": m.GlueRegistryName,
		"glue_role_arn":      m.GlueRoleArn,
	})
}

type ClickPipeKinesisSourceModel struct {
	Format            types.String `tfsdk:"format"`
	ProtobufSchema    types.String `tfsdk:"protobuf_schema"`
	SchemaRegistry    types.Object `tfsdk:"schema_registry"`
	StreamName        types.String `tfsdk:"stream_name"`
	Region            types.String `tfsdk:"region"`
	IteratorType      types.String `tfsdk:"iterator_type"`
	Timestamp         types.String `tfsdk:"timestamp"`
	UseEnhancedFanOut types.Bool   `tfsdk:"use_enhanced_fan_out"`
	Authentication    types.String `tfsdk:"authentication"`
	AccessKey         types.Object `tfsdk:"access_key"`
	IAMRole           types.String `tfsdk:"iam_role"`
}

func (m ClickPipeKinesisSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"format":               types.StringType,
			"protobuf_schema":      types.StringType,
			"schema_registry":      ClickPipeKinesisSchemaRegistryModel{}.ObjectType(),
			"stream_name":          types.StringType,
			"region":               types.StringType,
			"iterator_type":        types.StringType,
			"timestamp":            types.StringType,
			"use_enhanced_fan_out": types.BoolType,
			"authentication":       types.StringType,
			"access_key":           ClickPipeSourceAccessKeyModel{}.ObjectType(),
			"iam_role":             types.StringType,
		},
	}
}

func (m ClickPipeKinesisSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"format":               m.Format,
		"protobuf_schema":      m.ProtobufSchema,
		"schema_registry":      m.SchemaRegistry,
		"stream_name":          m.StreamName,
		"region":               m.Region,
		"iterator_type":        m.IteratorType,
		"timestamp":            m.Timestamp,
		"use_enhanced_fan_out": m.UseEnhancedFanOut,
		"authentication":       m.Authentication,
		"access_key":           m.AccessKey,
		"iam_role":             m.IAMRole,
	})
}

type ClickPipePubSubSourceModel struct {
	Format            types.String `tfsdk:"format"`
	ProjectID         types.String `tfsdk:"project_id"`
	Topic             types.String `tfsdk:"topic"`
	Authentication    types.String `tfsdk:"authentication"`
	SeekType          types.String `tfsdk:"seek_type"`
	SeekTimestamp     types.String `tfsdk:"seek_timestamp"`
	Filter            types.String `tfsdk:"filter"`
	EnableOrdering    types.Bool   `tfsdk:"enable_ordering"`
	AckDeadline       types.Int64  `tfsdk:"ack_deadline"`
	ExactlyOnce       types.Bool   `tfsdk:"exactly_once"`
	ServiceAccountKey types.Object `tfsdk:"service_account_key"`
}

func (m ClickPipePubSubSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"format":              types.StringType,
			"project_id":          types.StringType,
			"topic":               types.StringType,
			"authentication":      types.StringType,
			"seek_type":           types.StringType,
			"seek_timestamp":      types.StringType,
			"filter":              types.StringType,
			"enable_ordering":     types.BoolType,
			"ack_deadline":        types.Int64Type,
			"exactly_once":        types.BoolType,
			"service_account_key": ClickPipeServiceAccountModel{}.ObjectType(),
		},
	}
}

func (m ClickPipePubSubSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"format":              m.Format,
		"project_id":          m.ProjectID,
		"topic":               m.Topic,
		"authentication":      m.Authentication,
		"seek_type":           m.SeekType,
		"seek_timestamp":      m.SeekTimestamp,
		"filter":              m.Filter,
		"enable_ordering":     m.EnableOrdering,
		"ack_deadline":        m.AckDeadline,
		"exactly_once":        m.ExactlyOnce,
		"service_account_key": m.ServiceAccountKey,
	})
}

type ClickPipePostgresSettingsModel struct {
	SyncIntervalSeconds            types.Int64  `tfsdk:"sync_interval_seconds"`
	PullBatchSize                  types.Int64  `tfsdk:"pull_batch_size"`
	PublicationName                types.String `tfsdk:"publication_name"`
	ReplicationMode                types.String `tfsdk:"replication_mode"`
	ReplicationSlotName            types.String `tfsdk:"replication_slot_name"`
	AllowNullableColumns           types.Bool   `tfsdk:"allow_nullable_columns"`
	UseJsonNativeFormat            types.Bool   `tfsdk:"use_json_native_format"`
	InitialLoadParallelism         types.Int64  `tfsdk:"initial_load_parallelism"`
	SnapshotNumRowsPerPartition    types.Int64  `tfsdk:"snapshot_num_rows_per_partition"`
	SnapshotNumberOfParallelTables types.Int64  `tfsdk:"snapshot_number_of_parallel_tables"`
	EnableFailoverSlots            types.Bool   `tfsdk:"enable_failover_slots"`
	DeleteOnMerge                  types.Bool   `tfsdk:"delete_on_merge"`
}

func (m ClickPipePostgresSettingsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"sync_interval_seconds":              types.Int64Type,
			"pull_batch_size":                    types.Int64Type,
			"publication_name":                   types.StringType,
			"replication_mode":                   types.StringType,
			"replication_slot_name":              types.StringType,
			"allow_nullable_columns":             types.BoolType,
			"use_json_native_format":             types.BoolType,
			"initial_load_parallelism":           types.Int64Type,
			"snapshot_num_rows_per_partition":    types.Int64Type,
			"snapshot_number_of_parallel_tables": types.Int64Type,
			"enable_failover_slots":              types.BoolType,
			"delete_on_merge":                    types.BoolType,
		},
	}
}

func (m ClickPipePostgresSettingsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"sync_interval_seconds":              m.SyncIntervalSeconds,
		"pull_batch_size":                    m.PullBatchSize,
		"publication_name":                   m.PublicationName,
		"replication_mode":                   m.ReplicationMode,
		"replication_slot_name":              m.ReplicationSlotName,
		"allow_nullable_columns":             m.AllowNullableColumns,
		"use_json_native_format":             m.UseJsonNativeFormat,
		"initial_load_parallelism":           m.InitialLoadParallelism,
		"snapshot_num_rows_per_partition":    m.SnapshotNumRowsPerPartition,
		"snapshot_number_of_parallel_tables": m.SnapshotNumberOfParallelTables,
		"enable_failover_slots":              m.EnableFailoverSlots,
		"delete_on_merge":                    m.DeleteOnMerge,
	})
}

type ClickPipePostgresTableMappingModel struct {
	SourceSchemaName    types.String `tfsdk:"source_schema_name"`
	SourceTable         types.String `tfsdk:"source_table"`
	TargetTable         types.String `tfsdk:"target_table"`
	ExcludedColumns     types.Set    `tfsdk:"excluded_columns"`
	UseCustomSortingKey types.Bool   `tfsdk:"use_custom_sorting_key"`
	SortingKeys         types.List   `tfsdk:"sorting_keys"`
	TableEngine         types.String `tfsdk:"table_engine"`
	PartitionKey        types.String `tfsdk:"partition_key"`
	PartitionByExpr     types.String `tfsdk:"partition_by_expr"`
	// ResyncVersion is provider-side only, it is never sent to the API.
	ResyncVersion types.Int64 `tfsdk:"resync_version"`
}

func (m ClickPipePostgresTableMappingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"source_schema_name":     types.StringType,
			"source_table":           types.StringType,
			"target_table":           types.StringType,
			"excluded_columns":       types.SetType{ElemType: types.StringType},
			"use_custom_sorting_key": types.BoolType,
			"sorting_keys":           types.ListType{ElemType: types.StringType},
			"table_engine":           types.StringType,
			"partition_key":          types.StringType,
			"partition_by_expr":      types.StringType,
			"resync_version":         types.Int64Type,
		},
	}
}

func (m ClickPipePostgresTableMappingModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"source_schema_name":     m.SourceSchemaName,
		"source_table":           m.SourceTable,
		"target_table":           m.TargetTable,
		"excluded_columns":       m.ExcludedColumns,
		"use_custom_sorting_key": m.UseCustomSortingKey,
		"sorting_keys":           m.SortingKeys,
		"table_engine":           m.TableEngine,
		"partition_key":          m.PartitionKey,
		"partition_by_expr":      m.PartitionByExpr,
		"resync_version":         m.ResyncVersion,
	})
}

type ClickPipePostgresSourceModel struct {
	Type                 types.String `tfsdk:"type"`
	Host                 types.String `tfsdk:"host"`
	Port                 types.Int64  `tfsdk:"port"`
	Database             types.String `tfsdk:"database"`
	Authentication       types.String `tfsdk:"authentication"`
	IAMRole              types.String `tfsdk:"iam_role"`
	TLSHost              types.String `tfsdk:"tls_host"`
	CACertificate        types.String `tfsdk:"ca_certificate"`
	DisableTLS           types.Bool   `tfsdk:"disable_tls"`
	SkipCertVerification types.Bool   `tfsdk:"skip_cert_verification"`
	Credentials          types.Object `tfsdk:"credentials"`
	Settings             types.Object `tfsdk:"settings"`
	TableMappings        types.Set    `tfsdk:"table_mappings"`
	SSHKeyResourceID     types.String `tfsdk:"ssh_key_resource_id"`
}

func (m ClickPipePostgresSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":                   types.StringType,
			"host":                   types.StringType,
			"port":                   types.Int64Type,
			"database":               types.StringType,
			"authentication":         types.StringType,
			"iam_role":               types.StringType,
			"tls_host":               types.StringType,
			"ca_certificate":         types.StringType,
			"disable_tls":            types.BoolType,
			"skip_cert_verification": types.BoolType,
			"credentials":            ClickPipeSourceCredentialsModel{}.ObjectType(),
			"settings":               ClickPipePostgresSettingsModel{}.ObjectType(),
			"table_mappings":         types.SetType{ElemType: ClickPipePostgresTableMappingModel{}.ObjectType()},
			"ssh_key_resource_id":    types.StringType,
		},
	}
}

func (m ClickPipePostgresSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":                   m.Type,
		"host":                   m.Host,
		"port":                   m.Port,
		"database":               m.Database,
		"authentication":         m.Authentication,
		"iam_role":               m.IAMRole,
		"tls_host":               m.TLSHost,
		"ca_certificate":         m.CACertificate,
		"disable_tls":            m.DisableTLS,
		"skip_cert_verification": m.SkipCertVerification,
		"credentials":            m.Credentials,
		"settings":               m.Settings,
		"table_mappings":         m.TableMappings,
		"ssh_key_resource_id":    m.SSHKeyResourceID,
	})
}

type ClickPipeObjectStorageSourceModel struct {
	Type            types.String `tfsdk:"type"`
	Format          types.String `tfsdk:"format"`
	URL             types.String `tfsdk:"url"`
	Delimiter       types.String `tfsdk:"delimiter"`
	SkipFirstLines  types.Int64  `tfsdk:"skip_first_lines"`
	Compression     types.String `tfsdk:"compression"`
	IsContinuous    types.Bool   `tfsdk:"is_continuous"`
	QueueURL        types.String `tfsdk:"queue_url"`
	SkipInitialLoad types.Bool   `tfsdk:"skip_initial_load"`
	StartAfter      types.String `tfsdk:"start_after"`
	Authentication  types.String `tfsdk:"authentication"`
	AccessKey       types.Object `tfsdk:"access_key"`
	IAMRole         types.String `tfsdk:"iam_role"`

	// GCS specific fields
	ServiceAccountKey types.String `tfsdk:"service_account_key"`

	// Azure Blob Storage specific fields
	ConnectionString   types.String `tfsdk:"connection_string"`
	Path               types.String `tfsdk:"path"`
	AzureContainerName types.String `tfsdk:"azure_container_name"`
}

func (m ClickPipeObjectStorageSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":                 types.StringType,
			"format":               types.StringType,
			"url":                  types.StringType,
			"delimiter":            types.StringType,
			"skip_first_lines":     types.Int64Type,
			"compression":          types.StringType,
			"is_continuous":        types.BoolType,
			"queue_url":            types.StringType,
			"skip_initial_load":    types.BoolType,
			"start_after":          types.StringType,
			"authentication":       types.StringType,
			"access_key":           ClickPipeSourceAccessKeyModel{}.ObjectType(),
			"iam_role":             types.StringType,
			"service_account_key":  types.StringType,
			"connection_string":    types.StringType,
			"path":                 types.StringType,
			"azure_container_name": types.StringType,
		},
	}
}

func (m ClickPipeObjectStorageSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":                 m.Type,
		"format":               m.Format,
		"url":                  m.URL,
		"delimiter":            m.Delimiter,
		"skip_first_lines":     m.SkipFirstLines,
		"compression":          m.Compression,
		"is_continuous":        m.IsContinuous,
		"queue_url":            m.QueueURL,
		"skip_initial_load":    m.SkipInitialLoad,
		"start_after":          m.StartAfter,
		"authentication":       m.Authentication,
		"access_key":           m.AccessKey,
		"iam_role":             m.IAMRole,
		"service_account_key":  m.ServiceAccountKey,
		"connection_string":    m.ConnectionString,
		"path":                 m.Path,
		"azure_container_name": m.AzureContainerName,
	})
}

type ClickPipeServiceAccountModel struct {
	ServiceAccountFile types.String `tfsdk:"service_account_file"`
}

func (m ClickPipeServiceAccountModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"service_account_file": types.StringType,
		},
	}
}

func (m ClickPipeServiceAccountModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"service_account_file": m.ServiceAccountFile,
	})
}

type ClickPipeBigQuerySettingsModel struct {
	ReplicationMode                types.String `tfsdk:"replication_mode"`
	ReplicationMethod              types.String `tfsdk:"replication_method"`
	SyncIntervalSeconds            types.Int64  `tfsdk:"sync_interval_seconds"`
	SyncCron                       types.String `tfsdk:"sync_cron"`
	QueryCDCPullSyncParallelism    types.Int64  `tfsdk:"query_cdc_pull_sync_parallelism"`
	SyncDelaySeconds               types.Int64  `tfsdk:"sync_delay_seconds"`
	PullWindowSizeSeconds          types.Int64  `tfsdk:"pull_window_size_seconds"`
	AllowNullableColumns           types.Bool   `tfsdk:"allow_nullable_columns"`
	InitialLoadParallelism         types.Int64  `tfsdk:"initial_load_parallelism"`
	SnapshotNumRowsPerPartition    types.Int64  `tfsdk:"snapshot_num_rows_per_partition"`
	SnapshotNumberOfParallelTables types.Int64  `tfsdk:"snapshot_number_of_parallel_tables"`
}

func (m ClickPipeBigQuerySettingsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"replication_mode":                   types.StringType,
			"replication_method":                 types.StringType,
			"sync_interval_seconds":              types.Int64Type,
			"sync_cron":                          types.StringType,
			"query_cdc_pull_sync_parallelism":    types.Int64Type,
			"sync_delay_seconds":                 types.Int64Type,
			"pull_window_size_seconds":           types.Int64Type,
			"allow_nullable_columns":             types.BoolType,
			"initial_load_parallelism":           types.Int64Type,
			"snapshot_num_rows_per_partition":    types.Int64Type,
			"snapshot_number_of_parallel_tables": types.Int64Type,
		},
	}
}

func (m ClickPipeBigQuerySettingsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"replication_mode":                   m.ReplicationMode,
		"replication_method":                 m.ReplicationMethod,
		"sync_interval_seconds":              m.SyncIntervalSeconds,
		"sync_cron":                          m.SyncCron,
		"query_cdc_pull_sync_parallelism":    m.QueryCDCPullSyncParallelism,
		"sync_delay_seconds":                 m.SyncDelaySeconds,
		"pull_window_size_seconds":           m.PullWindowSizeSeconds,
		"allow_nullable_columns":             m.AllowNullableColumns,
		"initial_load_parallelism":           m.InitialLoadParallelism,
		"snapshot_num_rows_per_partition":    m.SnapshotNumRowsPerPartition,
		"snapshot_number_of_parallel_tables": m.SnapshotNumberOfParallelTables,
	})
}

type ClickPipeBigQueryTableMappingModel struct {
	SourceDatasetName   types.String `tfsdk:"source_dataset_name"`
	SourceTable         types.String `tfsdk:"source_table"`
	TargetTable         types.String `tfsdk:"target_table"`
	ExcludedColumns     types.Set    `tfsdk:"excluded_columns"`
	UseCustomSortingKey types.Bool   `tfsdk:"use_custom_sorting_key"`
	SortingKeys         types.List   `tfsdk:"sorting_keys"`
	TableEngine         types.String `tfsdk:"table_engine"`

	QueryCDCWatermarkColumn types.String `tfsdk:"query_cdc_watermark_column"`
	EventsFunction          types.String `tfsdk:"events_function"`
	ResyncVersion           types.Int64  `tfsdk:"resync_version"`
}

func (m ClickPipeBigQueryTableMappingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"source_dataset_name":    types.StringType,
			"source_table":           types.StringType,
			"target_table":           types.StringType,
			"excluded_columns":       types.SetType{ElemType: types.StringType},
			"use_custom_sorting_key": types.BoolType,
			"sorting_keys":           types.ListType{ElemType: types.StringType},
			"table_engine":           types.StringType,

			"query_cdc_watermark_column": types.StringType,
			"events_function":            types.StringType,
			"resync_version":             types.Int64Type,
		},
	}
}

func (m ClickPipeBigQueryTableMappingModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"source_dataset_name":    m.SourceDatasetName,
		"source_table":           m.SourceTable,
		"target_table":           m.TargetTable,
		"excluded_columns":       m.ExcludedColumns,
		"use_custom_sorting_key": m.UseCustomSortingKey,
		"sorting_keys":           m.SortingKeys,
		"table_engine":           m.TableEngine,

		"query_cdc_watermark_column": m.QueryCDCWatermarkColumn,
		"events_function":            m.EventsFunction,
		"resync_version":             m.ResyncVersion,
	})
}

type ClickPipeBigQuerySourceModel struct {
	SnapshotStagingPath types.String `tfsdk:"snapshot_staging_path"`
	Authentication      types.String `tfsdk:"authentication"`
	ProjectID           types.String `tfsdk:"project_id"`
	Settings            types.Object `tfsdk:"settings"`
	TableMappings       types.List   `tfsdk:"table_mappings"`
	Credentials         types.Object `tfsdk:"credentials"`
}

func (m ClickPipeBigQuerySourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"snapshot_staging_path": types.StringType,
			"authentication":        types.StringType,
			"project_id":            types.StringType,
			"settings":              ClickPipeBigQuerySettingsModel{}.ObjectType(),
			"table_mappings":        types.ListType{ElemType: ClickPipeBigQueryTableMappingModel{}.ObjectType()},
			"credentials":           ClickPipeServiceAccountModel{}.ObjectType(),
		},
	}
}

func (m ClickPipeBigQuerySourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"snapshot_staging_path": m.SnapshotStagingPath,
		"authentication":        m.Authentication,
		"project_id":            m.ProjectID,
		"settings":              m.Settings,
		"table_mappings":        m.TableMappings,
		"credentials":           m.Credentials,
	})
}

type ClickPipeMySQLSettingsModel struct {
	SyncIntervalSeconds            types.Int64  `tfsdk:"sync_interval_seconds"`
	PullBatchSize                  types.Int64  `tfsdk:"pull_batch_size"`
	ReplicationMode                types.String `tfsdk:"replication_mode"`
	ReplicationMechanism           types.String `tfsdk:"replication_mechanism"`
	UseCompression                 types.Bool   `tfsdk:"use_compression"`
	AllowNullableColumns           types.Bool   `tfsdk:"allow_nullable_columns"`
	UseJsonNativeFormat            types.Bool   `tfsdk:"use_json_native_format"`
	InitialLoadParallelism         types.Int64  `tfsdk:"initial_load_parallelism"`
	SnapshotNumRowsPerPartition    types.Int64  `tfsdk:"snapshot_num_rows_per_partition"`
	SnapshotNumberOfParallelTables types.Int64  `tfsdk:"snapshot_number_of_parallel_tables"`
	DeleteOnMerge                  types.Bool   `tfsdk:"delete_on_merge"`
}

func (m ClickPipeMySQLSettingsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"sync_interval_seconds":              types.Int64Type,
			"pull_batch_size":                    types.Int64Type,
			"replication_mode":                   types.StringType,
			"replication_mechanism":              types.StringType,
			"use_compression":                    types.BoolType,
			"allow_nullable_columns":             types.BoolType,
			"use_json_native_format":             types.BoolType,
			"initial_load_parallelism":           types.Int64Type,
			"snapshot_num_rows_per_partition":    types.Int64Type,
			"snapshot_number_of_parallel_tables": types.Int64Type,
			"delete_on_merge":                    types.BoolType,
		},
	}
}

func (m ClickPipeMySQLSettingsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"sync_interval_seconds":              m.SyncIntervalSeconds,
		"pull_batch_size":                    m.PullBatchSize,
		"replication_mode":                   m.ReplicationMode,
		"replication_mechanism":              m.ReplicationMechanism,
		"use_compression":                    m.UseCompression,
		"allow_nullable_columns":             m.AllowNullableColumns,
		"use_json_native_format":             m.UseJsonNativeFormat,
		"initial_load_parallelism":           m.InitialLoadParallelism,
		"snapshot_num_rows_per_partition":    m.SnapshotNumRowsPerPartition,
		"snapshot_number_of_parallel_tables": m.SnapshotNumberOfParallelTables,
		"delete_on_merge":                    m.DeleteOnMerge,
	})
}

type ClickPipeMySQLTableMappingModel struct {
	SourceSchemaName    types.String `tfsdk:"source_schema_name"`
	SourceTable         types.String `tfsdk:"source_table"`
	TargetTable         types.String `tfsdk:"target_table"`
	ExcludedColumns     types.Set    `tfsdk:"excluded_columns"`
	UseCustomSortingKey types.Bool   `tfsdk:"use_custom_sorting_key"`
	SortingKeys         types.List   `tfsdk:"sorting_keys"`
	TableEngine         types.String `tfsdk:"table_engine"`
	PartitionKey        types.String `tfsdk:"partition_key"`
	PartitionByExpr     types.String `tfsdk:"partition_by_expr"`
	// ResyncVersion is provider-side only, it is never sent to the API.
	ResyncVersion types.Int64 `tfsdk:"resync_version"`
}

func (m ClickPipeMySQLTableMappingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"source_schema_name":     types.StringType,
			"source_table":           types.StringType,
			"target_table":           types.StringType,
			"excluded_columns":       types.SetType{ElemType: types.StringType},
			"use_custom_sorting_key": types.BoolType,
			"sorting_keys":           types.ListType{ElemType: types.StringType},
			"table_engine":           types.StringType,
			"partition_key":          types.StringType,
			"partition_by_expr":      types.StringType,
			"resync_version":         types.Int64Type,
		},
	}
}

func (m ClickPipeMySQLTableMappingModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"source_schema_name":     m.SourceSchemaName,
		"source_table":           m.SourceTable,
		"target_table":           m.TargetTable,
		"excluded_columns":       m.ExcludedColumns,
		"use_custom_sorting_key": m.UseCustomSortingKey,
		"sorting_keys":           m.SortingKeys,
		"table_engine":           m.TableEngine,
		"partition_key":          m.PartitionKey,
		"partition_by_expr":      m.PartitionByExpr,
		"resync_version":         m.ResyncVersion,
	})
}

// ClickPipeMySQLSourceModel is the Terraform view of api.ClickPipeMySQLSource.
//
// ServerID is a uint32 in the API but is held as Int64 here: the plugin
// framework has no unsigned type and Int32 cannot represent values above
// 2147483647. The schema validator enforces the uint32 range.
type ClickPipeMySQLSourceModel struct {
	Type                 types.String `tfsdk:"type"`
	Host                 types.String `tfsdk:"host"`
	Port                 types.Int64  `tfsdk:"port"`
	Authentication       types.String `tfsdk:"authentication"`
	IAMRole              types.String `tfsdk:"iam_role"`
	TLSHost              types.String `tfsdk:"tls_host"`
	CACertificate        types.String `tfsdk:"ca_certificate"`
	DisableTLS           types.Bool   `tfsdk:"disable_tls"`
	SkipCertVerification types.Bool   `tfsdk:"skip_cert_verification"`
	ServerID             types.Int64  `tfsdk:"server_id"`
	Credentials          types.Object `tfsdk:"credentials"`
	Settings             types.Object `tfsdk:"settings"`
	TableMappings        types.Set    `tfsdk:"table_mappings"`
	SSHKeyResourceID     types.String `tfsdk:"ssh_key_resource_id"`
}

func (m ClickPipeMySQLSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":                   types.StringType,
			"host":                   types.StringType,
			"port":                   types.Int64Type,
			"authentication":         types.StringType,
			"iam_role":               types.StringType,
			"tls_host":               types.StringType,
			"ca_certificate":         types.StringType,
			"disable_tls":            types.BoolType,
			"skip_cert_verification": types.BoolType,
			"server_id":              types.Int64Type,
			"credentials":            ClickPipeSourceCredentialsModel{}.ObjectType(),
			"settings":               ClickPipeMySQLSettingsModel{}.ObjectType(),
			"table_mappings":         types.SetType{ElemType: ClickPipeMySQLTableMappingModel{}.ObjectType()},
			"ssh_key_resource_id":    types.StringType,
		},
	}
}

func (m ClickPipeMySQLSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":                   m.Type,
		"host":                   m.Host,
		"port":                   m.Port,
		"authentication":         m.Authentication,
		"iam_role":               m.IAMRole,
		"tls_host":               m.TLSHost,
		"ca_certificate":         m.CACertificate,
		"disable_tls":            m.DisableTLS,
		"skip_cert_verification": m.SkipCertVerification,
		"server_id":              m.ServerID,
		"credentials":            m.Credentials,
		"settings":               m.Settings,
		"table_mappings":         m.TableMappings,
		"ssh_key_resource_id":    m.SSHKeyResourceID,
	})
}

type ClickPipeMongoDBSettingsModel struct {
	SyncIntervalSeconds            types.Int64  `tfsdk:"sync_interval_seconds"`
	PullBatchSize                  types.Int64  `tfsdk:"pull_batch_size"`
	ReplicationMode                types.String `tfsdk:"replication_mode"`
	InitialLoadParallelism         types.Int64  `tfsdk:"initial_load_parallelism"`
	SnapshotNumRowsPerPartition    types.Int64  `tfsdk:"snapshot_num_rows_per_partition"`
	SnapshotNumberOfParallelTables types.Int64  `tfsdk:"snapshot_number_of_parallel_tables"`
	DeleteOnMerge                  types.Bool   `tfsdk:"delete_on_merge"`
	UseJsonNativeFormat            types.Bool   `tfsdk:"use_json_native_format"`
}

func (m ClickPipeMongoDBSettingsModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"sync_interval_seconds":              types.Int64Type,
			"pull_batch_size":                    types.Int64Type,
			"replication_mode":                   types.StringType,
			"initial_load_parallelism":           types.Int64Type,
			"snapshot_num_rows_per_partition":    types.Int64Type,
			"snapshot_number_of_parallel_tables": types.Int64Type,
			"delete_on_merge":                    types.BoolType,
			"use_json_native_format":             types.BoolType,
		},
	}
}

func (m ClickPipeMongoDBSettingsModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"sync_interval_seconds":              m.SyncIntervalSeconds,
		"pull_batch_size":                    m.PullBatchSize,
		"replication_mode":                   m.ReplicationMode,
		"initial_load_parallelism":           m.InitialLoadParallelism,
		"snapshot_num_rows_per_partition":    m.SnapshotNumRowsPerPartition,
		"snapshot_number_of_parallel_tables": m.SnapshotNumberOfParallelTables,
		"delete_on_merge":                    m.DeleteOnMerge,
		"use_json_native_format":             m.UseJsonNativeFormat,
	})
}

type ClickPipeMongoDBColumnModel struct {
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
}

func (m ClickPipeMongoDBColumnModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"name": types.StringType,
			"type": types.StringType,
		},
	}
}

func (m ClickPipeMongoDBColumnModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"name": m.Name,
		"type": m.Type,
	})
}

// ClickPipeMongoDBStructuredIngestionModel maps to structuredIngestion in the API.
// Its presence on a table mapping enables structured ingestion.
type ClickPipeMongoDBStructuredIngestionModel struct {
	DropUnexpectedValues types.Bool `tfsdk:"drop_unexpected_values"`
	Columns              types.List `tfsdk:"columns"`
	// ReinferColumnsOnResync is only sent to the API: it is not stored, so state keeps the configured value.
	ReinferColumnsOnResync types.Bool   `tfsdk:"reinfer_columns_on_resync"`
	ExcludedColumns        types.Set    `tfsdk:"excluded_columns"`
	SortingKeys            types.List   `tfsdk:"sorting_keys"`
	PartitionByExpr        types.String `tfsdk:"partition_by_expr"`
}

func (m ClickPipeMongoDBStructuredIngestionModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"drop_unexpected_values":    types.BoolType,
			"columns":                   types.ListType{ElemType: ClickPipeMongoDBColumnModel{}.ObjectType()},
			"reinfer_columns_on_resync": types.BoolType,
			"excluded_columns":          types.SetType{ElemType: types.StringType},
			"sorting_keys":              types.ListType{ElemType: types.StringType},
			"partition_by_expr":         types.StringType,
		},
	}
}

func (m ClickPipeMongoDBStructuredIngestionModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"drop_unexpected_values":    m.DropUnexpectedValues,
		"columns":                   m.Columns,
		"reinfer_columns_on_resync": m.ReinferColumnsOnResync,
		"excluded_columns":          m.ExcludedColumns,
		"sorting_keys":              m.SortingKeys,
		"partition_by_expr":         m.PartitionByExpr,
	})
}

type ClickPipeMongoDBTableMappingModel struct {
	SourceDatabaseName types.String `tfsdk:"source_database_name"`
	SourceCollection   types.String `tfsdk:"source_collection"`
	TargetTable        types.String `tfsdk:"target_table"`
	TableEngine        types.String `tfsdk:"table_engine"`
	// PersistDeletedDocuments maps to mongoConfig.persistDeletedDocuments in the API.
	PersistDeletedDocuments types.Bool   `tfsdk:"persist_deleted_documents"`
	StructuredIngestion     types.Object `tfsdk:"structured_ingestion"`
	// ResyncVersion is provider-side only, it is never sent to the API.
	ResyncVersion types.Int64 `tfsdk:"resync_version"`
}

func (m ClickPipeMongoDBTableMappingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"source_database_name":      types.StringType,
			"source_collection":         types.StringType,
			"target_table":              types.StringType,
			"table_engine":              types.StringType,
			"persist_deleted_documents": types.BoolType,
			"structured_ingestion":      ClickPipeMongoDBStructuredIngestionModel{}.ObjectType(),
			"resync_version":            types.Int64Type,
		},
	}
}

func (m ClickPipeMongoDBTableMappingModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"source_database_name":      m.SourceDatabaseName,
		"source_collection":         m.SourceCollection,
		"target_table":              m.TargetTable,
		"table_engine":              m.TableEngine,
		"persist_deleted_documents": m.PersistDeletedDocuments,
		"structured_ingestion":      m.StructuredIngestion,
		"resync_version":            m.ResyncVersion,
	})
}

type ClickPipeMongoDBSourceModel struct {
	URI                  types.String `tfsdk:"uri"`
	ReadPreference       types.String `tfsdk:"read_preference"`
	TLSHost              types.String `tfsdk:"tls_host"`
	CACertificate        types.String `tfsdk:"ca_certificate"`
	DisableTLS           types.Bool   `tfsdk:"disable_tls"`
	SkipCertVerification types.Bool   `tfsdk:"skip_cert_verification"`
	Credentials          types.Object `tfsdk:"credentials"`
	Settings             types.Object `tfsdk:"settings"`
	TableMappings        types.Set    `tfsdk:"table_mappings"`
	SSHKeyResourceID     types.String `tfsdk:"ssh_key_resource_id"`
}

func (m ClickPipeMongoDBSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"uri":                    types.StringType,
			"read_preference":        types.StringType,
			"tls_host":               types.StringType,
			"ca_certificate":         types.StringType,
			"disable_tls":            types.BoolType,
			"skip_cert_verification": types.BoolType,
			"credentials":            ClickPipeSourceCredentialsModel{}.ObjectType(),
			"settings":               ClickPipeMongoDBSettingsModel{}.ObjectType(),
			"table_mappings":         types.SetType{ElemType: ClickPipeMongoDBTableMappingModel{}.ObjectType()},
			"ssh_key_resource_id":    types.StringType,
		},
	}
}

func (m ClickPipeMongoDBSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"uri":                    m.URI,
		"read_preference":        m.ReadPreference,
		"tls_host":               m.TLSHost,
		"ca_certificate":         m.CACertificate,
		"disable_tls":            m.DisableTLS,
		"skip_cert_verification": m.SkipCertVerification,
		"credentials":            m.Credentials,
		"settings":               m.Settings,
		"table_mappings":         m.TableMappings,
		"ssh_key_resource_id":    m.SSHKeyResourceID,
	})
}

type ClickPipeSourceModel struct {
	Kafka         types.Object `tfsdk:"kafka"`
	ObjectStorage types.Object `tfsdk:"object_storage"`
	Kinesis       types.Object `tfsdk:"kinesis"`
	PubSub        types.Object `tfsdk:"pubsub"`
	Postgres      types.Object `tfsdk:"postgres"`
	MySQL         types.Object `tfsdk:"mysql"`
	BigQuery      types.Object `tfsdk:"bigquery"`
	MongoDB       types.Object `tfsdk:"mongodb"`
}

func (m ClickPipeSourceModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"kafka":          ClickPipeKafkaSourceModel{}.ObjectType(),
			"object_storage": ClickPipeObjectStorageSourceModel{}.ObjectType(),
			"kinesis":        ClickPipeKinesisSourceModel{}.ObjectType(),
			"pubsub":         ClickPipePubSubSourceModel{}.ObjectType(),
			"postgres":       ClickPipePostgresSourceModel{}.ObjectType(),
			"mysql":          ClickPipeMySQLSourceModel{}.ObjectType(),
			"bigquery":       ClickPipeBigQuerySourceModel{}.ObjectType(),
			"mongodb":        ClickPipeMongoDBSourceModel{}.ObjectType(),
		},
	}
}

func (m ClickPipeSourceModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"kafka":          m.Kafka,
		"object_storage": m.ObjectStorage,
		"kinesis":        m.Kinesis,
		"pubsub":         m.PubSub,
		"postgres":       m.Postgres,
		"mysql":          m.MySQL,
		"bigquery":       m.BigQuery,
		"mongodb":        m.MongoDB,
	})
}

type ClickPipeDestinationColumnModel struct {
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
}

func (m ClickPipeDestinationColumnModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"name": types.StringType,
			"type": types.StringType,
		},
	}
}

func (m ClickPipeDestinationColumnModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"name": m.Name,
		"type": m.Type,
	})
}

type ClickPipeDestinationTableEngineModel struct {
	Type            types.String `tfsdk:"type"`
	VersionColumnID types.String `tfsdk:"version_column_id"`
	ColumnIDs       types.List   `tfsdk:"column_ids"`
}

func (m ClickPipeDestinationTableEngineModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"type":              types.StringType,
			"version_column_id": types.StringType,
			"column_ids":        types.ListType{ElemType: types.StringType},
		},
	}
}

func (m ClickPipeDestinationTableEngineModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"type":              m.Type,
		"version_column_id": m.VersionColumnID,
		"column_ids":        m.ColumnIDs,
	})
}

type ClickPipeDestinationTableDefinitionModel struct {
	Engine      types.Object `tfsdk:"engine"`
	SortingKey  types.List   `tfsdk:"sorting_key"`
	PartitionBy types.String `tfsdk:"partition_by"`
	PrimaryKey  types.String `tfsdk:"primary_key"`
	TTL         types.String `tfsdk:"ttl"`
}

func (m ClickPipeDestinationTableDefinitionModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"engine":       ClickPipeDestinationTableEngineModel{}.ObjectType(),
			"sorting_key":  types.ListType{ElemType: types.StringType},
			"partition_by": types.StringType,
			"primary_key":  types.StringType,
			"ttl":          types.StringType,
		},
	}
}

func (m ClickPipeDestinationTableDefinitionModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"engine":       m.Engine,
		"sorting_key":  m.SortingKey,
		"partition_by": m.PartitionBy,
		"primary_key":  m.PrimaryKey,
		"ttl":          m.TTL,
	})
}

type ClickPipeDestinationModel struct {
	Database        types.String `tfsdk:"database"`
	Table           types.String `tfsdk:"table"`
	ManagedTable    types.Bool   `tfsdk:"managed_table"`
	TableDefinition types.Object `tfsdk:"table_definition"`
	Columns         types.List   `tfsdk:"columns"`
	Roles           types.List   `tfsdk:"roles"`
}

func (m ClickPipeDestinationModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"database":         types.StringType,
			"table":            types.StringType,
			"managed_table":    types.BoolType,
			"table_definition": ClickPipeDestinationTableDefinitionModel{}.ObjectType(),
			"columns":          types.ListType{ElemType: ClickPipeDestinationColumnModel{}.ObjectType()},
			"roles":            types.ListType{ElemType: types.StringType},
		},
	}
}

func (m ClickPipeDestinationModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"database":         m.Database,
		"table":            m.Table,
		"managed_table":    m.ManagedTable,
		"table_definition": m.TableDefinition,
		"columns":          m.Columns,
		"roles":            m.Roles,
	})
}

type ClickPipeFieldMappingModel struct {
	SourceField      types.String `tfsdk:"source_field"`
	DestinationField types.String `tfsdk:"destination_field"`
}

func (m ClickPipeFieldMappingModel) ObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"source_field":      types.StringType,
			"destination_field": types.StringType,
		},
	}
}

func (m ClickPipeFieldMappingModel) ObjectValue() types.Object {
	return types.ObjectValueMust(m.ObjectType().AttrTypes, map[string]attr.Value{
		"source_field":      m.SourceField,
		"destination_field": m.DestinationField,
	})
}

type ClickPipeResourceModel struct {
	ID            types.String  `tfsdk:"id"`
	ServiceID     types.String  `tfsdk:"service_id"`
	Name          types.String  `tfsdk:"name"`
	Scaling       types.Object  `tfsdk:"scaling"`
	State         types.String  `tfsdk:"state"`
	Stopped       types.Bool    `tfsdk:"stopped"`
	Source        types.Object  `tfsdk:"source"`
	Destination   types.Object  `tfsdk:"destination"`
	FieldMappings types.List    `tfsdk:"field_mappings"`
	Settings      types.Dynamic `tfsdk:"settings"`
	TriggerResync types.Bool    `tfsdk:"trigger_resync"`
}

type ClickPipeCdcInfrastructureModel struct {
	ServiceID            types.String  `tfsdk:"service_id"`
	ReplicaCpuMillicores types.Int64   `tfsdk:"replica_cpu_millicores"`
	ReplicaMemoryGb      types.Float64 `tfsdk:"replica_memory_gb"`
}
