package resource

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

const (
	dashboardServiceID = "22222222-2222-2222-2222-222222222222"
	dashboardID        = "44444444-4444-4444-4444-444444444444"

	dashboardAuthoredConfig  = `{"settings":{"rowLimit":100}}`
	dashboardCanonicalServer = `{"filters":{},"panels":[],"settings":{"rowLimit":100}}`
)

type fakeDashboardPrivate struct {
	data map[string][]byte
}

func (f *fakeDashboardPrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	return f.data[key], nil
}

func (f *fakeDashboardPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[key] = append([]byte(nil), value...)
	return nil
}

func TestDashboardResourceMetadata(t *testing.T) {
	r := NewDashboardResource()
	resp := resource.MetadataResponse{}
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "clickhouse"}, &resp)
	if got, want := resp.TypeName, "clickhouse_dashboard"; got != want {
		t.Fatalf("type name = %q; want %q", got, want)
	}
}

func TestDashboardResourceSchema(t *testing.T) {
	ctx := context.Background()
	_, resp := dashboardSchema(t)
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("invalid schema implementation: %v", diags)
	}

	wantAttributes := []string{"id", "service_id", "name", "config_json"}
	if len(resp.Schema.Attributes) != len(wantAttributes) {
		t.Fatalf("attribute count = %d; want %d", len(resp.Schema.Attributes), len(wantAttributes))
	}
	for _, name := range wantAttributes {
		if _, ok := resp.Schema.Attributes[name]; !ok {
			t.Errorf("schema missing %q", name)
		}
	}

	id, ok := resp.Schema.Attributes["id"].(schema.StringAttribute)
	if !ok || !id.Computed || len(id.PlanModifiers) != 1 {
		t.Errorf("id must be computed with UseStateForUnknown: %#v", id)
	}
	serviceID, ok := resp.Schema.Attributes["service_id"].(schema.StringAttribute)
	if !ok || !serviceID.Required || len(serviceID.PlanModifiers) != 1 || len(serviceID.Validators) != 1 {
		t.Errorf("service_id must be required with UUID validation and replacement: %#v", serviceID)
	}
	name, ok := resp.Schema.Attributes["name"].(schema.StringAttribute)
	if !ok || !name.Required || len(name.Validators) != 1 {
		t.Errorf("name must be required with one validator: %#v", name)
	}
	assertStringValidatorAccepts(t, name.Validators[0], "Overview")
	assertStringValidatorRejects(t, name.Validators[0], "")
	assertStringValidatorRejects(t, name.Validators[0], "   ")

	configJSON, ok := resp.Schema.Attributes["config_json"].(schema.StringAttribute)
	if !ok || !configJSON.Required || len(configJSON.PlanModifiers) != 1 || len(configJSON.Validators) != 1 {
		t.Errorf("config_json must be required with JSON plan modifier and object validator: %#v", configJSON)
	}
}

func TestDashboardResourceConfigure(t *testing.T) {
	ctx := context.Background()

	t.Run("nil provider data is accepted", func(t *testing.T) {
		r := NewDashboardResource().(*DashboardResource)
		resp := resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Configure diagnostics: %v", resp.Diagnostics)
		}
	})

	t.Run("unexpected provider data is rejected", func(t *testing.T) {
		r := NewDashboardResource().(*DashboardResource)
		resp := resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: "not provider data"}, &resp)
		if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Unexpected provider data" {
			t.Fatalf("diagnostics = %v; want unexpected provider data", resp.Diagnostics)
		}
	})

	t.Run("missing API is rejected", func(t *testing.T) {
		r := NewDashboardResource().(*DashboardResource)
		resp := resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: &service.ProviderData{}}, &resp)
		if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "ClickHouse Cloud API not configured" {
			t.Fatalf("diagnostics = %v; want missing API", resp.Diagnostics)
		}
	})

	t.Run("stores configured API", func(t *testing.T) {
		r := NewDashboardResource().(*DashboardResource)
		client := api.NewClientMock(minimock.NewController(t))
		resp := resource.ConfigureResponse{}
		r.Configure(ctx, resource.ConfigureRequest{ProviderData: &service.ProviderData{API: client}}, &resp)
		if resp.Diagnostics.HasError() || r.client != client {
			t.Fatalf("Configure failed: diagnostics=%v clientMatch=%v", resp.Diagnostics, r.client == client)
		}
	})
}

func dashboardSchema(t *testing.T) (*DashboardResource, resource.SchemaResponse) {
	t.Helper()
	r := NewDashboardResource().(*DashboardResource)
	resp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema diagnostics: %v", resp.Diagnostics)
	}
	return r, resp
}

