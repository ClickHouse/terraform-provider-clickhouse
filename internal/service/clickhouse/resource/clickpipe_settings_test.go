package resource

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"testing"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

const (
	concurrencySetting     = "object_storage_concurrency"
	pollingIntervalSetting = "object_storage_polling_interval_ms"
)

// clickPipeSettings builds a `settings` value from numeric settings; nil stands
// for a configuration with no settings block.
func clickPipeSettings(settings map[string]float64) types.Dynamic {
	if settings == nil {
		return types.DynamicNull()
	}
	values := make(map[string]attr.Value, len(settings))
	attrTypes := make(map[string]attr.Type, len(settings))
	for key, value := range settings {
		values[key] = types.NumberValue(big.NewFloat(value))
		attrTypes[key] = types.NumberType
	}
	return types.DynamicValue(types.ObjectValueMust(attrTypes, values))
}

// objectStorageSettingsModel returns an object storage pipe model with the
// given settings, usable as plan or state.
func objectStorageSettingsModel(settings map[string]float64) models.ClickPipeResourceModel {
	model := buildObjectStoragePlan(types.BoolNull(), types.StringNull())
	destination := buildObjectStorageDestination()
	destination.ManagedTable = types.BoolValue(false)
	model.Destination = destination.ObjectValue()
	model.Settings = clickPipeSettings(settings)
	return model
}

// storedClickPipeSettings mirrors how the API reports settings: JSON numbers.
func storedClickPipeSettings(settings map[string]float64) map[string]any {
	stored := make(map[string]any, len(settings))
	for key, value := range settings {
		stored[key] = value
	}
	return stored
}

// newClickPipeSettingsAPI returns a client backed by one in-memory object
// storage pipe, along with that pipe. Like the ClickPipes API, it stores a
// concurrency for a new pipe even when none is sent, returns every stored
// setting, merges settings updates and rejects an empty one. Methods that
// change anything else about a pipe are not available, so a call to one fails
// the test.
func newClickPipeSettingsAPI(t *testing.T, state string, settings map[string]float64) (*api.ClientMock, *api.ClickPipe) {
	t.Helper()

	queueURL := "https://sqs.us-east-1.amazonaws.com/123456789012/MyQueue"
	authentication := api.ClickPipeAuthenticationIAMUser
	table := "data"
	managedTable := false
	pipe := &api.ClickPipe{
		ID:    "test-pipe-id",
		Name:  "test-object-storage-pipe",
		State: state,
		Source: api.ClickPipeSource{
			ObjectStorage: &api.ClickPipeObjectStorageSource{
				Type:           api.ClickPipeObjectStorageS3Type,
				Format:         "JSONEachRow",
				URL:            "https://test-bucket.s3.us-east-1.amazonaws.com/data/*.json",
				IsContinuous:   true,
				QueueURL:       &queueURL,
				Authentication: &authentication,
			},
		},
		Destination: api.ClickPipeDestination{
			Database:     "default",
			Table:        &table,
			ManagedTable: &managedTable,
			Columns:      []api.ClickPipeDestinationColumn{{Name: "id", Type: "Int32"}},
		},
		Settings: storedClickPipeSettings(settings),
	}

	current := func() *api.ClickPipe {
		reported := *pipe
		reported.Settings = maps.Clone(pipe.Settings)
		return &reported
	}
	store := func(settings map[string]any) {
		encoded, err := json.Marshal(settings)
		require.NoError(t, err)
		decoded := map[string]any{}
		require.NoError(t, json.Unmarshal(encoded, &decoded))
		maps.Copy(pipe.Settings, decoded)
	}

	mock := api.NewClientMock(minimock.NewController(t))
	mock.CreateClickPipeMock.Optional().Set(func(_ context.Context, _ string, created api.ClickPipe) (*api.ClickPipe, error) {
		pipe.Settings = map[string]any{concurrencySetting: float64(1)}
		store(created.Settings)
		return current(), nil
	})
	mock.GetClickPipeMock.Optional().Set(func(context.Context, string, string) (*api.ClickPipe, error) {
		return current(), nil
	})
	mock.WaitForClickPipeStateMock.Optional().Set(func(context.Context, string, string, func(string) bool, time.Duration) (*api.ClickPipe, error) {
		return current(), nil
	})
	mock.UpdateClickPipeSettingsMock.Optional().Set(func(_ context.Context, _, _ string, updated map[string]any) (map[string]any, error) {
		if len(updated) == 0 {
			return nil, errors.New(`status: 400, body: {"error":"BAD_REQUEST: request body: [object]","status":400}`)
		}
		store(updated)
		return current().Settings, nil
	})
	return mock, pipe
}

