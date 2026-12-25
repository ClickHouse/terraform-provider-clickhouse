package api

import (
	"time"

	"k8s.io/apimachinery/pkg/api/resource"
)

type ClickPipeScaling struct {
	Replicas             *int64      `json:"replicas,omitempty"`
	ReplicaCpuMillicores interface{} `json:"replicaCpuMillicores,omitempty"`
	ReplicaMemoryGb      interface{} `json:"replicaMemoryGb,omitempty"`
}

// This accounts for both the string from kubernetes and the int input
func (s *ClickPipeScaling) GetCpuMillicores() *int64 {
	if s.ReplicaCpuMillicores == nil {
		return nil
	}
	switch v := s.ReplicaCpuMillicores.(type) {
	case string:
		// Parse using Kubernetes resource.Quantity
		quantity, err := resource.ParseQuantity(v)
		if err != nil {
			return nil
		}
		val := quantity.MilliValue()
		return &val
	case float64:
		val := int64(v)
		return &val
	default:
	}
	return nil
}

// This accounts for both the string from kubernetes and the float input
func (s *ClickPipeScaling) GetMemoryGb() *float64 {
	if s.ReplicaMemoryGb == nil {
		return nil
	}
	switch v := s.ReplicaMemoryGb.(type) {
	case string:
		// Parse using Kubernetes resource.Quantity
		quantity, err := resource.ParseQuantity(v)
		if err != nil {
			return nil
		}
		// Convert to bytes, then to GB (1 GiB = 1073741824 bytes)
		bytes := quantity.Value()
		gb := float64(bytes) / 1073741824.0 // Convert bytes to GiB
		return &gb
	case float64:
		return &v
	default:
	}
	return nil
}

type ClickPipeSourceCredentials struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type ClickPipeSourceAccessKey struct {
	AccessKeyID string `json:"accessKeyId,omitempty"`
	SecretKey   string `json:"secretKey,omitempty"`
}

// ClickPipesGCPWorkloadIdentityContext describes the tenant identity used to access customer GCP sources.
type ClickPipesGCPWorkloadIdentityContext struct {
	Supported bool    `json:"supported"`
	Ready     *bool   `json:"ready,omitempty"`
	Principal *string `json:"principal,omitempty"`
}

// ClickPipesServiceContext describes service-level ClickPipes capabilities.
type ClickPipesServiceContext struct {
	GCPWorkloadIdentity ClickPipesGCPWorkloadIdentityContext `json:"gcpWorkloadIdentity"`
}

type ClickPipeKafkaSourceCredentials struct {
	*ClickPipeSourceCredentials
	*ClickPipeSourceAccessKey

	ConnectionString *string `json:"connectionString,omitempty"`

	// MutualTLS credentials
	Certificate *string `json:"certificate,omitempty"`
	PrivateKey  *string `json:"privateKey,omitempty"`
}

type ClickPipeKafkaOffset struct {
	Strategy  string  `json:"strategy"`
	Timestamp *string `json:"timestamp,omitempty"`
}

// ClickPipeKafkaSchemaRegistry is the schema registry of a Kafka source: either a Confluent-compatible
// registry (URL, Authentication, Credentials) or an AWS Glue registry (the Glue fields), selected by Type.
// The API omits Type for Confluent registries, so an empty Type means Confluent.
type ClickPipeKafkaSchemaRegistry struct {
	Type             string                      `json:"type,omitempty"`
	URL              string                      `json:"url,omitempty"`
	Authentication   string                      `json:"authentication,omitempty"`
	Credentials      *ClickPipeSourceCredentials `json:"credentials,omitempty"`
	GlueRegion       string                      `json:"glueRegion,omitempty"`
	GlueRegistryName string                      `json:"glueRegistryName,omitempty"`
	GlueRoleArn      *string                     `json:"glueRoleArn,omitempty"`
}

