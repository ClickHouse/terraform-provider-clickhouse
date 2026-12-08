package resource

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// buildMySQLSkipBinlogPlan returns the minimal MySQL CDC plan from
// buildMySQLServerIDPlan with skip_binlog_retention_check set to skip.
func buildMySQLSkipBinlogPlan(t *testing.T, skip types.Bool) models.ClickPipeResourceModel {
	t.Helper()
	m := buildMySQLServerIDPlan(types.Int64Null())
	setMySQLSkipBinlog(t, &m, skip)
	return m
}

func setMySQLSkipBinlog(t *testing.T, m *models.ClickPipeResourceModel, skip types.Bool) {
	t.Helper()
	ctx := context.Background()
	var src models.ClickPipeSourceModel
	require.False(t, m.Source.As(ctx, &src, basetypes.ObjectAsOptions{}).HasError())
	var mysql models.ClickPipeMySQLSourceModel
	require.False(t, src.MySQL.As(ctx, &mysql, basetypes.ObjectAsOptions{}).HasError())
	mysql.SkipBinlogRetentionCheck = skip
	src.MySQL = mysql.ObjectValue()
	m.Source = src.ObjectValue()
}

func TestExtractSourceFromPlan_MySQL_SkipBinlogRetentionCheck(t *testing.T) {
	tests := []struct {
		name     string
		skip     types.Bool
		isUpdate bool
		expected *bool
	}{
		{name: "true is sent on create", skip: types.BoolValue(true), expected: boolPtr(true)},
		{name: "true is sent on update", skip: types.BoolValue(true), isUpdate: true, expected: boolPtr(true)},
		{name: "false is omitted", skip: types.BoolValue(false), expected: nil},
		{name: "null is omitted", skip: types.BoolNull(), expected: nil},
		{name: "unknown is omitted", skip: types.BoolUnknown(), expected: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &ClickPipeResource{}
			diagnostics := diag.Diagnostics{}
			source := r.extractSourceFromPlan(context.Background(), &diagnostics, buildMySQLSkipBinlogPlan(t, tt.skip), nil, tt.isUpdate)

			require.False(t, diagnostics.HasError(), "expected no errors, got: %v", diagnostics.Errors())
			require.NotNil(t, source.MySQL)
			assert.Equal(t, tt.expected, source.MySQL.SkipBinlogRetentionCheck)
		})
	}
}

func TestClickPipeMySQLSource_SkipBinlogRetentionCheckJSON(t *testing.T) {
	withTrue, err := json.Marshal(api.ClickPipeMySQLSource{Host: "h", SkipBinlogRetentionCheck: boolPtr(true)})
	require.NoError(t, err)
	assert.Contains(t, string(withTrue), `"skipBinlogRetentionCheck":true`)

	withFalse, err := json.Marshal(api.ClickPipeMySQLSource{Host: "h", SkipBinlogRetentionCheck: boolPtr(false)})
	require.NoError(t, err)
	assert.Contains(t, string(withFalse), `"skipBinlogRetentionCheck":false`)

	unset, err := json.Marshal(api.ClickPipeMySQLSource{Host: "h"})
	require.NoError(t, err)
	assert.NotContains(t, string(unset), "skipBinlogRetentionCheck")
}

func TestClickPipeResource_syncClickPipeState_MySQLSkipBinlogRetentionCheck(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name     string
		state    types.Bool
		apiValue *bool
		expected types.Bool
	}{
		{name: "API true", state: types.BoolValue(false), apiValue: boolPtr(true), expected: types.BoolValue(true)},
		{name: "API false", state: types.BoolValue(true), apiValue: boolPtr(false), expected: types.BoolValue(false)},
		// Matches the schema default, so pipes that predate the field plan no diff.
		{name: "API omits the field", state: types.BoolNull(), apiValue: nil, expected: types.BoolValue(false)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := buildMySQLSkipBinlogPlan(t, tt.state)
			apiPipe := mysqlAPIResponse(nil)
			apiPipe.Source.MySQL.SkipBinlogRetentionCheck = tt.apiValue

			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(ctx, state.ServiceID.ValueString(), state.ID.ValueString()).
				Return(apiPipe, nil)

			r := &ClickPipeResource{client: apiClientMock}
			require.NoError(t, r.syncClickPipeState(ctx, &state))

			mysqlModel := readMySQLModelFromState(ctx, t, state)
			assert.True(t, tt.expected.Equal(mysqlModel.SkipBinlogRetentionCheck), "expected %v, got %v", tt.expected, mysqlModel.SkipBinlogRetentionCheck)
		})
	}
}

// mysqlUpdateModel returns a MySQL CDC model encodable against the resource
// schema, reusing the Postgres update fixture for the non-source attributes.
func mysqlUpdateModel(ctx context.Context, t *testing.T, skip bool) models.ClickPipeResourceModel {
	t.Helper()
	m := postgresUpdateModel(ctx, t)
	m.Source = buildMySQLSkipBinlogPlan(t, types.BoolValue(skip)).Source
	return m
}

func TestClickPipeResource_Update_MySQLSkipBinlogRetentionCheckToggle(t *testing.T) {
	for _, tt := range []struct {
		name      string
		stateSkip bool
		planSkip  bool
	}{
		{name: "false to true", stateSkip: false, planSkip: true},
		{name: "true to false", stateSkip: true, planSkip: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			state := mysqlUpdateModel(ctx, t, tt.stateSkip)
			plan := mysqlUpdateModel(ctx, t, tt.planSkip)

			apiPipe := mysqlAPIResponse(nil)
			apiPipe.Source.MySQL.SkipBinlogRetentionCheck = boolPtr(tt.planSkip)
			var captured []api.ClickPipeUpdate
			mock := api.NewClientMock(minimock.NewController(t))
			mock.UpdateClickPipeMock.Set(func(_ context.Context, _, _ string, update api.ClickPipeUpdate) (*api.ClickPipe, error) {
				captured = append(captured, update)
				return apiPipe, nil
			})
			mock.WaitForClickPipeStateMock.Set(func(_ context.Context, _, _ string, _ func(string) bool, _ time.Duration) (*api.ClickPipe, error) {
				return apiPipe, nil
			})
			mock.GetClickPipeMock.Set(func(_ context.Context, _, _ string) (*api.ClickPipe, error) {
				return apiPipe, nil
			})

			resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
			require.False(t, resp.Diagnostics.HasError(), "update failed: %v", resp.Diagnostics.Errors())

			require.Len(t, captured, 1, "the toggle must go in one PATCH")
			require.NotNil(t, captured[0].Source)
			mysql := captured[0].Source.MySQL
			require.NotNil(t, mysql, "update payload carries no mysql source")
			assert.Equal(t, boolPtr(tt.planSkip), mysql.SkipBinlogRetentionCheck)
			assert.Nil(t, mysql.Credentials, "unchanged credentials must not be re-sent")
			assert.Empty(t, mysql.TableMappingsToAdd)
			assert.Empty(t, mysql.TableMappingsToRemove)
		})
	}
}
