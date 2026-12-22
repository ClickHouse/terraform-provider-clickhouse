package resource

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/test"
)

func TestMCPEnabledFromAPI(t *testing.T) {
	tests := []struct {
		name     string
		current  types.Bool
		apiValue *bool
		want     types.Bool
	}{
		{name: "true from the API fills an unset attribute", current: types.BoolNull(), apiValue: boolPtr(true), want: types.BoolValue(true)},
		{name: "true from the API overrides a stored false", current: types.BoolValue(false), apiValue: boolPtr(true), want: types.BoolValue(true)},
		{name: "false from the API leaves an unset attribute unset", current: types.BoolNull(), apiValue: boolPtr(false), want: types.BoolNull()},
		{name: "false from the API overrides a stored true", current: types.BoolValue(true), apiValue: boolPtr(false), want: types.BoolValue(false)},
		{name: "false from the API keeps a stored false", current: types.BoolValue(false), apiValue: boolPtr(false), want: types.BoolValue(false)},
		{name: "omitted field turns a stored true into false", current: types.BoolValue(true), apiValue: nil, want: types.BoolValue(false)},
		{name: "omitted field keeps a stored false", current: types.BoolValue(false), apiValue: nil, want: types.BoolValue(false)},
		{name: "omitted field keeps an unset attribute unset", current: types.BoolNull(), apiValue: nil, want: types.BoolNull()},
		{name: "omitted field settles an unknown value to null", current: types.BoolUnknown(), apiValue: nil, want: types.BoolNull()},
		{name: "false from the API settles an unknown value to null", current: types.BoolUnknown(), apiValue: boolPtr(false), want: types.BoolNull()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mcpEnabledFromAPI(tt.current, tt.apiValue); !got.Equal(tt.want) {
				t.Errorf("mcpEnabledFromAPI(%v, %v) = %v; want %v", tt.current, tt.apiValue, got, tt.want)
			}
		})
	}
}

func TestServiceResource_Create_mcpEnabled(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	tests := []struct {
		name       string
		planned    types.Bool
		patchValue *bool
		syncValue  *bool
		wantCalled bool
		wantSent   *bool
		wantState  types.Bool
		wantErr    bool
	}{
		{name: "true is sent with an update once the service is running", planned: types.BoolValue(true), patchValue: boolPtr(true), syncValue: boolPtr(true), wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(true)},
		{name: "false is sent with an update once the service is running", planned: types.BoolValue(false), patchValue: boolPtr(false), syncValue: boolPtr(false), wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(false)},
		{name: "unset sends no update", planned: types.BoolNull(), patchValue: nil, syncValue: nil, wantCalled: false, wantSent: nil, wantState: types.BoolNull()},
		{name: "unset stays unset when the new service reports true", planned: types.BoolNull(), patchValue: nil, syncValue: boolPtr(true), wantCalled: false, wantSent: nil, wantState: types.BoolNull()},
		{name: "a sent true the API did not apply fails and records the API's false", planned: types.BoolValue(true), patchValue: boolPtr(false), syncValue: boolPtr(false), wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(false), wantErr: true},
		{name: "a sent true the API did not report back fails and records unset", planned: types.BoolValue(true), patchValue: nil, syncValue: nil, wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolNull(), wantErr: true},
		{name: "a sent false the API did not report back stays false", planned: types.BoolValue(false), patchValue: nil, syncValue: nil, wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(false)},
		{name: "a sent false the API reports as true fails and records true", planned: types.BoolValue(false), patchValue: boolPtr(true), syncValue: boolPtr(true), wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(true), wantErr: true},
		{name: "the update response, not the follow-up read, confirms the sent value", planned: types.BoolValue(true), patchValue: boolPtr(true), syncValue: boolPtr(false), wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(true)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createResp := getBaseResponse("svc-new")
			createResp.State = api.StateProvisioning
			patchResp := getBaseResponse("svc-new")
			patchResp.State = api.StateRunning
			patchResp.MCPEnabled = tt.patchValue
			syncResp := patchResp
			syncResp.MCPEnabled = tt.syncValue

			var postSent *bool
			var waited, called, patchedBeforeRunning bool
			var sent *bool
			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
				postSent = s.MCPEnabled
				return &createResp, "api-generated-secret", nil
			}).
				WaitForServiceStateMock.Set(func(_ context.Context, _ string, _ func(string) bool, _ int) error {
				waited = true
				return nil
			}).
				UpdateServiceMock.Optional().Set(func(_ context.Context, _ string, s api.ServiceUpdate) (*api.Service, error) {
				called = true
				patchedBeforeRunning = !waited
				sent = s.MCPEnabled
				return &patchResp, nil
			}).
				GetServiceMock.Return(&syncResp, nil)

			plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.MCPEnabled = tt.planned
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				s.GeneratedPassword = types.StringUnknown()
			}).Get()

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, resource.CreateRequest{Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
			assertMCPNotAppliedError(t, resp.Diagnostics, tt.wantErr)
			if tt.wantErr && !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "terraform untaint") {
				t.Errorf("create error detail should tell the user to untaint the new service: %q", resp.Diagnostics.Errors()[0].Detail())
			}

			if postSent != nil {
				t.Errorf("create request carried mcpEnabled = %v; the API accepts it only on update", *postSent)
			}
			if called != tt.wantCalled {
				t.Fatalf("UpdateService called = %v; want %v", called, tt.wantCalled)
			}
			if patchedBeforeRunning {
				t.Errorf("mcpEnabled was sent before the service left provisioning")
			}
			if !reflect.DeepEqual(sent, tt.wantSent) {
				t.Errorf("mcpEnabled sent = %v; want %v", sent, tt.wantSent)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if !out.MCPEnabled.Equal(tt.wantState) {
				t.Errorf("mcp_enabled in state = %v; want %v", out.MCPEnabled, tt.wantState)
			}
		})
	}
}