type ClickPipeKafkaSource struct {
	Type   string `json:"type,omitempty"`
	Format string `json:"format,omitempty"`
	// ProtobufSchema contains the base64-encoded schema used when no schema registry is configured.
	ProtobufSchema *string `json:"protobufSchema,omitempty"`

	Brokers string `json:"brokers,omitempty"`
	Topics  string `json:"topics,omitempty"`

	ConsumerGroup *string `json:"consumerGroup,omitempty"`

	Offset *ClickPipeKafkaOffset `json:"offset,omitempty"`

	SchemaRegistry *ClickPipeKafkaSchemaRegistry `json:"schemaRegistry,omitempty"`

	Authentication string                           `json:"authentication,omitempty"`
	Credentials    *ClickPipeKafkaSourceCredentials `json:"credentials,omitempty"`
	IAMRole        *string                          `json:"iamRole,omitempty"`
	CACertificate  *string                          `json:"caCertificate,omitempty"`

	ReversePrivateEndpointIDs []string `json:"reversePrivateEndpointIds,omitempty"`

	ExactlyOnce   *bool   `json:"exactlyOnce,omitempty"`
	TombstoneMode *string `json:"tombstoneMode,omitempty"`

	SSHKeyResourceID *string `json:"sshKeyResourceId,omitempty"`
}

type ClickPipeObjectStorageSource struct {
	Type   string `json:"type"`
	Format string `json:"format"`

	URL            string  `json:"url,omitempty"`
	Delimiter      *string `json:"delimiter,omitempty"`
	Compression    *string `json:"compression,omitempty"`
	SkipFirstLines *int64  `json:"skipFirstLines,omitempty"`

	IsContinuous    bool    `json:"isContinuous"`
	QueueURL        *string `json:"queueUrl,omitempty"`
	SkipInitialLoad *bool   `json:"skipInitialLoad,omitempty"`
	StartAfter      *string `json:"startAfter,omitempty"`

	Authentication *string                   `json:"authentication,omitempty"`
	AccessKey      *ClickPipeSourceAccessKey `json:"accessKey,omitempty"`
	IAMRole        *string                   `json:"iamRole,omitempty"`

	// GCS specific fields
	ServiceAccountKey *string `json:"serviceAccountKey,omitempty"`

	// Azure Blob Storage specific fields
	ConnectionString   *string `json:"connectionString,omitempty"`
	Path               *string `json:"path,omitempty"`
	AzureContainerName *string `json:"azureContainerName,omitempty"`
}

// ClickPipeKinesisSchemaRegistry is the AWS Glue schema registry of a Kinesis source. Glue authenticates
// with the source's IAM identity, or with GlueRoleArn when set, so it carries no credentials.
type ClickPipeKinesisSchemaRegistry struct {
	Type             string  `json:"type"`
	GlueRegion       string  `json:"glueRegion"`
	GlueRegistryName string  `json:"glueRegistryName"`
	GlueRoleArn      *string `json:"glueRoleArn,omitempty"`
}

type ClickPipeKinesisSource struct {
	Format string `json:"format"`
	// ProtobufSchema contains the base64-encoded schema used when no schema registry is configured.
	ProtobufSchema *string `json:"protobufSchema,omitempty"`
	// SchemaRegistry is required for AvroConfluent and replaces ProtobufSchema for Protobuf.
	SchemaRegistry *ClickPipeKinesisSchemaRegistry `json:"schemaRegistry,omitempty"`

	StreamName string `json:"streamName"`
	Region     string `json:"region"`

	IteratorType string `json:"iteratorType"`
	// Timestamp is the Unix time in seconds to start reading from. It is a JSON number,
	// unlike the Kafka offset timestamp, which is a formatted string.
	Timestamp *int64 `json:"timestamp,omitempty"`

	UseEnhancedFanOut bool `json:"useEnhancedFanOut,omitempty"`

	Authentication string                    `json:"authentication"`
	AccessKey      *ClickPipeSourceAccessKey `json:"accessKey,omitempty"`
	IAMRole        *string                   `json:"iamRole,omitempty"`
}

type ClickPipePubSubSource struct {
	// format, projectId, topic and seekType are required on POST. They are immutable,
	// like seekTimestamp, filter, enableOrdering and exactlyOnce, so PATCH must omit
	// them: the API rejects them even when unchanged.
	Format         string `json:"format,omitempty"`
	ProjectID      string `json:"projectId,omitempty"`
	Topic          string `json:"topic,omitempty"`
	Authentication string `json:"authentication"`

	SeekType      string  `json:"seekType,omitempty"`
	SeekTimestamp *string `json:"seekTimestamp,omitempty"`

	Filter         *string `json:"filter,omitempty"`
	EnableOrdering *bool   `json:"enableOrdering,omitempty"`
	AckDeadline    *int64  `json:"ackDeadline,omitempty"`
	ExactlyOnce    *bool   `json:"exactlyOnce,omitempty"`

	// Write-only; never returned by GET. Required on POST, optional on PATCH.
	ServiceAccountKey *ClickPipeServiceAccount `json:"serviceAccountKey,omitempty"`
}

