package resource

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/test"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestServiceResource_syncServiceState(t *testing.T) {
	ctx := context.Background()
	state := getInitialState()

	tests := []struct {
		name            string
		state           models.ServiceResourceModel
		response        *api.Service
		responseErr     error
		desiredState    models.ServiceResourceModel
		updateTimestamp bool
		wantErr         bool
	}{
		{
			name:  "Updates name field in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Name = "newname"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Name = types.StringValue("newname")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update Endpoints field with mysql disabled",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Endpoints = []api.Endpoint{
					{
						Protocol: "nativesecure",
						Host:     "a.b.c.d",
						Port:     1234,
					},
					{
						Protocol: "https",
						Host:     "e.f.g.h",
						Port:     5678,
					},
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Endpoints = models.Endpoints{
					NativeSecure: models.Endpoint{
						Host: types.StringValue("a.b.c.d"),
						Port: types.Int32Value(1234),
					}.ObjectValue(),
					HTTPS: models.Endpoint{
						Host: types.StringValue("e.f.g.h"),
						Port: types.Int32Value(5678),
					}.ObjectValue(),
					MySQL: models.OptionalEndpoint{
						Enabled: types.BoolValue(false),
						Host:    types.StringNull(),
						Port:    types.Int32Null(),
					}.ObjectValue(),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update Endpoints field with mysql enabled",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Endpoints = []api.Endpoint{
					{
						Protocol: "nativesecure",
						Host:     "a.b.c.d",
						Port:     1234,
					},
					{
						Protocol: "https",
						Host:     "e.f.g.h",
						Port:     5678,
					},
					{
						Protocol: "mysql",
						Host:     "i.j.k.l",
						Port:     9012,
					},
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Endpoints = models.Endpoints{
					NativeSecure: models.Endpoint{
						Host: types.StringValue("a.b.c.d"),
						Port: types.Int32Value(1234),
					}.ObjectValue(),
					HTTPS: models.Endpoint{
						Host: types.StringValue("e.f.g.h"),
						Port: types.Int32Value(5678),
					}.ObjectValue(),
					MySQL: models.OptionalEndpoint{
						Enabled: types.BoolValue(true),
						Host:    types.StringValue("i.j.k.l"),
						Port:    types.Int32Value(9012),
					}.ObjectValue(),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates provider field in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Provider = "newprovider"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.CloudProvider = types.StringValue("newprovider")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates region field in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Region = "newregion"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Region = types.StringValue("newregion")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates tier field in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = "newtier"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue("newtier")
				src.AutoscalingMode = types.StringNull()
				src.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates profile field in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				profile := "v1-standard-byoc-4"
				src.Profile = &profile
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Profile = types.StringValue("v1-standard-byoc-4")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Set IdleScaling field to true",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IdleScaling = true
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.IdleScaling = types.BoolValue(true)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Set IdleScaling field to false",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IdleScaling = false
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.IdleScaling = types.BoolValue(false)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update IPAccessList field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IpAccessList = []api.IpAccess{
					{
						Source:      "0.0.0.0/0",
						Description: "whitelist",
					},
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				ipAccessList := []attr.Value{
					models.IPAccessList{Source: types.StringValue("0.0.0.0/0"), Description: types.StringValue("whitelist")}.ObjectValue(),
				}

				src.IpAccessList, _ = types.ListValue(models.IPAccessList{}.ObjectType(), ipAccessList)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates MinReplicaMemoryGb field when in production tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				minReplicaMemory := 10
				src.MinReplicaMemoryGb = &minReplicaMemory
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
				src.MinReplicaMemoryGb = types.Int64Value(10)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Does not update MinTotalMemoryGb field when in development tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierDevelopment
				minReplicaMemory := 10
				src.MinReplicaMemoryGb = &minReplicaMemory
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierDevelopment)
				src.AutoscalingMode = types.StringNull()
				src.MinReplicaMemoryGb = types.Int64{}
				src.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates MaxReplicaMemoryGb field when in production tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				maxReplicaMemory := 10
				src.MaxReplicaMemoryGb = &maxReplicaMemory
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
				src.MaxReplicaMemoryGb = types.Int64Value(10)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Does not update MaxReplicaMemoryGb field when in development tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierDevelopment
				maxReplicaMemory := 10
				src.MaxReplicaMemoryGb = &maxReplicaMemory
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierDevelopment)
				src.AutoscalingMode = types.StringNull()
				src.MaxTotalMemoryGb = types.Int64{}
				src.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Updates NumReplicas field when in production tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				replicas := 3
				src.NumReplicas = &replicas
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
				src.NumReplicas = types.Int64Value(3)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Reflects the horizontal autoscaling mode the API returns in production tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				minReplicas := 2
				maxReplicas := 6
				replicaMemoryGb := 16
				src.AutoscalingMode = api.AutoscalingModeHorizontal
				src.MinReplicas = &minReplicas
				src.MaxReplicas = &maxReplicas
				src.MinReplicaMemoryGb = &replicaMemoryGb
				src.MaxReplicaMemoryGb = &replicaMemoryGb
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
				src.MinReplicas = types.Int64Value(2)
				src.MaxReplicas = types.Int64Value(6)
				src.MinReplicaMemoryGb = types.Int64Value(16)
				src.MaxReplicaMemoryGb = types.Int64Value(16)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Horizontal read that echoes a concrete num_replicas nulls it (matches the plan's off-mode nulling)",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				minReplicas := 2
				maxReplicas := 6
				numReplicas := 4
				replicaMemoryGb := 16
				src.AutoscalingMode = api.AutoscalingModeHorizontal
				src.MinReplicas = &minReplicas
				src.MaxReplicas = &maxReplicas
				// A horizontal service whose read echoes the live count in num_replicas: ModifyPlan force-nulls
				// num_replicas for horizontal, so the read must null it too or the apply is inconsistent.
				src.NumReplicas = &numReplicas
				src.MinReplicaMemoryGb = &replicaMemoryGb
				src.MaxReplicaMemoryGb = &replicaMemoryGb
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
				src.MinReplicas = types.Int64Value(2)
				src.MaxReplicas = types.Int64Value(6)
				src.NumReplicas = types.Int64Null()
				src.MinReplicaMemoryGb = types.Int64Value(16)
				src.MaxReplicaMemoryGb = types.Int64Value(16)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Derives horizontal from a distinct replica band when the API omits the mode",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				minReplicas := 2
				maxReplicas := 6
				replicaMemoryGb := 16
				// autoscalingMode intentionally left empty — a response from an API predating the explicit
				// field falls back to deriving horizontal from a distinct (min != max) band.
				src.MinReplicas = &minReplicas
				src.MaxReplicas = &maxReplicas
				src.MinReplicaMemoryGb = &replicaMemoryGb
				src.MaxReplicaMemoryGb = &replicaMemoryGb
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
				src.MinReplicas = types.Int64Value(2)
				src.MaxReplicas = types.Int64Value(6)
				src.MinReplicaMemoryGb = types.Int64Value(16)
				src.MaxReplicaMemoryGb = types.Int64Value(16)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Falls back to vertical when the API response has a partial band (min only, no mode)",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierProduction
				minReplicas := 3
				replicaMemoryGb := 16
				// Only MinReplicas set (no MaxReplicas, no mode): the min != max horizontal fallback needs BOTH
				// bounds, so a partial band resolves vertical. The off-mode nulling then clears the whole band
				// (a vertical service's count is num_replicas), so a lopsided min-only band never reaches state.
				src.MinReplicas = &minReplicas
				src.MinReplicaMemoryGb = &replicaMemoryGb
				src.MaxReplicaMemoryGb = &replicaMemoryGb
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierProduction)
				src.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
				src.MinReplicas = types.Int64Null()
				src.MaxReplicas = types.Int64Null()
				src.MinReplicaMemoryGb = types.Int64Value(16)
				src.MaxReplicaMemoryGb = types.Int64Value(16)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Does not update NumReplicas field when in development tier",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tier = api.TierDevelopment
				replicas := 3
				src.NumReplicas = &replicas
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tier = types.StringValue(api.TierDevelopment)
				src.AutoscalingMode = types.StringNull()
				src.NumReplicas = types.Int64{}
				src.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update IdleTimeoutMinutes field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IdleScaling = true
				timeout := 25
				src.IdleTimeoutMinutes = &timeout
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.IdleScaling = types.BoolValue(true)
				src.IdleTimeoutMinutes = types.Int64Value(25)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Nullify IdleTimeoutMinutes when idle scaling is false",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IdleScaling = false
				timeout := 25
				src.IdleTimeoutMinutes = &timeout
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.IdleScaling = types.BoolValue(false)
				src.IdleTimeoutMinutes = types.Int64Null()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update IAMRole field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.IAMRole = "newiamrole"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.IAMRole = types.StringValue("newiamrole")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update PrivateEndpointConfig field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.PrivateEndpointConfig = &api.ServicePrivateEndpointConfig{
					EndpointServiceId:  "newendpointserviceid",
					PrivateDnsHostname: "new.endpoint.service.hostname",
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.PrivateEndpointConfig = models.PrivateEndpointConfig{
					EndpointServiceID:  types.StringValue("newendpointserviceid"),
					PrivateDNSHostname: types.StringValue("new.endpoint.service.hostname"),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update EncryptionKey field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.EncryptionKey = "newencryptionkey"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.EncryptionKey = types.StringValue("newencryptionkey")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update EncryptionAssumedRoleIdentifier field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.EncryptionAssumedRoleIdentifier = "newroleidentifier"
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.EncryptionAssumedRoleIdentifier = types.StringValue("newroleidentifier")
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update EncryptionKey field to null",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.EncryptionKey = ""
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.EncryptionKey = types.StringNull()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update EncryptionAssumedRoleIdentifier field to null",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.EncryptionAssumedRoleIdentifier = ""
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.EncryptionAssumedRoleIdentifier = types.StringNull()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update BackupConfiguration.BackupPeriodInHours field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				ten := int32(10)
				src.BackupConfiguration = &api.BackupConfiguration{
					BackupPeriodInHours: &ten,
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.BackupConfiguration = models.BackupConfiguration{
					BackupPeriodInHours: types.Int32Value(10),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update BackupConfiguration.BackupRetentionPeriodInHours field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				ten := int32(10)
				src.BackupConfiguration = &api.BackupConfiguration{
					BackupRetentionPeriodInHours: &ten,
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.BackupConfiguration = models.BackupConfiguration{
					BackupRetentionPeriodInHours: types.Int32Value(10),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update BackupConfiguration.BackupStartTime field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				chg := "changed"
				src.BackupConfiguration = &api.BackupConfiguration{
					BackupStartTime: &chg,
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.BackupConfiguration = models.BackupConfiguration{
					BackupStartTime: types.StringValue("changed"),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Update Tags field",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tags = []api.Tag{
					{
						Key:   "cost-center",
						Value: "business-a",
					},
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				tagsMap := make(map[string]attr.Value)
				tagsMap["cost-center"] = types.StringValue("business-a")
				src.Tags, _ = types.MapValue(types.StringType, tagsMap)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Tags field empty array returns null map",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.Tags = []api.Tag{}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.Tags = types.MapNull(types.StringType)
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Populates SnapshotConfiguration from response",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				enabled := true
				gap := int32(30)
				timeFrame := int32(1440)
				src.SnapshotConfiguration = &api.SnapshotConfiguration{
					Enabled:   &enabled,
					Gap:       &gap,
					TimeFrame: &timeFrame,
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.SnapshotConfiguration = models.SnapshotConfiguration{
					Enabled:   types.BoolValue(true),
					Gap:       types.Int32Value(30),
					TimeFrame: types.Int32Value(1440),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			// The API keeps gap/time_frame on a disabled config, so a disabled response still carries the cadence
			// through to state (rather than nulling it).
			name:  "Maps a disabled SnapshotConfiguration that retains its cadence",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				enabled := false
				gap := int32(30)
				timeFrame := int32(1440)
				src.SnapshotConfiguration = &api.SnapshotConfiguration{
					Enabled:   &enabled,
					Gap:       &gap,
					TimeFrame: &timeFrame,
				}
			}).GetPtr(),
			responseErr: nil,
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.SnapshotConfiguration = models.SnapshotConfiguration{
					Enabled:   types.BoolValue(false),
					Gap:       types.Int32Value(30),
					TimeFrame: types.Int32Value(1440),
				}.ObjectValue()
			}).Get(),
			updateTimestamp: false,
			wantErr:         false,
		},
		{
			name:  "Deletion protection turned on outside Terraform shows up in state",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.DeletionProtection = boolPtr(true)
			}).GetPtr(),
			desiredState: test.NewUpdater(state).Update(func(src *models.ServiceResourceModel) {
				src.DeletionProtection = types.BoolValue(true)
			}).Get(),
		},
		{
			name:  "Deletion protection false from the API leaves an unset attribute unset",
			state: state,
			response: test.NewUpdater(getBaseResponse(state.ID.ValueString())).Update(func(src *api.Service) {
				src.DeletionProtection = boolPtr(false)
			}).GetPtr(),
			desiredState: state,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)

			apiClientMock := api.NewClientMock(mc).
				GetServiceMock.
				Expect(context.Background(), tt.state.ID.ValueString()).
				Return(tt.response, tt.responseErr)

			r := &ServiceResource{
				client: apiClientMock,
			}

			err := r.syncServiceState(ctx, &tt.state, tt.updateTimestamp)

			if (err != nil) != tt.wantErr {
				t.Errorf("%s error does not match:\ngot  = %v\nwant = %v", tt.name, err, tt.wantErr)
			}

			if !tt.state.Equals(tt.desiredState) {
				t.Errorf("%s state does not match:\ngot  = %v\nwant = %v\n", tt.name, tt.state, tt.desiredState)
			}
		})
	}
}

func getInitialState() models.ServiceResourceModel {
	uuid := "773bb8b4-34e8-4ecf-8e23-4f7e20aa14b3"

	endpoints := models.Endpoints{
		NativeSecure: models.Endpoint{
			Host: types.StringNull(),
			Port: types.Int32Null(),
		}.ObjectValue(),
		HTTPS: models.Endpoint{
			Host: types.StringNull(),
			Port: types.Int32Null(),
		}.ObjectValue(),
		MySQL: models.OptionalEndpoint{
			Enabled: types.BoolValue(false),
			Host:    types.StringNull(),
			Port:    types.Int32Null(),
		}.ObjectValue(),
	}.ObjectValue()
	ipAccessList, _ := types.ListValue(models.IPAccessList{}.ObjectType(), []attr.Value{})
	privateEndpointConfig := models.PrivateEndpointConfig{
		EndpointServiceID:  types.StringValue(""),
		PrivateDNSHostname: types.StringValue(""),
	}.ObjectValue()
	backupConfiguration := models.BackupConfiguration{
		BackupPeriodInHours:          types.Int32{},
		BackupRetentionPeriodInHours: types.Int32{},
		BackupStartTime:              types.String{},
	}.ObjectValue()
	tags := types.MapNull(types.StringType)

	state := models.ServiceResourceModel{
		ID:                              types.StringValue(uuid),
		BYOCID:                          types.StringNull(),
		DataWarehouseID:                 types.StringNull(),
		IsPrimary:                       types.BoolValue(true),
		ReadOnly:                        types.BoolValue(false),
		Name:                            types.StringValue(""),
		Password:                        types.String{},
		PasswordHash:                    types.String{},
		DoubleSha1PasswordHash:          types.String{},
		PasswordWO:                      types.StringNull(),
		PasswordWOVersion:               types.Int64Null(),
		Endpoints:                       endpoints,
		CloudProvider:                   types.StringValue(""),
		Region:                          types.StringValue(""),
		Tier:                            types.StringValue("production"),
		ReleaseChannel:                  types.StringValue("default"),
		IdleScaling:                     types.BoolValue(false),
		IpAccessList:                    ipAccessList,
		MinTotalMemoryGb:                types.Int64{},
		MaxTotalMemoryGb:                types.Int64{},
		NumReplicas:                     types.Int64{},
		AutoscalingMode:                 types.StringValue(api.AutoscalingModeVertical),
		MinReplicas:                     types.Int64Null(),
		MaxReplicas:                     types.Int64Null(),
		IdleTimeoutMinutes:              types.Int64{},
		IAMRole:                         types.StringValue(""),
		PrivateEndpointConfig:           privateEndpointConfig,
		EncryptionKey:                   types.StringNull(),
		EncryptionAssumedRoleIdentifier: types.StringNull(),
		BackupConfiguration:             backupConfiguration,
		SnapshotConfiguration:           types.ObjectNull(models.SnapshotConfiguration{}.ObjectType().AttrTypes),
		ReplicaAwareRouting:             types.ObjectNull(models.ReplicaAwareRouting{}.ObjectType().AttrTypes),
		TransparentEncryptionData: models.TransparentEncryptionData{
			Enabled: types.BoolValue(false),
			RoleID:  types.StringNull(),
		}.ObjectValue(),
		ComplianceType:     types.StringNull(),
		Tags:               tags,
		EnableCoreDumps:    types.BoolNull(),
		DeletionProtection: types.BoolNull(),
	}

	return state
}

func getBaseResponse(id string) api.Service {
	trueVal := true
	return api.Service{
		Id:        id,
		IsPrimary: &trueVal,
		// Name: "newname",
		// Provider:                        "",
		// Region:                          "",

		Tier:        "production",
		IdleScaling: false,
		// IPAccessList:                    nil,
		// MinTotalMemoryGb:                nil,
		// MaxTotalMemoryGb:                nil,
		// NumReplicas:                     nil,
		// IdleTimeoutMinutes:              nil,
		// State:                           "",
		// Endpoints:                       nil,
		// IAMRole:                         "",
		PrivateEndpointConfig: &api.ServicePrivateEndpointConfig{
			EndpointServiceId:  "",
			PrivateDnsHostname: "",
		},
		// EncryptionKey:                   "",
		// EncryptionAssumedRoleIdentifier: "",
		BackupConfiguration: &api.BackupConfiguration{
			BackupPeriodInHours:          nil,
			BackupRetentionPeriodInHours: nil,
			BackupStartTime:              nil,
		},
		HasTransparentDataEncryption:   false,
		TransparentEncryptionDataKeyID: "",
		ReleaseChannel:                 "default",
		EnableCoreDumps:                nil,
	}
}

func TestComputeTagChanges(t *testing.T) {
	tests := []struct {
		name        string
		currentTags map[string]string
		desiredTags map[string]string
		wantAdd     []api.Tag
		wantRemove  []api.Tag
	}{
		{
			name:        "Returns empty slices when both maps are empty",
			currentTags: map[string]string{},
			desiredTags: map[string]string{},
			wantAdd:     []api.Tag{},
			wantRemove:  []api.Tag{},
		},
		{
			name:        "Returns empty slices when tags are identical",
			currentTags: map[string]string{"env": "prod", "team": "backend"},
			desiredTags: map[string]string{"team": "backend", "env": "prod"},
			wantAdd:     []api.Tag{},
			wantRemove:  []api.Tag{},
		},
		{
			name:        "Adds new tags when current is empty",
			currentTags: map[string]string{},
			desiredTags: map[string]string{"env": "prod", "team": "backend"},
			wantAdd: []api.Tag{
				{Key: "env", Value: "prod"},
				{Key: "team", Value: "backend"},
			},
			wantRemove: []api.Tag{},
		},
		{
			name:        "Removes all tags when desired is empty",
			currentTags: map[string]string{"env": "prod", "team": "backend"},
			desiredTags: map[string]string{},
			wantAdd:     []api.Tag{},
			wantRemove: []api.Tag{
				{Key: "env", Value: "prod"},
				{Key: "team", Value: "backend"},
			},
		},
		{
			name:        "Updates tag value by removing old and adding new",
			currentTags: map[string]string{"env": "staging"},
			desiredTags: map[string]string{"env": "production"},
			wantAdd: []api.Tag{
				{Key: "env", Value: "production"},
			},
			wantRemove: []api.Tag{
				{Key: "env", Value: "staging"},
			},
		},
		{
			name:        "Handles mixed operations with add, remove, update and keep",
			currentTags: map[string]string{"env": "staging", "team": "backend", "region": "us-west"},
			desiredTags: map[string]string{"env": "production", "region": "us-west", "owner": "alice"},
			wantAdd: []api.Tag{
				{Key: "env", Value: "production"},
				{Key: "owner", Value: "alice"},
			},
			wantRemove: []api.Tag{
				{Key: "env", Value: "staging"},
				{Key: "team", Value: "backend"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			add, remove := computeTagChanges(tt.currentTags, tt.desiredTags)

			if !tagsEqual(add, tt.wantAdd) {
				t.Errorf("'%s' add tags do not match:\ngot  = %v\nwant = %v", tt.name, add, tt.wantAdd)
			}

			if !tagsEqual(remove, tt.wantRemove) {
				t.Errorf("'%s' remove tags do not match:\ngot  = %v\nwant = %v", tt.name, remove, tt.wantRemove)
			}
		})
	}
}

// tagsEqual compares two slices of tags as sets (order-independent)
func tagsEqual(a, b []api.Tag) bool {
	if len(a) != len(b) {
		return false
	}

	aMap := make(map[string]string, len(a))
	for _, tag := range a {
		aMap[tag.Key] = tag.Value
	}

	for _, tag := range b {
		value, exists := aMap[tag.Key]
		if !exists || value != tag.Value {
			return false
		}
	}

	return true
}

// buildServiceSchema compiles the resource schema for plan-layer tests.
func buildServiceSchema(t *testing.T, ctx context.Context, r *ServiceResource) schema.Schema {
	t.Helper()
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	}
	return schemaResp.Schema
}

// encodableInitialState returns a model that round-trips through the resource schema. getInitialState
// leaves query_api_endpoints as a bare object (fine for Equals-based tests, but tfsdk.Plan.Set needs a
// properly-typed null), so set it here.
func encodableInitialState() models.ServiceResourceModel {
	return test.NewUpdater(getInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.QueryAPIEndpoints = types.ObjectNull(models.QueryAPIEndpoints{}.ObjectType().AttrTypes)
	}).Get()
}

func detailContains(diags diag.Diagnostics, substr string) bool {
	for _, d := range diags.Errors() {
		if strings.Contains(d.Detail(), substr) {
			return true
		}
	}
	return false
}

func TestServiceResource_ValidateConfig(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	run := func(t *testing.T, cfg models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &cfg); d.HasError() {
			t.Fatalf("encoding config failed: %v", d.Errors())
		}
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
		return resp.Diagnostics
	}

	// A horizontal config: the replica band plus a fixed (min == max) per-replica memory.
	horizontal := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.NumReplicas = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
			if mut != nil {
				mut(s)
			}
		}).Get()
	}

	t.Run("valid horizontal config passes", func(t *testing.T) {
		if diags := run(t, horizontal(nil)); diags.HasError() {
			t.Errorf("valid horizontal config should pass, got: %v", diags.Errors())
		}
	})

	t.Run("valid vertical config passes", func(t *testing.T) {
		cfg := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
			s.NumReplicas = types.Int64Value(3)
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
		}).Get()
		if diags := run(t, cfg); diags.HasError() {
			t.Errorf("valid vertical config should pass, got: %v", diags.Errors())
		}
	})

	// The mode ↔ field contradiction rules (band-without-mode, num_replicas-in-horizontal, fixed-vs-ranged
	// memory) are owned by the API, not re-checked here — so a band without an explicit mode, or num_replicas
	// alongside horizontal, must NOT be rejected at plan time. ValidateConfig keeps only ordering checks.
	t.Run("band without an explicit mode is not rejected at plan time", func(t *testing.T) {
		cfg := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.NumReplicas = types.Int64Null()
		}).Get()
		if diags := run(t, cfg); diags.HasError() {
			t.Errorf("a band without an explicit mode must defer to the server, not fail at plan time; got: %v", diags.Errors())
		}
	})

	t.Run("inverted replica band (min > max) is rejected", func(t *testing.T) {
		cfg := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Value(10)
			s.MaxReplicas = types.Int64Value(3)
		})
		if !detailContains(run(t, cfg), "min_replicas must be less than or equal to max_replicas") {
			t.Errorf("an inverted replica band must be rejected")
		}
	})

	t.Run("inverted per-replica memory range (min > max) is rejected", func(t *testing.T) {
		cfg := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
			s.MinReplicaMemoryGb = types.Int64Value(32)
			s.MaxReplicaMemoryGb = types.Int64Value(8)
		}).Get()
		if !detailContains(run(t, cfg), "min_replica_memory_gb must be less than or equal to max_replica_memory_gb") {
			t.Errorf("an inverted per-replica memory range must be rejected")
		}
	})

	// snapshot_configuration cadence: only validated when enabled. An enabled config requires a supported preset;
	// a disabled config accepts any pairing (matching the API, which ignores the cadence when snapshots are off).
	snapshotCfg := func(sc models.SnapshotConfiguration) models.ServiceResourceModel {
		return horizontal(func(s *models.ServiceResourceModel) {
			s.SnapshotConfiguration = sc.ObjectValue()
		})
	}

	t.Run("enabled snapshots without a cadence are rejected", func(t *testing.T) {
		cfg := snapshotCfg(models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Null(), TimeFrame: types.Int32Null()})
		if !detailContains(run(t, cfg), "gap and time_frame are required when snapshots are enabled") {
			t.Errorf("enabled snapshots without gap/time_frame must be rejected")
		}
	})

	t.Run("enabled snapshots with interpolated (unknown) cadence defer to apply, not rejected", func(t *testing.T) {
		// ValidateConfig sees raw config pre-plan-modifiers: an omitted Optional field is Null (rejected above), but
		// an interpolated `gap = var.x` is Unknown and must NOT trip the required-cadence check — it resolves at
		// apply. Confirms the required check's IsNull() (not IsUnknown()) is the correct test.
		cfg := snapshotCfg(models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Unknown(), TimeFrame: types.Int32Unknown()})
		if detailContains(run(t, cfg), "gap and time_frame are required when snapshots are enabled") {
			t.Errorf("interpolated (unknown) cadence must defer to apply, not be rejected as missing")
		}
	})

	t.Run("enabled snapshots with a mismatched preset pair are rejected", func(t *testing.T) {
		cfg := snapshotCfg(models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(2880)})
		if !detailContains(run(t, cfg), "must be a supported preset") {
			t.Errorf("a mismatched (gap 30, time_frame 2880) pair must be rejected")
		}
	})

	t.Run("enabled snapshots with a supported preset pass", func(t *testing.T) {
		for _, sc := range []models.SnapshotConfiguration{
			{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)},
			{Enabled: types.BoolValue(true), Gap: types.Int32Value(60), TimeFrame: types.Int32Value(2880)},
		} {
			if diags := run(t, snapshotCfg(sc)); diags.HasError() {
				t.Errorf("a supported preset (gap %d, time_frame %d) should pass, got: %v", sc.Gap.ValueInt32(), sc.TimeFrame.ValueInt32(), diags.Errors())
			}
		}
	})

	t.Run("a disabled config with any pairing passes (matches the API)", func(t *testing.T) {
		cfg := snapshotCfg(models.SnapshotConfiguration{Enabled: types.BoolValue(false), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(2880)})
		if diags := run(t, cfg); diags.HasError() {
			t.Errorf("a disabled config with a swapped pair must not be rejected at plan time, got: %v", diags.Errors())
		}
	})

	byobRestore := func(encryptionConfig types.String, tde types.Object) models.ServiceResourceModel {
		return horizontal(func(s *models.ServiceResourceModel) {
			s.BackupID = types.StringValue("11111111-2222-3333-4444-555555555555")
			s.BackupEncryptionConfig = encryptionConfig
			s.TransparentEncryptionData = tde
		})
	}
	tdeEnabled := func(v types.Bool) types.Object {
		return models.TransparentEncryptionData{Enabled: v, RoleID: types.StringNull()}.ObjectValue()
	}
	validEncryptionConfig := types.StringValue(`{"schema_version":1,"restore_key_pairs":[{"wrapped_dek":"abc"}]}`)

	t.Run("backup_encryption_config with TDE enabled passes", func(t *testing.T) {
		if diags := run(t, byobRestore(validEncryptionConfig, tdeEnabled(types.BoolValue(true)))); diags.HasError() {
			t.Errorf("a JSON object with TDE enabled should pass, got: %v", diags.Errors())
		}
	})

	t.Run("backup_encryption_config that is not a JSON object is rejected", func(t *testing.T) {
		for _, raw := range []string{``, `not json`, `[{"a":1}]`, `"a string"`, `42`, `null`} {
			cfg := byobRestore(types.StringValue(raw), tdeEnabled(types.BoolValue(true)))
			if !detailContains(run(t, cfg), "backup_encryption_config must be a JSON object") {
				t.Errorf("backup_encryption_config %q must be rejected", raw)
			}
		}
	})

	t.Run("backup_encryption_config with an unknown value defers to apply", func(t *testing.T) {
		if diags := run(t, byobRestore(types.StringUnknown(), tdeEnabled(types.BoolValue(true)))); diags.HasError() {
			t.Errorf("an unknown backup_encryption_config must not be rejected at plan time, got: %v", diags.Errors())
		}
	})

	t.Run("backup_encryption_config without TDE enabled is rejected", func(t *testing.T) {
		for name, tde := range map[string]types.Object{
			"TDE block omitted":  types.ObjectNull(models.TransparentEncryptionData{}.ObjectType().AttrTypes),
			"TDE enabled false":  tdeEnabled(types.BoolValue(false)),
			"TDE enabled absent": tdeEnabled(types.BoolNull()),
		} {
			if !detailContains(run(t, byobRestore(validEncryptionConfig, tde)), "always enables Transparent Data Encryption") {
				t.Errorf("%s: backup_encryption_config must require TDE enabled", name)
			}
		}
	})

	t.Run("backup_encryption_config with an unknown TDE flag defers to apply", func(t *testing.T) {
		if diags := run(t, byobRestore(validEncryptionConfig, tdeEnabled(types.BoolUnknown()))); diags.HasError() {
			t.Errorf("an unknown transparent_data_encryption.enabled must not be rejected at plan time, got: %v", diags.Errors())
		}
	})
}