func TestServiceResource_Update_mcpEnabled(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	withMCP := func(v types.Bool) models.ServiceResourceModel {
		return test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
			s.MCPEnabled = v
		}).Get()
	}

	tests := []struct {
		name       string
		state      types.Bool
		plan       types.Bool
		apiValue   *bool
		syncValue  *bool
		wantCalled bool
		wantSent   *bool
		wantState  types.Bool
		wantErr    bool
	}{
		{name: "turning MCP on sends true", state: types.BoolNull(), plan: types.BoolValue(true), apiValue: boolPtr(true), syncValue: nil, wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(true)},
		{name: "turning MCP off sends false", state: types.BoolValue(true), plan: types.BoolValue(false), apiValue: boolPtr(false), syncValue: nil, wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(false)},
		{name: "setting false on an unset attribute sends false", state: types.BoolNull(), plan: types.BoolValue(false), apiValue: boolPtr(false), syncValue: nil, wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(false)},
		{name: "unchanged value sends nothing", state: types.BoolValue(true), plan: types.BoolValue(true), apiValue: boolPtr(true), syncValue: nil, wantCalled: false, wantSent: nil, wantState: types.BoolValue(true)},
		{name: "unset value sends nothing", state: types.BoolNull(), plan: types.BoolNull(), apiValue: nil, syncValue: nil, wantCalled: false, wantSent: nil, wantState: types.BoolNull()},
		{name: "unset value stays unset when MCP was turned on outside Terraform", state: types.BoolNull(), plan: types.BoolNull(), apiValue: boolPtr(true), syncValue: nil, wantCalled: false, wantSent: nil, wantState: types.BoolNull()},
		{name: "a sent true the API did not apply fails and records the API's false", state: types.BoolNull(), plan: types.BoolValue(true), apiValue: boolPtr(false), syncValue: nil, wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(false), wantErr: true},
		{name: "a sent true the API did not report back fails and records unset", state: types.BoolValue(false), plan: types.BoolValue(true), apiValue: nil, syncValue: nil, wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolNull(), wantErr: true},
		{name: "a sent false the API did not report back stays false", state: types.BoolValue(true), plan: types.BoolValue(false), apiValue: nil, syncValue: nil, wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(false)},
		{name: "a sent false the API reports as true fails and records true", state: types.BoolValue(true), plan: types.BoolValue(false), apiValue: boolPtr(true), syncValue: nil, wantCalled: true, wantSent: boolPtr(false), wantState: types.BoolValue(true), wantErr: true},
		{name: "the update response, not the follow-up read, confirms the sent value", state: types.BoolNull(), plan: types.BoolValue(true), apiValue: boolPtr(true), syncValue: boolPtr(false), wantCalled: true, wantSent: boolPtr(true), wantState: types.BoolValue(true)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			syncResp := getBaseResponse(encodableInitialState().ID.ValueString())
			syncResp.State = api.StateRunning
			syncResp.MCPEnabled = tt.apiValue
			patchResp := syncResp
			if tt.syncValue != nil {
				syncResp.MCPEnabled = tt.syncValue
			}

			var called bool
			var sent *bool
			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				UpdateServiceMock.Optional().Set(func(_ context.Context, _ string, s api.ServiceUpdate) (*api.Service, error) {
				called = true
				sent = s.MCPEnabled
				return &patchResp, nil
			}).
				UpdateReplicaScalingMock.Optional().Return(&syncResp, nil).
				GetServiceMock.Return(&syncResp, nil)

			state := withMCP(tt.state)
			plan := withMCP(tt.plan)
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
			assertMCPNotAppliedError(t, resp.Diagnostics, tt.wantErr)

			if called != tt.wantCalled {
				t.Fatalf("UpdateService called = %v; want %v", called, tt.wantCalled)
			}
			if !reflect.DeepEqual(sent, tt.wantSent) {
				t.Errorf("mcpEnabled sent = %v; want %v", sent, tt.wantSent)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if !out.MCPEnabled.Equal(tt.wantState) {
				t.Errorf("mcp_enabled in state = %v; want %v", out.MCPEnabled, tt.wantState)
			}
		})
	}
}

func assertMCPNotAppliedError(t *testing.T, diags diag.Diagnostics, wantErr bool) {
	t.Helper()
	if !wantErr {
		if diags.HasError() {
			t.Fatalf("unexpected errors: %v", diags.Errors())
		}
		return
	}
	errs := diags.Errors()
	if len(errs) != 1 || errs[0].Summary() != "ClickHouse Service MCP Access Not Applied" {
		t.Fatalf("errors = %v; want one MCP access not applied error", errs)
	}
}