type ClickPipePostgresSource struct {
	Type                  string                          `json:"type,omitempty"`
	Host                  string                          `json:"host,omitempty"`
	Port                  int                             `json:"port,omitempty"`
	Database              string                          `json:"database,omitempty"`
	Authentication        *string                         `json:"authentication,omitempty"`
	IAMRole               *string                         `json:"iamRole,omitempty"`
	TLSHost               *string                         `json:"tlsHost,omitempty"`
	CACertificate         *string                         `json:"caCertificate,omitempty"`
	DisableTLS            *bool                           `json:"disableTls,omitempty"`
	SkipCertVerification  *bool                           `json:"skipCertVerification,omitempty"`
	Credentials           *ClickPipeSourceCredentials     `json:"credentials,omitempty"`
	Settings              *ClickPipePostgresSettings      `json:"settings,omitempty"`
	Mappings              []ClickPipePostgresTableMapping `json:"tableMappings,omitempty"`
	TableMappingsToRemove []ClickPipePostgresTableMapping `json:"tableMappingsToRemove,omitempty"`
	TableMappingsToAdd    []ClickPipePostgresTableMapping `json:"tableMappingsToAdd,omitempty"`
	TableMappingsToResync []ClickPipePostgresTableMapping `json:"tableMappingsToResync,omitempty"`
	SSHKeyResourceID      *string                         `json:"sshKeyResourceId,omitempty"`
}

type ClickPipePostgresSettings struct {
	SyncIntervalSeconds            *int    `json:"syncIntervalSeconds,omitempty"`
	PullBatchSize                  *int    `json:"pullBatchSize,omitempty"`
	PublicationName                *string `json:"publicationName,omitempty"`
	ReplicationMode                string  `json:"replicationMode,omitempty"`
	ReplicationSlotName            *string `json:"replicationSlotName,omitempty"`
	AllowNullableColumns           *bool   `json:"allowNullableColumns,omitempty"`
	UseJsonNativeFormat            *bool   `json:"useJsonNativeFormat,omitempty"`
	InitialLoadParallelism         *int    `json:"initialLoadParallelism,omitempty"`
	SnapshotNumRowsPerPartition    *int    `json:"snapshotNumRowsPerPartition,omitempty"`
	SnapshotNumberOfParallelTables *int    `json:"snapshotNumberOfParallelTables,omitempty"`
	EnableFailoverSlots            *bool   `json:"enableFailoverSlots,omitempty"`
	DeleteOnMerge                  *bool   `json:"deleteOnMerge,omitempty"`
}

type ClickPipePostgresTableMapping struct {
	SourceSchemaName    string   `json:"sourceSchemaName"`
	SourceTable         string   `json:"sourceTable"`
	TargetTable         string   `json:"targetTable"`
	ExcludedColumns     []string `json:"excludedColumns,omitempty"`
	UseCustomSortingKey *bool    `json:"useCustomSortingKey,omitempty"`
	SortingKeys         []string `json:"sortingKeys,omitempty"`
	TableEngine         *string  `json:"tableEngine,omitempty"`
	PartitionKey        *string  `json:"partitionKey,omitempty"`
	PartitionByExpr     *string  `json:"partitionByExpr,omitempty"`
}

type ClickPipeMySQLSource struct {
	Type                  string                       `json:"type,omitempty"`
	Host                  string                       `json:"host,omitempty"`
	Port                  int                          `json:"port,omitempty"`
	Authentication        *string                      `json:"authentication,omitempty"`
	IAMRole               *string                      `json:"iamRole,omitempty"`
	TLSHost               *string                      `json:"tlsHost,omitempty"`
	CACertificate         *string                      `json:"caCertificate,omitempty"`
	DisableTLS            *bool                        `json:"disableTls,omitempty"`
	SkipCertVerification  *bool                        `json:"skipCertVerification,omitempty"`
	ServerID              *uint32                      `json:"serverId,omitempty"`
	Credentials           *ClickPipeSourceCredentials  `json:"credentials,omitempty"`
	Settings              *ClickPipeMySQLSettings      `json:"settings,omitempty"`
	Mappings              []ClickPipeMySQLTableMapping `json:"tableMappings,omitempty"`
	TableMappingsToRemove []ClickPipeMySQLTableMapping `json:"tableMappingsToRemove,omitempty"`
	TableMappingsToAdd    []ClickPipeMySQLTableMapping `json:"tableMappingsToAdd,omitempty"`
	TableMappingsToResync []ClickPipeMySQLTableMapping `json:"tableMappingsToResync,omitempty"`
	SSHKeyResourceID      *string                      `json:"sshKeyResourceId,omitempty"`
}