func TestServiceResource_Create_backupEncryptionConfig(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	backupID := "11111111-2222-3333-4444-555555555555"
	// Includes characters json.Marshal re-escapes, so the request is compared by meaning, not by bytes.
	encryptionConfig := `{"schema_version": 1, "restore_key_pairs": [{"wrapped_dek": "a<b>&c"}]}`

	tests := []struct {
		name        string
		configVal   types.String
		tdeDisabled bool
		wantSent    string
		wantErr     string
	}{
		{
			name:      "configured value is sent in the request body",
			configVal: types.StringValue(encryptionConfig),
			wantSent:  encryptionConfig,
		},
		{
			name:      "unset value is omitted from the request body",
			configVal: types.StringNull(),
		},
		{
			// A value unknown at plan time skips ValidateConfig, so Create must reject it before calling the API.
			name:      "invalid value known only at apply is rejected without calling the API",
			configVal: types.StringValue(`[1, 2]`),
			wantErr:   "backup_encryption_config must be a JSON object",
		},
		{
			name:        "TDE disabled once known at apply is rejected without calling the API",
			configVal:   types.StringValue(encryptionConfig),
			tdeDisabled: true,
			wantErr:     "always enables Transparent Data Encryption",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createResp := getBaseResponse("svc-new")
			createResp.State = api.StateRunning
			createResp.HasTransparentDataEncryption = true
			syncResp := createResp

			var sentBody []byte
			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc)
			if tt.wantErr == "" {
				apiClientMock.
					CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
					body, err := json.Marshal(s)
					if err != nil {
						t.Fatalf("marshalling request: %v", err)
					}
					sentBody = body
					return &createResp, "api-generated-secret", nil
				}).
					WaitForServiceStateMock.Return(nil).
					GetServiceMock.Return(&syncResp, nil)
			}

			r.client = apiClientMock

			base := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
				return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
					s.BackupID = types.StringValue(backupID)
					s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
					s.TransparentEncryptionData = models.TransparentEncryptionData{Enabled: types.BoolValue(!tt.tdeDisabled), RoleID: types.StringUnknown()}.ObjectValue()
					s.GeneratedPassword = types.StringUnknown()
					mut(s)
				}).Get()
			}
			// Write-only: Terraform always plans the attribute as null; only the config carries the value.
			plan := base(func(s *models.ServiceResourceModel) { s.BackupEncryptionConfig = types.StringNull() })
			config := base(func(s *models.ServiceResourceModel) { s.BackupEncryptionConfig = tt.configVal })

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			configVal := tfsdk.Plan{Schema: sch}
			if d := configVal.Set(ctx, &config); d.HasError() {
				t.Fatalf("encoding config: %v", d.Errors())
			}
			req := resource.CreateRequest{
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: configVal.Raw},
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, req, resp)
			if tt.wantErr != "" {
				if !detailContains(resp.Diagnostics, tt.wantErr) {
					t.Errorf("Create must fail with %q, got: %v", tt.wantErr, resp.Diagnostics)
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
			}

			var body map[string]json.RawMessage
			if err := json.Unmarshal(sentBody, &body); err != nil {
				t.Fatalf("decoding request body: %v", err)
			}
			if got := string(body["backupId"]); got != `"`+backupID+`"` {
				t.Errorf("backupId in request body = %s, want %q", got, backupID)
			}
			got, present := body["backupEncryptionConfig"]
			if tt.wantSent == "" {
				if present {
					t.Errorf("unset backupEncryptionConfig must be omitted from the request body, got %s", got)
				}
				return
			}
			var gotVal, wantVal any
			if err := json.Unmarshal(got, &gotVal); err != nil {
				t.Fatalf("decoding sent backupEncryptionConfig: %v", err)
			}
			if err := json.Unmarshal([]byte(tt.wantSent), &wantVal); err != nil {
				t.Fatalf("decoding expected backupEncryptionConfig: %v", err)
			}
			if !reflect.DeepEqual(gotVal, wantVal) {
				t.Errorf("backupEncryptionConfig in request body = %s, want the same JSON as %s", got, tt.wantSent)
			}
		})
	}
}

