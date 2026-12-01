package clickstack

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickstack/client"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = (*connectionResource)(nil)
	_ resource.ResourceWithConfigure   = (*connectionResource)(nil)
	_ resource.ResourceWithImportState = (*connectionResource)(nil)
)

// NewConnectionResource is a helper to register the resource with the provider.
func NewConnectionResource() resource.Resource {
	return &connectionResource{}
}

// connectionResource manages a ClickHouse connection in ClickStack.
type connectionResource struct {
	client *client.Client
}

// connectionResourceModel maps the resource schema data.
type connectionResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Team                  types.String `tfsdk:"team"`
	Name                  types.String `tfsdk:"name"`
	Host                  types.String `tfsdk:"host"`
	Username              types.String `tfsdk:"username"`
	Password              types.String `tfsdk:"password"`
	HyperdxSettingPrefix  types.String `tfsdk:"hyperdx_setting_prefix"`
	IsPrometheusEndpoint  types.Bool   `tfsdk:"is_prometheus_endpoint"`
	IsAgentAccessDisabled types.Bool   `tfsdk:"is_agent_access_disabled"`
}

func (r *connectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_clickstack_connection"
}

func (r *connectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a ClickHouse connection in ClickStack. Connections hold the " +
			"credentials and endpoint used by sources to query ClickHouse, or a Prometheus-compatible " +
			"API for PromQL sources. " +
			"**Note:** on ClickHouse Cloud the connections endpoint is not exposed, and each " +
			"service has a single connection to itself that the platform creates; this resource " +
			"is for self-hosted ClickStack. To point a source at the Cloud connection, read its " +
			"id from an existing source rather than creating one here.",
		Attributes: map[string]schema.Attribute{
			idAttr: schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the connection.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			teamAttr: schema.StringAttribute{
				Optional: true,
				Description: "Team ID to manage this connection under, sent as the `x-hdx-team` " +
					"header. Defaults to the API key's team. Only honored by multi-team (EE) " +
					"deployments, which validate the API key's membership in the team; single-team " +
					"(OSS) deployments ignore it. Changing this forces the connection to be " +
					"replaced, since a connection ID is scoped to a single team.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			nameAttr: schema.StringAttribute{
				Required:    true,
				Description: "Display name for the connection.",
			},
			"host": schema.StringAttribute{
				Required: true,
				Description: "ClickHouse HTTP endpoint URL, e.g. `https://clickhouse.example.com:8443`. When " +
					"`is_prometheus_endpoint` is true, the Prometheus-compatible API URL instead, e.g. " +
					"`http://prometheus:9090`; put any Basic auth credentials in the URL " +
					"(`https://user:pass@prometheus.example.com`). This attribute is not sensitive, so " +
					"credentials in it appear in plan output unless `host` comes from a sensitive variable.",
			},
			"username": schema.StringAttribute{
				Required:    true,
				Description: "ClickHouse username. Ignored when `is_prometheus_endpoint` is true; set it to `\"\"`.",
			},
			passwordAttr: schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "ClickHouse password. The API never returns the password, so drift in " +
					"this attribute cannot be detected. After import, the next apply re-sends the " +
					"configured password. Ignored when `is_prometheus_endpoint` is true.",
			},
			"hyperdx_setting_prefix": schema.StringAttribute{
				Optional: true,
				Description: "Prefix for ClickStack-specific ClickHouse settings. Must only contain " +
					"alphanumeric characters and underscores.",
			},
			"is_prometheus_endpoint": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				Description: "When true, `host` is a Prometheus-compatible API endpoint (e.g. Prometheus " +
					"or Thanos) and PromQL sources on this connection proxy their queries to it. Such a " +
					"connection serves only `promql` sources. Defaults to false, where `host` is a " +
					"ClickHouse HTTP endpoint.",
			},
			"is_agent_access_disabled": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "When true, agents (MCP, Notebooks, and other AI tools) cannot list or query " +
					"this connection or its sources. Only takes effect when the deployment enables " +
					"connection agent access control. When not set, the server picks the value for a new " +
					"connection (false, unless the deployment hides new connections from agents) and an " +
					"update keeps the stored value, so removing the attribute does not reset it.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *connectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("expected *service.ProviderData, got: %T. This is a bug in the provider.", req.ProviderData),
		)
		return
	}

	if providerData.ClickStack == nil {
		addNotConfiguredError(&resp.Diagnostics, "resource")
		return
	}
	r.client = providerData.ClickStack
}