func settingsInState(ctx context.Context, t *testing.T, state tfsdk.State) types.Dynamic {
	t.Helper()
	var settings types.Dynamic
	diags := state.GetAttribute(ctx, path.Root("settings"), &settings)
	require.False(t, diags.HasError(), "reading settings from state failed: %v", diags.Errors())
	return settings
}

func assertClickPipeSettings(t *testing.T, want map[string]float64, got types.Dynamic) {
	t.Helper()
	wantValue := clickPipeSettings(want)
	assert.True(t, wantValue.Equal(got), "settings in state: want %s, got %s", wantValue, got)
}

func driveClickPipeCreate(ctx context.Context, t *testing.T, r *ClickPipeResource, planModel models.ClickPipeResourceModel) *resource.CreateResponse {
	t.Helper()

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "building resource schema failed: %v", schemaResp.Diagnostics.Errors())
	sch := schemaResp.Schema

	planVal := tfsdk.Plan{Schema: sch}
	require.False(t, planVal.Set(ctx, &planModel).HasError(), "encoding plan failed")

	req := resource.CreateRequest{
		Plan:   planVal,
		Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw},
	}
	// Like the framework, start from a null state of the resource's type.
	nullState := tftypes.NewValue(sch.Type().TerraformType(ctx), nil)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: nullState}}
	r.Create(ctx, req, resp)
	return resp
}

func TestClickPipeResource_Create_StateHoldsOnlyConfiguredSettings(t *testing.T) {
	tests := []struct {
		name       string
		configured map[string]float64
		wantStored map[string]float64
	}{
		{
			name:       "no settings block",
			configured: nil,
			wantStored: map[string]float64{concurrencySetting: 1},
		},
		{
			name:       "block that does not set the concurrency",
			configured: map[string]float64{pollingIntervalSetting: 10000},
			wantStored: map[string]float64{pollingIntervalSetting: 10000, concurrencySetting: 1},
		},
		{
			name:       "block that sets the concurrency",
			configured: map[string]float64{concurrencySetting: 4},
			wantStored: map[string]float64{concurrencySetting: 4},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			client, pipe := newClickPipeSettingsAPI(t, api.ClickPipeRunningState, nil)

			resp := driveClickPipeCreate(ctx, t, &ClickPipeResource{client: client}, objectStorageSettingsModel(test.configured))

			require.False(t, resp.Diagnostics.HasError(), "create failed: %v", resp.Diagnostics.Errors())
			assertClickPipeSettings(t, test.configured, settingsInState(ctx, t, resp.State))
			assert.Equal(t, storedClickPipeSettings(test.wantStored), pipe.Settings)
		})
	}
}

func TestClickPipeResource_Update_SendsOnlyConfiguredSettings(t *testing.T) {
	tests := []struct {
		name       string
		pipeState  string
		stored     map[string]float64
		tracked    map[string]float64
		configured map[string]float64
		wantStored map[string]float64
	}{
		{
			name:       "no settings block and state picked up the stored concurrency",
			pipeState:  api.ClickPipeRunningState,
			stored:     map[string]float64{concurrencySetting: 5},
			tracked:    map[string]float64{concurrencySetting: 5},
			configured: nil,
			wantStored: map[string]float64{concurrencySetting: 5},
		},
		{
			name:       "no settings block on a completed pipe",
			pipeState:  api.ClickPipeCompletedState,
			stored:     map[string]float64{concurrencySetting: 5},
			tracked:    map[string]float64{concurrencySetting: 5},
			configured: nil,
			wantStored: map[string]float64{concurrencySetting: 5},
		},
		{
			name:       "block that does not set the concurrency changes its own setting",
			pipeState:  api.ClickPipeRunningState,
			stored:     map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
			tracked:    map[string]float64{pollingIntervalSetting: 30000},
			configured: map[string]float64{pollingIntervalSetting: 10000},
			wantStored: map[string]float64{pollingIntervalSetting: 10000, concurrencySetting: 5},
		},
		{
			name:       "setting removed from the block keeps its value on the pipe",
			pipeState:  api.ClickPipeRunningState,
			stored:     map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
			tracked:    map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
			configured: map[string]float64{concurrencySetting: 5},
			wantStored: map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
		},
		{
			name:       "configured concurrency changes",
			pipeState:  api.ClickPipeRunningState,
			stored:     map[string]float64{concurrencySetting: 5},
			tracked:    map[string]float64{concurrencySetting: 5},
			configured: map[string]float64{concurrencySetting: 10},
			wantStored: map[string]float64{concurrencySetting: 10},
		},
		{
			name:       "block starts setting the value a completed pipe already has",
			pipeState:  api.ClickPipeCompletedState,
			stored:     map[string]float64{concurrencySetting: 5},
			tracked:    nil,
			configured: map[string]float64{concurrencySetting: 5},
			wantStored: map[string]float64{concurrencySetting: 5},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			client, pipe := newClickPipeSettingsAPI(t, test.pipeState, test.stored)
			state := objectStorageSettingsModel(test.tracked)
			state.State = types.StringValue(test.pipeState)
			plan := objectStorageSettingsModel(test.configured)
			plan.State = types.StringUnknown()

			resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: client}, state, plan)

			require.False(t, resp.Diagnostics.HasError(), "update failed: %v", resp.Diagnostics.Errors())
			assertClickPipeSettings(t, test.configured, settingsInState(ctx, t, resp.State))
			assert.Equal(t, storedClickPipeSettings(test.wantStored), pipe.Settings)
		})
	}
}