func TestResolveIsHorizontal(t *testing.T) {
	horizontalState := models.ServiceResourceModel{AutoscalingMode: types.StringValue(api.AutoscalingModeHorizontal)}
	verticalState := models.ServiceResourceModel{AutoscalingMode: types.StringValue(api.AutoscalingModeVertical)}

	cases := []struct {
		name     string
		config   models.ServiceResourceModel
		state    models.ServiceResourceModel
		hasState bool
		want     bool
	}{
		{"explicit horizontal token wins", models.ServiceResourceModel{AutoscalingMode: types.StringValue(api.AutoscalingModeHorizontal)}, verticalState, true, true},
		{"explicit vertical token wins", models.ServiceResourceModel{AutoscalingMode: types.StringValue(api.AutoscalingModeVertical)}, horizontalState, true, false},
		{"distinct band, no mode, is horizontal", models.ServiceResourceModel{MinReplicas: types.Int64Value(3), MaxReplicas: types.Int64Value(10)}, models.ServiceResourceModel{}, false, true},
		{"equal band, no mode, is vertical", models.ServiceResourceModel{MinReplicas: types.Int64Value(2), MaxReplicas: types.Int64Value(2)}, models.ServiceResourceModel{}, false, false},
		{"num_replicas, no mode, is vertical", models.ServiceResourceModel{NumReplicas: types.Int64Value(3)}, models.ServiceResourceModel{}, false, false},
		{"no scaling signal keeps horizontal state", models.ServiceResourceModel{}, horizontalState, true, true},
		{"no scaling signal keeps vertical state", models.ServiceResourceModel{}, verticalState, true, false},
		{"no scaling signal, no state, defaults vertical", models.ServiceResourceModel{}, models.ServiceResourceModel{}, false, false},
		{"band resize on a horizontal service stays horizontal", models.ServiceResourceModel{MinReplicas: types.Int64Value(3), MaxReplicas: types.Int64Value(15)}, horizontalState, true, true},
		{"equal band on a horizontal state keeps horizontal (no silent flip)", models.ServiceResourceModel{MinReplicas: types.Int64Value(5), MaxReplicas: types.Int64Value(5)}, horizontalState, true, true},
		{"equal band on a vertical state stays vertical", models.ServiceResourceModel{MinReplicas: types.Int64Value(5), MaxReplicas: types.Int64Value(5)}, verticalState, true, false},
		{"explicit vertical token beats a distinct band", models.ServiceResourceModel{AutoscalingMode: types.StringValue(api.AutoscalingModeVertical), MinReplicas: types.Int64Value(3), MaxReplicas: types.Int64Value(10)}, verticalState, true, false},
		{"band with one bound unknown is horizontal", models.ServiceResourceModel{MinReplicas: types.Int64Value(3), MaxReplicas: types.Int64Unknown()}, verticalState, true, true},
		{"band with both bounds unknown is horizontal", models.ServiceResourceModel{MinReplicas: types.Int64Unknown(), MaxReplicas: types.Int64Unknown()}, verticalState, true, true},
		{"half-band (min set, max omitted) is not a horizontal signal", models.ServiceResourceModel{MinReplicas: types.Int64Value(3)}, models.ServiceResourceModel{}, false, false},
		{"concrete num_replicas flips an imported horizontal service to vertical (config-presence)", models.ServiceResourceModel{NumReplicas: types.Int64Value(3)}, horizontalState, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveIsHorizontal(tc.config, tc.state, tc.hasState); got != tc.want {
				t.Errorf("resolveIsHorizontal = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestServiceResource_ModifyPlan_horizontal(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	run := func(t *testing.T, plan models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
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
		return resp.Diagnostics
	}

	// Horizontal config on PPv2 — the band plus a fixed (min == max) per-replica memory.
	horizontalPPv2 := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierPPv2)
		s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
		s.MinReplicas = types.Int64Value(3)
		s.MaxReplicas = types.Int64Value(10)
		s.MinReplicaMemoryGb = types.Int64Value(16)
		s.MaxReplicaMemoryGb = types.Int64Value(16)
		s.NumReplicas = types.Int64Null()
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()

	t.Run("horizontal production/PPv2 plan with fixed per-replica memory plans cleanly", func(t *testing.T) {
		diags := run(t, horizontalPPv2)
		if diags.HasError() {
			t.Errorf("a horizontal plan carrying the fixed per-replica memory must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("horizontal production/PPv2 plan without per-replica memory is rejected", func(t *testing.T) {
		// Both modes require the per-replica memory fields now (horizontal fixes them at min == max).
		noMemory := test.NewUpdater(horizontalPPv2).Update(func(s *models.ServiceResourceModel) {
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
		}).Get()
		if !detailContains(run(t, noMemory), "must be defined if the service tier is production or PPv2") {
			t.Errorf("a horizontal plan missing the per-replica memory must be rejected")
		}
	})

	t.Run("horizontal on development tier is rejected", func(t *testing.T) {
		devHorizontal := test.NewUpdater(horizontalPPv2).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierDevelopment)
		}).Get()
		if !detailContains(run(t, devHorizontal), "cannot be defined if the service tier is development") {
			t.Errorf("horizontal autoscaling on development tier must be rejected")
		}
	})

	t.Run("development tier rejects an explicit autoscaling_mode = vertical", func(t *testing.T) {
		devVertical := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierDevelopment)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
		}).Get()
		if !detailContains(run(t, devVertical), "cannot be defined if the service tier is development") {
			t.Errorf("an explicit autoscaling_mode on development tier must be rejected")
		}
	})

	t.Run("snapshot_configuration on development tier is rejected", func(t *testing.T) {
		devSnapshot := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierDevelopment)
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.SnapshotConfiguration = models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)}.ObjectValue()
		}).Get()
		if !detailContains(run(t, devSnapshot), "snapshot_configuration cannot be defined if the service tier is development") {
			t.Errorf("a snapshot_configuration on development tier must be rejected")
		}
	})

	t.Run("snapshot_configuration with warehouse_id set is rejected", func(t *testing.T) {
		warehouseSnapshot := test.NewUpdater(horizontalPPv2).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseID = types.StringValue("wh-123")
			s.SnapshotConfiguration = models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)}.ObjectValue()
		}).Get()
		if !detailContains(run(t, warehouseSnapshot), "snapshot_configuration cannot be specified when warehouse_id is set") {
			t.Errorf("a snapshot_configuration with warehouse_id set must be rejected")
		}
	})

	// A create that omits autoscaling_mode leaves the plan value Unknown (Computed, no static default), so the
	// vertical-memory guard must key off the config (null ⇒ vertical), not the plan's unknown mode — else every
	// vertical create silently skips the guard. Config-on-create carries a null (not unknown) mode.
	t.Run("production create omitting the memory fields is rejected", func(t *testing.T) {
		// The guard reads the config: a field the user omitted is Null there, so a memory-less production
		// create is rejected at plan time rather than POSTing a 0 GiB bound. (This harness sets config == plan.)
		omittedMode := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringNull()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
		}).Get()
		if !detailContains(run(t, omittedMode), "must be defined if the service tier is production or PPv2") {
			t.Errorf("an omitted-mode production create with no memory fields must still require them")
		}
	})

	t.Run("production create with interpolated (unknown) per-replica memory is allowed", func(t *testing.T) {
		// An interpolated `min_replica_memory_gb = local.mem` is Unknown in the config (present, not omitted);
		// the required-field guard must defer to apply, not reject it as missing.
		interpolatedMemory := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringNull()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Unknown()
			s.MaxReplicaMemoryGb = types.Int64Unknown()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
		}).Get()
		if detailContains(run(t, interpolatedMemory), "must be defined if the service tier is production or PPv2") {
			t.Errorf("an interpolated (unknown) per-replica memory create must not be rejected as missing")
		}
	})

	t.Run("production create omitting autoscaling_mode with the memory fields plans cleanly", func(t *testing.T) {
		omittedModeWithMemory := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringNull()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
		}).Get()
		if detailContains(run(t, omittedModeWithMemory), "must be defined if the service tier is production or PPv2") {
			t.Errorf("an omitted-mode production create with the memory fields set must plan cleanly")
		}
	})

	t.Run("explicit-vertical create without num_replicas plans cleanly (switch guard is update-only)", func(t *testing.T) {
		// The switch-to-vertical guard is gated on hasState — a fresh create (null state) omitting num_replicas
		// must not be rejected; the API defaults the count. This pins the create-path exemption, which the
		// update-only modeSwitch cases don't exercise.
		verticalCreate := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
		}).Get()
		if detailContains(run(t, verticalCreate), "switching to vertical autoscaling requires num_replicas") {
			t.Errorf("a fresh vertical create without num_replicas must not trip the update-only switch guard")
		}
	})

	t.Run("deprecated total-memory only (per-replica null) does not trip the mutual-exclusion conflict", func(t *testing.T) {
		// A config using only the deprecated min/max_total_memory_gb (per-replica fields null, as a module
		// passing null produces) must not be rejected as "can't be specified at the same time".
		totalsOnly := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringNull()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Value(24)
			s.MaxTotalMemoryGb = types.Int64Value(96)
		}).Get()
		if detailContains(run(t, totalsOnly), "can't be specified at the same time") {
			t.Errorf("a deprecated-total-memory-only config must not trip the per-replica mutual-exclusion error")
		}
	})

	t.Run("deprecated total-memory only with unknown per-replica fields (a real create) does not conflict", func(t *testing.T) {
		// On a real create the omitted Optional+Computed per-replica fields are Unknown (not Null); the
		// mutual-exclusion guard must treat Unknown as "not set" or a totals-only create is wrongly rejected.
		totalsOnlyUnknown := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringNull()
			s.MinReplicaMemoryGb = types.Int64Unknown()
			s.MaxReplicaMemoryGb = types.Int64Unknown()
			s.MinTotalMemoryGb = types.Int64Value(24)
			s.MaxTotalMemoryGb = types.Int64Value(96)
		}).Get()
		if detailContains(run(t, totalsOnlyUnknown), "can't be specified at the same time") {
			t.Errorf("a totals-only create with unknown per-replica fields must not trip the mutual-exclusion error")
		}
	})

	t.Run("horizontal with num_replicas is rejected at plan time", func(t *testing.T) {
		// The num_replicas<->band ConflictsWith validator doesn't cover mode+num_replicas, so ModifyPlan must
		// reject horizontal + num_replicas (no band) to make the schema's "Forbidden when horizontal" true.
		horizontalWithCount := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.NumReplicas = types.Int64Value(3)
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
		}).Get()
		if !detailContains(run(t, horizontalWithCount), "num_replicas can't be set when autoscaling_mode is \"horizontal\"") {
			t.Errorf("horizontal + num_replicas must be rejected at plan time")
		}
	})
}

func TestValidateGen2Profile(t *testing.T) {
	gen2 := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierPPv2)
			s.Profile = types.StringValue(api.ProfileGen2)
			s.IdleScaling = types.BoolValue(false)
			s.NumReplicas = types.Int64Value(3)
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
			if mut != nil {
				mut(s)
			}
		}).Get()
	}
	gen1 := func(profile types.String) models.ServiceResourceModel {
		return gen2(func(s *models.ServiceResourceModel) {
			s.Profile = profile
			s.MaxReplicaMemoryGb = types.Int64Value(64)
			s.IdleScaling = types.BoolValue(true)
		})
	}
	byoc := func(profile string) models.ServiceResourceModel {
		return gen2(func(s *models.ServiceResourceModel) {
			s.BYOCID = types.StringValue("byoc-1")
			s.Profile = types.StringValue(profile)
			s.IdleScaling = types.BoolValue(true)
		})
	}
	tests := []struct {
		name      string
		plan      models.ServiceResourceModel
		wantPath  string
		wantError string
	}{
		{
			name: "fixed-size Gen 2 create plans cleanly",
			plan: gen2(nil),
		},
		{
			name: "a Gen 2 create with idle_scaling left out plans cleanly",
			// An omitted Optional+Computed attribute plans as unknown on create.
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.IdleScaling = types.BoolUnknown()
			}),
		},
		{
			name: "an incomplete replica pair is left to the schema's AlsoRequires validator",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.MinReplicas = types.Int64Value(3)
				s.MaxReplicas = types.Int64Null()
			}),
		},
		{
			name: "Gen 2 with a per-replica memory range is rejected",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.MaxReplicaMemoryGb = types.Int64Value(32)
			}),
			wantPath:  "min_replica_memory_gb",
			wantError: "min_replica_memory_gb must equal max_replica_memory_gb",
		},
		{
			name: "Gen 2 with a deprecated total memory range is rejected",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.MinReplicaMemoryGb = types.Int64Unknown()
				s.MaxReplicaMemoryGb = types.Int64Unknown()
				s.MinTotalMemoryGb = types.Int64Value(48)
				s.MaxTotalMemoryGb = types.Int64Value(96)
			}),
			wantPath:  "min_total_memory_gb",
			wantError: "min_total_memory_gb must equal max_total_memory_gb",
		},
		{
			name: "Gen 2 with a replica band is rejected",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
				s.NumReplicas = types.Int64Null()
				s.MinReplicas = types.Int64Value(3)
				s.MaxReplicas = types.Int64Value(6)
			}),
			wantPath:  "min_replicas",
			wantError: "fixed replica count",
		},
		{
			name: "Gen 2 with idling on is rejected",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.IdleScaling = types.BoolValue(true)
			}),
			wantPath:  "idle_scaling",
			wantError: "can't idle",
		},
		{
			name: "Gen 2 values not known yet are left to the API",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.MaxReplicaMemoryGb = types.Int64Unknown()
				s.MaxReplicas = types.Int64Unknown()
				s.MinReplicas = types.Int64Value(3)
				s.IdleScaling = types.BoolUnknown()
			}),
		},
		{
			name: "a ranged service with no profile is not checked",
			plan: gen1(types.StringNull()),
		},
		{
			name: "an unknown profile is not checked",
			plan: gen2(func(s *models.ServiceResourceModel) {
				s.Profile = types.StringUnknown()
				s.MaxReplicaMemoryGb = types.Int64Value(32)
			}),
		},
		{
			name: "a ranged v1-default service is not checked",
			plan: gen1(types.StringValue("v1-default")),
		},
		{
			name: "a ranged service on another Gen 1 profile is not checked",
			plan: gen1(types.StringValue("v1-highmem-m")),
		},
		{
			name: "a BYOC profile is not checked",
			plan: byoc("v1-highcpu-byoc-16"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			validateGen2Profile(tt.plan, &diags)

			if tt.wantError == "" {
				if diags.HasError() {
					t.Fatalf("expected no errors, got: %v", diags.Errors())
				}
				return
			}
			if len(diags.Errors()) != 1 {
				t.Fatalf("expected exactly one error, got: %v", diags.Errors())
			}
			if !detailContains(diags, tt.wantError) {
				t.Errorf("expected an error containing %q, got: %v", tt.wantError, diags.Errors())
			}
			withPath, ok := diags.Errors()[0].(diag.DiagnosticWithPath)
			if !ok || !withPath.Path().Equal(path.Root(tt.wantPath)) {
				t.Errorf("expected the error on %q, got: %v", tt.wantPath, diags.Errors()[0])
			}
		})
	}

	t.Run("ranged, idling Gen 2 sizing reports every rule", func(t *testing.T) {
		var diags diag.Diagnostics
		plan := gen2(func(s *models.ServiceResourceModel) {
			s.MaxReplicaMemoryGb = types.Int64Value(32)
			s.IdleScaling = types.BoolValue(true)
		})
		validateGen2Profile(plan, &diags)

		var got []string
		for _, d := range diags.Errors() {
			if withPath, ok := d.(diag.DiagnosticWithPath); ok {
				got = append(got, withPath.Path().String())
			}
		}
		want := []string{"min_replica_memory_gb", "idle_scaling"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("expected errors on %v, got: %v", want, diags.Errors())
		}
	})
}

