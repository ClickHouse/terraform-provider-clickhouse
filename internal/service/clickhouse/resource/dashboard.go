package resource

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

const (
	dashboardResourceName           = "clickhouse_dashboard"
	dashboardServerConfigPrivateKey = "server_config_json"
)

var (
	_ resource.Resource                = (*DashboardResource)(nil)
	_ resource.ResourceWithConfigure   = (*DashboardResource)(nil)
	_ resource.ResourceWithImportState = (*DashboardResource)(nil)

	dashboardNonWhitespacePattern = regexp.MustCompile(`\S`)
)

//go:embed descriptions/dashboard.md
var dashboardResourceDescription string

func NewDashboardResource() resource.Resource {
	return &DashboardResource{}
}

type DashboardResource struct {
	client api.Client
}

type dashboardPrivateGetter interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type dashboardPrivateSetter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

func (r *DashboardResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_dashboard"
}

func (r *DashboardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: dashboardResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Unique ID of the dashboard.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"service_id": schema.StringAttribute{
				Description: "ID of the ClickHouse Cloud service for the dashboard.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(uuidPattern, "must be a UUID"),
				},
			},
			"name": schema.StringAttribute{
				Description: "Name of the dashboard. Unique within the service.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(dashboardNonWhitespacePattern, "must contain at least one non-whitespace character"),
				},
			},
			"config_json": schema.StringAttribute{
				Description: "Dashboard configuration as a JSON object string with panels, filters, and settings. Use jsonencode(...) or file(...).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					jsonEqualPlanModifier{},
				},
				Validators: []validator.String{
					jsonObjectValidator{},
				},
			},
		},
	}
}

func (r *DashboardResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}
	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data",
			fmt.Sprintf("expected *service.ProviderData, got %T. This is a bug in the provider.", req.ProviderData),
		)
		return
	}
	if providerData.API == nil {
		resp.Diagnostics.AddError(
			"ClickHouse Cloud API not configured",
			"This resource requires ClickHouse Cloud credentials. Set organization_id, token_key and token_secret on the provider (or the corresponding CLICKHOUSE_* environment variables).",
		)
		return
	}
	r.client = providerData.API
}

