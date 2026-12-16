package resource

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/test"
)

func TestServiceResource_Create_warehouseName(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	tests := []struct {
		name        string
		planned     types.String
		warehouseID types.String
		wantSent    *string
	}{
		{name: "a set name is sent for a primary service", planned: types.StringValue("analytics"), warehouseID: types.StringUnknown(), wantSent: strPtr("analytics")},
		{name: "an unset name is omitted", planned: types.StringUnknown(), warehouseID: types.StringUnknown(), wantSent: nil},
		{name: "a secondary service never sends a name", planned: types.StringUnknown(), warehouseID: types.StringValue("wh-1"), wantSent: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createResp := getBaseResponse("svc-new")
			createResp.State = api.StateRunning
			createResp.DataWarehouseId = strPtr("wh-1")

			var sent *string
			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
				sent = s.DataWarehouseName
				return &createResp, "api-generated-secret", nil
			}).
				WaitForServiceStateMock.Return(nil).
				GetServiceMock.Return(&createResp, nil).
				GetWarehouseMock.Expect(minimock.AnyContext, "wh-1").Return(&api.Warehouse{Id: "wh-1", Name: "analytics"}, nil)

			plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.DataWarehouseName = tt.planned
				s.DataWarehouseID = tt.warehouseID
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				s.GeneratedPassword = types.StringUnknown()
			}).Get()

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, resource.CreateRequest{Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
			}

			if !reflect.DeepEqual(sent, tt.wantSent) {
				t.Errorf("dataWarehouseName sent = %v; want %v", sent, tt.wantSent)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if want := types.StringValue("analytics"); !out.DataWarehouseName.Equal(want) {
				t.Errorf("warehouse_name in state = %v; want %v", out.DataWarehouseName, want)
			}
		})
	}
}

// A failed warehouse lookup after the service POST must not lose the new service: Create warns and saves state.
func TestServiceResource_Create_warehouseLookupFailureSavesState(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	tests := []struct {
		name    string
		planned types.String
		want    types.String
	}{
		{name: "a set name keeps the planned value", planned: types.StringValue("analytics"), want: types.StringValue("analytics")},
		{name: "an unset name settles to null", planned: types.StringUnknown(), want: types.StringNull()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			createResp := getBaseResponse("svc-new")
			createResp.State = api.StateRunning
			createResp.DataWarehouseId = strPtr("wh-1")

			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				CreateServiceMock.Return(&createResp, "api-generated-secret", nil).
				WaitForServiceStateMock.Return(nil).
				GetServiceMock.Return(&createResp, nil).
				GetWarehouseMock.Expect(minimock.AnyContext, "wh-1").Return(nil, errors.New("status: 500, body: boom"))

			plan := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.DataWarehouseName = tt.planned
				s.DataWarehouseID = types.StringUnknown()
				s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
				s.GeneratedPassword = types.StringUnknown()
			}).Get()

			planVal := tfsdk.Plan{Schema: sch}
			if d := planVal.Set(ctx, &plan); d.HasError() {
				t.Fatalf("encoding plan: %v", d.Errors())
			}
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, resource.CreateRequest{Plan: planVal, Config: tfsdk.Config{Schema: sch, Raw: planVal.Raw}}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create returned errors: %v", resp.Diagnostics.Errors())
			}
			if resp.Diagnostics.WarningsCount() != 1 {
				t.Errorf("warnings = %v; want one warehouse lookup warning", resp.Diagnostics.Warnings())
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if want := types.StringValue("svc-new"); !out.ID.Equal(want) {
				t.Errorf("id in state = %v; want %v", out.ID, want)
			}
			if !out.DataWarehouseName.Equal(tt.want) {
				t.Errorf("warehouse_name in state = %v; want %v", out.DataWarehouseName, tt.want)
			}
		})
	}
}