// ModifyPlan runs the Gen 2 check on both a create and an update.
func TestServiceResource_ModifyPlan_gen2(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	modifyPlan := func(t *testing.T, state *models.ServiceResourceModel, config, plan models.ServiceResourceModel) *resource.ModifyPlanResponse {
		t.Helper()
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		configVal := tfsdk.Plan{Schema: sch}
		if d := configVal.Set(ctx, &config); d.HasError() {
			t.Fatalf("encoding config failed: %v", d.Errors())
		}
		stateVal := tfsdk.State{Schema: sch}
		if state != nil {
			if d := stateVal.Set(ctx, state); d.HasError() {
				t.Fatalf("encoding state failed: %v", d.Errors())
			}
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal,
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: configVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)
		return resp
	}
	runWithConfig := func(t *testing.T, state *models.ServiceResourceModel, config, plan models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		return modifyPlan(t, state, config, plan).Diagnostics
	}
	run := func(t *testing.T, state *models.ServiceResourceModel, plan models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		return runWithConfig(t, state, plan, plan)
	}

	gen2 := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierPPv2)
		s.Profile = types.StringValue(api.ProfileGen2)
		s.NumReplicas = types.Int64Value(3)
		s.MinReplicaMemoryGb = types.Int64Value(16)
		s.MaxReplicaMemoryGb = types.Int64Value(16)
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()

	t.Run("a fixed-size Gen 2 create plans cleanly", func(t *testing.T) {
		if diags := run(t, nil, gen2); diags.HasError() {
			t.Errorf("a fixed-size Gen 2 create must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("a ranged Gen 2 create fails at plan time", func(t *testing.T) {
		ranged := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.MaxReplicaMemoryGb = types.Int64Value(32)
		}).Get()
		if !detailContains(run(t, nil, ranged), "min_replica_memory_gb must equal max_replica_memory_gb") {
			t.Errorf("a ranged Gen 2 create must fail at plan time")
		}
	})

	t.Run("a fixed-size Gen 2 resize plans cleanly", func(t *testing.T) {
		resized := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Value(4)
			s.MinReplicaMemoryGb = types.Int64Value(32)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
		}).Get()
		if diags := run(t, &gen2, resized); diags.HasError() {
			t.Errorf("a fixed-size Gen 2 resize must plan cleanly; got: %v", diags.Errors())
		}
	})

	// A ranged, idling Gen 1 service: the usual starting point for a switch to Gen 2.
	rangedGen1 := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue("v1-default")
		s.MaxReplicaMemoryGb = types.Int64Value(64)
		s.IdleScaling = types.BoolValue(true)
		s.IdleTimeoutMinutes = types.Int64Value(5)
	}).Get()

	t.Run("switching a Gen 1 service to Gen 2 with Gen 2 sizing plans cleanly", func(t *testing.T) {
		if diags := run(t, &rangedGen1, gen2); diags.HasError() {
			t.Errorf("a Gen 1 to Gen 2 switch that also fixes the size and stops idling must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("switching a service with no profile to Gen 2 plans cleanly", func(t *testing.T) {
		noProfile := test.NewUpdater(rangedGen1).Update(func(s *models.ServiceResourceModel) {
			s.Profile = types.StringNull()
		}).Get()
		if diags := run(t, &noProfile, gen2); diags.HasError() {
			t.Errorf("a switch to Gen 2 from a service with no stored profile must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("switching a Gen 2 service to Gen 1 plans cleanly, ranged sizing included", func(t *testing.T) {
		if diags := run(t, &gen2, rangedGen1); diags.HasError() {
			t.Errorf("a Gen 2 to Gen 1 switch must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("switching a Gen 2 service to idling Gen 1 without idle_timeout_minutes fails at plan time", func(t *testing.T) {
		noTimeout := test.NewUpdater(rangedGen1).Update(func(s *models.ServiceResourceModel) {
			s.IdleTimeoutMinutes = types.Int64Null()
		}).Get()
		if !detailContains(runWithConfig(t, &gen2, noTimeout, rangedGen1), "idle_timeout_minutes must be defined if idle_scaling is enabled") {
			t.Errorf("a switch to an idling Gen 1 service must require idle_timeout_minutes")
		}
	})

	t.Run("ModifyPlan leaves a state-carried Gen 2 sizing untouched on a profile-only switch to Gen 1", func(t *testing.T) {
		// The plan holds what the attributes' UseStateForUnknown carries from state for the fields the config leaves out.
		profileOnly := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.Profile = types.StringValue("v1-default")
		}).Get()
		config := test.NewUpdater(profileOnly).Update(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.IdleScaling = types.BoolNull()
		}).Get()
		resp := modifyPlan(t, &gen2, config, profileOnly)
		if resp.Diagnostics.HasError() {
			t.Fatalf("a profile-only switch to Gen 1 must plan cleanly; got: %v", resp.Diagnostics.Errors())
		}
		var planned models.ServiceResourceModel
		if d := resp.Plan.Get(ctx, &planned); d.HasError() {
			t.Fatalf("decoding plan failed: %v", d.Errors())
		}
		if planned.MinReplicaMemoryGb.ValueInt64() != 16 || planned.MaxReplicaMemoryGb.ValueInt64() != 16 || planned.NumReplicas.ValueInt64() != 3 ||
			!planned.IdleScaling.Equal(types.BoolValue(false)) {
			t.Errorf("planned sizing = %v/%v x%v idle=%v, want the Gen 2 16/16 x3 without idling kept",
				planned.MinReplicaMemoryGb, planned.MaxReplicaMemoryGb, planned.NumReplicas, planned.IdleScaling)
		}
	})

	t.Run("ModifyPlan does not rewrite a state-carried v2-default when the config omits profile", func(t *testing.T) {
		config := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.Profile = types.StringNull()
		}).Get()
		resp := modifyPlan(t, &gen2, config, gen2)
		if resp.Diagnostics.HasError() {
			t.Fatalf("expected no errors, got: %v", resp.Diagnostics.Errors())
		}
		var planned models.ServiceResourceModel
		if d := resp.Plan.Get(ctx, &planned); d.HasError() {
			t.Fatalf("decoding plan failed: %v", d.Errors())
		}
		if planned.Profile.ValueString() != api.ProfileGen2 {
			t.Errorf("planned profile = %v, want %q", planned.Profile, api.ProfileGen2)
		}
	})

	t.Run("a switch to Gen 2 that keeps the Gen 1 sizing fails only on the Gen 2 rules", func(t *testing.T) {
		keepsGen1Sizing := test.NewUpdater(rangedGen1).Update(func(s *models.ServiceResourceModel) {
			s.Profile = types.StringValue(api.ProfileGen2)
		}).Get()
		diags := run(t, &rangedGen1, keepsGen1Sizing)
		var got []string
		for _, d := range diags.Errors() {
			if withPath, ok := d.(diag.DiagnosticWithPath); ok {
				got = append(got, withPath.Path().String())
			}
		}
		want := []string{"min_replica_memory_gb", "idle_scaling"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("expected errors on %v, got: %v", want, diags.Errors())
		}
	})

	t.Run("an idling Gen 2 create fails at plan time", func(t *testing.T) {
		idling := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.IdleScaling = types.BoolValue(true)
			s.IdleTimeoutMinutes = types.Int64Value(5)
		}).Get()
		if !detailContains(run(t, nil, idling), "can't idle") {
			t.Errorf("an idling Gen 2 create must fail at plan time")
		}
	})

	t.Run("an update whose config leaves profile out is checked against the Gen 2 profile carried from state", func(t *testing.T) {
		omitProfile := func(m models.ServiceResourceModel) models.ServiceResourceModel {
			return test.NewUpdater(m).Update(func(s *models.ServiceResourceModel) {
				s.Profile = types.StringNull()
			}).Get()
		}
		ranged := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.MaxReplicaMemoryGb = types.Int64Value(32)
		}).Get()
		if !detailContains(runWithConfig(t, &gen2, omitProfile(ranged), ranged), "min_replica_memory_gb must equal max_replica_memory_gb") {
			t.Errorf("a ranged update of a Gen 2 service must fail even when the config omits profile")
		}
		resized := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.MinReplicaMemoryGb = types.Int64Value(32)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
		}).Get()
		if diags := runWithConfig(t, &gen2, omitProfile(resized), resized); diags.HasError() {
			t.Errorf("a fixed-size resize of a Gen 2 service must plan cleanly when the config omits profile; got: %v", diags.Errors())
		}
	})

	band := func(mode types.String, minV, maxV int64) models.ServiceResourceModel {
		return test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = mode
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Value(minV)
			s.MaxReplicas = types.Int64Value(maxV)
		}).Get()
	}

	t.Run("a horizontal Gen 2 create with an equal replica band plans cleanly", func(t *testing.T) {
		if diags := run(t, nil, band(types.StringValue(api.AutoscalingModeHorizontal), 3, 3)); diags.HasError() {
			t.Errorf("an equal horizontal band is a fixed Gen 2 replica count; got: %v", diags.Errors())
		}
	})

	t.Run("an unequal Gen 2 replica band reports a single error", func(t *testing.T) {
		for _, mode := range []types.String{types.StringNull(), types.StringValue(api.AutoscalingModeVertical), types.StringValue(api.AutoscalingModeHorizontal)} {
			diags := run(t, nil, band(mode, 3, 6))
			if len(diags.Errors()) != 1 {
				t.Errorf("autoscaling_mode %s: expected exactly one error, got: %v", mode, diags.Errors())
			}
		}
	})

	t.Run("an unequal Gen 2 band with a not-yet-known autoscaling_mode reports a single error", func(t *testing.T) {
		withUnknownMode := func(m models.ServiceResourceModel) models.ServiceResourceModel {
			return test.NewUpdater(m).Update(func(s *models.ServiceResourceModel) {
				s.AutoscalingMode = types.StringUnknown()
			}).Get()
		}
		ranged := withUnknownMode(band(types.StringNull(), 3, 6))
		diags := runWithConfig(t, nil, ranged, ranged)
		if len(diags.Errors()) != 1 || !detailContains(diags, "use a fixed replica count") {
			t.Errorf("expected only the Gen 2 replica-count error, got: %v", diags.Errors())
		}
		equal := withUnknownMode(band(types.StringNull(), 3, 3))
		if diags := runWithConfig(t, nil, equal, equal); diags.HasError() {
			t.Errorf("an equal band with an unknown mode must plan cleanly; got: %v", diags.Errors())
		}
	})

	t.Run("a switch from horizontal Gen 1 to a fixed replica count plans cleanly, ignoring the band carried from state", func(t *testing.T) {
		horizontalGen1 := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.Profile = types.StringValue("v1-default")
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
		}).Get()
		config := test.NewUpdater(gen2).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
		}).Get()
		plan := test.NewUpdater(config).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
		}).Get()
		if diags := runWithConfig(t, &horizontalGen1, config, plan); diags.HasError() {
			t.Errorf("the replica band carried from the horizontal Gen 1 state must not fail the switch; got: %v", diags.Errors())
		}
	})
}

// profile is Optional+Computed and keeps its state value when the config leaves it out, so removing it from
// a Gen 2 service's config plans no change instead of a switch back to Gen 1.
func TestServiceResource_profileOmittedKeepsState(t *testing.T) {
	ctx := context.Background()
	sch := buildServiceSchema(t, ctx, &ServiceResource{})
	attr, ok := sch.Attributes["profile"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("profile is not a string attribute: %T", sch.Attributes["profile"])
	}

	gen2State := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue(api.ProfileGen2)
	}).Get()
	state := tfsdk.State{Schema: sch}
	if d := state.Set(ctx, &gen2State); d.HasError() {
		t.Fatalf("encoding state failed: %v", d.Errors())
	}

	req := planmodifier.StringRequest{
		Path:        path.Root("profile"),
		ConfigValue: types.StringNull(),
		StateValue:  types.StringValue(api.ProfileGen2),
		PlanValue:   types.StringUnknown(),
		State:       state,
	}
	resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
	for _, m := range attr.PlanModifiers {
		m.PlanModifyString(ctx, req, resp)
	}
	if !resp.PlanValue.Equal(types.StringValue(api.ProfileGen2)) {
		t.Errorf("planned profile = %v, want %q carried from state", resp.PlanValue, api.ProfileGen2)
	}
}