func dashboardModel() models.DashboardResourceModel {
	return models.DashboardResourceModel{
		ID:         types.StringNull(),
		ServiceID:  types.StringValue(dashboardServiceID),
		Name:       types.StringValue("Service overview"),
		ConfigJSON: types.StringValue(dashboardAuthoredConfig),
	}
}

func dashboardRequest() api.DashboardRequest {
	return api.DashboardRequest{
		Name:   "Service overview",
		Config: json.RawMessage(dashboardAuthoredConfig),
	}
}

func dashboardResponse() *api.Dashboard {
	return &api.Dashboard{
		ID: dashboardID,
		DashboardRequest: api.DashboardRequest{
			Name:   "Service overview",
			Config: json.RawMessage(dashboardCanonicalServer),
		},
	}
}

func TestDashboardResourceCreate(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "false")
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		CreateDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardRequest()).
		Return(dashboardResponse(), nil)

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	assertBetaWarning(t, resp.Diagnostics)

	var state models.DashboardResourceModel
	if diags := resp.State.Get(ctx, &state); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if state.ID.ValueString() != dashboardID {
		t.Errorf("id = %q; want %q", state.ID.ValueString(), dashboardID)
	}
	if state.ConfigJSON.ValueString() != dashboardAuthoredConfig {
		t.Errorf("config_json = %q; want authored %q", state.ConfigJSON.ValueString(), dashboardAuthoredConfig)
	}
}

func TestDashboardResourceCreateReportsAPIError(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		CreateDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardRequest()).
		Return(nil, errors.New("status: 400, body: invalid queryId"))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Error creating dashboard" {
		t.Fatalf("diagnostics = %v; want create error", resp.Diagnostics)
	}
}

func TestDashboardResourceUpdate(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "false")
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	model.ID = types.StringValue(dashboardID)
	model.Name = types.StringValue("Updated overview")
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	request := dashboardRequest()
	request.Name = "Updated overview"
	response := dashboardResponse()
	response.Name = "Updated overview"
	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		UpdateDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardID, request).
		Return(response, nil)

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &resp)
	assertBetaWarning(t, resp.Diagnostics)

	var state models.DashboardResourceModel
	if diags := resp.State.Get(ctx, &state); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if state.Name.ValueString() != "Updated overview" || state.ConfigJSON.ValueString() != dashboardAuthoredConfig {
		t.Errorf("state = %+v; want updated name and preserved authored config_json", state)
	}
}

func TestDashboardResourceUpdateReportsConflict(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	model.ID = types.StringValue(dashboardID)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		UpdateDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardID, dashboardRequest()).
		Return(nil, errors.New("status: 409, body: A dashboard with this name already exists"))

	resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Update(ctx, resource.UpdateRequest{Plan: plan}, &resp)
	if len(resp.Diagnostics.Errors()) != 1 {
		t.Fatalf("diagnostics = %v; want one error", resp.Diagnostics)
	}
	if got := resp.Diagnostics.Errors()[0]; got.Summary() != "Error updating dashboard" || !strings.Contains(got.Detail(), "already exists") {
		t.Errorf("diagnostic = %v; want name conflict", got)
	}
}

func TestDashboardResourceRead(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "false")
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	model.ID = types.StringValue(dashboardID)
	model.Name = types.StringValue("stale-name")
	model.ConfigJSON = types.StringNull()
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		GetDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardID).
		Return(dashboardResponse(), nil)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if len(resp.Diagnostics) != 0 {
		t.Fatalf("Read diagnostics: %v; want none", resp.Diagnostics)
	}

	var got models.DashboardResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if got.Name.ValueString() != "Service overview" {
		t.Errorf("name = %q; want Service overview", got.Name.ValueString())
	}
	if got.ConfigJSON.ValueString() != dashboardCanonicalServer {
		t.Errorf("config_json = %q; want %q", got.ConfigJSON.ValueString(), dashboardCanonicalServer)
	}
}

func TestDashboardResourceReadRemovesMissingDashboard(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	model.ID = types.StringValue(dashboardID)
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		GetDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardID).
		Return(nil, errors.New("status: 404, body: not found"))

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diagnostics: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("expected resource to be removed from state")
	}
}

func TestDashboardResourceReadReportsUnexpectedError(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	model := dashboardModel()
	model.ID = types.StringValue(dashboardID)
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		GetDashboardMock.
		Expect(ctx, dashboardServiceID, dashboardID).
		Return(nil, errors.New("status: 500, body: internal server error"))

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if !resp.Diagnostics.HasError() || resp.Diagnostics.Errors()[0].Summary() != "Error reading dashboard" {
		t.Fatalf("diagnostics = %v; want read error", resp.Diagnostics)
	}
}

