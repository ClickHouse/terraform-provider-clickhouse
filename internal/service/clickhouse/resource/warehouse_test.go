package resource

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

func warehouseResourceWithSchema(t *testing.T) (*WarehouseResource, schema.Schema) {
	t.Helper()
	r := NewWarehouseResource().(*WarehouseResource)
	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("Schema: %v", schemaResp.Diagnostics)
	}
	return r, schemaResp.Schema
}

// warehouseRaw builds a value with id equal to warehouse_id, as the plan modifier and Read keep them.
func warehouseRaw(ctx context.Context, sch schema.Schema, warehouseID, name string) tftypes.Value {
	return tftypes.NewValue(sch.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":           tftypes.NewValue(tftypes.String, warehouseID),
		"warehouse_id": tftypes.NewValue(tftypes.String, warehouseID),
		"name":         tftypes.NewValue(tftypes.String, name),
	})
}

func emptyState(ctx context.Context, sch schema.Schema) tfsdk.State {
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
}

func stateAttr(t *testing.T, ctx context.Context, s tfsdk.State, attr string) string {
	t.Helper()
	var v types.String
	if d := s.GetAttribute(ctx, path.Root(attr), &v); d.HasError() {
		t.Fatalf("read %s: %v", attr, d)
	}
	return v.ValueString()
}

func stateName(t *testing.T, ctx context.Context, s tfsdk.State) string {
	t.Helper()
	return stateAttr(t, ctx, s, "name")
}

func TestWarehouseResource_CreateRenames(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)

	name := "analytics"
	r.client = api.NewClientMock(minimock.NewController(t)).
		UpdateWarehouseMock.
		Expect(ctx, "wh-1", api.WarehouseUpdate{Name: &name}).
		// An empty result must not reach state: Create keeps the planned values.
		Return(&api.Warehouse{}, nil)

	resp := &resource.CreateResponse{State: emptyState(ctx, sch)}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create diags: %v", resp.Diagnostics)
	}
	if got := stateName(t, ctx, resp.State); got != "analytics" {
		t.Errorf("name = %q; want analytics", got)
	}
	if got := stateAttr(t, ctx, resp.State, "id"); got != "wh-1" {
		t.Errorf("id = %q; want wh-1", got)
	}
}

func TestWarehouseResource_UpdateRenames(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)

	name := "renamed"
	r.client = api.NewClientMock(minimock.NewController(t)).
		UpdateWarehouseMock.
		Expect(ctx, "wh-1", api.WarehouseUpdate{Name: &name}).
		Return(&api.Warehouse{ID: "wh-1", Name: "renamed"}, nil)

	prior := tfsdk.State{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}
	resp := &resource.UpdateResponse{State: prior}
	r.Update(ctx, resource.UpdateRequest{
		State: prior,
		Plan:  tfsdk.Plan{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "renamed")},
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update diags: %v", resp.Diagnostics)
	}
	if got := stateName(t, ctx, resp.State); got != "renamed" {
		t.Errorf("name = %q; want renamed", got)
	}
	if got := stateAttr(t, ctx, resp.State, "id"); got != "wh-1" {
		t.Errorf("id = %q; want wh-1", got)
	}
}

func TestWarehouseResource_CreateErrors(t *testing.T) {
	for _, tc := range []struct {
		err     error
		summary string
	}{
		{errors.New("status: 409, body: conflict"), "Warehouse name already in use"},
		{errors.New("status: 404, body: Cannot PATCH /v1/organizations/org/warehouses/wh-1"), "Warehouse not found"},
		{errors.New("status: 403, body: forbidden"), "Not allowed to rename the warehouse"},
		{errors.New("status: 500, body: boom"), "Error renaming warehouse"},
	} {
		t.Run(tc.summary, func(t *testing.T) {
			ctx := context.Background()
			r, sch := warehouseResourceWithSchema(t)
			r.client = api.NewClientMock(minimock.NewController(t)).
				UpdateWarehouseMock.Return(nil, tc.err)

			resp := &resource.CreateResponse{State: emptyState(ctx, sch)}
			r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}}, resp)
			if !resp.Diagnostics.HasError() {
				t.Fatal("Create should fail")
			}
			if got := resp.Diagnostics.Errors()[0].Summary(); got != tc.summary {
				t.Errorf("summary = %q; want %q", got, tc.summary)
			}
			if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, tc.err.Error()) {
				t.Errorf("detail %q should include the raw API error %q", detail, tc.err.Error())
			}
			if !resp.State.Raw.IsNull() {
				t.Error("state should stay empty on failure")
			}
		})
	}
}

