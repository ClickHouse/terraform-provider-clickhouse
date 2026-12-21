package resource

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/postgres/resource/models"
)

func runningPostgresMCP(mcp *bool) *api.Postgres {
	pg := runningPostgres(nil)
	pg.MCPEnabled = mcp
	return pg
}

func TestPostgresMCPEnabledFromAPI(t *testing.T) {
	cases := []struct {
		name     string
		current  types.Bool
		apiValue *bool
		want     types.Bool
	}{
		{"api true", types.BoolNull(), ptrBool(true), types.BoolValue(true)},
		{"api false, unset stays null", types.BoolNull(), ptrBool(false), types.BoolNull()},
		{"api omitted, unset stays null", types.BoolNull(), nil, types.BoolNull()},
		{"api omitted, unknown becomes null", types.BoolUnknown(), nil, types.BoolNull()},
		{"api omitted, managed true reads as off", types.BoolValue(true), nil, types.BoolValue(false)},
		{"api false, managed false", types.BoolValue(false), ptrBool(false), types.BoolValue(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := postgresMCPEnabledFromAPI(tc.current, tc.apiValue); !got.Equal(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSettlePostgresMCPEnabled(t *testing.T) {
	cases := []struct {
		name      string
		planned   types.Bool
		sent      *bool
		reported  *bool
		want      types.Bool
		wantError bool
	}{
		{"nothing sent keeps plan", types.BoolValue(false), nil, nil, types.BoolValue(false), false},
		{"nothing sent, null plan", types.BoolNull(), nil, ptrBool(false), types.BoolNull(), false},
		{"sent true confirmed", types.BoolValue(true), ptrBool(true), ptrBool(true), types.BoolValue(true), false},
		{"sent true not reported", types.BoolValue(true), ptrBool(true), nil, types.BoolNull(), true},
		{"sent true reported false", types.BoolValue(true), ptrBool(true), ptrBool(false), types.BoolValue(false), true},
		{"sent false omitted", types.BoolValue(false), ptrBool(false), nil, types.BoolValue(false), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m models.PostgresServiceResourceModel
			m.MCPEnabled = types.BoolValue(true) // overwritten unless sent is nil and planned unknown
			detail := settlePostgresMCPEnabled(tc.planned, tc.sent, tc.reported, &m)
			if (detail != "") != tc.wantError {
				t.Errorf("detail = %q, wantError %v", detail, tc.wantError)
			}
			if !m.MCPEnabled.Equal(tc.want) {
				t.Errorf("state = %v, want %v", m.MCPEnabled, tc.want)
			}
		})
	}
}

func TestBuildPostgresUpdate_MCPEnabled(t *testing.T) {
	ctx := context.Background()
	m := func(mcp types.Bool) models.PostgresServiceResourceModel {
		return models.PostgresServiceResourceModel{
			Size:         types.StringValue("c6gd.large"),
			HaType:       types.StringValue("none"),
			StandbyCount: types.Int64Value(0),
			Tags:         mapTags("env", "prod"),
			MCPEnabled:   mcp,
		}
	}

	t.Run("turning on sends the flag and re-asserts tags", func(t *testing.T) {
		result, diags := buildPostgresUpdate(ctx, m(types.BoolValue(true)), m(types.BoolNull()))
		require.False(t, diags.HasError(), "%v", diags)
		require.NotNil(t, result.Body)
		require.NotNil(t, result.Body.MCPEnabled)
		require.True(t, *result.Body.MCPEnabled)
		require.Nil(t, result.Body.DeletionProtection)
		require.False(t, result.TransitionExpected, "the flag is not an instance transition")
		require.NotNil(t, result.Body.Tags)
		require.Equal(t, []api.Tag{{Key: "env", Value: "prod"}}, *result.Body.Tags)
		require.Empty(t, result.Body.Size)
		require.Empty(t, result.Body.HaType)
	})
	t.Run("turning off sends false", func(t *testing.T) {
		result, diags := buildPostgresUpdate(ctx, m(types.BoolValue(false)), m(types.BoolValue(true)))
		require.False(t, diags.HasError(), "%v", diags)
		require.NotNil(t, result.Body)
		require.NotNil(t, result.Body.MCPEnabled)
		require.False(t, *result.Body.MCPEnabled)
	})
	t.Run("removed from config is no change", func(t *testing.T) {
		result, diags := buildPostgresUpdate(ctx, m(types.BoolNull()), m(types.BoolValue(true)))
		require.False(t, diags.HasError(), "%v", diags)
		require.Nil(t, result.Body)
	})
	t.Run("unchanged is no change", func(t *testing.T) {
		result, diags := buildPostgresUpdate(ctx, m(types.BoolValue(true)), m(types.BoolValue(true)))
		require.False(t, diags.HasError(), "%v", diags)
		require.Nil(t, result.Body)
	})
}

func TestReplicaUpdateForbidden_MCPEnabled(t *testing.T) {
	state := gateModel(false)
	plan := gateModel(false)
	plan.MCPEnabled = types.BoolValue(true)
	diags := replicaUpdateForbidden(plan, state)
	require.True(t, diags.HasError())
	require.Contains(t, diags.Errors()[0].Detail(), "mcp_enabled")

	require.False(t, replicaUpdateForbidden(state, state).HasError())
}

func TestForbidMCPEnabledOnReplicaCreate(t *testing.T) {
	replica := func(mcp types.Bool) models.PostgresServiceResourceModel {
		m := gateModel(false)
		m.ReadReplicaOf = types.StringValue("pg-primary")
		m.MCPEnabled = mcp
		return m
	}
	require.True(t, forbidMCPEnabledOnReplicaCreate(replica(types.BoolValue(true))).HasError())
	require.False(t, forbidMCPEnabledOnReplicaCreate(replica(types.BoolValue(false))).HasError())
	require.False(t, forbidMCPEnabledOnReplicaCreate(replica(types.BoolNull())).HasError())
	require.False(t, forbidMCPEnabledOnReplicaCreate(replica(types.BoolUnknown())).HasError())

	primary := gateModel(true)
	primary.MCPEnabled = types.BoolValue(true)
	require.False(t, forbidMCPEnabledOnReplicaCreate(primary).HasError())
}

func TestSyncPostgresState_MCPEnabled(t *testing.T) {
	var state models.PostgresServiceResourceModel
	state.MCPEnabled = types.BoolNull()
	require.False(t, syncPostgresState(context.Background(), &api.Postgres{MCPEnabled: ptrBool(true)}, &state).HasError())
	require.True(t, state.MCPEnabled.Equal(types.BoolValue(true)))
}

// A read replica reports its primary's value, so its state follows the primary
// without an update to the replica.
func TestSyncPostgresState_MCPEnabledReplicaFollowsPrimary(t *testing.T) {
	ctx := context.Background()
	state := gateModel(false)
	state.ReadReplicaOf = types.StringValue("pg-primary")

	require.False(t, syncPostgresState(ctx, &api.Postgres{MCPEnabled: ptrBool(true)}, &state).HasError())
	require.True(t, state.MCPEnabled.Equal(types.BoolValue(true)))
	// Config leaves mcp_enabled out, so the plan keeps the state value: no update.
	result, diags := buildPostgresUpdate(ctx, state, state)
	require.False(t, diags.HasError(), "%v", diags)
	require.Nil(t, result.Body)

	require.False(t, syncPostgresState(ctx, &api.Postgres{MCPEnabled: ptrBool(false)}, &state).HasError())
	require.True(t, state.MCPEnabled.Equal(types.BoolValue(false)))
}

func TestPostgresUpdate_EnablesMCP(t *testing.T) {
	ctx := context.Background()
	client := api.NewClientMock(minimock.NewController(t))
	r := &PostgresServiceResource{client: client}
	sch := postgresSchema(t).Schema

	stateModel := gateModel(true)
	stateModel.StandbyCount = types.Int64Value(0)
	stateModel.Password = types.StringValue("ValidPass1234x")
	prior := tfsdk.State{Schema: sch}
	require.False(t, prior.Set(ctx, stateModel).HasError())
	planModel := stateModel
	planModel.MCPEnabled = types.BoolValue(true)
	planned := tfsdk.State{Schema: sch}
	require.False(t, planned.Set(ctx, planModel).HasError())

	client.UpdatePostgresMock.Expect(ctx, "pg-1", api.PostgresUpdate{MCPEnabled: ptrBool(true)}).
		Return(runningPostgresMCP(ptrBool(true)), nil)
	client.GetPostgresMock.Expect(ctx, "pg-1").Return(runningPostgresMCP(ptrBool(true)), nil)
	client.GetPostgresConfigMock.Expect(ctx, "pg-1").Return(&api.PostgresConfig{}, nil)

	resp := resource.UpdateResponse{State: prior}
	r.Update(ctx, resource.UpdateRequest{
		Plan:   tfsdk.Plan{Schema: sch, Raw: planned.Raw},
		Config: tfsdk.Config{Schema: sch, Raw: planned.Raw},
		State:  prior,
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got models.PostgresServiceResourceModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	require.True(t, got.MCPEnabled.Equal(types.BoolValue(true)), "%v", got.MCPEnabled)
}

func TestPostgresUpdate_MCPEnabledNotConfirmed(t *testing.T) {
	ctx := context.Background()
	client := api.NewClientMock(minimock.NewController(t))
	r := &PostgresServiceResource{client: client}
	sch := postgresSchema(t).Schema

	stateModel := gateModel(true)
	stateModel.StandbyCount = types.Int64Value(0)
	prior := tfsdk.State{Schema: sch}
	require.False(t, prior.Set(ctx, stateModel).HasError())
	planModel := stateModel
	planModel.MCPEnabled = types.BoolValue(true)
	planned := tfsdk.State{Schema: sch}
	require.False(t, planned.Set(ctx, planModel).HasError())

	// An API version without the field accepts the PATCH but never reports it.
	client.UpdatePostgresMock.Return(runningPostgresMCP(nil), nil)
	client.GetPostgresMock.Return(runningPostgresMCP(nil), nil)
	client.GetPostgresConfigMock.Return(&api.PostgresConfig{}, nil)

	resp := resource.UpdateResponse{State: prior}
	r.Update(ctx, resource.UpdateRequest{
		Plan:   tfsdk.Plan{Schema: sch, Raw: planned.Raw},
		Config: tfsdk.Config{Schema: sch, Raw: planned.Raw},
		State:  prior,
	}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	require.Equal(t, "Postgres MCP Access Not Applied", resp.Diagnostics.Errors()[0].Summary())
}

// MCP access is turned on before deletion protection, so a failed MCP update
// never leaves a protected service behind.
func TestPostgresCreate_EnablesMCPBeforeDeletionProtection(t *testing.T) {
	ctx := context.Background()
	client := api.NewClientMock(minimock.NewController(t))
	r := &PostgresServiceResource{client: client}
	sch := postgresSchema(t).Schema

	planModel := gateModel(true)
	planModel.ID = types.StringUnknown()
	planModel.StandbyCount = types.Int64Value(0)
	planModel.Password = types.StringValue("ValidPass1234x")
	planModel.Tags = mapTags("env", "prod")
	planModel.MCPEnabled = types.BoolValue(true)
	planModel.DeletionProtection = types.BoolValue(true)
	planned := tfsdk.State{Schema: sch}
	require.False(t, planned.Set(ctx, planModel).HasError())

	both := runningPostgresMCP(ptrBool(true))
	both.DeletionProtection = ptrBool(true)
	var order []string
	client.CreatePostgresMock.Set(func(_ context.Context, body api.PostgresCreate) (*api.Postgres, string, error) {
		order = append(order, "create")
		return runningPostgres(nil), "", nil
	})
	client.WaitForPostgresStateMock.Set(func(context.Context, string, func(string) bool, int) error {
		order = append(order, "wait")
		return nil
	})
	client.SetPostgresPasswordMock.Set(func(context.Context, string, api.PostgresPassword) (*api.PostgresPassword, error) {
		order = append(order, "password")
		return &api.PostgresPassword{}, nil
	})
	client.UpdatePostgresMock.Set(func(_ context.Context, id string, body api.PostgresUpdate) (*api.Postgres, error) {
		if body.Tags == nil || len(*body.Tags) != 1 {
			return nil, fmt.Errorf("want tags re-asserted, got %v", body.Tags)
		}
		switch {
		case body.MCPEnabled != nil && *body.MCPEnabled && body.DeletionProtection == nil:
			order = append(order, "mcp")
			return runningPostgresMCP(ptrBool(true)), nil
		case body.DeletionProtection != nil && *body.DeletionProtection && body.MCPEnabled == nil:
			order = append(order, "protect")
			return both, nil
		default:
			return nil, fmt.Errorf("want one flag per update, got mcpEnabled=%v deletionProtection=%v", body.MCPEnabled, body.DeletionProtection)
		}
	})
	client.GetPostgresMock.Return(both, nil)
	client.GetPostgresConfigMock.Return(&api.PostgresConfig{}, nil)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch, Raw: planned.Raw.Copy()}}
	r.Create(ctx, resource.CreateRequest{
		Plan:   tfsdk.Plan{Schema: sch, Raw: planned.Raw},
		Config: tfsdk.Config{Schema: sch, Raw: planned.Raw},
	}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Equal(t, "create,wait,password,mcp,protect", strings.Join(order, ","))
	var got models.PostgresServiceResourceModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	require.True(t, got.MCPEnabled.Equal(types.BoolValue(true)), "%v", got.MCPEnabled)
	require.True(t, got.DeletionProtection.Equal(types.BoolValue(true)), "%v", got.DeletionProtection)
}

// An updated replica leaves an omitted mcp_enabled unknown, because its
// primary may change in the same apply; an unchanged one keeps its value.
func TestPlanReplicaMCPEnabled(t *testing.T) {
	ctx := context.Background()
	sch := postgresSchema(t).Schema
	run := func(config, state, plan models.PostgresServiceResourceModel) types.Bool {
		st := tfsdk.State{Schema: sch}
		require.False(t, st.Set(ctx, state).HasError())
		pl := tfsdk.Plan{Schema: sch}
		require.False(t, pl.Set(ctx, plan).HasError())
		resp := resource.ModifyPlanResponse{Plan: pl}
		planReplicaMCPEnabled(ctx, config, state, resource.ModifyPlanRequest{State: st, Plan: pl}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got models.PostgresServiceResourceModel
		require.False(t, resp.Plan.Get(ctx, &got).HasError())
		return got.MCPEnabled
	}

	replica := gateModel(false)
	replica.ReadReplicaOf = types.StringValue("pg-primary")
	replica.StandbyCount = types.Int64Value(0)
	replica.MCPEnabled = types.BoolValue(false)
	config := replica
	config.MCPEnabled = types.BoolNull()
	changed := replica
	changed.PgConfig = mapTags("work_mem", "64MB")

	require.True(t, run(config, replica, replica).Equal(types.BoolValue(false)), "no other change, no diff")
	require.True(t, run(config, replica, changed).IsUnknown())

	primary := gateModel(true)
	primary.StandbyCount = types.Int64Value(0)
	primary.MCPEnabled = types.BoolValue(false)
	primaryChanged := primary
	primaryChanged.PgConfig = mapTags("work_mem", "64MB")
	primaryConfig := primary
	primaryConfig.MCPEnabled = types.BoolNull()
	require.True(t, run(primaryConfig, primary, primaryChanged).Equal(types.BoolValue(false)), "a primary keeps its value")
}