func TestClickPipeResource_syncClickPipeState_TracksOnlySettingsAlreadyInState(t *testing.T) {
	tests := []struct {
		name    string
		stored  map[string]float64
		tracked map[string]float64
		want    map[string]float64
	}{
		{
			name:    "no settings in state",
			stored:  map[string]float64{concurrencySetting: 5},
			tracked: nil,
			want:    nil,
		},
		{
			name:    "state without the concurrency",
			stored:  map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
			tracked: map[string]float64{pollingIntervalSetting: 30000},
			want:    map[string]float64{pollingIntervalSetting: 30000},
		},
		{
			name:    "tracked setting changed outside Terraform",
			stored:  map[string]float64{concurrencySetting: 8},
			tracked: map[string]float64{concurrencySetting: 5},
			want:    map[string]float64{concurrencySetting: 8},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			client, _ := newClickPipeSettingsAPI(t, api.ClickPipeRunningState, test.stored)
			state := objectStorageSettingsModel(test.tracked)

			require.NoError(t, (&ClickPipeResource{client: client}).syncClickPipeState(ctx, &state))

			assertClickPipeSettings(t, test.want, state.Settings)
		})
	}
}

func TestClickPipeResource_syncClickPipeState_ImportLeavesSettingsUnset(t *testing.T) {
	ctx := context.Background()
	client, _ := newClickPipeSettingsAPI(t, api.ClickPipeRunningState, map[string]float64{concurrencySetting: 5})
	imported := models.ClickPipeResourceModel{
		Timeouts:  clickPipeTimeouts("", ""),
		ID:        types.StringValue("test-pipe-id"),
		ServiceID: types.StringValue("service-123"),
		Source:    types.ObjectNull(models.ClickPipeSourceModel{}.ObjectType().AttrTypes),
	}

	require.NoError(t, (&ClickPipeResource{client: client}).syncClickPipeState(ctx, &imported))

	assertClickPipeSettings(t, nil, imported.Settings)
}

func TestClickPipeResource_ModifyPlan_WarnsWhenSettingsLeaveState(t *testing.T) {
	const summary = "ClickPipe settings are not reset"

	tests := []struct {
		name        string
		tracked     map[string]float64
		configured  map[string]float64
		wantWarning bool
	}{
		{
			name:        "settings block removed",
			tracked:     map[string]float64{concurrencySetting: 5},
			configured:  nil,
			wantWarning: true,
		},
		{
			name:        "setting removed from the block",
			tracked:     map[string]float64{pollingIntervalSetting: 30000, concurrencySetting: 5},
			configured:  map[string]float64{pollingIntervalSetting: 30000},
			wantWarning: true,
		},
		{
			name:        "setting changed",
			tracked:     map[string]float64{concurrencySetting: 5},
			configured:  map[string]float64{concurrencySetting: 10},
			wantWarning: false,
		},
		{
			name:        "setting added",
			tracked:     nil,
			configured:  map[string]float64{concurrencySetting: 5},
			wantWarning: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diags := driveClickPipeModifyPlan(context.Background(), t, objectStorageSettingsModel(test.tracked), objectStorageSettingsModel(test.configured))

			require.False(t, diags.HasError(), "planning failed: %v", diags.Errors())
			var details []string
			for _, warning := range diags.Warnings() {
				if warning.Summary() == summary {
					details = append(details, warning.Detail())
				}
			}
			if !test.wantWarning {
				assert.Empty(t, details)
				return
			}
			require.Len(t, details, 1)
			assert.Contains(t, details[0], concurrencySetting)
			assert.NotContains(t, details[0], pollingIntervalSetting)
		})
	}
}