type ClickPipeMySQLSettings struct {
	SyncIntervalSeconds            *int    `json:"syncIntervalSeconds,omitempty"`
	PullBatchSize                  *int    `json:"pullBatchSize,omitempty"`
	ReplicationMode                string  `json:"replicationMode,omitempty"`
	ReplicationMechanism           *string `json:"replicationMechanism,omitempty"`
	UseCompression                 *bool   `json:"useCompression,omitempty"`
	AllowNullableColumns           *bool   `json:"allowNullableColumns,omitempty"`
	UseJsonNativeFormat            *bool   `json:"useJsonNativeFormat,omitempty"`
	InitialLoadParallelism         *int    `json:"initialLoadParallelism,omitempty"`
	SnapshotNumRowsPerPartition    *int    `json:"snapshotNumRowsPerPartition,omitempty"`
	SnapshotNumberOfParallelTables *int    `json:"snapshotNumberOfParallelTables,omitempty"`
	DeleteOnMerge                  *bool   `json:"deleteOnMerge,omitempty"`
}

type ClickPipeMySQLTableMapping struct {
	SourceSchemaName    string   `json:"sourceSchemaName"`
	SourceTable         string   `json:"sourceTable"`
	TargetTable         string   `json:"targetTable"`
	ExcludedColumns     []string `json:"excludedColumns,omitempty"`
	UseCustomSortingKey *bool    `json:"useCustomSortingKey,omitempty"`
	SortingKeys         []string `json:"sortingKeys,omitempty"`
	TableEngine         *string  `json:"tableEngine,omitempty"`
	PartitionKey        *string  `json:"partitionKey,omitempty"`
	PartitionByExpr     *string  `json:"partitionByExpr,omitempty"`
}

type ClickPipeMongoDBSettings struct {
	SyncIntervalSeconds            *int   `json:"syncIntervalSeconds,omitempty"`
	PullBatchSize                  *int   `json:"pullBatchSize,omitempty"`
	ReplicationMode                string `json:"replicationMode,omitempty"`
	InitialLoadParallelism         *int   `json:"initialLoadParallelism,omitempty"`
	SnapshotNumRowsPerPartition    *int   `json:"snapshotNumRowsPerPartition,omitempty"`
	SnapshotNumberOfParallelTables *int   `json:"snapshotNumberOfParallelTables,omitempty"`
	DeleteOnMerge                  *bool  `json:"deleteOnMerge,omitempty"`
	UseJsonNativeFormat            *bool  `json:"useJsonNativeFormat,omitempty"`
}

type ClickPipeMongoDBColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ClickPipeMongoDBStructuredIngestion replicates a collection into typed columns
// instead of a single JSON document column. When Columns is nil the API infers
// them from a sample of an added collection. A resynced collection is only
// inferred again with ReinferColumns, which cannot be set together with Columns.
// Automatic inference is not currently available for pipes using an SSH key
// resource.
type ClickPipeMongoDBStructuredIngestion struct {
	Enabled              bool                     `json:"enabled"`
	DropUnexpectedValues *bool                    `json:"dropUnexpectedValues,omitempty"`
	Columns              []ClickPipeMongoDBColumn `json:"columns,omitempty"`
	ReinferColumns       *bool                    `json:"reinferColumns,omitempty"`
	ExcludedColumns      []string                 `json:"excludedColumns,omitempty"`
	SortingKeys          []string                 `json:"sortingKeys,omitempty"`
	PartitionByExpr      *string                  `json:"partitionByExpr,omitempty"`
}

