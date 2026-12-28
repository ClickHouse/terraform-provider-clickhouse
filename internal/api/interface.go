package api

import (
	"context"
	"time"
)

type Client interface {
	GetApiKeyID(ctx context.Context, name *string) (*ApiKey, error)
	CreateApiKey(ctx context.Context, req ApiKeyCreateRequest) (*ApiKeyCreateResult, error)
	GetApiKey(ctx context.Context, keyId string) (*ApiKey, error)
	UpdateApiKey(ctx context.Context, keyId string, req ApiKeyUpdateRequest) (*ApiKey, error)
	DeleteApiKey(ctx context.Context, keyId string) error

	GetService(ctx context.Context, serviceId string) (*Service, error)
	GetServiceBase(ctx context.Context, serviceId string) (*Service, error)
	ListServices(ctx context.Context, filters []string) ([]Service, error)
	ListServiceProfiles(ctx context.Context, regionId string, byocId string) ([]ServiceProfile, error)
	CreateByocInfrastructure(ctx context.Context, r ByocInfrastructureCreateRequest) (*ByocInfrastructure, error)
	ValidateByocInfrastructure(ctx context.Context, r ByocInfrastructureValidateRequest) (*ByocInfrastructureValidation, error)
	GetByocInfrastructure(ctx context.Context, byocId string) (*ByocInfrastructureDetails, error)
	UpdateByocInfrastructure(ctx context.Context, byocId string, r ByocInfrastructureUpdateRequest) (*ByocInfrastructure, error)
	DeleteByocInfrastructure(ctx context.Context, byocId string) error
	GetByocInfrastructureTags(ctx context.Context, byocId string) (map[string]string, error)
	GetByocInfrastructurePrivateEndpointConfig(ctx context.Context, byocId string) (*ByocInfrastructurePrivateEndpointConfig, error)
	GetByocInfrastructureCustomerAuthorizedAccess(ctx context.Context, byocId string) (*ByocInfrastructureCustomerAuthorizedAccess, error)
	UpdateByocInfrastructureCustomerAuthorizedAccess(ctx context.Context, byocId string, r ByocInfrastructureCustomerAuthorizedAccessUpdateRequest) (*ByocInfrastructureCustomerAuthorizedAccess, error)
	WaitForByocInfrastructureState(ctx context.Context, byocId string, stateChecker func(string) bool, maxWaitSeconds int) error
	CreateByocInfrastructureEnrollmentToken(ctx context.Context, byocId string, r ByocEnrollmentTokenRequest) (*ByocEnrollmentToken, error)
	GetOrgPrivateEndpointConfig(ctx context.Context, cloudProvider string, region string) (*OrgPrivateEndpointConfig, error)
	CreateService(ctx context.Context, s Service) (*Service, string, error)
	WaitForServiceState(ctx context.Context, serviceId string, stateChecker func(string) bool, maxWaitSeconds int) error
	UpdateService(ctx context.Context, serviceId string, s ServiceUpdate) (*Service, error)
	UpdateReplicaScaling(ctx context.Context, serviceId string, s ReplicaScalingUpdate) (*Service, error)
	GetScheduledScaling(ctx context.Context, serviceId string) (*AutoScalingSchedule, error)
	UpdateScheduledScaling(ctx context.Context, serviceId string, s AutoScalingScheduleUpdate) (*AutoScalingSchedule, error)
	DeleteScheduledScaling(ctx context.Context, serviceId string) error
	GetUpgradeWindow(ctx context.Context, serviceId string) (*UpgradeWindow, error)
	UpdateUpgradeWindow(ctx context.Context, serviceId string, u UpgradeWindowUpdate) (*UpgradeWindow, error)
	DeleteUpgradeWindow(ctx context.Context, serviceId string) error
	GetWarehouse(ctx context.Context, warehouseID string) (*Warehouse, error)
	UpdateWarehouse(ctx context.Context, warehouseID string, u WarehouseUpdate) (*Warehouse, error)
	ListServiceClickhouseSettings(ctx context.Context, serviceId string) (map[string]string, error)
	UpdateServiceClickhouseSettings(ctx context.Context, serviceId string, settings map[string]any, resetSettings []string) (*ServiceClickhouseSettingsUpdateResult, error)
	DeleteServiceClickhouseSetting(ctx context.Context, serviceId string, settingName string) error
	GetServiceClickhouseSettingsSchema(ctx context.Context, serviceId string) ([]ServiceClickhouseSettingSchemaEntry, error)
	GetJWTProvider(ctx context.Context, serviceID, name string) (*JWTProvider, error)
	CreateJWTProvider(ctx context.Context, serviceID string, provider JWTProvider) (*JWTProvider, error)
	UpdateJWTProvider(ctx context.Context, serviceID, name string, update JWTProviderUpdate) (*JWTProvider, error)
	DeleteJWTProvider(ctx context.Context, serviceID, name string) error
	UpdateServicePassword(ctx context.Context, serviceId string, u ServicePasswordUpdate) (*ServicePasswordUpdateResult, error)
	DeleteService(ctx context.Context, serviceId string) (*Service, error)
	GetOrganization(ctx context.Context) (*OrgResult, error)
	UpdateOrganization(ctx context.Context, orgUpdate OrganizationUpdate) (*OrgResult, error)
	GetOrganizationPrivateEndpoints(ctx context.Context) (*[]PrivateEndpoint, error)
	UpdateOrganizationPrivateEndpoints(ctx context.Context, orgUpdate OrganizationUpdate) (*[]PrivateEndpoint, error)
	GetBackupConfiguration(ctx context.Context, serviceId string) (*BackupConfiguration, error)
	UpdateBackupConfiguration(ctx context.Context, serviceId string, b BackupConfiguration) (*BackupConfiguration, error)
	GetSnapshotConfiguration(ctx context.Context, serviceId string) (*SnapshotConfiguration, error)
	UpdateSnapshotConfiguration(ctx context.Context, serviceId string, s SnapshotConfiguration) (*SnapshotConfiguration, error)
	GetReplicaAwareRouting(ctx context.Context, serviceId string) (*ReplicaAwareRouting, error)
	UpdateReplicaAwareRouting(ctx context.Context, serviceId string, routing ReplicaAwareRouting) (*ReplicaAwareRouting, error)
	RotateTDEKey(ctx context.Context, serviceId string, keyId string) error

	CreateUDFUploadSession(ctx context.Context) (*UDFUploadSession, error)
	UploadUDFArchive(ctx context.Context, uploadURL string, archive []byte) error
	CreateUDF(ctx context.Context, request UDFCreateRequest) (*UDF, error)
	GetUDF(ctx context.Context, functionName string) (*UDF, error)
	CreateUDFVersion(ctx context.Context, functionName string, request UDFVersionCreateRequest) (*UDF, error)
	DeleteUDF(ctx context.Context, functionName string) error
	AttachUDF(ctx context.Context, functionName, serviceID string, request UDFAttachRequest) (*UDFAttachment, error)
	GetUDFAttachment(ctx context.Context, functionName, serviceID string) (*UDFAttachment, error)
	DetachUDF(ctx context.Context, functionName, serviceID string) error
	WakeService(ctx context.Context, serviceID string) error

	GetQueryEndpoint(ctx context.Context, serviceID string) (*ServiceQueryEndpoint, error)
	CreateQueryEndpoint(ctx context.Context, serviceID string, endpoint ServiceQueryEndpoint) (*ServiceQueryEndpoint, error)
	DeleteQueryEndpoint(ctx context.Context, serviceID string) error
	GetQueryAPIEndpoint(ctx context.Context, serviceID, endpointID string) (*QueryAPIEndpoint, error)
	CreateQueryAPIEndpoint(ctx context.Context, serviceID string, endpoint QueryAPIEndpointRequest) (*QueryAPIEndpoint, error)
	UpdateQueryAPIEndpoint(ctx context.Context, serviceID, endpointID string, endpoint QueryAPIEndpointRequest) (*QueryAPIEndpoint, error)
	DeleteQueryAPIEndpoint(ctx context.Context, serviceID, endpointID string) error
	GetSavedQuery(ctx context.Context, serviceID, queryID string) (*SavedQuery, error)
	CreateSavedQuery(ctx context.Context, serviceID string, query SavedQueryRequest) (*SavedQuery, error)
	UpdateSavedQuery(ctx context.Context, serviceID, queryID string, query SavedQueryRequest) (*SavedQuery, error)
	DeleteSavedQuery(ctx context.Context, serviceID, queryID string) error

	GetClickPipe(ctx context.Context, serviceId string, clickPipeId string) (*ClickPipe, error)
	GetClickPipesServiceContext(ctx context.Context, serviceId string) (*ClickPipesServiceContext, error)
	WaitForClickPipesGCPWorkloadIdentity(ctx context.Context, serviceId string, maxWait time.Duration) (*ClickPipesGCPWorkloadIdentityContext, error)
	CreateClickPipe(ctx context.Context, serviceId string, clickPipe ClickPipe) (*ClickPipe, error)
	UpdateClickPipe(ctx context.Context, serviceId string, clickPipeId string, request ClickPipeUpdate) (*ClickPipe, error)
	WaitForClickPipeState(ctx context.Context, serviceId string, clickPipeId string, stateChecker func(string) bool, maxWait time.Duration) (*ClickPipe, error)
	ScalingClickPipe(ctx context.Context, serviceId string, clickPipeId string, request ClickPipeScalingRequest) (*ClickPipe, error)
	ChangeClickPipeState(ctx context.Context, serviceId string, clickPipeId string, command string) (*ClickPipe, error)
	DeleteClickPipe(ctx context.Context, serviceId string, clickPipeId string) error
	GetClickPipeSettings(ctx context.Context, serviceId string, clickPipeId string) (map[string]any, error)
	UpdateClickPipeSettings(ctx context.Context, serviceId string, clickPipeId string, settings map[string]any) (map[string]any, error)
	GetClickPipeCdcScaling(ctx context.Context, serviceId string) (*ClickPipeCdcScaling, error)
	UpdateClickPipeCdcScaling(ctx context.Context, serviceId string, request ClickPipeCdcScalingRequest) (*ClickPipeCdcScaling, error)
	WaitForClickPipeCdcScaling(ctx context.Context, serviceId string, expectedCpuMillicores int64, expectedMemoryGb float64, maxElapsedTime time.Duration) (*ClickPipeCdcScaling, error)

	GetReversePrivateEndpointPath(serviceId, reversePrivateEndpointId string) string
	ListReversePrivateEndpoints(ctx context.Context, serviceId string) ([]*ReversePrivateEndpoint, error)
	GetReversePrivateEndpoint(ctx context.Context, serviceId, reversePrivateEndpointId string) (*ReversePrivateEndpoint, error)
	CreateReversePrivateEndpoint(ctx context.Context, serviceId string, request CreateReversePrivateEndpoint) (*ReversePrivateEndpoint, error)
	DeleteReversePrivateEndpoint(ctx context.Context, serviceId, reversePrivateEndpointId string) error
	WaitForReversePrivateEndpointState(ctx context.Context, serviceId string, reversePrivateEndpointId string, stateChecker func(string) bool, maxWaitSeconds uint64) (*ReversePrivateEndpoint, error)

	GetSSHKeyPath(serviceId, sshKeyId string) string
	ListSSHKeys(ctx context.Context, serviceId string) ([]*SSHKey, error)
	GetSSHKey(ctx context.Context, serviceId, sshKeyId string) (*SSHKey, error)
	CreateSSHKey(ctx context.Context, serviceId string, request CreateSSHKey) (*SSHKey, error)
	DeleteSSHKey(ctx context.Context, serviceId, sshKeyId string) error
	ValidateSSHKey(ctx context.Context, serviceId, sshKeyId string) (*SSHKey, error)

	ListMembers(ctx context.Context) ([]Member, error)
	GetMember(ctx context.Context, userID string) (*Member, error)

	ListMemberNotificationSettings(ctx context.Context, userID string) ([]NotificationSetting, error)
	UpdateMemberNotificationSettings(ctx context.Context, userID string, rules []NotificationSettingRule) ([]NotificationSetting, error)
	ListNotificationTypes(ctx context.Context) ([]NotificationType, error)

	ListNotificationDestinations(ctx context.Context, workspace string) ([]NotificationDestination, error)
	CreateNotificationDestination(ctx context.Context, email string) (*NotificationDestination, error)
	DeleteNotificationDestination(ctx context.Context, destinationID string) error
	ListNotificationRouting(ctx context.Context, destinationID string) ([]NotificationRoutingEntry, error)
	UpdateNotificationRouting(ctx context.Context, destinationID string, rules []NotificationSettingRule) ([]NotificationRoutingEntry, error)

	ListRoles(ctx context.Context) ([]RBACRole, error)
	GetRole(ctx context.Context, roleId string) (*RBACRole, error)
	CreateRole(ctx context.Context, req RoleCreateRequest) (*RBACRole, error)
	UpdateRole(ctx context.Context, roleId string, req RoleUpdateRequest) (*RBACRole, error)
	DeleteRole(ctx context.Context, roleId string) error

	GetPostgres(ctx context.Context, postgresId string) (*Postgres, error)
	ListPostgres(ctx context.Context) ([]PostgresListItem, error)
	CreatePostgres(ctx context.Context, body PostgresCreate) (*Postgres, string, error)
	UpdatePostgres(ctx context.Context, postgresId string, body PostgresUpdate) (*Postgres, error)
	DeletePostgres(ctx context.Context, postgresId string) error
	WaitForPostgresState(ctx context.Context, postgresId string, stateChecker func(string) bool, maxWaitSeconds int) error
	WaitForPostgresMatch(ctx context.Context, postgresId string, predicate func(*Postgres) bool, maxWaitSeconds int) error
	RestorePostgres(ctx context.Context, sourceId string, body PostgresRestoreRequest) (*Postgres, error)
	SetPostgresPassword(ctx context.Context, postgresId string, body PostgresPassword) (*PostgresPassword, error)
	CreatePostgresReadReplica(ctx context.Context, sourceId string, body PostgresReadReplicaRequest) (*Postgres, error)
	GetPostgresConfig(ctx context.Context, postgresId string) (*PostgresConfig, error)
	ReplacePostgresConfig(ctx context.Context, postgresId string, body PostgresConfig) (*PostgresConfigUpdateResponse, error)
	GetPostgresCaCertificates(ctx context.Context, postgresId string) ([]byte, error)
	GetPostgresPrivateEndpoint(ctx context.Context, postgresId string) (*PostgresPrivateEndpoint, error)
	CreatePostgresPrivateEndpoint(ctx context.Context, postgresId string) (*PostgresPrivateEndpoint, error)
	UpdatePostgresPrivateEndpoint(ctx context.Context, postgresId string, body PostgresPrivateEndpointUpdate) (*PostgresPrivateEndpoint, error)
	DeletePostgresPrivateEndpoint(ctx context.Context, postgresId string) error
	WaitForPostgresPrivateEndpoint(ctx context.Context, postgresId string, done func(*PostgresPrivateEndpoint) bool, maxWaitSeconds int) error
	ListPostgresJWTProviders(ctx context.Context, postgresID string) ([]PostgresJWTProvider, error)
	GetPostgresJWTProvider(ctx context.Context, postgresID, providerID string) (*PostgresJWTProvider, error)
	CreatePostgresJWTProvider(ctx context.Context, postgresID string, body PostgresJWTProviderCreate) (*PostgresJWTProvider, error)
	UpdatePostgresJWTProvider(ctx context.Context, postgresID, providerID string, body PostgresJWTProviderUpdate) (*PostgresJWTProvider, error)
	DeletePostgresJWTProvider(ctx context.Context, postgresID, providerID string) error
}