func TestWarehouseResource_ReadRefreshesName(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)
	r.client = api.NewClientMock(minimock.NewController(t)).
		GetWarehouseMock.Expect(ctx, "wh-1").
		Return(&api.Warehouse{ID: "wh-1", Name: "renamed in console"}, nil)

	state := tfsdk.State{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diags: %v", resp.Diagnostics)
	}
	if got := stateName(t, ctx, resp.State); got != "renamed in console" {
		t.Errorf("name = %q; want drift picked up", got)
	}
}

func TestWarehouseResource_ReadNotFoundRemoves(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)
	r.client = api.NewClientMock(minimock.NewController(t)).
		GetWarehouseMock.Return(nil, errors.New("status: 404, body: not found"))

	state := tfsdk.State{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diags: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Error("resource should be removed from state on 404")
	}
}

// A non-404 error on refresh must fail the refresh and keep the resource in state.
func TestWarehouseResource_ReadErrorKeepsState(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)
	r.client = api.NewClientMock(minimock.NewController(t)).
		GetWarehouseMock.Return(nil, errors.New("status: 500, body: boom"))

	state := tfsdk.State{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}
	resp := &resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Read should fail on a 500")
	}
	if resp.State.Raw.IsNull() {
		t.Error("resource must stay in state on a non-404 error")
	}
}

// Delete must not call the API: the mock has no expectations, so any call fails the test.
func TestWarehouseResource_DeleteMakesNoAPICall(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)
	r.client = api.NewClientMock(minimock.NewController(t))

	state := tfsdk.State{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}
	resp := &resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Delete diags: %v", resp.Diagnostics)
	}
}

func TestWarehouseResource_ImportSetsID(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)

	resp := &resource.ImportStateResponse{State: emptyState(ctx, sch)}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "wh-1"}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("ImportState diags: %v", resp.Diagnostics)
	}
	if got := stateAttr(t, ctx, resp.State, "id"); got != "wh-1" {
		t.Errorf("id = %q; want wh-1", got)
	}
	if got := stateAttr(t, ctx, resp.State, "warehouse_id"); got != "wh-1" {
		t.Errorf("warehouse_id = %q; want wh-1", got)
	}
}

// id must be known at plan when warehouse_id changes, so services that reference it are not replaced.
func TestWarehouseResource_IDPlannedFromWarehouseID(t *testing.T) {
	ctx := context.Background()
	_, sch := warehouseResourceWithSchema(t)
	modifiers := sch.Attributes["id"].(schema.StringAttribute).PlanModifiers

	for name, tc := range map[string]struct {
		warehouseID tftypes.Value
		want        types.String
	}{
		"known":   {tftypes.NewValue(tftypes.String, "wh-2"), types.StringValue("wh-2")},
		"unknown": {tftypes.NewValue(tftypes.String, tftypes.UnknownValue), types.StringUnknown()},
	} {
		t.Run(name, func(t *testing.T) {
			plan := tfsdk.Plan{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), map[string]tftypes.Value{
				"id":           tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"warehouse_id": tc.warehouseID,
				"name":         tftypes.NewValue(tftypes.String, "analytics"),
			})}
			resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
			for _, m := range modifiers {
				m.PlanModifyString(ctx, planmodifier.StringRequest{Path: path.Root("id"), Plan: plan, PlanValue: resp.PlanValue}, resp)
			}
			if resp.Diagnostics.HasError() {
				t.Fatalf("plan modifier diags: %v", resp.Diagnostics)
			}
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("planned id = %s; want %s", resp.PlanValue, tc.want)
			}
		})
	}
}

func TestWarehouseResource_NameValidation(t *testing.T) {
	ctx := context.Background()
	_, sch := warehouseResourceWithSchema(t)
	validators := sch.Attributes["name"].(schema.StringAttribute).Validators

	for name, wantErr := range map[string]bool{
		"analytics":                  false,
		"a":                          false,
		"my warehouse":               false,
		"analytics (prod) [eu]/v1.2": false,
		"a  b":                       false,
		" ":                          true,
		"o'brien-db_2":               false,
		strings.Repeat("a", 50):      false,
		"":                           true,
		" analytics":                 true,
		"analytics ":                 true,
		strings.Repeat("a", 51):      true,
		"prod@eu":                    true,
		"analytics🚀":                 true,
		"café":                       true,
		"analytics\u00a0eu":          true,
		"analytics\teu":              true,
		"\u00a0analytics":            true,
	} {
		var failed bool
		for _, v := range validators {
			resp := &validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root("name"), ConfigValue: types.StringValue(name)}, resp)
			failed = failed || resp.Diagnostics.HasError()
		}
		if failed != wantErr {
			t.Errorf("name %q: error = %v; want %v", name, failed, wantErr)
		}
	}
}