// ClickPipeMongoDBTableConfig holds the MongoDB specific settings of a collection.
type ClickPipeMongoDBTableConfig struct {
	PersistDeletedDocuments *bool `json:"persistDeletedDocuments,omitempty"`
}

type ClickPipeMongoDBTableMapping struct {
	SourceDatabaseName  string                               `json:"sourceDatabaseName"`
	SourceCollection    string                               `json:"sourceCollection"`
	TargetTable         string                               `json:"targetTable"`
	TableEngine         *string                              `json:"tableEngine,omitempty"`
	StructuredIngestion *ClickPipeMongoDBStructuredIngestion `json:"structuredIngestion,omitempty"`
	MongoConfig         *ClickPipeMongoDBTableConfig         `json:"mongoConfig,omitempty"`
}

type ClickPipeMongoDBSource struct {
	URI                   string                         `json:"uri,omitempty"`
	ReadPreference        string                         `json:"readPreference,omitempty"`
	TLSHost               *string                        `json:"tlsHost,omitempty"`
	DisableTLS            *bool                          `json:"disableTls,omitempty"`
	SkipCertVerification  *bool                          `json:"skipCertVerification,omitempty"`
	CACertificate         *string                        `json:"caCertificate,omitempty"`
	Credentials           *ClickPipeSourceCredentials    `json:"credentials,omitempty"`
	Settings              *ClickPipeMongoDBSettings      `json:"settings,omitempty"`
	Mappings              []ClickPipeMongoDBTableMapping `json:"tableMappings,omitempty"`
	TableMappingsToRemove []ClickPipeMongoDBTableMapping `json:"tableMappingsToRemove,omitempty"`
	TableMappingsToAdd    []ClickPipeMongoDBTableMapping `json:"tableMappingsToAdd,omitempty"`
	TableMappingsToResync []ClickPipeMongoDBTableMapping `json:"tableMappingsToResync,omitempty"`
	SSHKeyResourceID      *string                        `json:"sshKeyResourceId,omitempty"`
}

type ClickPipeServiceAccount struct {
	ServiceAccountFile string `json:"serviceAccountFile,omitempty"`
}

type ClickPipeBigQuerySettings struct {
	ReplicationMode                string  `json:"replicationMode,omitempty"`
	ReplicationMethod              *string `json:"replicationMethod,omitempty"`
	SyncIntervalSeconds            *int    `json:"syncIntervalSeconds,omitempty"`
	SyncCron                       *string `json:"syncCron,omitempty"`
	QueryCDCPullSyncParallelism    *int    `json:"queryCdcPullSyncParallelism,omitempty"`
	SyncDelaySeconds               *int    `json:"syncDelaySeconds,omitempty"`
	PullWindowSizeSeconds          *int    `json:"pullWindowSizeSeconds,omitempty"`
	AllowNullableColumns           *bool   `json:"allowNullableColumns,omitempty"`
	InitialLoadParallelism         *int    `json:"initialLoadParallelism,omitempty"`
	SnapshotNumRowsPerPartition    *int    `json:"snapshotNumRowsPerPartition,omitempty"`
	SnapshotNumberOfParallelTables *int    `json:"snapshotNumberOfParallelTables,omitempty"`
}

type ClickPipeBigQueryTableMapping struct {
	SourceDatasetName   string   `json:"sourceDatasetName"`
	SourceTable         string   `json:"sourceTable"`
	TargetTable         string   `json:"targetTable"`
	ExcludedColumns     []string `json:"excludedColumns,omitempty"`
	UseCustomSortingKey *bool    `json:"useCustomSortingKey,omitempty"`
	SortingKeys         []string `json:"sortingKeys,omitempty"`
	TableEngine         *string  `json:"tableEngine,omitempty"`

	QueryCDCWatermarkColumn *string `json:"queryCdcWatermarkColumn,omitempty"`
	EventsFunction          *string `json:"eventsFunction,omitempty"`
}

// ClickPipeBigQueryTableRef identifies a source table: a removal sends nothing else.
type ClickPipeBigQueryTableRef struct {
	SourceDatasetName string `json:"sourceDatasetName"`
	SourceTable       string `json:"sourceTable"`
}