// On an in-place mode switch the Computed scaling fields are pinned by UseStateForUnknown, so the plan pins
// them to the prior state value while the post-apply read reflects the new mode's shape — "inconsistent
// result after apply" unless ModifyPlan nulls the fields the resolved mode doesn't use. Both modes carry the
// band and per-replica memory now; the only field a mode forbids is num_replicas (horizontal) and, when a
// vertical config sets num_replicas, the stale band pinned from a prior horizontal plan. This drives
// ModifyPlan with a non-null prior state and asserts the resolved plan matches what syncServiceState writes.
func TestServiceResource_ModifyPlan_modeSwitch(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	// state = prior state, config = the user's HCL (dropped fields omitted on a switch),
	// plan = config with the dropped fields pinned to prior state by UseStateForUnknown. Mode derivation
	// keys off config, so config and plan must differ exactly as they do for a real in-place switch.
	run := func(t *testing.T, state, config, plan models.ServiceResourceModel) models.ServiceResourceModel {
		t.Helper()
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state failed: %v", d.Errors())
		}
		configPlan := tfsdk.Plan{Schema: sch}
		if d := configPlan.Set(ctx, &config); d.HasError() {
			t.Fatalf("encoding config failed: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal, // non-null Raw => update
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: configPlan.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("ModifyPlan returned errors: %v", resp.Diagnostics.Errors())
		}
		var out models.ServiceResourceModel
		if d := resp.Plan.Get(ctx, &out); d.HasError() {
			t.Fatalf("decoding plan failed: %v", d.Errors())
		}
		return out
	}

	// runErr mirrors run but returns the diagnostics instead of failing on them, for plan-time rejection cases.
	runErr := func(t *testing.T, state, config, plan models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state failed: %v", d.Errors())
		}
		configPlan := tfsdk.Plan{Schema: sch}
		if d := configPlan.Set(ctx, &config); d.HasError() {
			t.Fatalf("encoding config failed: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal,
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: configPlan.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		r.ModifyPlan(ctx, req, resp)
		return resp.Diagnostics
	}

	vertical := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
			s.NumReplicas = types.Int64Value(3)
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(32)
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
			if mut != nil {
				mut(s)
			}
		}).Get()
	}

	horizontal := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierProduction)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.NumReplicas = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
			if mut != nil {
				mut(s)
			}
		}).Get()
	}

	t.Run("vertical->horizontal nulls num_replicas but keeps the per-replica memory", func(t *testing.T) {
		// Config is horizontal (num_replicas omitted); the plan pins num_replicas to the prior state value.
		// The per-replica memory is used by both modes, so it must be preserved, not nulled.
		plan := horizontal(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Value(3)
		})
		out := run(t, vertical(nil), horizontal(nil), plan)
		if !out.NumReplicas.IsNull() {
			t.Errorf("num_replicas must be nulled on a switch to horizontal; got %v", out.NumReplicas)
		}
		if out.MinReplicaMemoryGb.IsNull() || out.MaxReplicaMemoryGb.IsNull() {
			t.Errorf("the per-replica memory must be preserved on a switch to horizontal; got minMem=%v maxMem=%v",
				out.MinReplicaMemoryGb, out.MaxReplicaMemoryGb)
		}
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeHorizontal {
			t.Errorf("planned autoscaling_mode must resolve to horizontal; got %v", out.AutoscalingMode)
		}
	})

	t.Run("horizontal->vertical with num_replicas nulls the stale band", func(t *testing.T) {
		// Config is vertical with num_replicas (band omitted); the plan pins the band to the prior state.
		// Vertical + num_replicas forbids a band, so the stale band must be nulled.
		plan := vertical(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
		})
		out := run(t, horizontal(nil), vertical(nil), plan)
		if !out.MinReplicas.IsNull() || !out.MaxReplicas.IsNull() {
			t.Errorf("the band must be nulled on a switch to vertical with num_replicas; got min=%v max=%v",
				out.MinReplicas, out.MaxReplicas)
		}
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeVertical {
			t.Errorf("planned autoscaling_mode must resolve to vertical; got %v", out.AutoscalingMode)
		}
	})

	t.Run("horizontal->vertical with omitted autoscaling_mode resolves the planned mode to vertical", func(t *testing.T) {
		// The user removes the band + adds num_replicas but omits autoscaling_mode; UseStateForUnknown pins the
		// planned mode to the prior "horizontal". ModifyPlan must reset it to vertical so the plan matches the
		// post-apply read (else "inconsistent result after apply").
		omittedModeConfig := vertical(func(s *models.ServiceResourceModel) { s.AutoscalingMode = types.StringNull() })
		plan := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
		})
		out := run(t, horizontal(nil), omittedModeConfig, plan)
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeVertical {
			t.Errorf("planned autoscaling_mode must resolve to vertical on an omitted-mode switch; got %v", out.AutoscalingMode)
		}
		if !out.MinReplicas.IsNull() || !out.MaxReplicas.IsNull() {
			t.Errorf("band fields must be nulled; got min=%v max=%v", out.MinReplicas, out.MaxReplicas)
		}
	})

	t.Run("imported horizontal service with no scaling fields in config stays horizontal", func(t *testing.T) {
		// terraform import brings horizontal state but the user's HCL omits every scaling field. Omitting an
		// Optional+Computed field means "keep current", so the service must stay horizontal — not be misread
		// as vertical (which would rewrite the plan back to vertical).
		noScalingConfig := test.NewUpdater(horizontal(nil)).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
		}).Get()
		// Plan: UseStateForUnknown pins the prior horizontal mode + band.
		out := run(t, horizontal(nil), noScalingConfig, horizontal(nil))
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeHorizontal {
			t.Errorf("an imported horizontal service with no scaling config must stay horizontal; got %v", out.AutoscalingMode)
		}
		if out.MinReplicas.IsNull() || out.MaxReplicas.IsNull() {
			t.Errorf("the band must be preserved, not nulled; got min=%v max=%v", out.MinReplicas, out.MaxReplicas)
		}
	})

	t.Run("vertical with an equal min==max replicas band is rejected (must use num_replicas)", func(t *testing.T) {
		// The API reports every vertical service's replica count as num_replicas — an equal min==max band is
		// collapsed on read (UC-1173) — so a vertical service spelled with an equal band can't round-trip (the
		// read returns num_replicas with the band cleared → inconsistent result after apply). The provider
		// rejects it at plan time and steers to num_replicas rather than letting it fail at apply.
		bandConfig := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(3)
		})
		diags := runErr(t, vertical(nil), bandConfig, bandConfig)
		if !diags.HasError() {
			t.Fatalf("a vertical service with an equal min==max band must be rejected at plan time; got no error")
		}
		foundBandGuard := false
		for _, e := range diags.Errors() {
			if strings.Contains(e.Detail(), "min_replicas/max_replicas define a horizontal replica band") {
				foundBandGuard = true
			}
		}
		if !foundBandGuard {
			t.Errorf("expected the vertical-band guard message; got %v", diags.Errors())
		}
	})

	t.Run("horizontal->vertical without num_replicas is rejected at plan time", func(t *testing.T) {
		// The reported case (UC-1264): drop the band + set autoscaling_mode = "vertical" but supply no
		// num_replicas. The service was horizontal, so there is no stored count to keep — without num_replicas
		// the switch fails at apply with an opaque 400. Catch it at plan time and steer to num_replicas.
		noCountConfig := vertical(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
		})
		if !detailContains(runErr(t, horizontal(nil), noCountConfig, noCountConfig), "switching to vertical autoscaling requires num_replicas") {
			t.Errorf("a horizontal->vertical switch with no num_replicas must be rejected at plan time")
		}
	})

	t.Run("vertical resize omitting num_replicas keeps the stored count (no false reject)", func(t *testing.T) {
		// An existing vertical service updated with num_replicas omitted keeps its stored count
		// (UseStateForUnknown pins it). The switch-requires-a-count guard must NOT fire — state.AutoscalingMode
		// already matches the target (vertical), so this is a keep-current resize, not a switch. run t.Fatalf's
		// on any error.
		resizeConfig := vertical(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(4)
		})
		plan := vertical(func(s *models.ServiceResourceModel) {
			s.MinReplicaMemoryGb = types.Int64Value(4)
		})
		run(t, vertical(nil), resizeConfig, plan)
	})

	t.Run("switch to vertical with an interpolated (unknown) mode defers, not rejects", func(t *testing.T) {
		// autoscaling_mode = var.mode is Unknown in config; the mode can't be resolved yet, so the enforceMode
		// gate skips the switch guards and defers to apply rather than false-rejecting a config that may
		// resolve valid.
		unknownModeConfig := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringUnknown()
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
		})
		if detailContains(runErr(t, horizontal(nil), unknownModeConfig, unknownModeConfig), "switching to vertical autoscaling requires num_replicas") {
			t.Errorf("an interpolated (unknown) mode must defer the switch guard, not reject")
		}
	})

	t.Run("vertical->horizontal without a band is rejected at plan time", func(t *testing.T) {
		// The mirror of the reported case: set autoscaling_mode = "horizontal" (with equal memory) but supply
		// no min_replicas/max_replicas. The service was vertical, so there is no stored band to keep — without
		// the band the switch fails at apply. Catch it at plan time and steer to the replica band.
		noBandConfig := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
		})
		if !detailContains(runErr(t, vertical(nil), noBandConfig, noBandConfig), "switching to horizontal autoscaling requires min_replicas and max_replicas") {
			t.Errorf("a vertical->horizontal switch with no band must be rejected at plan time")
		}
	})

	t.Run("horizontal resize omitting the band keeps the stored band (no false reject)", func(t *testing.T) {
		// An existing horizontal service updated with the band omitted keeps its stored band. The
		// switch-requires-a-band guard must NOT fire — state.AutoscalingMode already matches the target
		// (horizontal), so this is a keep-current memory-only resize, not a switch.
		resizeConfig := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(8)
		})
		plan := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicaMemoryGb = types.Int64Value(8)
			s.MaxReplicaMemoryGb = types.Int64Value(8)
		})
		run(t, horizontal(nil), resizeConfig, plan)
	})

	t.Run("vertical->horizontal with a leftover num_replicas emits one diagnostic, not two", func(t *testing.T) {
		// A v→h switch that leaves num_replicas set and omits the band trips the num_replicas-forbidden guard;
		// the switch-requires-a-band guard must defer (parallel to the h→v guard deferring to the band guard),
		// so the caller sees the single most-specific error, not a stacked pair.
		leftoverCount := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.NumReplicas = types.Int64Value(3)
		})
		diags := runErr(t, vertical(nil), leftoverCount, leftoverCount)
		if !detailContains(diags, "num_replicas can't be set when autoscaling_mode is \"horizontal\"") {
			t.Errorf("expected the num_replicas-forbidden diagnostic; got %v", diags.Errors())
		}
		if detailContains(diags, "switching to horizontal autoscaling requires") {
			t.Errorf("the switch-requires-a-band guard must defer to the num_replicas-forbidden guard, not stack a second error; got %v", diags.Errors())
		}
	})

	t.Run("vertical->horizontal with leftover total-memory emits one diagnostic, not two", func(t *testing.T) {
		// The deprecated min/max_total_memory_gb aren't cleared by the read path, so a legacy totals-sized
		// vertical service edited to horizontal (band omitted, totals left in the HCL) trips the
		// totals-forbidden guard; the switch-requires-a-band guard must defer to it, mirroring the num_replicas
		// case above, so only the single most-specific error fires.
		leftoverTotals := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Value(48)
			s.MaxTotalMemoryGb = types.Int64Value(48)
		})
		diags := runErr(t, vertical(nil), leftoverTotals, leftoverTotals)
		if !detailContains(diags, "min_total_memory_gb/max_total_memory_gb can't be used with autoscaling_mode") {
			t.Errorf("expected the totals-forbidden diagnostic; got %v", diags.Errors())
		}
		if detailContains(diags, "switching to horizontal autoscaling requires") {
			t.Errorf("the switch-requires-a-band guard must defer to the totals-forbidden guard, not stack a second error; got %v", diags.Errors())
		}
	})

	t.Run("horizontal->vertical with a leftover band emits one diagnostic, not two", func(t *testing.T) {
		// The h→v mirror of the leftover-field dedup: a switch to vertical that leaves a band set (and omits
		// num_replicas) trips the band-rejected-for-vertical guard; the switch-requires-a-count guard must
		// defer to it via its band-null clause, so only the single band-rejected error fires.
		leftoverBand := vertical(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
		})
		diags := runErr(t, horizontal(nil), leftoverBand, leftoverBand)
		if !detailContains(diags, "min_replicas/max_replicas define a horizontal replica band") {
			t.Errorf("expected the band-rejected diagnostic; got %v", diags.Errors())
		}
		if detailContains(diags, "switching to vertical autoscaling requires") {
			t.Errorf("the switch-requires-a-count guard must defer to the band-rejected guard, not stack a second error; got %v", diags.Errors())
		}
	})

	t.Run("legacy vertical service with null num_replicas resizes without a false switch-reject", func(t *testing.T) {
		// A legacy vertical service (sized via the deprecated total-memory path) can read back with num_replicas
		// null while its stored mode is still vertical. A keep-current memory resize (mode + num_replicas
		// omitted) must not be misread as a switch-to-vertical: the guard keys on the stored mode, not on
		// num_replicas nullness.
		legacyState := vertical(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
		})
		resizeConfig := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.NumReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(16)
		})
		plan := vertical(func(s *models.ServiceResourceModel) {
			s.NumReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Value(16)
		})
		run(t, legacyState, resizeConfig, plan)
	})

	t.Run("interpolated (Unknown) mode with an equal band defers, not rejected", func(t *testing.T) {
		// resolveIsHorizontal can't resolve an Unknown mode, so the vertical-band guard must defer (like the
		// mode-switch nulling block and the scheduled validator) rather than false-rejecting a config that may
		// resolve to a valid horizontal service at apply.
		cfg := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringUnknown()
			s.NumReplicas = types.Int64Null()
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(3)
		})
		diags := runErr(t, vertical(nil), cfg, cfg)
		if diags.HasError() {
			t.Errorf("an interpolated mode + equal band must defer, not reject; got %v", diags.Errors())
		}
	})

	t.Run("horizontal with deprecated total-memory is rejected (requires per-replica)", func(t *testing.T) {
		// A horizontal config that omits per-replica memory and sets the deprecated totals would hit the
		// legacy /3 conversion and silently mis-size, since horizontal has no fixed total across the band.
		cfg := horizontal(func(s *models.ServiceResourceModel) {
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Value(48)
			s.MaxTotalMemoryGb = types.Int64Value(48)
		})
		diags := runErr(t, horizontal(nil), cfg, cfg)
		if !diags.HasError() {
			t.Fatalf("horizontal + deprecated total-memory must be rejected; got no error")
		}
	})

	t.Run("backwards compatibility: legacy num_replicas vertical service upgrades cleanly", func(t *testing.T) {
		// A service created by an older provider version (num_replicas, no autoscaling_mode, no replica band)
		// must be unaffected by the upgrade: it resolves to vertical, keeps num_replicas, and the new guard
		// does NOT fire (it only rejects a min/max band on a vertical service, which legacy configs never set).
		legacy := vertical(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.NumReplicas = types.Int64Value(3)
			s.MinReplicas = types.Int64Null()
			s.MaxReplicas = types.Int64Null()
		})
		out := run(t, legacy, legacy, legacy)
		if out.NumReplicas.ValueInt64() != 3 {
			t.Errorf("legacy num_replicas must be preserved on upgrade; got %v", out.NumReplicas)
		}
		if !out.MinReplicas.IsNull() || !out.MaxReplicas.IsNull() {
			t.Errorf("upgrade must not introduce a replica band; got min=%v max=%v", out.MinReplicas, out.MaxReplicas)
		}
	})

	t.Run("resize a horizontal service with omitted autoscaling_mode stays horizontal", func(t *testing.T) {
		// The user edits only max_replicas on an existing horizontal service and omits autoscaling_mode. The
		// band is still in the config, so the mode must resolve horizontal — not be silently flipped to
		// vertical (which would PATCH autoscaling_mode=vertical on a routine resize).
		resizedConfig := test.NewUpdater(horizontal(nil)).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.MaxReplicas = types.Int64Value(15)
		}).Get()
		// Plan: UseStateForUnknown pins the prior horizontal mode; max_replicas takes the new value.
		plan := test.NewUpdater(horizontal(nil)).Update(func(s *models.ServiceResourceModel) {
			s.MaxReplicas = types.Int64Value(15)
		}).Get()
		out := run(t, horizontal(nil), resizedConfig, plan)
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeHorizontal {
			t.Errorf("a resize with omitted autoscaling_mode must keep the service horizontal; got %v", out.AutoscalingMode)
		}
		if out.MinReplicas.IsNull() || out.MaxReplicas.ValueInt64() != 15 {
			t.Errorf("the resized band must be preserved; got min=%v max=%v", out.MinReplicas, out.MaxReplicas)
		}
	})

	t.Run("imported vertical service with no scaling fields in config stays vertical", func(t *testing.T) {
		// The mirror of the horizontal case: the fallback must not spuriously flip a vertical service when the
		// imported HCL omits every scaling field.
		noScalingConfig := test.NewUpdater(vertical(nil)).Update(func(s *models.ServiceResourceModel) {
			s.AutoscalingMode = types.StringNull()
			s.NumReplicas = types.Int64Null()
			s.MinReplicaMemoryGb = types.Int64Null()
			s.MaxReplicaMemoryGb = types.Int64Null()
		}).Get()
		out := run(t, vertical(nil), noScalingConfig, vertical(nil))
		if out.AutoscalingMode.ValueString() != api.AutoscalingModeVertical {
			t.Errorf("an imported vertical service with no scaling config must stay vertical; got %v", out.AutoscalingMode)
		}
	})
}

// Update diffs the scaling fields into a ReplicaScalingUpdate. On a mode switch ModifyPlan nulls the fields
// the target mode doesn't use, so the `!plan.X.IsNull()` inner guards keep them OUT of the PATCH body. This
// drives the resource Update with a mock client and asserts both the captured PATCH carries the mode plus the
// target mode's fields AND the post-apply synced state reflects the new mode. The plan is hand-built in the
// post-ModifyPlan shape — this test deliberately bypasses ModifyPlan to isolate the Update diff + sync contract.
func TestServiceResource_Update_horizontal(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	horizontalResp := test.NewUpdater(getBaseResponse(encodableInitialState().ID.ValueString())).Update(func(src *api.Service) {
		mn, mx, rm := 3, 10, 16
		src.Tier = api.TierProduction
		src.AutoscalingMode = api.AutoscalingModeHorizontal
		src.MinReplicas = &mn
		src.MaxReplicas = &mx
		src.MinReplicaMemoryGb = &rm
		src.MaxReplicaMemoryGb = &rm
	}).GetPtr()
	verticalResp := test.NewUpdater(getBaseResponse(encodableInitialState().ID.ValueString())).Update(func(src *api.Service) {
		num, mn, mx := 3, 8, 32
		src.Tier = api.TierProduction
		src.AutoscalingMode = api.AutoscalingModeVertical
		src.NumReplicas = &num
		src.MinReplicaMemoryGb = &mn
		src.MaxReplicaMemoryGb = &mx
	}).GetPtr()

	verticalState := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierProduction)
		s.AutoscalingMode = types.StringValue(api.AutoscalingModeVertical)
		s.NumReplicas = types.Int64Value(3)
		s.MinReplicaMemoryGb = types.Int64Value(8)
		s.MaxReplicaMemoryGb = types.Int64Value(32)
		s.MinReplicas = types.Int64Null()
		s.MaxReplicas = types.Int64Null()
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()
	horizontalPlan := test.NewUpdater(verticalState).Update(func(s *models.ServiceResourceModel) {
		s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
		s.NumReplicas = types.Int64Null()
		s.MinReplicaMemoryGb = types.Int64Value(16)
		s.MaxReplicaMemoryGb = types.Int64Value(16)
		s.MinReplicas = types.Int64Value(3)
		s.MaxReplicas = types.Int64Value(10)
	}).Get()
	fixedMemoryVerticalState := test.NewUpdater(verticalState).Update(func(s *models.ServiceResourceModel) {
		s.MinReplicaMemoryGb = types.Int64Value(16)
		s.MaxReplicaMemoryGb = types.Int64Value(16)
	}).Get()

	tests := []struct {
		name     string
		state    models.ServiceResourceModel
		plan     models.ServiceResourceModel
		response *api.Service // what GetService returns for the post-apply sync
		wantMode string       // expected autoscaling_mode in the synced post-apply state
		check    func(t *testing.T, u api.ReplicaScalingUpdate)
	}{
		{
			name:     "vertical->horizontal sends the mode, band, and fixed memory but not num_replicas",
			state:    verticalState,
			plan:     horizontalPlan,
			response: horizontalResp,
			wantMode: api.AutoscalingModeHorizontal,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.AutoscalingMode == nil || *u.AutoscalingMode != api.AutoscalingModeHorizontal {
					t.Errorf("autoscaling_mode not sent: %v", u.AutoscalingMode)
				}
				if u.MinReplicas == nil || *u.MinReplicas != 3 || u.MaxReplicas == nil || *u.MaxReplicas != 10 {
					t.Errorf("band not sent: min=%v max=%v", u.MinReplicas, u.MaxReplicas)
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 16 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 16 {
					t.Errorf("fixed per-replica memory not sent: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
				if u.NumReplicas != nil {
					t.Errorf("num_replicas must not be sent on a switch to horizontal: %v", u.NumReplicas)
				}
			},
		},
		{
			name:     "vertical->horizontal sends the fixed memory even when it is unchanged",
			state:    fixedMemoryVerticalState,
			plan:     horizontalPlan,
			response: horizontalResp,
			wantMode: api.AutoscalingModeHorizontal,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 16 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 16 {
					t.Errorf("unchanged per-replica memory not sent on a mode switch: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
			},
		},
		{
			name: "horizontal min_replicas-only change sends the unchanged max_replicas too",
			state: test.NewUpdater(horizontalPlan).Update(func(s *models.ServiceResourceModel) {
				s.MinReplicas = types.Int64Value(7)
			}).Get(),
			plan:     horizontalPlan,
			response: horizontalResp,
			wantMode: api.AutoscalingModeHorizontal,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.MinReplicas == nil || *u.MinReplicas != 3 || u.MaxReplicas == nil || *u.MaxReplicas != 10 {
					t.Errorf("band must be sent whole: min=%v max=%v", u.MinReplicas, u.MaxReplicas)
				}
			},
		},
		{
			name: "horizontal max_replicas-only change sends the unchanged min_replicas too",
			state: test.NewUpdater(horizontalPlan).Update(func(s *models.ServiceResourceModel) {
				s.MaxReplicas = types.Int64Value(20)
			}).Get(),
			plan:     horizontalPlan,
			response: horizontalResp,
			wantMode: api.AutoscalingModeHorizontal,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.MinReplicas == nil || *u.MinReplicas != 3 || u.MaxReplicas == nil || *u.MaxReplicas != 10 {
					t.Errorf("band must be sent whole: min=%v max=%v", u.MinReplicas, u.MaxReplicas)
				}
			},
		},
		{
			name: "horizontal idle_timeout-only change does not send the band",
			state: test.NewUpdater(horizontalPlan).Update(func(s *models.ServiceResourceModel) {
				s.IdleTimeoutMinutes = types.Int64Value(15)
			}).Get(),
			plan:     horizontalPlan,
			response: horizontalResp,
			wantMode: api.AutoscalingModeHorizontal,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.MinReplicas != nil || u.MaxReplicas != nil {
					t.Errorf("unchanged band must not be sent: min=%v max=%v", u.MinReplicas, u.MaxReplicas)
				}
			},
		},
		{
			name:     "horizontal->vertical sends num_replicas and the memory range but not the band",
			state:    horizontalPlan,
			plan:     verticalState,
			response: verticalResp,
			wantMode: api.AutoscalingModeVertical,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.AutoscalingMode == nil || *u.AutoscalingMode != api.AutoscalingModeVertical {
					t.Errorf("autoscaling_mode not sent: %v", u.AutoscalingMode)
				}
				if u.NumReplicas == nil || *u.NumReplicas != 3 || u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 8 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 32 {
					t.Errorf("vertical fields not sent: num=%v minMem=%v maxMem=%v", u.NumReplicas, u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
				if u.MinReplicas != nil || u.MaxReplicas != nil {
					t.Errorf("band fields must not be sent on a switch to vertical: min=%v max=%v", u.MinReplicas, u.MaxReplicas)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			var captured api.ReplicaScalingUpdate
			apiClientMock := api.NewClientMock(mc).
				UpdateReplicaScalingMock.Set(func(_ context.Context, _ string, u api.ReplicaScalingUpdate) (*api.Service, error) {
				captured = u
				return tt.response, nil
			}).
				GetServiceMock.Return(tt.response, nil)

			r.client = apiClientMock

			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &tt.state); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &tt.plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			req := resource.UpdateRequest{
				State:  stateVal,
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update returned errors: %v", resp.Diagnostics.Errors())
			}
			tt.check(t, captured)

			// The post-apply state (synced from the band-carrying GetService response) must reflect the new
			// mode — a regression in syncServiceState's horizontal derivation would otherwise pass silently.
			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if out.AutoscalingMode.ValueString() != tt.wantMode {
				t.Errorf("post-apply autoscaling_mode = %v, want %q", out.AutoscalingMode, tt.wantMode)
			}
		})
	}
}

