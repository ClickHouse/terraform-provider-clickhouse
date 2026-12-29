package resource

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

// clickPipeTimeouts builds the timeouts attribute. An empty string leaves that
// operation unset, and two leave the whole attribute null.
func clickPipeTimeouts(create, update string) timeouts.Value {
	attrTypes := map[string]attr.Type{"create": types.StringType, "update": types.StringType}
	if create == "" && update == "" {
		return timeouts.Value{Object: types.ObjectNull(attrTypes)}
	}
	value := func(s string) attr.Value {
		if s == "" {
			return types.StringNull()
		}
		return types.StringValue(s)
	}
	return timeouts.Value{Object: types.ObjectValueMust(attrTypes, map[string]attr.Value{
		"create": value(create),
		"update": value(update),
	})}
}

func TestClickPipeResource_Update_UsesConfiguredTimeout(t *testing.T) {
	tests := map[string]struct {
		timeouts timeouts.Value
		want     time.Duration
	}{
		"default":            {clickPipeTimeouts("", ""), 2 * time.Minute},
		"only create is set": {clickPipeTimeouts("20m", ""), 2 * time.Minute},
		"configured":         {clickPipeTimeouts("20m", "45m"), 45 * time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			state := postgresUpdateModel(ctx, t, "users")
			plan := postgresUpdateModel(ctx, t, "users", "orders")
			plan.Timeouts = tt.timeouts

			apiPipe := postgresAPIPipe(api.ClickPipeRunningState, "users", "orders")
			mock, calls := pauseEditClientMock(minimock.NewController(t), apiPipe, func(int) (*api.ClickPipe, error) {
				return apiPipe, nil
			})
			expectSyncRead(mock, calls, apiPipe)
			var waits []time.Duration
			mock.WaitForClickPipeStateMock.Inspect(func(_ context.Context, _, _ string, _ func(string) bool, maxWait time.Duration) {
				waits = append(waits, maxWait)
			})

			resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics.Errors())
			// The pause before the edit, then the final wait.
			assert.Equal(t, []time.Duration{tt.want, tt.want}, waits)
		})
	}
}

// Changing only the timeouts is recorded in state without calling the API: the
// mock has no method armed, so any call fails the test.
func TestClickPipeResource_Update_TimeoutsOnlyChangeSendsNothing(t *testing.T) {
	ctx := context.Background()
	state := postgresUpdateModel(ctx, t, "users")
	plan := postgresUpdateModel(ctx, t, "users")
	plan.Timeouts = clickPipeTimeouts("", "45m")

	resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: api.NewClientMock(minimock.NewController(t))}, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics.Errors())

	var got timeouts.Value
	require.False(t, resp.State.GetAttribute(ctx, path.Root("timeouts"), &got).HasError())
	assert.True(t, plan.Timeouts.Equal(got), "timeouts in state: %s", got)
}

// An interrupted create must still leave the pipe in state, or it keeps running
// without Terraform knowing about it.
func TestClickPipeResource_Create_InterruptedWaitKeepsPipeInState(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	plan := postgresUpdateModel(ctx, t, "users")
	plan.Timeouts = clickPipeTimeouts("20m", "")

	mock := api.NewClientMock(minimock.NewController(t))
	mock.CreateClickPipeMock.Return(postgresAPIPipe(api.ClickPipeProvisioningState, "users"), nil)
	var waited time.Duration
	mock.WaitForClickPipeStateMock.Set(func(ctx context.Context, _, _ string, _ func(string) bool, maxWait time.Duration) (*api.ClickPipe, error) {
		waited = maxWait
		cancel()
		return nil, ctx.Err()
	})
	mock.GetClickPipeMock.Set(func(ctx context.Context, _, _ string) (*api.ClickPipe, error) {
		return nil, ctx.Err()
	})

	resp := driveClickPipeCreate(ctx, t, &ClickPipeResource{client: mock}, plan)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, 20*time.Minute, waited)

	var id, serviceID types.String
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("service_id"), &serviceID).HasError())
	assert.Equal(t, "test-pipe-id", id.ValueString())
	assert.Equal(t, plan.ServiceID, serviceID)
}

// When the pause before an edit is interrupted or times out, the pipe is still
// pausing, and the API ignores a start until it has paused. Update must wait for
// that before resuming, although an interrupt has cancelled its context.
func TestClickPipeResource_Update_UnfinishedPauseResumesPipe(t *testing.T) {
	stillPausing := errors.New("ClickPipe test-pipe-id is in state Pausing")
	tests := map[string]struct {
		update      string
		interrupt   bool
		settles     bool
		wantResume  time.Duration
		wantCalls   []string
		wantWarning bool
	}{
		"interrupted":            {interrupt: true, settles: true, wantResume: 2 * time.Minute, wantCalls: []string{"stop", "wait", "wait", "start"}},
		"longer update timeout":  {update: "30m", interrupt: true, settles: true, wantResume: 30 * time.Minute, wantCalls: []string{"stop", "wait", "wait", "start"}},
		"shorter update timeout": {update: "30s", settles: true, wantResume: 2 * time.Minute, wantCalls: []string{"stop", "wait", "wait", "start"}},
		"never finishes pausing": {wantResume: 2 * time.Minute, wantCalls: []string{"stop", "wait", "wait"}, wantWarning: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			state := postgresUpdateModel(ctx, t, "users")
			plan := postgresUpdateModel(ctx, t, "users", "orders")

			plan.Timeouts = clickPipeTimeouts("", tt.update)

			var calls []string
			waits := 0
			mock := api.NewClientMock(minimock.NewController(t))
			mock.ChangeClickPipeStateMock.Set(func(ctx context.Context, _, _, command string) (*api.ClickPipe, error) {
				calls = append(calls, command)
				return nil, ctx.Err()
			})
			mock.WaitForClickPipeStateMock.Set(func(ctx context.Context, _, _ string, checker func(string) bool, maxWait time.Duration) (*api.ClickPipe, error) {
				calls = append(calls, "wait")
				assert.False(t, checker(api.ClickPipeRunningState), "Running may be reported before the pause begins")
				waits++
				if waits == 1 {
					if tt.interrupt {
						cancel()
						return nil, ctx.Err()
					}
					return nil, stillPausing
				}
				assert.Equal(t, tt.wantResume, maxWait)
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if !tt.settles {
					return nil, stillPausing
				}
				return postgresAPIPipe(api.ClickPipePausedState, "users"), nil
			})

			resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tt.wantCalls, calls)
			warned := false
			for _, d := range resp.Diagnostics.Warnings() {
				warned = warned || d.Summary() == "ClickPipe may be left paused"
			}
			assert.Equal(t, tt.wantWarning, warned)
		})
	}
}