func TestApplyDashboardPrivateStateLifecycle(t *testing.T) {
	ctx := context.Background()
	private := &fakeDashboardPrivate{}
	model := dashboardModel()

	if diags := applyDashboardWriteResult(ctx, dashboardResponse(), private, &model); diags.HasError() {
		t.Fatalf("write result diagnostics: %v", diags)
	}
	if got := string(private.data[dashboardServerConfigPrivateKey]); got != dashboardCanonicalServer {
		t.Fatalf("private server config = %q; want %q", got, dashboardCanonicalServer)
	}

	// Read with unchanged server config preserves authored config_json (no default drift).
	if diags := applyDashboardReadResult(ctx, dashboardResponse(), private, private, &model); diags.HasError() {
		t.Fatalf("read unchanged diagnostics: %v", diags)
	}
	if model.ConfigJSON.ValueString() != dashboardAuthoredConfig {
		t.Errorf("unchanged read config_json = %q; want authored %q", model.ConfigJSON.ValueString(), dashboardAuthoredConfig)
	}

	// Out-of-band server edit updates config_json so Terraform detects drift.
	drifted := dashboardResponse()
	drifted.Config = json.RawMessage(`{"settings":{"rowLimit":250},"panels":[],"filters":{}}`)
	if diags := applyDashboardReadResult(ctx, drifted, private, private, &model); diags.HasError() {
		t.Fatalf("read drifted diagnostics: %v", diags)
	}
	wantDrifted := `{"filters":{},"panels":[],"settings":{"rowLimit":250}}`
	if model.ConfigJSON.ValueString() != wantDrifted {
		t.Errorf("drifted read config_json = %q; want %q", model.ConfigJSON.ValueString(), wantDrifted)
	}

	// Empty server config normalizes to "{}" on import.
	emptyResp := dashboardResponse()
	emptyResp.Config = nil
	imported := dashboardModel()
	imported.ConfigJSON = types.StringNull()
	if diags := applyDashboardReadResult(ctx, emptyResp, nil, private, &imported); diags.HasError() {
		t.Fatalf("read empty diagnostics: %v", diags)
	}
	if imported.ConfigJSON.ValueString() != "{}" {
		t.Errorf("empty config_json = %q; want {}", imported.ConfigJSON.ValueString())
	}

	// Invalid server JSON surfaces a diagnostic error.
	badResp := dashboardResponse()
	badResp.Config = json.RawMessage("{bad")
	if diags := applyDashboardWriteResult(ctx, badResp, private, &model); !diags.HasError() {
		t.Error("expected error for invalid server JSON on write")
	}
	if diags := applyDashboardReadResult(ctx, badResp, private, private, &model); !diags.HasError() {
		t.Error("expected error for invalid server JSON on read")
	}
}

func TestDashboardResourceDelete(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name        string
		err         error
		wantSummary string
	}{
		{name: "success"},
		{name: "ignores not found", err: errors.New("status: 404, body: not found")},
		{
			name:        "rejects conflict",
			err:         errors.New("status: 409, body: Dashboard cannot be managed via this API"),
			wantSummary: "Dashboard cannot be managed by this resource",
		},
		{
			name:        "reports unexpected error",
			err:         errors.New("status: 500, body: internal server error"),
			wantSummary: "Error deleting dashboard",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, schemaResp := dashboardSchema(t)
			model := dashboardModel()
			model.ID = types.StringValue(dashboardID)
			state := tfsdk.State{Schema: schemaResp.Schema}
			if diags := state.Set(ctx, &model); diags.HasError() {
				t.Fatalf("set state: %v", diags)
			}

			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				DeleteDashboardMock.
				Expect(ctx, dashboardServiceID, dashboardID).
				Return(tc.err)

			resp := resource.DeleteResponse{}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
			if tc.wantSummary == "" {
				if resp.Diagnostics.HasError() {
					t.Fatalf("Delete diagnostics: %v", resp.Diagnostics)
				}
				return
			}
			if len(resp.Diagnostics.Errors()) != 1 || resp.Diagnostics.Errors()[0].Summary() != tc.wantSummary {
				t.Fatalf("diagnostics = %v; want %q", resp.Diagnostics, tc.wantSummary)
			}
		})
	}
}

func TestDashboardResourceImport(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "false")
	ctx := context.Background()
	r, schemaResp := dashboardSchema(t)
	resp := resource.ImportStateResponse{
		State: tfsdk.State{
			Schema: schemaResp.Schema,
			Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
		},
	}
	r.ImportState(ctx, resource.ImportStateRequest{
		ID: dashboardServiceID + ":" + dashboardID,
	}, &resp)
	assertBetaWarning(t, resp.Diagnostics)

	for attribute, want := range map[string]string{
		"service_id": dashboardServiceID,
		"id":         dashboardID,
	} {
		var got types.String
		if diags := resp.State.GetAttribute(ctx, path.Root(attribute), &got); diags.HasError() {
			t.Fatalf("read %s: %v", attribute, diags)
		}
		if got.ValueString() != want {
			t.Errorf("%s = %q; want %q", attribute, got.ValueString(), want)
		}
	}
}