// When no password/password_hash/non-empty password_wo is supplied, Create must surface the
// API-assigned password via generated_password. When an explicit password IS supplied, the
// API-assigned one from the create call is immediately overwritten and generated_password must
// stay null — it never took effect and would be misleading to expose.
func TestServiceResource_Create_generatedPassword(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	createResp := getBaseResponse("svc-new")
	createResp.State = api.StateRunning
	syncResp := createResp

	tests := []struct {
		name           string
		plan           models.ServiceResourceModel
		expectPassword bool // whether UpdateServicePassword must be called
		wantGenerated  string
	}{
		{
			name: "no password supplied: generated_password is populated from the create response",
			plan: test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.Password = types.StringNull()
				s.PasswordHash = types.StringNull()
				s.DoubleSha1PasswordHash = types.StringNull()
				s.PasswordWO = types.StringNull()
				s.PasswordWOVersion = types.Int64Null()
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get(),
			expectPassword: false,
			wantGenerated:  "api-generated-secret",
		},
		{
			name: "explicit password supplied: generated_password stays null",
			plan: test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.Password = types.StringValue("hunter2")
				s.PasswordHash = types.StringNull()
				s.DoubleSha1PasswordHash = types.StringNull()
				s.PasswordWO = types.StringNull()
				s.PasswordWOVersion = types.Int64Null()
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get(),
			expectPassword: true,
			wantGenerated:  "",
		},
		{
			// The password_wo = "" workaround this attribute exists for -
			// a real, non-empty password_wo must behave the same as the
			// plain "password" field: overwrite the generated one.
			name: "explicit non-empty password_wo supplied: generated_password stays null",
			plan: test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.Password = types.StringNull()
				s.PasswordHash = types.StringNull()
				s.DoubleSha1PasswordHash = types.StringNull()
				s.PasswordWO = types.StringValue("hunter2")
				s.PasswordWOVersion = types.Int64Value(1)
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get(),
			expectPassword: true,
			wantGenerated:  "",
		},
		{
			// password_hash takes a separate branch from password/password_wo
			// (its own UpdateServicePassword call), so it needs its own case.
			name: "explicit password_hash supplied: generated_password stays null",
			plan: test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.Password = types.StringNull()
				s.PasswordHash = types.StringValue("n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg=")
				s.DoubleSha1PasswordHash = types.StringNull()
				s.PasswordWO = types.StringNull()
				s.PasswordWOVersion = types.Int64Null()
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get(),
			expectPassword: true,
			wantGenerated:  "",
		},
		{
			// Secondary/hydra services (data_warehouse_id set) share the
			// parent's default user and never get their own password -
			// generated_password must be null even though CreateService's
			// mock still returns one.
			name: "secondary service: generated_password is null, no password call at all",
			plan: test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.DataWarehouseID = types.StringValue("dwh-1")
				s.Password = types.StringNull()
				s.PasswordHash = types.StringNull()
				s.DoubleSha1PasswordHash = types.StringNull()
				s.PasswordWO = types.StringNull()
				s.PasswordWOVersion = types.Int64Null()
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get(),
			expectPassword: false,
			wantGenerated:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			var passwordCalled bool
			apiClientMock := api.NewClientMock(mc).
				CreateServiceMock.Return(&createResp, "api-generated-secret", nil).
				WaitForServiceStateMock.Return(nil).
				GetServiceMock.Return(&syncResp, nil).
				UpdateServicePasswordMock.Optional().Set(func(_ context.Context, _ string, _ api.ServicePasswordUpdate) (*api.ServicePasswordUpdateResult, error) {
				passwordCalled = true
				return &api.ServicePasswordUpdateResult{}, nil
			})

			r.client = apiClientMock

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &tt.plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			req := resource.CreateRequest{
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
			}

			if passwordCalled != tt.expectPassword {
				t.Errorf("UpdateServicePassword called = %v, want %v", passwordCalled, tt.expectPassword)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			// Computed: must always settle to a known value, never stay unknown.
			if out.GeneratedPassword.IsUnknown() {
				t.Error("generated_password is still unknown after apply")
			}
			if tt.wantGenerated == "" {
				if !out.GeneratedPassword.IsNull() {
					t.Errorf("generated_password = %q, want null", out.GeneratedPassword.ValueString())
				}
			} else if out.GeneratedPassword.ValueString() != tt.wantGenerated {
				t.Errorf("generated_password = %q, want %q", out.GeneratedPassword.ValueString(), tt.wantGenerated)
			}
		})
	}
}

// When gap/time_frame are unknown in the plan (Optional+Computed, no prior state), Create must omit them from the
// UpdateSnapshotConfiguration call — ValueInt32Pointer() on an unknown returns a pointer to 0, which omitempty can't
// drop, so a naive mapping would PATCH gap:0/timeFrame:0 and be rejected as an unsupported cadence.
func TestServiceResource_Create_snapshotOmitsUnknownCadence(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	createResp := getBaseResponse("svc-new")
	createResp.State = api.StateRunning
	syncResp := createResp

	plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Password = types.StringNull()
		s.PasswordHash = types.StringNull()
		s.DoubleSha1PasswordHash = types.StringNull()
		s.PasswordWO = types.StringNull()
		s.PasswordWOVersion = types.Int64Null()
		s.GeneratedPassword = types.StringUnknown()
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
		s.SnapshotConfiguration = models.SnapshotConfiguration{
			Enabled:   types.BoolValue(true),
			Gap:       types.Int32Unknown(),
			TimeFrame: types.Int32Unknown(),
		}.ObjectValue()
	}).Get()

	mc := minimock.NewController(t)
	var captured api.SnapshotConfiguration
	apiClientMock := api.NewClientMock(mc).
		CreateServiceMock.Return(&createResp, "api-generated-secret", nil).
		WaitForServiceStateMock.Return(nil).
		GetServiceMock.Return(&syncResp, nil).
		UpdateServicePasswordMock.Optional().Return(&api.ServicePasswordUpdateResult{}, nil).
		UpdateSnapshotConfigurationMock.Set(func(_ context.Context, _ string, cfg api.SnapshotConfiguration) (*api.SnapshotConfiguration, error) {
		captured = cfg
		return &cfg, nil
	})

	r.client = apiClientMock

	planVal := tfsdk.Plan{Schema: sch}
	if d := planVal.Set(ctx, &plan); d.HasError() {
		t.Fatalf("encoding plan: %v", d.Errors())
	}
	req := resource.CreateRequest{
		Plan:   planVal,
		Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
	}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
	r.Create(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
	}

	if captured.Enabled == nil || !*captured.Enabled {
		t.Errorf("enabled = %v, want a pointer to true", captured.Enabled)
	}
	if captured.Gap != nil {
		t.Errorf("gap = %v, want nil (unknown must be omitted)", *captured.Gap)
	}
	if captured.TimeFrame != nil {
		t.Errorf("timeFrame = %v, want nil (unknown must be omitted)", *captured.TimeFrame)
	}
}

// A snapshot PATCH failure during Create surfaces a clear, snapshot-specific error. (Matching the backup and
// query-endpoint paths, the service is already created at this point and is left untracked on failure. The ModifyPlan
// eligibility gate catches the common ineligible-org case at plan; this residual path remains only when the gate
// deferred — a transient GetOrganization error, an API predating capabilities.snapshots, or eligibility lapsing
// between plan and apply.)
func TestServiceResource_Create_snapshotFailureSurfacesError(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	createResp := getBaseResponse("svc-new")
	createResp.State = api.StateRunning

	plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Password = types.StringNull()
		s.PasswordHash = types.StringNull()
		s.DoubleSha1PasswordHash = types.StringNull()
		s.PasswordWO = types.StringNull()
		s.PasswordWOVersion = types.Int64Null()
		s.GeneratedPassword = types.StringUnknown()
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
		s.SnapshotConfiguration = models.SnapshotConfiguration{
			Enabled:   types.BoolValue(true),
			Gap:       types.Int32Value(30),
			TimeFrame: types.Int32Value(1440),
		}.ObjectValue()
	}).Get()

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		CreateServiceMock.Return(&createResp, "api-generated-secret", nil).
		WaitForServiceStateMock.Return(nil).
		UpdateServicePasswordMock.Optional().Return(&api.ServicePasswordUpdateResult{}, nil).
		UpdateSnapshotConfigurationMock.Return(nil, errors.New("snapshots are not enabled for this organization"))

	planVal := tfsdk.Plan{Schema: sch}
	if d := planVal.Set(ctx, &plan); d.HasError() {
		t.Fatalf("encoding plan: %v", d.Errors())
	}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
	r.Create(ctx, resource.CreateRequest{Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected Create to surface the snapshot PATCH error")
	}
	if !detailContains(resp.Diagnostics, "snapshot") {
		t.Errorf("expected the surfaced error to mention the snapshot configuration; got %v", resp.Diagnostics.Errors())
	}
}

// If CreateService's response carries an empty (rather than absent) password
// - a tier that doesn't assign one, or a future API change - generated_password
// must be stored as null, not as the empty string, which would be
// indistinguishable in HCL from "the password really is empty".
func TestServiceResource_Create_generatedPassword_emptyResponseStaysNull(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	createResp := getBaseResponse("svc-new")
	createResp.State = api.StateRunning
	syncResp := createResp

	plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Password = types.StringNull()
		s.PasswordHash = types.StringNull()
		s.DoubleSha1PasswordHash = types.StringNull()
		s.PasswordWO = types.StringNull()
		s.PasswordWOVersion = types.Int64Null()
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
		// Computed with no prior state: the framework plans this as unknown.
		s.GeneratedPassword = types.StringUnknown()
	}).Get()

	mc := minimock.NewController(t)
	apiClientMock := api.NewClientMock(mc).
		CreateServiceMock.Return(&createResp, "", nil). // empty password in the create response
		WaitForServiceStateMock.Return(nil).
		GetServiceMock.Return(&syncResp, nil).
		UpdateServicePasswordMock.Optional().Return(&api.ServicePasswordUpdateResult{}, nil)

	r.client = apiClientMock

	planVal := tfsdk.Plan{Schema: sch}
	if d := planVal.Set(ctx, &plan); d.HasError() {
		t.Fatalf("encoding plan: %v", d.Errors())
	}
	req := resource.CreateRequest{
		Plan:   planVal,
		Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
	}
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
	r.Create(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
	}

	var out models.ServiceResourceModel
	if d := resp.State.Get(ctx, &out); d.HasError() {
		t.Fatalf("decoding post-apply state: %v", d.Errors())
	}
	if out.GeneratedPassword.IsUnknown() {
		t.Fatal("generated_password is still unknown after apply")
	}
	if !out.GeneratedPassword.IsNull() {
		t.Errorf("generated_password = %q, want null (not empty string)", out.GeneratedPassword.ValueString())
	}
}