// ClickPipeBigQuerySource is the BigQuery source of a create request and of a
// read. A PATCH only sends Settings, with the CDC settings to change, and the
// table mapping deltas.
type ClickPipeBigQuerySource struct {
	SnapshotStagingPath   string                          `json:"snapshotStagingPath,omitempty"`
	Authentication        string                          `json:"authentication,omitempty"`
	ProjectID             *string                         `json:"projectId,omitempty"`
	Settings              ClickPipeBigQuerySettings       `json:"settings,omitzero"`
	Mappings              []ClickPipeBigQueryTableMapping `json:"tableMappings,omitempty"`
	TableMappingsToRemove []ClickPipeBigQueryTableRef     `json:"tableMappingsToRemove,omitempty"`
	TableMappingsToAdd    []ClickPipeBigQueryTableMapping `json:"tableMappingsToAdd,omitempty"`
	TableMappingsToResync []ClickPipeBigQueryTableMapping `json:"tableMappingsToResync,omitempty"`
	Credentials           *ClickPipeServiceAccount        `json:"credentials,omitempty"`
}

type ClickPipeSource struct {
	Kafka           *ClickPipeKafkaSource         `json:"kafka,omitempty"`
	ObjectStorage   *ClickPipeObjectStorageSource `json:"objectStorage,omitempty"`
	Kinesis         *ClickPipeKinesisSource       `json:"kinesis,omitempty"`
	PubSub          *ClickPipePubSubSource        `json:"pubsub,omitempty"`
	Postgres        *ClickPipePostgresSource      `json:"postgres,omitempty"`
	MySQL           *ClickPipeMySQLSource         `json:"mysql,omitempty"`
	BigQuery        *ClickPipeBigQuerySource      `json:"bigquery,omitempty"`
	MongoDB         *ClickPipeMongoDBSource       `json:"mongodb,omitempty"`
	ValidateSamples bool                          `json:"validateSamples,omitempty"`
}

type ClickPipeDestinationColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type ClickPipeDestinationTableEngine struct {
	Type            string   `json:"type"`
	VersionColumnID *string  `json:"versionColumnId,omitempty"`
	ColumnIDs       []string `json:"columnIds,omitempty"`
}

type ClickPipeDestinationTableDefinition struct {
	Engine      ClickPipeDestinationTableEngine `json:"engine"`
	SortingKey  []string                        `json:"sortingKey"`
	PartitionBy *string                         `json:"partitionBy,omitempty"`
	PrimaryKey  *string                         `json:"primaryKey,omitempty"`
	TTL         *string                         `json:"ttl,omitempty"`
}

type ClickPipeDestination struct {
	Database        string                               `json:"database"`
	Table           *string                              `json:"table,omitempty"`
	ManagedTable    *bool                                `json:"managedTable,omitempty"`
	TableDefinition *ClickPipeDestinationTableDefinition `json:"tableDefinition,omitempty"`
	Columns         []ClickPipeDestinationColumn         `json:"columns,omitempty"`
	Roles           []string                             `json:"roles,omitempty"`
}

type ClickPipeDestinationUpdate struct {
	Columns []ClickPipeDestinationColumn `json:"columns"`
}

type ClickPipeFieldMapping struct {
	SourceField      string `json:"sourceField"`
	DestinationField string `json:"destinationField"`
}

type ClickPipe struct {
	ID            string                  `json:"id,omitempty"`
	Name          string                  `json:"name"`
	Scaling       *ClickPipeScaling       `json:"scaling,omitempty"`
	State         string                  `json:"state,omitempty"`
	Source        ClickPipeSource         `json:"source"`
	Destination   ClickPipeDestination    `json:"destination"`
	FieldMappings []ClickPipeFieldMapping `json:"fieldMappings,omitempty"`
	Settings      map[string]any          `json:"settings,omitempty"`
	CreatedAt     *time.Time              `json:"createdAt,omitempty"`
	UpdatedAt     *time.Time              `json:"updatedAt,omitempty"`
	// StartPaused is a create-only option; the API reports the live state in State.
	StartPaused bool `json:"startPaused,omitempty"`
}

type ClickPipeUpdate struct {
	Name          *string                     `json:"name,omitempty"`
	Source        *ClickPipeSource            `json:"source,omitempty"`
	Destination   *ClickPipeDestinationUpdate `json:"destination,omitempty"`
	FieldMappings []ClickPipeFieldMapping     `json:"fieldMappings,omitempty"`
	Settings      map[string]any              `json:"settings,omitempty"`
}
