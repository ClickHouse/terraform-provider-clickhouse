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

func warehouseRaw(ctx context.Context, sch schema.Schema, id, name string) tftypes.Value {
	return tftypes.NewValue(sch.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":   tftypes.NewValue(tftypes.String, id),
		"name": tftypes.NewValue(tftypes.String, name),
	})
}

func emptyState(ctx context.Context, sch schema.Schema) tfsdk.State {
	return tfsdk.State{Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(ctx), nil)}
}

func stateName(t *testing.T, ctx context.Context, s tfsdk.State) string {
	t.Helper()
	var name types.String
	if d := s.GetAttribute(ctx, path.Root("name"), &name); d.HasError() {
		t.Fatalf("read name: %v", d)
	}
	return name.ValueString()
}

func TestWarehouseResource_CreateRenames(t *testing.T) {
	ctx := context.Background()
	r, sch := warehouseResourceWithSchema(t)

	name := "analytics"
	r.client = api.NewClientMock(minimock.NewController(t)).
		UpdateWarehouseMock.
		Expect(ctx, "wh-1", api.WarehouseUpdate{Name: &name}).
		Return(&api.Warehouse{Id: "wh-1", Name: "analytics"}, nil)

	resp := &resource.CreateResponse{State: emptyState(ctx, sch)}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sch, Raw: warehouseRaw(ctx, sch, "wh-1", "analytics")}}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create diags: %v", resp.Diagnostics)
	}
	if got := stateName(t, ctx, resp.State); got != "analytics" {
		t.Errorf("name = %q; want analytics", got)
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
		Return(&api.Warehouse{Id: "wh-1", Name: "renamed in console"}, nil)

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
	var id types.String
	resp.State.GetAttribute(ctx, path.Root("id"), &id)
	if id.ValueString() != "wh-1" {
		t.Errorf("id = %q; want wh-1", id.ValueString())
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
