package resource

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

func cdcInfrastructureModel(cpuMillicores int64, waits timeouts.Value) models.ClickPipeCdcInfrastructureModel {
	return models.ClickPipeCdcInfrastructureModel{
		ServiceID:            types.StringValue("service-123"),
		ReplicaCpuMillicores: types.Int64Value(cpuMillicores),
		ReplicaMemoryGb:      types.Float64Value(float64(cpuMillicores) / 250),
		Timeouts:             waits,
	}
}

func cdcInfrastructurePlan(ctx context.Context, t *testing.T, r *ClickPipeCdcInfrastructureResource, model models.ClickPipeCdcInfrastructureModel) tfsdk.Plan {
	t.Helper()
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	diags := plan.Set(ctx, &model)
	require.False(t, diags.HasError(), "encoding plan failed: %v", diags.Errors())
	return plan
}

func driveCdcInfrastructureCreate(ctx context.Context, t *testing.T, client api.Client, model models.ClickPipeCdcInfrastructureModel) *resource.CreateResponse {
	t.Helper()
	r := &ClickPipeCdcInfrastructureResource{client: client}
	plan := cdcInfrastructurePlan(ctx, t, r, model)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func driveCdcInfrastructureUpdate(ctx context.Context, t *testing.T, client api.Client, state, plan models.ClickPipeCdcInfrastructureModel) *resource.UpdateResponse {
	t.Helper()
	r := &ClickPipeCdcInfrastructureResource{client: client}
	planValue := cdcInfrastructurePlan(ctx, t, r, plan)
	stateValue := cdcInfrastructurePlan(ctx, t, r, state)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: planValue.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: planValue, State: tfsdk.State(stateValue)}, resp)
	return resp
}

func TestClickPipeCdcInfrastructure_UsesConfiguredTimeout(t *testing.T) {
	tests := map[string]struct {
		timeouts               timeouts.Value
		wantCreate, wantUpdate time.Duration
	}{
		"default":    {clickPipeTimeouts("", ""), 10 * time.Minute, 10 * time.Minute},
		"configured": {clickPipeTimeouts("20m", "45m"), 20 * time.Minute, 45 * time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			scaling := &api.ClickPipeCdcScaling{ReplicaCpuMillicores: 2000, ReplicaMemoryGb: 8}
			var waits []time.Duration
			mock := api.NewClientMock(minimock.NewController(t))
			mock.GetClickPipeCdcScalingMock.Return(scaling, nil)
			mock.UpdateClickPipeCdcScalingMock.Return(scaling, nil)
			mock.WaitForClickPipeCdcScalingMock.Set(func(_ context.Context, _ string, _ int64, _ float64, maxWait time.Duration) (*api.ClickPipeCdcScaling, error) {
				waits = append(waits, maxWait)
				return scaling, nil
			})
			plan := cdcInfrastructureModel(2000, tt.timeouts)

			created := driveCdcInfrastructureCreate(ctx, t, mock, plan)
			require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics.Errors())
			updated := driveCdcInfrastructureUpdate(ctx, t, mock, cdcInfrastructureModel(1000, tt.timeouts), plan)
			require.False(t, updated.Diagnostics.HasError(), "%v", updated.Diagnostics.Errors())

			assert.Equal(t, []time.Duration{tt.wantCreate, tt.wantUpdate}, waits)
		})
	}
}

// The mock has no method armed, so any API call fails the test.
func TestClickPipeCdcInfrastructure_TimeoutsOnlyChangeSendsNothing(t *testing.T) {
	ctx := context.Background()
	plan := cdcInfrastructureModel(2000, clickPipeTimeouts("", "45m"))
	resp := driveCdcInfrastructureUpdate(ctx, t, api.NewClientMock(minimock.NewController(t)), cdcInfrastructureModel(2000, clickPipeTimeouts("", "")), plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics.Errors())

	var got models.ClickPipeCdcInfrastructureModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, plan, got)
}

func TestClickPipeCdcInfrastructure_Create_StopsWaitingForEndpoint(t *testing.T) {
	tests := map[string]struct {
		interruptAfter time.Duration
		want           time.Duration
	}{
		"timeout":     {want: 20 * time.Minute},
		"interrupted": {interruptAfter: time.Minute, want: time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			// The clock in the bubble is virtual, so the wait takes no real time.
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				if tt.interruptAfter > 0 {
					time.AfterFunc(tt.interruptAfter, cancel)
				}
				mock := api.NewClientMock(minimock.NewController(t))
				mock.GetClickPipeCdcScalingMock.Return(nil, errors.New("status: 404"))

				start := time.Now()
				resp := driveCdcInfrastructureCreate(ctx, t, mock, cdcInfrastructureModel(2000, clickPipeTimeouts("20m", "")))
				assert.Equal(t, tt.want, time.Since(start))
				require.Len(t, resp.Diagnostics.Errors(), 1)
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "within 20m0s")
			})
		})
	}
}

// The API has accepted the scaling when the wait for it starts, so a wait that
// does not finish keeps the accepted values in state and only warns.
func TestClickPipeCdcInfrastructure_UnfinishedScalingWaitWarns(t *testing.T) {
	tests := map[string]struct {
		interrupt bool
		want      string
	}{
		"interrupted": {interrupt: true, want: "the apply was interrupted before it was confirmed"},
		"timed out":   {want: "hasn't been fully applied after 20m0s"},
	}
	for name, tt := range tests {
		for _, operation := range []string{"create", "update"} {
			t.Run(name+"/"+operation, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				current := &api.ClickPipeCdcScaling{ReplicaCpuMillicores: 1000, ReplicaMemoryGb: 4}
				mock := api.NewClientMock(minimock.NewController(t))
				mock.UpdateClickPipeCdcScalingMock.Return(current, nil)
				mock.WaitForClickPipeCdcScalingMock.Set(func(ctx context.Context, _ string, _ int64, _ float64, _ time.Duration) (*api.ClickPipeCdcScaling, error) {
					if tt.interrupt {
						cancel()
						return current, ctx.Err()
					}
					return current, errors.New("CDC scaling not yet applied")
				})
				waits := clickPipeTimeouts("20m", "20m")
				plan := cdcInfrastructureModel(2000, waits)

				var state tfsdk.State
				var diags diag.Diagnostics
				if operation == "create" {
					mock.GetClickPipeCdcScalingMock.Return(current, nil)
					resp := driveCdcInfrastructureCreate(ctx, t, mock, plan)
					state, diags = resp.State, resp.Diagnostics
				} else {
					resp := driveCdcInfrastructureUpdate(ctx, t, mock, cdcInfrastructureModel(1000, waits), plan)
					state, diags = resp.State, resp.Diagnostics
				}

				require.False(t, diags.HasError(), "%v", diags.Errors())
				require.Len(t, diags.Warnings(), 1)
				assert.Contains(t, diags.Warnings()[0].Detail(), tt.want)
				var got models.ClickPipeCdcInfrastructureModel
				require.False(t, state.Get(context.Background(), &got).HasError())
				assert.Equal(t, plan, got)
			})
		}
	}
}
