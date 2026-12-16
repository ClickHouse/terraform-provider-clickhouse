package resource

import (
	"context"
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
		{name: "an unset name is omitted", planned: types.StringNull(), warehouseID: types.StringUnknown(), wantSent: nil},
		// ConflictsWith blocks this config at plan time; Create must still never send a name with a warehouse ID.
		{name: "a secondary service never sends a name", planned: types.StringValue("analytics"), warehouseID: types.StringValue("wh-1"), wantSent: nil},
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
				GetServiceMock.Return(&createResp, nil)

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

			// The name is never read back, so state holds exactly the planned value.
			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding post-apply state: %v", d.Errors())
			}
			if !out.DataWarehouseName.Equal(tt.planned) {
				t.Errorf("warehouse_name in state = %v; want %v", out.DataWarehouseName, tt.planned)
			}
		})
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

// Read never looks the name up (the client mock has no warehouse call), so it keeps whatever state holds.
func TestServiceResource_Read_keepsWarehouseName(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	for _, prior := range []types.String{types.StringValue("analytics"), types.StringNull()} {
		t.Run(prior.String(), func(t *testing.T) {
			service := getBaseResponse("svc-1")
			service.DataWarehouseId = strPtr("wh-1")
			mc := minimock.NewController(t)
			r.client = api.NewClientMock(mc).GetServiceMock.Return(&service, nil)

			state := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
				s.ID = types.StringValue("svc-1")
				s.DataWarehouseID = types.StringValue("wh-1")
				s.DataWarehouseName = prior
			}).Get()
			stateVal := tfsdk.State{Schema: sch}
			if d := stateVal.Set(ctx, &state); d.HasError() {
				t.Fatalf("encoding state: %v", d.Errors())
			}
			resp := &resource.ReadResponse{State: stateVal}
			r.Read(ctx, resource.ReadRequest{State: stateVal}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Read returned errors: %v", resp.Diagnostics.Errors())
			}

			var out models.ServiceResourceModel
			if d := resp.State.Get(ctx, &out); d.HasError() {
				t.Fatalf("decoding state: %v", d.Errors())
			}
			if !out.DataWarehouseName.Equal(prior) {
				t.Errorf("warehouse_name = %v; want %v", out.DataWarehouseName, prior)
			}
		})
	}
}

func TestServiceResource_ModifyPlan_warehouseName(t *testing.T) {
	ctx := context.Background()
	r := &ServiceResource{}
	sch := buildServiceSchema(t, ctx, r)

	run := func(t *testing.T, stateName, configName types.String) diag.Diagnostics {
		t.Helper()
		state := test.NewUpdater(encodableInitialState()).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseID = types.StringValue("wh-1")
			s.DataWarehouseName = stateName
		}).Get()
		config := test.NewUpdater(state).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseID = types.StringNull()
			s.DataWarehouseName = configName
		}).Get()
		// warehouse_name is not computed, so the plan takes the config value.
		plan := test.NewUpdater(state).Update(func(s *models.ServiceResourceModel) {
			s.DataWarehouseName = configName
		}).Get()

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

	const wantErr = "warehouse_name is only used when the service is created"
	t.Run("changing the name on an existing service is an error", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics"), types.StringValue("renamed")); !detailContains(diags, wantErr) {
			t.Errorf("want the warehouse_name error, got: %v", diags.Errors())
		}
	})
	t.Run("adding a name to an existing service without one is an error", func(t *testing.T) {
		// An imported service, or one created before warehouse_name existed: the name would have no effect.
		if diags := run(t, types.StringNull(), types.StringValue("analytics")); !detailContains(diags, wantErr) {
			t.Errorf("want the warehouse_name error, got: %v", diags.Errors())
		}
	})
	t.Run("removing the name is fine", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics"), types.StringNull()); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
	t.Run("a config matching state is fine", func(t *testing.T) {
		if diags := run(t, types.StringValue("analytics"), types.StringValue("analytics")); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
	t.Run("no name in config or state is fine", func(t *testing.T) {
		if diags := run(t, types.StringNull(), types.StringNull()); diags.HasError() {
			t.Errorf("unexpected errors: %v", diags.Errors())
		}
	})
}