func TestDashboardResourceImportRejectsInvalidID(t *testing.T) {
	for _, id := range []string{
		dashboardID,
		dashboardServiceID + "/" + dashboardID,
		"not-a-uuid:" + dashboardID,
		dashboardServiceID + ":not-a-uuid",
		dashboardServiceID + ":" + dashboardID + ":extra",
	} {
		t.Run(strings.ReplaceAll(id, "/", "_"), func(t *testing.T) {
			ctx := context.Background()
			r, schemaResp := dashboardSchema(t)
			resp := resource.ImportStateResponse{
				State: tfsdk.State{
					Schema: schemaResp.Schema,
					Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
				},
			}

			r.ImportState(ctx, resource.ImportStateRequest{ID: id}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatal("ImportState should reject an invalid ID")
			}
		})
	}
}

func TestJSONEqualPlanModifier(t *testing.T) {
	cases := []struct {
		name           string
		state, config  types.String
		wantSuppressed bool
	}{
		{
			name:           "reformatted and reordered keys inside panels are equal",
			state:          types.StringValue(`{"filters":{},"panels":[{"position":{"h":2,"w":12,"x":0,"y":0},"text":"a < b & c","type":"text"}],"settings":{"rowLimit":100}}`),
			config:         types.StringValue("{\n  \"settings\": { \"rowLimit\": 100 },\n  \"panels\": [{ \"type\": \"text\", \"text\": \"a < b & c\", \"position\": { \"x\": 0, \"y\": 0, \"w\": 12, \"h\": 2 } }],\n  \"filters\": {}\n}"),
			wantSuppressed: true,
		},
		{
			name:           "reordered panels array elements are not suppressed",
			state:          types.StringValue(`{"panels":[{"position":{"h":2,"w":6,"x":0,"y":0},"text":"first","type":"text"},{"position":{"h":2,"w":6,"x":6,"y":0},"text":"second","type":"text"}]}`),
			config:         types.StringValue(`{"panels":[{"position":{"h":2,"w":6,"x":6,"y":0},"text":"second","type":"text"},{"position":{"h":2,"w":6,"x":0,"y":0},"text":"first","type":"text"}]}`),
			wantSuppressed: false,
		},
		{
			name:           "different values are not suppressed",
			state:          types.StringValue(`{"settings":{"rowLimit":100}}`),
			config:         types.StringValue(`{"settings":{"rowLimit":200}}`),
			wantSuppressed: false,
		},
		{
			name:           "null state leaves plan unchanged",
			state:          types.StringNull(),
			config:         types.StringValue(`{}`),
			wantSuppressed: false,
		},
		{
			name:           "invalid JSON leaves plan unchanged",
			state:          types.StringValue(`{bad`),
			config:         types.StringValue(`{}`),
			wantSuppressed: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &planmodifier.StringResponse{PlanValue: tc.config}
			jsonEqualPlanModifier{}.PlanModifyString(context.Background(), planmodifier.StringRequest{
				StateValue:  tc.state,
				ConfigValue: tc.config,
				PlanValue:   tc.config,
			}, resp)
			want := tc.config
			if tc.wantSuppressed {
				want = tc.state
			}
			if !resp.PlanValue.Equal(want) {
				t.Errorf("PlanValue = %v; want %v", resp.PlanValue, want)
			}
		})
	}
}

func TestJSONObjectValidator(t *testing.T) {
	cases := []struct {
		name    string
		value   types.String
		wantErr bool
	}{
		{name: "valid object", value: types.StringValue(`{"settings":{}}`)},
		{name: "null skipped", value: types.StringNull()},
		{name: "unknown skipped", value: types.StringUnknown()},
		{name: "array rejected", value: types.StringValue(`[1,2]`), wantErr: true},
		{name: "null literal rejected", value: types.StringValue(`null`), wantErr: true},
		{name: "invalid JSON rejected", value: types.StringValue(`{bad`), wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &validator.StringResponse{}
			jsonObjectValidator{}.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root("config_json"),
				ConfigValue: tc.value,
			}, resp)
			if resp.Diagnostics.HasError() != tc.wantErr {
				t.Fatalf("HasError() = %v; want %v (%v)", resp.Diagnostics.HasError(), tc.wantErr, resp.Diagnostics)
			}
		})
	}
}