// A failed warehouse lookup after the PATCH must not drop the update: Update warns and saves the new state.
func TestServiceResource_Update_warehouseLookupFailureSavesState(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	service := getBaseResponse(encodableInitialState().ID.ValueString())
	service.State = api.StateRunning
	service.DataWarehouseId = strPtr("wh-1")
	service.DeletionProtection = boolPtr(true)

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		UpdateServiceMock.Return(&service, nil).
		UpdateReplicaScalingMock.Optional().Return(&service, nil).
		GetServiceMock.Return(&service, nil).
		GetWarehouseMock.Expect(minimock.AnyContext, "wh-1").Return(nil, errors.New("status: 500, body: boom"))

	state := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
		s.BackupConfiguration = types.ObjectNull(models.BackupConfiguration{}.ObjectType().AttrTypes)
		s.DataWarehouseID = types.StringValue("wh-1")
		s.DataWarehouseName = types.StringValue("analytics")
		s.DeletionProtection = types.BoolNull()
	}).Get()
	plan := test.NewUpdater(state).Update(func(s *models.ServiceResourceModel) {
		s.DeletionProtection = types.BoolValue(true)
	}).Get()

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
	if resp.Diagnostics.WarningsCount() != 1 {
		t.Errorf("warnings = %v; want one warehouse lookup warning", resp.Diagnostics.Warnings())
	}

	var out models.ServiceResourceModel
	if d := resp.State.Get(ctx, &out); d.HasError() {
		t.Fatalf("decoding post-apply state: %v", d.Errors())
	}
	if want := types.BoolValue(true); !out.DeletionProtection.Equal(want) {
		t.Errorf("deletion_protection in state = %v; want %v (the update must be saved)", out.DeletionProtection, want)
	}
	if want := types.StringValue("analytics"); !out.DataWarehouseName.Equal(want) {
		t.Errorf("warehouse_name in state = %v; want %v", out.DataWarehouseName, want)
	}
}

func TestServiceResource_warehouseNameValidators(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)
	attr, ok := sch.Attributes["warehouse_name"].(schema.StringAttribute)
	if !ok {
		t.Fatal("warehouse_name is not a string attribute")
	}

	run := func(t *testing.T, name, warehouseID types.String) diag.Diagnostics {
		t.Helper()
		cfg := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseName = name
			s.DataWarehouseID = warehouseID
		}).Get()
		cfgVal := tfsdk.Plan{Schema: sch}
		if d := cfgVal.Set(ctx, &cfg); d.HasError() {
			t.Fatalf("encoding config: %v", d.Errors())
		}
		req := validator.StringRequest{
			Path:        path.Root("warehouse_name"),
			ConfigValue: name,
			Config:      tfsdk.Config{Schema: sch, Raw: cfgVal.Raw},
		}
		var diags diag.Diagnostics
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, req, resp)
			diags.Append(resp.Diagnostics...)
		}
		return diags
	}

	t.Run("name alone is valid", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics"), types.StringNull()); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
	t.Run("name with warehouse_id conflicts", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics"), types.StringValue("wh-1")); !diags.HasError() {
			t.Error("warehouse_name with warehouse_id should be rejected")
		}
	})
	t.Run("empty name is rejected", func(t *testing.T) {
		if diags := run(t, types.StringValue(""), types.StringNull()); !diags.HasError() {
			t.Error("an empty warehouse_name should be rejected")
		}
	})
	t.Run("name over 50 characters is rejected", func(t *testing.T) {
		long := "a123456789a123456789a123456789a123456789a123456789x"
		if diags := run(t, types.StringValue(long), types.StringNull()); !diags.HasError() {
			t.Error("a 51-character warehouse_name should be rejected")
		}
	})
}