// A profile change is an in-place update carried on the replicaScaling PATCH. A BYOC profile is a pin
// the API checks against both per-replica memory bounds in the same request, so the planned memory
// must ride along even when unchanged; a non-BYOC profile change sends only the profile.
func TestServiceResource_Update_profile(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	byocState := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierProduction)
		s.BYOCID = types.StringValue("byoc-1")
		s.Profile = types.StringValue("v1-standard-byoc-16")
		s.MinReplicaMemoryGb = types.Int64Value(48)
		s.MaxReplicaMemoryGb = types.Int64Value(48)
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()
	byocPlan := test.NewUpdater(byocState).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue("v1-highcpu-byoc-16")
	}).Get()
	enterpriseState := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierProduction)
		s.Profile = types.StringValue("v1-default")
		s.MinReplicaMemoryGb = types.Int64Null()
		s.MaxReplicaMemoryGb = types.Int64Null()
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()
	enterprisePlan := test.NewUpdater(enterpriseState).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue("v1-highmem-m")
	}).Get()
	rangedGen1State := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.Tier = types.StringValue(api.TierPPv2)
		s.Profile = types.StringValue("v1-default")
		s.IdleScaling = types.BoolValue(true)
		s.IdleTimeoutMinutes = types.Int64Value(5)
		s.NumReplicas = types.Int64Value(3)
		s.MinReplicaMemoryGb = types.Int64Value(16)
		s.MaxReplicaMemoryGb = types.Int64Value(64)
		s.MinTotalMemoryGb = types.Int64Null()
		s.MaxTotalMemoryGb = types.Int64Null()
	}).Get()
	gen2State := test.NewUpdater(rangedGen1State).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue(api.ProfileGen2)
		s.IdleScaling = types.BoolValue(false)
		s.IdleTimeoutMinutes = types.Int64Null()
		s.NumReplicas = types.Int64Value(4)
		s.MinReplicaMemoryGb = types.Int64Value(32)
		s.MaxReplicaMemoryGb = types.Int64Value(32)
	}).Get()
	profileOnlyGen1State := test.NewUpdater(gen2State).Update(func(s *models.ServiceResourceModel) {
		s.Profile = types.StringValue("v1-default")
	}).Get()

	responseWithProfile := func(profile string, memoryGb *int) *api.Service {
		return test.NewUpdater(getBaseResponse(encodableInitialState().ID.ValueString())).Update(func(src *api.Service) {
			src.Tier = api.TierProduction
			src.Profile = &profile
			src.MinReplicaMemoryGb = memoryGb
			src.MaxReplicaMemoryGb = memoryGb
		}).GetPtr()
	}
	// The read after a switch returns what was planned, so the post-apply state can be compared with the plan.
	responseMatching := func(m models.ServiceResourceModel) *api.Service {
		return test.NewUpdater(getBaseResponse(encodableInitialState().ID.ValueString())).Update(func(src *api.Service) {
			profile := m.Profile.ValueString()
			minMemory := int(m.MinReplicaMemoryGb.ValueInt64())
			maxMemory := int(m.MaxReplicaMemoryGb.ValueInt64())
			replicas := int(m.NumReplicas.ValueInt64())
			src.Tier = api.TierPPv2
			src.Profile = &profile
			src.MinReplicaMemoryGb = &minMemory
			src.MaxReplicaMemoryGb = &maxMemory
			src.NumReplicas = &replicas
			src.IdleScaling = m.IdleScaling.ValueBool()
			src.IdleTimeoutMinutes = nil
			if !m.IdleTimeoutMinutes.IsNull() {
				timeout := int(m.IdleTimeoutMinutes.ValueInt64())
				src.IdleTimeoutMinutes = &timeout
			}
		}).GetPtr()
	}
	memory48 := 48

	tests := []struct {
		name        string
		state       models.ServiceResourceModel
		plan        models.ServiceResourceModel
		response    *api.Service
		wantPatch   bool
		wantProfile string
		wantSizing  bool
		check       func(t *testing.T, u api.ReplicaScalingUpdate)
	}{
		{
			name:        "BYOC profile change sends the profile with both unchanged memory bounds",
			state:       byocState,
			plan:        byocPlan,
			response:    responseWithProfile("v1-highcpu-byoc-16", &memory48),
			wantPatch:   true,
			wantProfile: "v1-highcpu-byoc-16",
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != "v1-highcpu-byoc-16" {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 48 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 48 {
					t.Errorf("unchanged per-replica memory must ride along with a BYOC profile pin: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
			},
		},
		{
			name:        "non-BYOC profile change sends only the profile",
			state:       enterpriseState,
			plan:        enterprisePlan,
			response:    responseWithProfile("v1-highmem-m", nil),
			wantPatch:   true,
			wantProfile: "v1-highmem-m",
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != "v1-highmem-m" {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.MinReplicaMemoryGb != nil || u.MaxReplicaMemoryGb != nil {
					t.Errorf("memory must not be sent when it is not configured: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
			},
		},
		{
			name:        "a Gen 1 to Gen 2 switch sends the profile, size, replica count and idling in one PATCH",
			state:       rangedGen1State,
			plan:        gen2State,
			response:    responseMatching(gen2State),
			wantPatch:   true,
			wantProfile: api.ProfileGen2,
			wantSizing:  true,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != api.ProfileGen2 {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 32 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 32 {
					t.Errorf("fixed Gen 2 memory not sent: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
				if u.NumReplicas == nil || *u.NumReplicas != 4 {
					t.Errorf("replica count not sent: %v", u.NumReplicas)
				}
				if u.IdleScaling == nil || *u.IdleScaling {
					t.Errorf("idle_scaling = false not sent: %v", u.IdleScaling)
				}
			},
		},
		{
			name:        "a Gen 2 to ranged, idling Gen 1 switch sends v1-default, the memory range and idling in one PATCH",
			state:       gen2State,
			plan:        rangedGen1State,
			response:    responseMatching(rangedGen1State),
			wantPatch:   true,
			wantProfile: "v1-default",
			wantSizing:  true,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != "v1-default" {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 16 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 64 {
					t.Errorf("Gen 1 memory range not sent: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
				if u.IdleScaling == nil || !*u.IdleScaling {
					t.Errorf("idle_scaling = true not sent: %v", u.IdleScaling)
				}
				if u.IdleTimeoutMinutes == nil || *u.IdleTimeoutMinutes != 5 {
					t.Errorf("idle_timeout_minutes not sent: %v", u.IdleTimeoutMinutes)
				}
				if u.NumReplicas == nil || *u.NumReplicas != 3 {
					t.Errorf("replica count not sent: %v", u.NumReplicas)
				}
			},
		},
		{
			name:        "a switch to Gen 2 from a service with no stored profile sends the profile",
			state:       test.NewUpdater(rangedGen1State).Update(func(s *models.ServiceResourceModel) { s.Profile = types.StringNull() }).Get(),
			plan:        gen2State,
			response:    responseMatching(gen2State),
			wantPatch:   true,
			wantProfile: api.ProfileGen2,
			wantSizing:  true,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != api.ProfileGen2 {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 32 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 32 {
					t.Errorf("fixed Gen 2 memory not sent: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
				if u.IdleScaling == nil || *u.IdleScaling {
					t.Errorf("idle_scaling = false not sent: %v", u.IdleScaling)
				}
			},
		},
		{
			name:        "a Gen 2 to Gen 1 switch that changes only profile sends v1-default and keeps the Gen 2 sizing",
			state:       gen2State,
			plan:        profileOnlyGen1State,
			response:    responseMatching(profileOnlyGen1State),
			wantPatch:   true,
			wantProfile: "v1-default",
			wantSizing:  true,
			check: func(t *testing.T, u api.ReplicaScalingUpdate) {
				if u.Profile == nil || *u.Profile != "v1-default" {
					t.Errorf("profile not sent: %v", u.Profile)
				}
				if u.IdleScaling != nil && *u.IdleScaling {
					t.Errorf("idle_scaling = true sent for a profile-only switch")
				}
				if u.MinReplicaMemoryGb == nil || *u.MinReplicaMemoryGb != 32 || u.MaxReplicaMemoryGb == nil || *u.MaxReplicaMemoryGb != 32 {
					t.Errorf("unchanged Gen 2 memory not sent with the profile: minMem=%v maxMem=%v", u.MinReplicaMemoryGb, u.MaxReplicaMemoryGb)
				}
			},
		},
		{
			name:        "unchanged profile does not trigger a scaling PATCH",
			state:       byocState,
			plan:        byocState,
			response:    responseWithProfile("v1-standard-byoc-16", &memory48),
			wantPatch:   false,
			wantProfile: "v1-standard-byoc-16",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			patched := false
			var captured api.ReplicaScalingUpdate
			apiClientMock := api.NewClientMock(mc).
				UpdateReplicaScalingMock.Optional().Set(func(_ context.Context, _ string, u api.ReplicaScalingUpdate) (*api.Service, error) {
				patched = true
				captured = u
				return tt.response, nil
			}).
				GetServiceMock.Return(tt.response, nil)

			r.client = apiClientMock

			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &tt.state); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &tt.plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			req := resource.UpdateRequest{
				State:  stateVal,
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update returned errors: %v", resp.Diagnostics.Errors())
			}
			if patched != tt.wantPatch {
				t.Fatalf("replicaScaling PATCH sent = %v, want %v", patched, tt.wantPatch)
			}
			if tt.check != nil {
				tt.check(t, captured)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if out.Profile.ValueString() != tt.wantProfile {
				t.Errorf("post-apply profile = %v, want %q", out.Profile, tt.wantProfile)
			}
			if tt.wantSizing {
				if !out.NumReplicas.Equal(tt.plan.NumReplicas) || !out.MinReplicaMemoryGb.Equal(tt.plan.MinReplicaMemoryGb) ||
					!out.MaxReplicaMemoryGb.Equal(tt.plan.MaxReplicaMemoryGb) || !out.IdleScaling.Equal(tt.plan.IdleScaling) ||
					!out.IdleTimeoutMinutes.Equal(tt.plan.IdleTimeoutMinutes) {
					t.Errorf("post-apply sizing differs from the plan: replicas=%v minMem=%v maxMem=%v idle=%v idleTimeout=%v",
						out.NumReplicas, out.MinReplicaMemoryGb, out.MaxReplicaMemoryGb, out.IdleScaling, out.IdleTimeoutMinutes)
				}
			}
		})
	}
}

func TestServiceResource_Create_profile(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	profileName := "v1-standard-byoc-4"

	tests := []struct {
		name        string
		planProfile types.String
		respProfile *string
		wantSent    *string
		wantState   types.String
	}{
		{
			name:        "configured profile is sent to the API and synced into state",
			planProfile: types.StringValue(profileName),
			respProfile: &profileName,
			wantSent:    &profileName,
			wantState:   types.StringValue(profileName),
		},
		{
			name:        "unconfigured profile (planned unknown) is omitted from the API payload",
			planProfile: types.StringUnknown(),
			respProfile: nil,
			wantSent:    nil,
			wantState:   types.StringNull(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createResp := getBaseResponse("svc-new")
			createResp.State = api.StateRunning
			createResp.Profile = tt.respProfile
			syncResp := createResp

			var sentProfile *string
			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
				sentProfile = s.Profile
				return &createResp, "api-generated-secret", nil
			}).
				WaitForServiceStateMock.Return(nil).
				GetServiceMock.Return(&syncResp, nil)

			r.client = apiClientMock

			plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.Profile = tt.planProfile
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				// Computed with no prior state: the framework plans this as unknown.
				s.GeneratedPassword = types.StringUnknown()
			}).Get()

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			req := resource.CreateRequest{
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
			}

			switch {
			case tt.wantSent == nil && sentProfile != nil:
				t.Errorf("profile sent to API = %q, want omitted", *sentProfile)
			case tt.wantSent != nil && sentProfile == nil:
				t.Errorf("profile omitted from API payload, want %q", *tt.wantSent)
			case tt.wantSent != nil && *sentProfile != *tt.wantSent:
				t.Errorf("profile sent to API = %q, want %q", *sentProfile, *tt.wantSent)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			// Computed: must always settle to a known value, never stay unknown.
			if out.Profile.IsUnknown() {
				t.Error("profile is still unknown after apply")
			}
			if !out.Profile.Equal(tt.wantState) {
				t.Errorf("profile in state = %v, want %v", out.Profile, tt.wantState)
			}
		})
	}
}

func TestServiceResource_Update_passwordHashes(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)
	state := encodableInitialState()
	state.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
	state.PasswordHash = types.StringValue(strings.Repeat("A", 43) + "=")
	state.DoubleSha1PasswordHash = types.StringValue(strings.Repeat("a", 40))

	syncResp := getBaseResponse(state.ID.ValueString())
	syncResp.State = api.StateRunning
	syncResp.Name = "renamed"

	tests := []struct {
		name           string
		hash           types.String
		doubleSHA1     types.String
		expectPassword bool
	}{
		{"rename preserves both hashes", state.PasswordHash, state.DoubleSha1PasswordHash, false},
		{"SHA256 changes", types.StringValue(strings.Repeat("B", 42) + "A="), state.DoubleSha1PasswordHash, true},
		{"double SHA1 changes", state.PasswordHash, types.StringValue(strings.Repeat("b", 40)), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := state
			plan.Name = types.StringValue(syncResp.Name)
			plan.PasswordHash = tt.hash
			plan.DoubleSha1PasswordHash = tt.doubleSHA1

			client := api.NewClientMock(minimock.NewController(t)).
				UpdateServiceMock.Return(&syncResp, nil).
				UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
				GetServiceMock.Return(&syncResp, nil)
			if tt.expectPassword {
				client.UpdateServicePasswordMock.Expect(ctx, state.ID.ValueString(), api.ServicePasswordUpdate{
					NewPasswordHash:   tt.hash.ValueString(),
					NewDoubleSha1Hash: tt.doubleSHA1.ValueString(),
				}).Times(1).Return(&api.ServicePasswordUpdateResult{}, nil)
			}
			r.client = client

			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &state); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, resource.UpdateRequest{State: stateVal, Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update returned errors: %v", resp.Diagnostics.Errors())
			}
		})
	}
}

// When Update itself changes the password, any generated_password carried
// forward from create is known-wrong (not merely possibly-stale), so it must
// be cleared rather than left in state via UseStateForUnknown.
func TestServiceResource_Update_generatedPasswordClearedOnPasswordChange(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	syncResp := getBaseResponse(encodableInitialState().ID.ValueString())
	syncResp.State = api.StateRunning

	base := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.GeneratedPassword = types.StringValue("api-generated-secret")
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
	}).Get()

	tests := []struct {
		name           string
		plan           models.ServiceResourceModel
		wantCleared    bool
		expectPassword bool
	}{
		{
			name: "password changed: generated_password is cleared",
			plan: test.NewUpdater(base).Update(func(s *models.ServiceResourceModel) {
				s.Password = types.StringValue("new-password")
			}).Get(),
			wantCleared:    true,
			expectPassword: true,
		},
		{
			name:           "nothing password-related changed: generated_password is preserved",
			plan:           base,
			wantCleared:    false,
			expectPassword: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mc := minimock.NewController(t)
			var passwordCalled bool
			apiClientMock := api.NewClientMock(mc).
				UpdateServiceMock.Optional().Return(&syncResp, nil).
				UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
				GetServiceMock.Return(&syncResp, nil).
				UpdateServicePasswordMock.Optional().Set(func(_ context.Context, _ string, _ api.ServicePasswordUpdate) (*api.ServicePasswordUpdateResult, error) {
				passwordCalled = true
				return &api.ServicePasswordUpdateResult{}, nil
			})

			r.client = apiClientMock

			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &base); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &tt.plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			req := resource.UpdateRequest{
				State:  stateVal,
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}
			resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update returned errors: %v", resp.Diagnostics.Errors())
			}

			if passwordCalled != tt.expectPassword {
				t.Errorf("UpdateServicePassword called = %v, want %v", passwordCalled, tt.expectPassword)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if tt.wantCleared {
				if !out.GeneratedPassword.IsNull() {
					t.Errorf("generated_password = %q, want null after a password change", out.GeneratedPassword.ValueString())
				}
			} else if out.GeneratedPassword.ValueString() != "api-generated-secret" {
				t.Errorf("generated_password = %v, want it preserved as %q", out.GeneratedPassword, "api-generated-secret")
			}
		})
	}
}

// Terraform rejects an applied value that differs from a known planned one.
// UseStateForUnknown copies the prior generated_password into the plan, so
// any apply that clears it must be preceded by ModifyPlan marking it unknown
// — otherwise the provider produces an inconsistent result after apply. This
// runs the two phases in order and asserts the applied value is legal for the
// planned one.
func TestServiceResource_generatedPassword_planApplyConsistency(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	syncResp := getBaseResponse(encodableInitialState().ID.ValueString())
	syncResp.State = api.StateRunning

	priorState := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.GeneratedPassword = types.StringValue("api-generated-secret")
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
	}).Get()

	tests := []struct {
		name    string
		mutate  func(s *models.ServiceResourceModel)
		wantNil bool // expected applied value: null (cleared) vs preserved
	}{
		{
			name:    "password change clears it",
			mutate:  func(s *models.ServiceResourceModel) { s.Password = types.StringValue("new-password") },
			wantNil: true,
		},
		{
			name:    "unrelated change preserves it",
			mutate:  func(s *models.ServiceResourceModel) { s.Name = types.StringValue("renamed") },
			wantNil: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The framework marks unconfigured Computed attributes unknown on
			// update; UseStateForUnknown then copies the prior value in. Model
			// that starting point explicitly.
			proposed := test.NewUpdater(priorState).Update(tt.mutate).Get()

			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &priorState); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &proposed); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}

			planResp := &resource.ModifyPlanResponse{Plan: planVal}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{
				State:  stateVal,
				Plan:   planVal,
				Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
			}, planResp)
			if planResp.Diagnostics.HasError() {
				t.Fatalf("ModifyPlan returned errors: %v", planResp.Diagnostics.Errors())
			}

			var planned models.ServiceResourceModel
			if d := planResp.Plan.Get(ctx, &planned); d.HasError() {
				t.Fatalf("decoding plan: %v", d.Errors())
			}

			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				UpdateServiceMock.Optional().Return(&syncResp, nil).
				UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
				GetServiceMock.Return(&syncResp, nil).
				UpdateServicePasswordMock.Optional().Return(&api.ServicePasswordUpdateResult{}, nil)
			r.client = apiClientMock

			applyResp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, resource.UpdateRequest{
				State:  stateVal,
				Plan:   planResp.Plan,
				Config: tfsdk.Config{Schema: sch, Raw: planResp.Plan.Raw},
			}, applyResp)
			if applyResp.Diagnostics.HasError() {
				t.Fatalf("Update returned errors: %v", applyResp.Diagnostics.Errors())
			}

			var applied models.ServiceResourceModel
			if d := applyResp.State.Get(ctx, &applied); d.HasError() {
				t.Fatalf("decoding applied state: %v", d.Errors())
			}

			// The contract: an applied value may only differ from the planned
			// one if the plan was unknown. It must also never stay unknown.
			if applied.GeneratedPassword.IsUnknown() {
				t.Error("generated_password is still unknown after apply")
			}
			if !planned.GeneratedPassword.IsUnknown() && !applied.GeneratedPassword.Equal(planned.GeneratedPassword) {
				t.Errorf("inconsistent result after apply: planned %v (known), applied %v",
					planned.GeneratedPassword, applied.GeneratedPassword)
			}

			if tt.wantNil && !applied.GeneratedPassword.IsNull() {
				t.Errorf("generated_password = %v, want null", applied.GeneratedPassword)
			}
			if !tt.wantNil && applied.GeneratedPassword.ValueString() != "api-generated-secret" {
				t.Errorf("generated_password = %v, want it preserved", applied.GeneratedPassword)
			}
		})
	}
}

