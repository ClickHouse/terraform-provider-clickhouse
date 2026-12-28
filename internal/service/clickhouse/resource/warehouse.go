package resource

import (
	"context"
	_ "embed"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

var (
	_ resource.Resource                = &WarehouseResource{}
	_ resource.ResourceWithConfigure   = &WarehouseResource{}
	_ resource.ResourceWithImportState = &WarehouseResource{}
)

//go:embed descriptions/warehouse.md
var warehouseResourceDescription string

const warehouseResourceName = "clickhouse_warehouse"

// warehouseNameCharsRegexp allows the ASCII letters, digits, spaces and punctuation the warehouse rename API accepts.
var warehouseNameCharsRegexp = regexp.MustCompile(`^[A-Za-z0-9\-_/.()\[\]' ]*$`)

func NewWarehouseResource() resource.Resource {
	return &WarehouseResource{}
}

// WarehouseResource adopts the warehouse a primary service creates and manages its name.
// The API has no warehouse create or delete: Create and Update rename, Delete only drops state.
type WarehouseResource struct {
	client api.Client
}

func (r *WarehouseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_warehouse"
}

func (r *WarehouseResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: warehouseResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Resource identifier. Equal to warehouse_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					// Known at plan, so services that reference it are not replaced when warehouse_id changes.
					warehouseIDFromInputModifier{},
				},
			},
			"warehouse_id": schema.StringAttribute{
				Description: "ID of the warehouse to manage. Set it to the 'warehouse_id' attribute of the warehouse's primary service. Changing it adopts the other warehouse and sets its name.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the warehouse. 1 to 50 characters: ASCII letters (A-Z, a-z), digits (0-9), spaces and - _ / . ( ) [ ] '. It can't start or end with a space, and must be unique in the organization (case-insensitive).",
				Required:    true,
				// Same rules as the API, checked during planning when Terraform already knows the value.
				// Within the allowed characters, trimmedNonEmptyRegex only has to reject a leading or trailing space.
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 50),
					stringvalidator.RegexMatches(warehouseNameCharsRegexp, "can only contain ASCII letters (A-Z, a-z), digits (0-9), spaces and - _ / . ( ) [ ] '"),
					stringvalidator.RegexMatches(trimmedNonEmptyRegex, "must not start or end with a space"),
				},
			},
		},
	}
}

func (r *WarehouseResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *service.ProviderData, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	if providerData.API == nil {
		resp.Diagnostics.AddError("ClickHouse Cloud API not configured",
			"This resource requires ClickHouse Cloud credentials. Set organization_id, token_key and token_secret on the provider (or the corresponding CLICKHOUSE_* environment variables).")
		return
	}
	r.client = providerData.API
}

func (r *WarehouseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	utils.BetaWarning(warehouseResourceName, &resp.Diagnostics)

	var plan models.WarehouseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.rename(ctx, plan, &resp.Diagnostics, &resp.State)
}

func (r *WarehouseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state models.WarehouseResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A 404 means the warehouse is gone, or the caller can view none of its services.
	warehouse, err := r.client.GetWarehouse(ctx, state.WarehouseID.ValueString())
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading warehouse", err.Error())
		return
	}

	applyWarehouseToState(warehouse, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *WarehouseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	utils.BetaWarning(warehouseResourceName, &resp.Diagnostics)

	var plan models.WarehouseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.rename(ctx, plan, &resp.Diagnostics, &resp.State)
}

// Delete makes no API call: the warehouse goes away with its last service and keeps its name.
func (r *WarehouseResource) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

func (r *WarehouseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.BetaWarning(warehouseResourceName, &resp.Diagnostics)
	// id and warehouse_id are equal: write both so Read finds the warehouse.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("warehouse_id"), req.ID)...)
}

// rename PATCHes the planned name. A PATCH with the current name is a no-op on the API side.
// State keeps the planned values, so an unusual response body can't fail the apply. Read reports drift.
func (r *WarehouseResource) rename(ctx context.Context, plan models.WarehouseResourceModel, diags *diag.Diagnostics, state *tfsdk.State) {
	warehouseID := plan.WarehouseID.ValueString()
	name := plan.Name.ValueString()

	if _, err := r.client.UpdateWarehouse(ctx, warehouseID, api.WarehouseUpdate{Name: &name}); err != nil {
		addWarehouseWriteErrorDiagnostic(diags, warehouseID, name, err)
		return
	}

	plan.ID = plan.WarehouseID

	diags.Append(state.Set(ctx, &plan)...)
}

// addWarehouseWriteErrorDiagnostic specializes the diagnostic for the documented errors of PATCH /warehouses/{id}.
func addWarehouseWriteErrorDiagnostic(diags *diag.Diagnostics, warehouseID, name string, err error) {
	switch {
	case api.IsNotFound(err):
		diags.AddError(
			"Warehouse not found",
			fmt.Sprintf("Warehouse %s does not exist, or the API key can view none of its services. Set warehouse_id to the warehouse_id attribute of the warehouse's primary service.\n\n%s", warehouseID, err.Error()),
		)
	case api.IsConflict(err):
		diags.AddError(
			"Warehouse name already in use",
			fmt.Sprintf("Another warehouse in this organization is already named %q (names are case-insensitive). Choose a different name. If warehouse_id was just changed, the warehouse this resource managed before still has the name: rename that warehouse first.\n\n%s", name, err.Error()),
		)
	case api.IsForbidden(err):
		diags.AddError(
			"Not allowed to rename the warehouse",
			fmt.Sprintf("The API refused to rename warehouse %s. This usually means the API key lacks the control-plane:service:manage permission on its primary service, or the warehouse belongs to ClickStack, which can't be renamed.\n\n%s", warehouseID, err.Error()),
		)
	default:
		diags.AddError("Error renaming warehouse", err.Error())
	}
}

// applyWarehouseToState copies the API name into state on Read. warehouse_id is user-configured and stays as is.
func applyWarehouseToState(warehouse *api.Warehouse, state *models.WarehouseResourceModel) {
	state.ID = state.WarehouseID
	state.Name = types.StringValue(warehouse.Name)
}

// warehouseIDFromInputModifier plans id as the planned warehouse_id.
// UseStateForUnknown would leave id unknown when warehouse_id changes, which replaces every service that references it.
type warehouseIDFromInputModifier struct{}

func (warehouseIDFromInputModifier) Description(_ context.Context) string {
	return "Sets id to the planned warehouse_id."
}

func (m warehouseIDFromInputModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (warehouseIDFromInputModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	var warehouseID types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("warehouse_id"), &warehouseID)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = warehouseID
}