func (r *connectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan connectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	conn, err := r.client.WithTeam(plan.Team.ValueString()).CreateConnection(ctx, client.CreateConnectionInput{
		Name:                 plan.Name.ValueString(),
		Host:                 plan.Host.ValueString(),
		Username:             plan.Username.ValueString(),
		Password:             plan.Password.ValueString(),
		HyperdxSettingPrefix: plan.HyperdxSettingPrefix.ValueStringPointer(),
		IsPrometheusEndpoint: plan.IsPrometheusEndpoint.ValueBool(),
		// Unknown when not configured; nil lets the server pick the default.
		IsAgentAccessDisabled: knownBoolPointer(plan.IsAgentAccessDisabled),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Connection", err.Error())
		return
	}

	plan.applyConnection(conn)
	tflog.Trace(ctx, "created connection resource")

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *connectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state connectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	conn, err := r.client.WithTeam(state.Team.ValueString()).GetConnection(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error Reading Connection", err.Error())
		return
	}

	// The password is write-only; the value already in state is kept as-is.
	state.applyConnection(conn)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *connectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan connectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The plan carries the prior state when is_agent_access_disabled is not
	// configured (UseStateForUnknown), so read the config to send it only when
	// set; omitting it keeps the stored value server-side.
	var isAgentAccessDisabled types.Bool
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("is_agent_access_disabled"), &isAgentAccessDisabled)...)
	if resp.Diagnostics.HasError() {
		return
	}

	input := client.UpdateConnectionInput{
		Name:     plan.Name.ValueString(),
		Host:     plan.Host.ValueString(),
		Username: plan.Username.ValueString(),
		// nil clears the value on the server; non-nil sets it.
		HyperdxSettingPrefix:  plan.HyperdxSettingPrefix.ValueStringPointer(),
		IsPrometheusEndpoint:  plan.IsPrometheusEndpoint.ValueBool(),
		IsAgentAccessDisabled: knownBoolPointer(isAgentAccessDisabled),
	}
	// A nil password means "keep the existing password" server-side, which
	// matches the write-only semantics of the attribute.
	if !plan.Password.IsNull() {
		input.Password = plan.Password.ValueStringPointer()
	}

	conn, err := r.client.WithTeam(plan.Team.ValueString()).UpdateConnection(ctx, plan.ID.ValueString(), input)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Connection", err.Error())
		return
	}

	plan.applyConnection(conn)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *connectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state connectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.WithTeam(state.Team.ValueString()).DeleteConnection(ctx, state.ID.ValueString()); err != nil {
		// A connection already deleted out-of-band is not an error.
		if errors.Is(err, client.ErrNotFound) {
			return
		}
		resp.Diagnostics.AddError("Error Deleting Connection", err.Error())
	}
}

func (r *connectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Accept either "<id>" (default team) or "<team>/<id>" so connections in a
	// non-default team can be imported. The team is required by the API to
	// resolve the team-scoped connection ID during the import Read.
	if team, id, ok := strings.Cut(req.ID, "/"); ok {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team"), team)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// applyConnection copies the API representation into the model. The password
// is intentionally untouched: the API never returns it, so the configured
// value in plan/state is authoritative.
func (m *connectionResourceModel) applyConnection(conn *client.Connection) {
	m.ID = types.StringValue(conn.ID)
	m.Name = types.StringValue(conn.Name)
	m.Host = types.StringValue(conn.Host)
	m.Username = types.StringValue(conn.Username)
	m.HyperdxSettingPrefix = types.StringPointerValue(conn.HyperdxSettingPrefix)
	m.IsPrometheusEndpoint = types.BoolValue(conn.IsPrometheusEndpoint != nil && *conn.IsPrometheusEndpoint)
	m.IsAgentAccessDisabled = types.BoolValue(conn.IsAgentAccessDisabled != nil && *conn.IsAgentAccessDisabled)
}

// knownBoolPointer returns nil for a null or unknown value, so the field is
// omitted from the request.
func knownBoolPointer(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}