func (r *DashboardResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	utils.BetaWarning(dashboardResourceName, &resp.Diagnostics)

	var plan models.DashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboard, err := r.client.CreateDashboard(ctx, plan.ServiceID.ValueString(), dashboardRequestFromModel(&plan))
	if err != nil {
		resp.Diagnostics.AddError("Error creating dashboard", err.Error())
		return
	}

	var private dashboardPrivateSetter
	if resp.Private != nil {
		private = resp.Private
	}
	resp.Diagnostics.Append(applyDashboardWriteResult(ctx, dashboard, private, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DashboardResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var state models.DashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboard, err := r.client.GetDashboard(ctx, state.ServiceID.ValueString(), state.ID.ValueString())
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading dashboard", err.Error())
		return
	}

	var reqPrivate dashboardPrivateGetter
	if req.Private != nil {
		reqPrivate = req.Private
	}
	var respPrivate dashboardPrivateSetter
	if resp.Private != nil {
		respPrivate = resp.Private
	}
	resp.Diagnostics.Append(applyDashboardReadResult(ctx, dashboard, reqPrivate, respPrivate, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *DashboardResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	utils.BetaWarning(dashboardResourceName, &resp.Diagnostics)

	var plan models.DashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	dashboard, err := r.client.UpdateDashboard(
		ctx,
		plan.ServiceID.ValueString(),
		plan.ID.ValueString(),
		dashboardRequestFromModel(&plan),
	)
	if err != nil {
		resp.Diagnostics.AddError("Error updating dashboard", err.Error())
		return
	}

	var private dashboardPrivateSetter
	if resp.Private != nil {
		private = resp.Private
	}
	resp.Diagnostics.Append(applyDashboardWriteResult(ctx, dashboard, private, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DashboardResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var state models.DashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteDashboard(ctx, state.ServiceID.ValueString(), state.ID.ValueString())
	if err == nil || api.IsNotFound(err) {
		return
	}
	if api.IsConflict(err) {
		addIncompatibleDashboardDiagnostic(&resp.Diagnostics, state.ID.ValueString())
		return
	}
	resp.Diagnostics.AddError("Error deleting dashboard", err.Error())
}

func (r *DashboardResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	utils.BetaWarning(dashboardResourceName, &resp.Diagnostics)

	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 || !uuidPattern.MatchString(parts[0]) || !uuidPattern.MatchString(parts[1]) {
		resp.Diagnostics.AddError(
			"Invalid dashboard import ID",
			"Use service_id:dashboard_id, with a UUID for each value.",
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

func dashboardRequestFromModel(model *models.DashboardResourceModel) api.DashboardRequest {
	return api.DashboardRequest{
		Name:   model.Name.ValueString(),
		Config: json.RawMessage(model.ConfigJSON.ValueString()),
	}
}

// applyDashboardWriteResult records the server-returned ID, name, and canonical
// server config in private state while keeping the authored config_json in state.
// Preserving authored config_json prevents Terraform inconsistent-result errors
// when the API fills in optional defaults.
func applyDashboardWriteResult(
	ctx context.Context,
	dashboard *api.Dashboard,
	private dashboardPrivateSetter,
	state *models.DashboardResourceModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	serverConfig, err := canonicalizeDashboardConfig(dashboard.Config)
	if err != nil {
		diags.AddError("Invalid dashboard response", err.Error())
		return diags
	}
	state.ID = types.StringValue(dashboard.ID)
	state.Name = types.StringValue(dashboard.Name)
	if private != nil {
		diags.Append(private.SetKey(ctx, dashboardServerConfigPrivateKey, []byte(serverConfig))...)
	}
	return diags
}

// applyDashboardReadResult refreshes state from the API. It preserves authored
// config_json when the server config matches the last applied server snapshot
// stored in private state, avoiding drift from server-applied defaults while
// still detecting out-of-band server edits and populating state on import.
func applyDashboardReadResult(
	ctx context.Context,
	dashboard *api.Dashboard,
	reqPrivate dashboardPrivateGetter,
	respPrivate dashboardPrivateSetter,
	state *models.DashboardResourceModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	serverConfig, err := canonicalizeDashboardConfig(dashboard.Config)
	if err != nil {
		diags.AddError("Invalid dashboard response", err.Error())
		return diags
	}

	state.ID = types.StringValue(dashboard.ID)
	state.Name = types.StringValue(dashboard.Name)

	if state.ConfigJSON.IsNull() || state.ConfigJSON.IsUnknown() {
		state.ConfigJSON = types.StringValue(serverConfig)
	} else {
		var priorServer []byte
		if reqPrivate != nil {
			var d diag.Diagnostics
			priorServer, d = reqPrivate.GetKey(ctx, dashboardServerConfigPrivateKey)
			diags.Append(d...)
			if diags.HasError() {
				return diags
			}
		}

		if len(priorServer) > 0 {
			if string(priorServer) != serverConfig {
				state.ConfigJSON = types.StringValue(serverConfig)
			}
		} else {
			stateCanonical, err := canonicalizeJSON(state.ConfigJSON.ValueString())
			if err != nil || stateCanonical != serverConfig {
				state.ConfigJSON = types.StringValue(serverConfig)
			}
		}
	}

	if respPrivate != nil {
		diags.Append(respPrivate.SetKey(ctx, dashboardServerConfigPrivateKey, []byte(serverConfig))...)
	}
	return diags
}

func addIncompatibleDashboardDiagnostic(diags *diag.Diagnostics, dashboardID string) {
	diags.AddError(
		"Dashboard cannot be managed by this resource",
		fmt.Sprintf("Dashboard %s is not compatible with this resource.", dashboardID),
	)
}

func canonicalizeDashboardConfig(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "{}", nil
	}
	return canonicalizeJSON(string(raw))
}

func canonicalizeJSON(s string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

type jsonEqualPlanModifier struct{}

func (m jsonEqualPlanModifier) Description(_ context.Context) string {
	return "Suppresses diffs when the config and stored state are semantically equal JSON."
}

func (m jsonEqualPlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m jsonEqualPlanModifier) PlanModifyString(
	_ context.Context,
	req planmodifier.StringRequest,
	resp *planmodifier.StringResponse,
) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	stateCanonical, err := canonicalizeJSON(req.StateValue.ValueString())
	if err != nil {
		return
	}
	configCanonical, err := canonicalizeJSON(req.ConfigValue.ValueString())
	if err != nil {
		return
	}
	if stateCanonical == configCanonical {
		resp.PlanValue = req.StateValue
	}
}

type jsonObjectValidator struct{}

func (v jsonObjectValidator) Description(_ context.Context) string {
	return "Value must be a valid JSON object string."
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v jsonObjectValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !isJSONObject(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid JSON object",
			"Value must be a valid JSON object string.",
		)
	}
}