func TestServiceResource_Read_warehouseName(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	tests := []struct {
		name         string
		prior        types.String
		warehouse    *api.Warehouse
		warehouseErr error
		want         types.String
		wantWarn     bool
	}{
		{name: "fills the name from the warehouse", prior: types.StringNull(), warehouse: &api.Warehouse{Id: "wh-1", Name: "analytics"}, want: types.StringValue("analytics")},
		{name: "a rename in the console shows up in state", prior: types.StringValue("old"), warehouse: &api.Warehouse{Id: "wh-1", Name: "new"}, want: types.StringValue("new")},
		{name: "a 404 keeps the prior value", prior: types.StringValue("analytics"), warehouseErr: errors.New("status: 404, body: not found"), want: types.StringValue("analytics")},
		{name: "other errors warn and keep the prior value", prior: types.StringValue("analytics"), warehouseErr: errors.New("status: 500, body: boom"), want: types.StringValue("analytics"), wantWarn: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := getBaseResponse("svc-1")
			service.DataWarehouseId = strPtr("wh-1")
			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).
				GetServiceMock.Return(&service, nil).
				GetWarehouseMock.Expect(minimock.AnyContext, "wh-1").Return(tt.warehouse, tt.warehouseErr)

			prior := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.ID = types.StringValue("svc-1")
				s.DataWarehouseID = types.StringValue("wh-1")
				s.DataWarehouseName = tt.prior
			}).Get()
			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &prior); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			resp := &resource.ReadResponse{State: stateVal}
			r.Read(ctx, resource.ReadRequest{State: stateVal}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Read returned errors: %v", resp.Diagnostics.Errors())
			}
			if got := resp.Diagnostics.WarningsCount() == 1; got != tt.wantWarn {
				t.Errorf("warnings = %v; wantWarn %v", resp.Diagnostics.Warnings(), tt.wantWarn)
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding state: %v", d.Errors())
			}
			if !out.DataWarehouseName.Equal(tt.want) {
				t.Errorf("warehouse_name = %v; want %v", out.DataWarehouseName, tt.want)
			}
		})
	}
}

// After a create the prior value is unknown, and state can't hold unknown, so a 404 settles it to null.
func TestServiceResource_syncServiceState_warehouseNotFoundSettlesUnknown(t *testing.T) {
	ctx := context.Background()
	service := getBaseResponse("svc-1")
	service.DataWarehouseId = strPtr("wh-1")
	mc := minimock.NewController(t)
	r := &ServiceResource{client: api.NewClientMock(mc).
		GetServiceMock.Return(&service, nil).
		GetWarehouseMock.Return(nil, errors.New("status: 404, body: not found"))}

	current := getInitialState()
	current.DataWarehouseName = types.StringUnknown()
	if err := r.syncServiceState(ctx, &current, false, &diag.Diagnostics{}); err != nil {
		t.Fatalf("syncServiceState: %v", err)
	}
	if !current.DataWarehouseName.IsNull() {
		t.Errorf("warehouse_name = %v; want null", current.DataWarehouseName)
	}
}

func TestServiceResource_ModifyPlan_warehouseName(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	run := func(t *testing.T, configName types.String) diag.Diagnostics {
		t.Helper()
		state := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseID = types.StringValue("wh-1")
			s.DataWarehouseName = types.StringValue("analytics")
		}).Get()
		config := test.NewUpdater(state).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseID = types.StringNull()
			s.DataWarehouseName = configName
		}).Get()
		// UseStateForUnknown keeps the prior name in the plan when the config leaves it out.
		plan := state
		if !configName.IsNull() {
			plan.DataWarehouseName = configName
		}

		stateVal := tfsdk.State{Schema: sch}
		if d := stateVal.Set(ctx, &state); d.HasError() {
			t.Fatalf("encoding state: %v", d.Errors())
		}
		configVal := tfsdk.Plan{Schema: sch}
		if d := configVal.Set(ctx, &config); d.HasError() {
			t.Fatalf("encoding config: %v", d.Errors())
		}
		planVal := tfsdk.Plan{Schema: sch}
		if d := planVal.Set(ctx, &plan); d.HasError() {
			t.Fatalf("encoding plan: %v", d.Errors())
		}
		resp := &resource.ModifyPlanResponse{Plan: planVal}
		r.ModifyPlan(ctx, resource.ModifyPlanRequest{
			State:  stateVal,
			Plan:   planVal,
			Config: tfsdk.Config{Schema: sch, Raw: configVal.Raw},
		}, resp)
		return resp.Diagnostics
	}

	t.Run("changing the name on an existing service is an error", func(t *testing.T) {
		diags := run(t, types.StringValue("renamed"))
		if !detailContains(diags, "warehouse_name can't be changed on an existing service") {
			t.Errorf("want the warehouse_name change error, got: %v", diags.Errors())
		}
	})
	t.Run("a null config keeps the computed name", func(t *testing.T) {
		if diags := run(t, types.StringNull()); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
	t.Run("a config matching state is fine", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics")); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
}