func TestToAPISnapshotConfiguration(t *testing.T) {
	i32 := func(v int32) *int32 { return &v }
	b := func(v bool) *bool { return &v }
	tests := []struct {
		name string
		in   models.SnapshotConfiguration
		want api.SnapshotConfiguration
	}{
		{
			name: "known fields are all sent",
			in:   models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)},
			want: api.SnapshotConfiguration{Enabled: b(true), Gap: i32(30), TimeFrame: i32(1440)},
		},
		{
			// An omitted Optional+Computed cadence field is Unknown and must be left off the payload — a
			// pointer-to-0 would reach the API as gap:0/timeFrame:0 and be rejected as an unsupported cadence.
			name: "unknown cadence is omitted, not sent as zero",
			in:   models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Unknown(), TimeFrame: types.Int32Unknown()},
			want: api.SnapshotConfiguration{Enabled: b(true)},
		},
		{
			name: "disabled with a known cadence sends every field",
			in:   models.SnapshotConfiguration{Enabled: types.BoolValue(false), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)},
			want: api.SnapshotConfiguration{Enabled: b(false), Gap: i32(30), TimeFrame: i32(1440)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toAPISnapshotConfiguration(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("toAPISnapshotConfiguration() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Update maps snapshot config through the same helper as Create (so an unknown cadence is omitted) and skips the
// API call entirely when the planned config equals state.
func TestServiceResource_Update_snapshotConfiguration(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	syncResp := getBaseResponse(encodableInitialState().ID.ValueString())
	syncResp.State = api.StateRunning

	withSnapshot := func(obj types.Object) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			s.SnapshotConfiguration = obj
		}).Get()
	}
	enabledPreset := models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Value(30), TimeFrame: types.Int32Value(1440)}.ObjectValue()
	nullSnapshot := types.ObjectNull(models.SnapshotConfiguration{}.ObjectType().AttrTypes)

	runUpdate := func(t *testing.T, state, plan models.ServiceResourceModel) {
		t.Helper()
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan: %v", d.Errors())
		}
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
		r.Update(ctx, resource.UpdateRequest{State: stateVal, Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Update returned errors: %v", resp.Diagnostics.Errors())
		}
	}

	t.Run("unchanged snapshot config makes no API call", func(t *testing.T) {
		mc := minimock.NewController(t)
		var snapshotCalled bool
		r.client = api.NewClientMock(mc).
			UpdateServiceMock.Optional().Return(&syncResp, nil).
			UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
			GetServiceMock.Return(&syncResp, nil).
			UpdateSnapshotConfigurationMock.Optional().Set(func(_ context.Context, _ string, _ api.SnapshotConfiguration) (*api.SnapshotConfiguration, error) {
			snapshotCalled = true
			return &api.SnapshotConfiguration{}, nil
		})

		runUpdate(t, withSnapshot(enabledPreset), withSnapshot(enabledPreset))
		if snapshotCalled {
			t.Error("UpdateSnapshotConfiguration should not be called when the snapshot config is unchanged")
		}
	})

	t.Run("enabling with unknown cadence omits gap/time_frame", func(t *testing.T) {
		mc := minimock.NewController(t)
		var captured api.SnapshotConfiguration
		r.client = api.NewClientMock(mc).
			UpdateServiceMock.Optional().Return(&syncResp, nil).
			UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
			GetServiceMock.Return(&syncResp, nil).
			UpdateSnapshotConfigurationMock.Set(func(_ context.Context, _ string, cfg api.SnapshotConfiguration) (*api.SnapshotConfiguration, error) {
			captured = cfg
			return &cfg, nil
		})

		plan := withSnapshot(models.SnapshotConfiguration{Enabled: types.BoolValue(true), Gap: types.Int32Unknown(), TimeFrame: types.Int32Unknown()}.ObjectValue())
		runUpdate(t, withSnapshot(nullSnapshot), plan)
		if captured.Enabled == nil || !*captured.Enabled {
			t.Errorf("enabled = %v, want a pointer to true", captured.Enabled)
		}
		if captured.Gap != nil {
			t.Errorf("gap = %v, want nil (unknown must be omitted)", *captured.Gap)
		}
		if captured.TimeFrame != nil {
			t.Errorf("timeFrame = %v, want nil (unknown must be omitted)", *captured.TimeFrame)
		}
	})
}

// The plan-time snapshot-eligibility gate asks the org API whether the org can use snapshots (UC-1759's
// capabilities.snapshots), rejecting an ineligible org at plan. Nil client / nil capability defer to apply.
func TestServiceResource_ModifyPlan_snapshotEligibility(t *testing.T) {
	ctx := context.Background()
	sch := buildServiceSchema(t, ctx, &ServiceResource{})

	// A valid PPv2 horizontal config with snapshots enabled — reaches the eligibility gate (clears the dev-tier,
	// warehouse, and per-replica-memory guards, so nothing else errors first).
	baseCfg := func(mut func(*models.ServiceResourceModel)) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.Tier = types.StringValue(api.TierPPv2)
			s.AutoscalingMode = types.StringValue(api.AutoscalingModeHorizontal)
			s.MinReplicas = types.Int64Value(3)
			s.MaxReplicas = types.Int64Value(10)
			s.MinReplicaMemoryGb = types.Int64Value(16)
			s.MaxReplicaMemoryGb = types.Int64Value(16)
			s.NumReplicas = types.Int64Null()
			s.MinTotalMemoryGb = types.Int64Null()
			s.MaxTotalMemoryGb = types.Int64Null()
			s.SnapshotConfiguration = models.SnapshotConfiguration{
				Enabled:   types.BoolValue(true),
				Gap:       types.Int32Value(30),
				TimeFrame: types.Int32Value(1440),
			}.ObjectValue()
			if mut != nil {
				mut(s)
			}
		}).Get()
	}

	run := func(t *testing.T, res *ServiceResource, cfg models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &cfg); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  tfsdk.State{Schema: sch}, // null Raw => create
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		res.ModifyPlan(ctx, req, resp)
		return resp.Diagnostics
	}

	const ineligibleDetail = "can't use service snapshots"

	t.Run("ineligible org is rejected at plan", func(t *testing.T) {
		mc := minimock.NewController(t)
		res := &ServiceResource{client: api.NewClientMock(mc).
			GetOrganizationMock.Return(&api.OrgResult{Capabilities: &api.OrganizationCapabilities{Snapshots: boolPtr(false)}}, nil)}
		if !detailContains(run(t, res, baseCfg(nil)), ineligibleDetail) {
			t.Errorf("an ineligible org must be rejected at plan when snapshots are enabled")
		}
	})

	t.Run("eligible org is not rejected", func(t *testing.T) {
		mc := minimock.NewController(t)
		res := &ServiceResource{client: api.NewClientMock(mc).
			GetOrganizationMock.Return(&api.OrgResult{Capabilities: &api.OrganizationCapabilities{Snapshots: boolPtr(true)}}, nil)}
		if detailContains(run(t, res, baseCfg(nil)), ineligibleDetail) {
			t.Errorf("an eligible org must not be rejected")
		}
	})

	t.Run("older API without the capability defers to apply", func(t *testing.T) {
		mc := minimock.NewController(t)
		res := &ServiceResource{client: api.NewClientMock(mc).
			GetOrganizationMock.Return(&api.OrgResult{Capabilities: nil}, nil)}
		if detailContains(run(t, res, baseCfg(nil)), ineligibleDetail) {
			t.Errorf("a nil capability must defer to apply, not block the plan")
		}
	})

	t.Run("no snapshot_configuration skips the org lookup", func(t *testing.T) {
		mc := minimock.NewController(t)
		// GetOrganization is deliberately not registered: any call fails the test.
		res := &ServiceResource{client: api.NewClientMock(mc)}
		cfg := baseCfg(func(s *models.ServiceResourceModel) {
			s.SnapshotConfiguration = types.ObjectNull(models.SnapshotConfiguration{}.ObjectType().AttrTypes)
		})
		if run(t, res, cfg).HasError() {
			t.Errorf("a config without snapshot_configuration must plan cleanly without an org lookup")
		}
	})

	t.Run("unchanged enabled config on a no-op replan is not rejected and skips the org lookup", func(t *testing.T) {
		mc := minimock.NewController(t)
		// The gate is scoped to the enable-transition, so an unchanged snapshot block on a replan must not call
		// GetOrganization (left unregistered → any call fails the test) and must not hard-fail even if the org has
		// since become ineligible: apply skips the unchanged PATCH, so such a plan would have succeeded.
		res := &ServiceResource{client: api.NewClientMock(mc)}
		cfg := baseCfg(nil)
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &cfg); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &cfg); d.HasError() {
			t.Fatalf("encoding state failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal, // non-null and equal to the plan => unchanged snapshot block
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		res.ModifyPlan(ctx, req, resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("an unchanged enabled config on a no-op replan must not be rejected: %v", resp.Diagnostics.Errors())
		}
	})

	t.Run("changed enabled config on an update is rejected when the org is ineligible", func(t *testing.T) {
		mc := minimock.NewController(t)
		// A real update (non-null prior state) that changes the enabled snapshot block while the org is ineligible
		// must be rejected: apply would PATCH the changed config and fail on the org gate.
		res := &ServiceResource{client: api.NewClientMock(mc).
			GetOrganizationMock.Return(&api.OrgResult{Capabilities: &api.OrganizationCapabilities{Snapshots: boolPtr(false)}}, nil)}
		state := baseCfg(nil) // enabled, preset (30, 1440)
		plan := baseCfg(func(s *models.ServiceResourceModel) {
			s.SnapshotConfiguration = models.SnapshotConfiguration{
				Enabled:   types.BoolValue(true),
				Gap:       types.Int32Value(60),
				TimeFrame: types.Int32Value(2880),
			}.ObjectValue()
		})
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan failed: %v", d.Errors())
		}
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state failed: %v", d.Errors())
		}
		req := resource.ModifyPlanRequest{
			State:  stateVal, // non-null and different from the plan => changed snapshot block
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
		}
		resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: sch, Raw: planVal.Raw}}
		res.ModifyPlan(ctx, req, resp)
		if !detailContains(resp.Diagnostics, ineligibleDetail) {
			t.Errorf("a changed enabled config on an update must be rejected when the org is ineligible")
		}
	})

	t.Run("GetOrganization error defers to apply", func(t *testing.T) {
		mc := minimock.NewController(t)
		res := &ServiceResource{client: api.NewClientMock(mc).
			GetOrganizationMock.Return(nil, errors.New("transient org lookup failure"))}
		if run(t, res, baseCfg(nil)).HasError() {
			t.Errorf("a GetOrganization error must defer to apply, not block the plan")
		}
	})
}

func TestServiceResource_Update_replicaAwareRouting(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	syncResp := getBaseResponse(encodableInitialState().ID.ValueString())
	syncResp.State = api.StateRunning

	withRouting := func(obj types.Object) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			s.ReplicaAwareRouting = obj
		}).Get()
	}
	enabled := models.ReplicaAwareRouting{HTTPEnabled: types.BoolValue(true), NativeEnabled: types.BoolValue(false)}.ObjectValue()
	disabled := models.ReplicaAwareRouting{HTTPEnabled: types.BoolValue(false), NativeEnabled: types.BoolValue(false)}.ObjectValue()
	nullRouting := types.ObjectNull(models.ReplicaAwareRouting{}.ObjectType().AttrTypes)

	runUpdate := func(t *testing.T, state, plan models.ServiceResourceModel) diag.Diagnostics {
		t.Helper()
		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan: %v", d.Errors())
		}
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: sch}}
		r.Update(ctx, resource.UpdateRequest{State: stateVal, Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
		return resp.Diagnostics
	}

	baseMock := func(mc *minimock.Controller) *api.ClientMock {
		return api.NewClientMock(mc).
			UpdateServiceMock.Optional().Return(&syncResp, nil).
			UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
			GetServiceMock.Return(&syncResp, nil)
	}

	t.Run("unchanged block makes no API call", func(t *testing.T) {
		mc := minimock.NewController(t)
		var called bool
		r.client = baseMock(mc).
			GetReplicaAwareRoutingMock.Return(&api.ReplicaAwareRouting{HTTPEnabled: boolPtr(true), NativeEnabled: boolPtr(false)}, nil).
			UpdateReplicaAwareRoutingMock.Optional().Set(func(_ context.Context, _ string, _ api.ReplicaAwareRouting) (*api.ReplicaAwareRouting, error) {
			called = true
			return &api.ReplicaAwareRouting{}, nil
		})

		if diag := runUpdate(t, withRouting(enabled), withRouting(enabled)); diag.HasError() {
			t.Fatalf("Update returned errors: %v", diag.Errors())
		}
		if called {
			t.Error("UpdateReplicaAwareRouting should not be called when the block is unchanged")
		}
	})

	t.Run("changed block sends both flags", func(t *testing.T) {
		mc := minimock.NewController(t)
		var captured api.ReplicaAwareRouting
		r.client = baseMock(mc).
			GetReplicaAwareRoutingMock.Return(&api.ReplicaAwareRouting{HTTPEnabled: boolPtr(true), NativeEnabled: boolPtr(false)}, nil).
			UpdateReplicaAwareRoutingMock.Set(func(_ context.Context, _ string, routing api.ReplicaAwareRouting) (*api.ReplicaAwareRouting, error) {
			captured = routing
			return &routing, nil
		})

		if diag := runUpdate(t, withRouting(disabled), withRouting(enabled)); diag.HasError() {
			t.Fatalf("Update returned errors: %v", diag.Errors())
		}
		if captured.HTTPEnabled == nil || !*captured.HTTPEnabled {
			t.Errorf("httpEnabled = %v, want true", captured.HTTPEnabled)
		}
		if captured.NativeEnabled == nil || *captured.NativeEnabled {
			t.Errorf("nativeEnabled = %v, want false", captured.NativeEnabled)
		}
	})

	t.Run("absent block makes no API call", func(t *testing.T) {
		mc := minimock.NewController(t)
		var called bool
		r.client = baseMock(mc).
			UpdateReplicaAwareRoutingMock.Optional().Set(func(_ context.Context, _ string, _ api.ReplicaAwareRouting) (*api.ReplicaAwareRouting, error) {
			called = true
			return &api.ReplicaAwareRouting{}, nil
		})

		if diag := runUpdate(t, withRouting(nullRouting), withRouting(nullRouting)); diag.HasError() {
			t.Fatalf("Update returned errors: %v", diag.Errors())
		}
		if called {
			t.Error("UpdateReplicaAwareRouting should not be called when the block is absent")
		}
	})

	t.Run("forbidden update fails the apply", func(t *testing.T) {
		mc := minimock.NewController(t)
		r.client = api.NewClientMock(mc).
			UpdateServiceMock.Optional().Return(&syncResp, nil).
			UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
			GetServiceMock.Optional().Return(&syncResp, nil).
			UpdateReplicaAwareRoutingMock.Return(nil, errors.New("status: 403, body: feature not enabled"))

		diag := runUpdate(t, withRouting(disabled), withRouting(enabled))
		if !diag.HasError() {
			t.Fatal("Update should fail when PATCH is forbidden")
		}
	})
}

func TestServiceResource_syncReplicaAwareRouting(t *testing.T) {
	ctx := context.Background()
	state := getInitialState()
	httpEnabled := true
	nativeEnabled := false

	t.Run("managed block refreshes both flags", func(t *testing.T) {
		mc := minimock.NewController(t)
		current := state
		current.ReplicaAwareRouting = models.ReplicaAwareRouting{
			HTTPEnabled:   types.BoolValue(false),
			NativeEnabled: types.BoolValue(false),
		}.ObjectValue()
		service := getBaseResponse(state.ID.ValueString())
		r := &ServiceResource{client: api.NewClientMock(mc).
			GetServiceMock.Return(&service, nil).
			GetReplicaAwareRoutingMock.Return(&api.ReplicaAwareRouting{
			HTTPEnabled:   &httpEnabled,
			NativeEnabled: &nativeEnabled,
		}, nil)}

		if err := r.syncServiceState(ctx, &current, false); err != nil {
			t.Fatalf("syncServiceState: %v", err)
		}
		want := models.ReplicaAwareRouting{HTTPEnabled: types.BoolValue(true), NativeEnabled: types.BoolValue(false)}.ObjectValue()
		if !current.ReplicaAwareRouting.Equal(want) {
			t.Errorf("replica_aware_routing = %#v, want refreshed flags", current.ReplicaAwareRouting)
		}
	})

	t.Run("forbidden read clears a managed block", func(t *testing.T) {
		mc := minimock.NewController(t)
		current := state
		current.ReplicaAwareRouting = models.ReplicaAwareRouting{
			HTTPEnabled:   types.BoolValue(true),
			NativeEnabled: types.BoolValue(false),
		}.ObjectValue()
		service := getBaseResponse(state.ID.ValueString())
		r := &ServiceResource{client: api.NewClientMock(mc).
			GetServiceMock.Return(&service, nil).
			GetReplicaAwareRoutingMock.Return(nil, errors.New("status: 403, body: feature not enabled"))}

		if err := r.syncServiceState(ctx, &current, false); err != nil {
			t.Fatalf("syncServiceState: %v", err)
		}
		if !current.ReplicaAwareRouting.IsNull() {
			t.Error("a 403 on read should leave replica_aware_routing unset")
		}
	})

	t.Run("absent block does not call the endpoint", func(t *testing.T) {
		mc := minimock.NewController(t)
		current := state
		var called bool
		service := getBaseResponse(state.ID.ValueString())
		r := &ServiceResource{client: api.NewClientMock(mc).
			GetServiceMock.Return(&service, nil).
			GetReplicaAwareRoutingMock.Optional().Set(func(context.Context, string) (*api.ReplicaAwareRouting, error) {
			called = true
			return &api.ReplicaAwareRouting{}, nil
		})}

		if err := r.syncServiceState(ctx, &current, false); err != nil {
			t.Fatalf("syncServiceState: %v", err)
		}
		if called {
			t.Error("GetReplicaAwareRouting should not be called when the block is absent")
		}
		if !current.ReplicaAwareRouting.IsNull() {
			t.Error("an absent block should stay unset")
		}
	})
}
