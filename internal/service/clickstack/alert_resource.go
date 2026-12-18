package clickstack

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickstack/client"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                   = (*alertResource)(nil)
	_ resource.ResourceWithConfigure      = (*alertResource)(nil)
	_ resource.ResourceWithImportState    = (*alertResource)(nil)
	_ resource.ResourceWithValidateConfig = (*alertResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*alertResource)(nil)
)

// Threshold type values referenced in more than one place.
const (
	thresholdTypeAbove   = "above"
	thresholdTypeBetween = "between"
)

// alertThresholdTypes is the set of accepted threshold comparison types.
var alertThresholdTypes = []string{
	thresholdTypeAbove, "below", "above_exclusive", "below_or_equal",
	"equal", "not_equal", thresholdTypeBetween, "not_between",
}

// alertRangeThresholdTypes are the threshold types that require threshold_max.
var alertRangeThresholdTypes = []string{thresholdTypeBetween, "not_between"}

// alertIntervalMinutes maps each accepted interval to its length in minutes.
var alertIntervalMinutes = map[string]int64{
	"1m": 1, "5m": 5, "15m": 15, "30m": 30,
	"1h": 60, "6h": 360, "12h": 720, "1d": 1440,
}

const (
	channelTypeWebhook = client.AlertChannelWebhook
	channelTypeEmail   = client.AlertChannelEmail
)

var alertChannelTypes = []string{channelTypeWebhook, channelTypeEmail}

// pagerDutySeverities are the severities the API accepts on a pagerduty_api channel.
var pagerDutySeverities = []string{"critical", "error", "warning", "info"}

// Alert sources. Mirrors the client constants so the resource never spells the
// API strings itself.
const (
	alertSourceSavedSearch = client.AlertSourceSavedSearch
	alertSourceTile        = client.AlertSourceTile
	alertSourceInline      = client.AlertSourceInline
)

// alertSources is the set of accepted alert sources.
var alertSources = []string{alertSourceSavedSearch, alertSourceTile, alertSourceInline}

// sourceRequiresReplace forces replacement when source changes, except from a
// null prior value: state written before source existed has it null, and the
// schema default then plans saved_search. That is an upgrade, not a change, so
// it must not replace every existing alert (a plan with -refresh=false would
// otherwise see null vs saved_search; a refreshed plan sees the server value).
func sourceRequiresReplace() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		},
		"Changing source forces replacement (a null prior source from an older provider version does not).",
		"Changing `source` forces replacement (a null prior source from an older provider version does not).",
	)
}

// tileIDRequiresReplace forces replacement when tile_id changes, but not when
// the planned id is unknown. tile_ids goes unknown whenever the dashboard body
// is unknown at plan, the id usually resolves to the same value, and the alert
// PUT is a partial $set that accepts the resolved id, so replacing on unknown
// would destroy every tile alert on the dashboard for nothing.
//
// dashboard_id deliberately does not get this exemption: dashboard id uses
// UseStateForUnknown, so it only goes unknown when the dashboard itself is
// being replaced, and then the server cascade-deletes the tile alerts with it.
// Planning that as an in-place update makes Update hit a 404 and remove state,
// which the framework rejects with "Missing Resource State After Update".
func tileIDRequiresReplace() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.PlanValue.IsUnknown()
		},
		"Changing tile_id forces replacement; an unknown planned value does not, the apply sends the resolved id in place.",
		"Changing `tile_id` forces replacement; an unknown planned value does not, the apply sends the resolved id in place.",
	)
}

func isRangeThresholdType(t string) bool { return slices.Contains(alertRangeThresholdTypes, t) }

// effectiveSource returns the alert source the config means. A null source is
// the saved_search default (ValidateConfig runs on the raw config, before the
// schema default is applied); an unknown source reports known=false so callers
// skip rules that depend on it.
func (m *alertResourceModel) effectiveSource() (string, bool) {
	if m.Source.IsUnknown() {
		return "", false
	}
	if m.Source.IsNull() {
		return alertSourceSavedSearch, true
	}
	return m.Source.ValueString(), true
}

// missingID reports whether a required id is absent: null, or set to "". The
// client marshals every id omitempty, so "" serializes as absent, and on the
// partial-update PUT the server would keep the old target instead of failing.
// Unknown counts as present: it is a reference that resolves at apply time.
func missingID(v types.String) bool { return v.IsNull() || (known(v) && v.ValueString() == "") }

// NewAlertResource is a helper to register the resource with the provider.
func NewAlertResource() resource.Resource {
	return &alertResource{}
}

// alertResource manages a ClickStack alert on a saved search, a dashboard tile,
// or its own chart config.
type alertResource struct {
	client      *client.Client
	defaultTags []string
}

// alertChannelModel maps the nested channel block.
type alertChannelModel struct {
	Type            types.String `tfsdk:"type"`
	WebhookID       types.String `tfsdk:"webhook_id"`
	WebhookService  types.String `tfsdk:"webhook_service"`
	SlackChannelID  types.String `tfsdk:"slack_channel_id"`
	Severity        types.String `tfsdk:"severity"`
	EmailRecipients types.List   `tfsdk:"email_recipients"`
}

// alertChannelAttrTypes mirrors alertChannelAttributes() for the framework-typed
// channel/channels model fields; the two must be kept in step.
var alertChannelAttrTypes = map[string]attr.Type{
	"type":             types.StringType,
	"webhook_id":       types.StringType,
	"webhook_service":  types.StringType,
	"slack_channel_id": types.StringType,
	"severity":         types.StringType,
	"email_recipients": types.ListType{ElemType: types.StringType},
}

var alertChannelObjectType = types.ObjectType{AttrTypes: alertChannelAttrTypes}

// alertResourceModel maps the resource schema data. Server-managed transient
// fields (state, silenced, execution_errors) are intentionally not modeled: they
// are never sent, and the API's partial-update PUT preserves them (KTD8).
type alertResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Team          types.String `tfsdk:"team"`
	Source        types.String `tfsdk:"source"`
	SavedSearchID types.String `tfsdk:"saved_search_id"`
	DashboardID   types.String `tfsdk:"dashboard_id"`
	TileID        types.String `tfsdk:"tile_id"`
	ChartConfig   types.String `tfsdk:"chart_config"`
	GroupBy       types.String `tfsdk:"group_by"`
	// Channel and Channels are framework types rather than a Go pointer/slice so
	// they can hold a wholly-unknown value. A config that takes either from a
	// module output or a data source leaves the whole attribute unknown until
	// Terraform resolves it, and reflecting that into *alertChannelModel or
	// []alertChannelModel fails Config.Get with a "this is always an error in
	// the provider" diagnostic (see asChannel/asChannels).
	Channel                 types.Object  `tfsdk:"channel"`
	Channels                types.List    `tfsdk:"channels"`
	Threshold               types.Float64 `tfsdk:"threshold"`
	ThresholdType           types.String  `tfsdk:"threshold_type"`
	ThresholdMax            types.Float64 `tfsdk:"threshold_max"`
	Interval                types.String  `tfsdk:"interval"`
	NumConsecutiveWindows   types.Int64   `tfsdk:"num_consecutive_windows"`
	RenotifyIntervalMinutes types.Int64   `tfsdk:"renotify_interval_minutes"`
	ScheduleOffsetMinutes   types.Int64   `tfsdk:"schedule_offset_minutes"`
	ScheduleStartAt         types.String  `tfsdk:"schedule_start_at"`
	Name                    types.String  `tfsdk:"name"`
	Message                 types.String  `tfsdk:"message"`
	Note                    types.String  `tfsdk:"note"`
	Tags                    types.List    `tfsdk:"tags"`
	TagsAll                 types.Set     `tfsdk:"tags_all"`
}

func (r *alertResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_clickstack_alert"
}

func (r *alertResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a ClickStack alert that evaluates a saved search, a dashboard tile, or its own " +
			"chart config on a schedule and notifies one or more channels when a threshold is crossed.\n\n" +
			"Set `source` to `saved_search` (the default) with `saved_search_id`, to `tile` with " +
			"`dashboard_id` and `tile_id`, or to `inline` with `chart_config` for a standalone alert that " +
			"has no saved search or dashboard behind it. Tile ids are assigned by the server and cannot be set in " +
			"`dashboard_json`; reference the tile through the dashboard's computed `tile_ids` map " +
			"(`tile_id = clickhouse_clickstack_dashboard.x.tile_ids[\"<tile name>\"]`). Keep the tile's " +
			"name unique and stable: a rename mints a new id and detaches the alert, and the " +
			"plan fails with an invalid `tile_ids` index until the reference is updated. Only line, stacked " +
			"bar, and number tiles can be alerted on. The server deletes a tile alert when its tile is " +
			"removed or changed to an unsupported display type; Terraform then plans to recreate it, " +
			"which fails with the server's \"Tile not found\" until the tile is restored.\n\n" +
			"Importing a dashboard does not import its tile alerts (`terraform import` maps one ID to one " +
			"resource). Import each alert separately by its own ID. Importing an `inline` alert fills in " +
			"`chart_config` from the server, and fails with a clear error for the rare chart whose stored " +
			"config uses query features the v2 API cannot express (`filters`, `having`, `orderBy`, `limit`), " +
			"since importing it would drop them.\n\n" +
			"Alerts are threshold-based (there is no anomaly mode). Configuration is validated at " +
			"plan time; those rules mirror the ClickStack server contract on a best-effort basis, so " +
			"a server-side rule change may make the plan-time checks slightly stale until a new " +
			"provider release.",
		Attributes: map[string]schema.Attribute{
			idAttr: schema.StringAttribute{
				Computed:      true,
				Description:   "Identifier of the alert.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			teamAttr: schema.StringAttribute{
				Optional: true,
				Description: "Team ID to manage this alert under (`x-hdx-team`). " +
					"Changing this forces the alert to be replaced.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			sourceAttr: schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(alertSourceSavedSearch),
				Description: "What the alert evaluates: `saved_search` (default, requires `saved_search_id`), " +
					"`tile` (requires `dashboard_id` and `tile_id`), or `inline` (requires `chart_config`). " +
					"Changing this forces replacement.",
				PlanModifiers: []planmodifier.String{sourceRequiresReplace()},
			},
			savedSearchIDAttr: schema.StringAttribute{
				Optional:    true,
				Description: "ID of the saved search this alert evaluates. Required when `source` is `saved_search`.",
			},
			dashboardIDAttr: schema.StringAttribute{
				Optional: true,
				Description: "ID of the dashboard that owns the tile. Required together with `tile_id` when " +
					"`source` is `tile`: a tile lives inside its dashboard document, so it can only be " +
					"looked up through the dashboard. Changing this forces replacement, including when the " +
					"dashboard itself is replaced: the server deletes a dashboard's tile alerts along with " +
					"it, so the alert cannot outlive the dashboard it points at.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			tileIDAttr: schema.StringAttribute{
				Optional: true,
				Description: "Server-assigned ID of the tile to alert on. Take it from the dashboard's " +
					"`tile_ids` map by tile name; ids cannot be chosen in `dashboard_json`. " +
					"Required together with `dashboard_id` when `source` is `tile`. The alert has no query of " +
					"its own: the server reads the tile's chart config from the dashboard on every evaluation. " +
					"The tile must be a line, stacked bar, or number tile, and not a PromQL tile: the API rejects " +
					"an alert on a PromQL tile at apply time (the tile's config lives on the dashboard, so it " +
					"cannot be checked at plan time). Changing this to a different known value forces replacement.",
				PlanModifiers: []planmodifier.String{tileIDRequiresReplace()},
			},
			chartConfigAttr: schema.StringAttribute{
				Optional: true,
				Description: "Chart config for a standalone alert, as a JSON string in the same v2 API dialect " +
					"as a tile's `config` in `dashboard_json`. Use `jsonencode(...)` or `file(...)`. Required " +
					"when `source` is `inline` and rejected for the other sources. Only `line`, `stacked_bar` " +
					"and `number` display types can be alerted on, as builder configs or raw SQL " +
					"(`configType = \"sql\"`); PromQL charts (`configType = \"promql\"`) cannot. A builder config " +
					"also takes a chart-level `name`, `where` and `whereLanguage`, which a tile config does not. " +
					"Like `dashboard_json`, this value is the sole source of truth: edits made to the alert's " +
					"chart in the UI are not reported as drift. Self-hosted ClickStack only for now: the " +
					"ClickHouse Cloud gateway's alert API does not list `inline` among its sources and has no " +
					"chart config field, so it rejects the request. `saved_search` and `tile` alerts work on both.",
				PlanModifiers: []planmodifier.String{jsonEqualPlanModifier{}},
			},
			"group_by": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Optional expression to evaluate the alert per group (saved-search alerts only). " +
					"Sticky once set: the API keeps the previous value when the field is omitted and " +
					"cannot clear it, so removing it from config is a no-op (recreate the alert to fully reset it).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"channel": schema.SingleNestedAttribute{
				Optional: true,
				DeprecationMessage: "Use channels instead. channel notifies a single target; " +
					"channels takes a list and is the only way to notify more than one. See " +
					"[the docs](https://github.com/ClickHouse/terraform-provider-clickhouse?tab=readme-ov-file#breaking-changes-and-deprecations) " +
					"for migration steps.",
				Description: "Single notification channel for the alert. Deprecated: use `channels`. " +
					"Exactly one of `channel` or `channels` must be set. Importing an alert always " +
					"populates `channels`, so a config still on `channel` shows a diff after import.",
				Attributes: alertChannelAttributes(),
			},
			"channels": schema.ListNestedAttribute{
				Optional: true,
				Description: fmt.Sprintf(
					"Notification channels for the alert, in order. Between 1 and %d entries, no duplicates. "+
						"Exactly one of `channel` or `channels` must be set.", client.MaxAlertChannels),
				NestedObject: schema.NestedAttributeObject{Attributes: alertChannelAttributes()},
			},
			"threshold": schema.Float64Attribute{
				Required:    true,
				Description: "Threshold value the alert compares against. For range types (`between`/`not_between`) this is the lower bound.",
			},
			"threshold_type": schema.StringAttribute{
				Required: true,
				Description: "Comparison type: one of `above`, `below`, `above_exclusive`, " +
					"`below_or_equal`, `equal`, `not_equal`, `between`, `not_between`.",
			},
			"threshold_max": schema.Float64Attribute{
				Optional:    true,
				Description: "Upper bound, required for `between`/`not_between` and ignored otherwise. Must be >= `threshold`.",
			},
			"interval": schema.StringAttribute{
				Required:    true,
				Description: "Evaluation window: one of `1m`, `5m`, `15m`, `30m`, `1h`, `6h`, `12h`, `1d`.",
			},
			"num_consecutive_windows": schema.Int64Attribute{
				Optional:    true,
				Description: "Fire only after the condition holds for this many consecutive windows (>= 1).",
			},
			"renotify_interval_minutes": schema.Int64Attribute{
				Optional: true,
				Description: "While the alert keeps firing, repeat its notification at most once every this many " +
					"minutes (>= 1). Unset notifies on every evaluation while the alert fires. The alert only " +
					"notifies when it is evaluated, so a value below the interval has no effect. A resolve " +
					"notification is always sent. Requires ClickStack API 2.48.0 or later.",
			},
			"schedule_offset_minutes": schema.Int64Attribute{
				Optional: true,
				Description: "Offset window boundaries by this many minutes (0-1439, and less than the " +
					"interval). Mutually exclusive with `schedule_start_at`; setting one clears the " +
					"other.",
			},
			"schedule_start_at": schema.StringAttribute{
				Optional: true,
				Description: "Absolute UTC anchor (RFC3339) for window alignment. Mutually exclusive with " +
					"a non-zero `schedule_offset_minutes`; setting one clears the other.",
				PlanModifiers: []planmodifier.String{rfc3339EqualPlanModifier{}},
			},
			nameAttr: schema.StringAttribute{
				Optional:    true,
				Description: "Optional alert name (1-512 characters).",
			},
			"message": schema.StringAttribute{
				Optional:    true,
				Description: "Optional notification message template (1-4096 characters).",
			},
			"note": schema.StringAttribute{
				Optional:    true,
				Description: "Optional markdown note (1-4096 characters).",
			},
			"tags": schema.ListAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Description: "Tags for the alert (up to 50, each at most 32 characters). Requires ClickStack " +
					"API 2.38.0 or later. When unset, the server copies the saved search or dashboard tags, " +
					"provider default tags included, each time the alert is written, and Terraform does not track " +
					"them. Set `[]` for no tags of its own; provider default tags still apply.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(50),
					listvalidator.ValueStringsAre(stringvalidator.LengthAtMost(32)),
				},
			},
			tagsAllAttr: tagsAllAttribute(" Null when `tags` is unset."),
		},
	}
}

// alertChannelAttributes is the attribute set of a single channel, shared by the
// deprecated `channel` object and each entry of `channels`.
func alertChannelAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"type": schema.StringAttribute{
			Required:    true,
			Description: "Channel type: `webhook` or `email`.",
		},
		"webhook_id": schema.StringAttribute{
			Optional:    true,
			Description: "ID of the webhook to notify. Required when `type` is `webhook`.",
		},
		"webhook_service": schema.StringAttribute{
			Optional: true,
			Computed: true,
			Description: "Service of the webhook in `webhook_id`, such as `slack_api` or `pagerduty_api`. " +
				"The server always sets it from the webhook, so a configured value must match it. Setting it " +
				"lets the plan check `slack_channel_id` and `severity` before apply.",
		},
		"slack_channel_id": schema.StringAttribute{
			Optional:    true,
			Description: "Slack channel ID to post to. Required when the webhook service is `slack_api`.",
		},
		"severity": schema.StringAttribute{
			Optional: true,
			Description: "PagerDuty severity: one of `critical`, `error`, `warning`, `info`. Required " +
				"when the webhook service is `pagerduty_api`.",
		},
		"email_recipients": schema.ListAttribute{
			ElementType: types.StringType,
			Optional:    true,
			Description: "Email addresses to notify. Required when `type` is `email`.",
		},
	}
}

// asChannel decodes the deprecated single `channel`. The returned pointer is nil
// when the attribute is unset. ok is false when the value is unknown as a whole,
// i.e. Terraform has not resolved it yet and no rule can inspect it.
func asChannel(ctx context.Context, o types.Object) (*alertChannelModel, bool, diag.Diagnostics) {
	if o.IsNull() {
		return nil, true, nil
	}
	if o.IsUnknown() {
		return nil, false, nil
	}
	var c alertChannelModel
	d := o.As(ctx, &c, basetypes.ObjectAsOptions{})
	return &c, true, d
}

// asChannels decodes `channels`. A null attribute yields a nil slice and an
// explicit `channels = []` yields a non-nil empty one, so callers can still tell
// "unset" from "set to empty". ok is false when the list is unknown as a whole;
// an unknown *element* field (a webhook_id referencing a webhook created in the
// same apply) decodes fine, since types.String holds unknown.
func asChannels(ctx context.Context, l types.List) ([]alertChannelModel, bool, diag.Diagnostics) {
	if l.IsNull() {
		return nil, true, nil
	}
	if l.IsUnknown() {
		return nil, false, nil
	}
	out := make([]alertChannelModel, 0, len(l.Elements()))
	d := l.ElementsAs(ctx, &out, false)
	return out, true, d
}

func (r *alertResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
	r.defaultTags = providerData.ClickStackDefaultTags
}

// ValidateConfig enforces the alert's cross-field rules at plan time. Every rule
// short-circuits when an operand is null or unknown, mirroring the guard in the
// dashboard resource's ValidateConfig.
func (r *alertResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg alertResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(cfg.validate(ctx)...)
}

// validate holds the alert's cross-field rules. It is a pure function of the
// model so it can be unit-tested directly. Every rule short-circuits when an
// operand is null or unknown.
func (m *alertResourceModel) validate(ctx context.Context) diag.Diagnostics {
	var diags diag.Diagnostics

	// Exactly one target, matching source. An unknown id counts as set: it is a
	// reference to a resource that does not exist yet, so it cannot be checked
	// here and must not fail the plan.
	if src, ok := m.effectiveSource(); ok {
		switch src {
		case alertSourceSavedSearch:
			if missingID(m.SavedSearchID) {
				diags.AddAttributeError(path.Root(savedSearchIDAttr), "saved_search_id required",
					"saved_search_id is required and must be non-empty when source is \"saved_search\"")
			}
			for _, p := range []struct {
				name    string
				v       types.String
				validIn string
			}{
				{dashboardIDAttr, m.DashboardID, alertSourceTile},
				{tileIDAttr, m.TileID, alertSourceTile},
				{chartConfigAttr, m.ChartConfig, alertSourceInline},
			} {
				if !p.v.IsNull() {
					diags.AddAttributeError(path.Root(p.name), "Not valid for saved_search alerts",
						fmt.Sprintf("%s is only valid when source is %q", p.name, p.validIn))
				}
			}
		case alertSourceTile:
			if missingID(m.DashboardID) {
				diags.AddAttributeError(path.Root(dashboardIDAttr), "dashboard_id required",
					"dashboard_id is required and must be non-empty when source is \"tile\"")
			}
			if missingID(m.TileID) {
				diags.AddAttributeError(path.Root(tileIDAttr), "tile_id required",
					"tile_id is required and must be non-empty when source is \"tile\"")
			}
			if !m.SavedSearchID.IsNull() {
				diags.AddAttributeError(path.Root(savedSearchIDAttr), "Not valid for tile alerts",
					"saved_search_id is only valid when source is \"saved_search\"")
			}
			if !m.ChartConfig.IsNull() {
				diags.AddAttributeError(path.Root(chartConfigAttr), "Not valid for tile alerts",
					"chart_config is only valid when source is \"inline\"; a tile alert reads the tile's own config")
			}
			// The API's tile branch has no groupBy and silently drops it, which
			// Terraform would then report as an inconsistent result after apply.
			if !m.GroupBy.IsNull() {
				diags.AddAttributeError(path.Root("group_by"), "Not valid for tile alerts",
					"group_by is only valid when source is \"saved_search\"")
			}
		case alertSourceInline:
			m.validateChartConfig(&diags)
			for _, p := range []struct {
				name    string
				v       types.String
				validIn string
			}{
				{savedSearchIDAttr, m.SavedSearchID, alertSourceSavedSearch},
				{dashboardIDAttr, m.DashboardID, alertSourceTile},
				{tileIDAttr, m.TileID, alertSourceTile},
				// The API's inline branch has no groupBy, same as the tile branch.
				{"group_by", m.GroupBy, alertSourceSavedSearch},
			} {
				if !p.v.IsNull() {
					diags.AddAttributeError(path.Root(p.name), "Not valid for inline alerts",
						fmt.Sprintf("%s is only valid when source is %q", p.name, p.validIn))
				}
			}
		default:
			diags.AddAttributeError(path.Root(sourceAttr), "Invalid source",
				fmt.Sprintf("source must be one of %s, got %q", strings.Join(alertSources, ", "), src))
		}
	}

	tt := m.ThresholdType
	if known(tt) && !slices.Contains(alertThresholdTypes, tt.ValueString()) {
		diags.AddAttributeError(path.Root("threshold_type"), "Invalid threshold_type",
			fmt.Sprintf("threshold_type must be one of %s, got %q", strings.Join(alertThresholdTypes, ", "), tt.ValueString()))
	}

	iv := m.Interval
	if known(iv) {
		if _, ok := alertIntervalMinutes[iv.ValueString()]; !ok {
			diags.AddAttributeError(path.Root("interval"), "Invalid interval",
				fmt.Sprintf("interval must be one of 1m, 5m, 15m, 30m, 1h, 6h, 12h, 1d, got %q", iv.ValueString()))
		}
	}

	// threshold_max presence/ordering for range types.
	if known(tt) && isRangeThresholdType(tt.ValueString()) {
		if m.ThresholdMax.IsNull() {
			diags.AddAttributeError(path.Root("threshold_max"), "threshold_max required",
				fmt.Sprintf("threshold_max is required when threshold_type is %q", tt.ValueString()))
		} else if known(m.ThresholdMax) && known(m.Threshold) &&
			m.ThresholdMax.ValueFloat64() < m.Threshold.ValueFloat64() {
			diags.AddAttributeError(path.Root("threshold_max"), "threshold_max too small",
				"threshold_max must be greater than or equal to threshold")
		}
	}

	// Scheduling modes are mutually exclusive.
	offsetSet := known(m.ScheduleOffsetMinutes) && m.ScheduleOffsetMinutes.ValueInt64() > 0
	if known(m.ScheduleStartAt) && offsetSet {
		diags.AddAttributeError(path.Root("schedule_offset_minutes"), "Conflicting scheduling",
			"set either schedule_start_at or a non-zero schedule_offset_minutes, not both")
	}

	// Offset must be within [0,1439] and smaller than the interval.
	if known(m.ScheduleOffsetMinutes) {
		off := m.ScheduleOffsetMinutes.ValueInt64()
		if off < 0 || off > 1439 {
			diags.AddAttributeError(path.Root("schedule_offset_minutes"), "Invalid offset",
				"schedule_offset_minutes must be between 0 and 1439")
		}
		if known(iv) {
			if mins, ok := alertIntervalMinutes[iv.ValueString()]; ok && off >= mins {
				diags.AddAttributeError(path.Root("schedule_offset_minutes"), "Offset too large",
					"schedule_offset_minutes must be smaller than the interval")
			}
		}
	}

	if known(m.NumConsecutiveWindows) && m.NumConsecutiveWindows.ValueInt64() < 1 {
		diags.AddAttributeError(path.Root("num_consecutive_windows"), "Invalid value",
			"num_consecutive_windows must be at least 1")
	}
	if known(m.RenotifyIntervalMinutes) && m.RenotifyIntervalMinutes.ValueInt64() < 1 {
		diags.AddAttributeError(path.Root("renotify_interval_minutes"), "Invalid value",
			"renotify_interval_minutes must be at least 1; leave it unset to notify on every evaluation")
	}

	validateLen(&diags, path.Root("name"), m.Name, 512)
	validateLen(&diags, path.Root("message"), m.Message, 4096)
	validateLen(&diags, path.Root("note"), m.Note, 4096)

	m.validateChannels(ctx, &diags)

	return diags
}

// validateChartConfig checks the inline alert's chart config: present, JSON the
// provider can hand to the API, and not a PromQL config. Beyond that, which
// display types and fields a config may use is the server's contract, enforced
// on write. An unknown value (a config built with jsonencode from another
// resource's attributes) is left for apply.
func (m *alertResourceModel) validateChartConfig(diags *diag.Diagnostics) {
	p := path.Root(chartConfigAttr)
	if m.ChartConfig.IsNull() {
		diags.AddAttributeError(p, "chart_config required",
			"chart_config is required when source is \"inline\"")
		return
	}
	if !known(m.ChartConfig) {
		return
	}
	// Decoding into a map rejects unparseable JSON and a parseable non-object
	// alike (a bare array, string, or the document `null`, which decodes to a
	// nil map without erroring), all of which the API would only turn into an
	// opaque 400.
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(m.ChartConfig.ValueString()), &obj); err != nil || obj == nil {
		diags.AddAttributeError(p, "Invalid chart_config",
			"chart_config must be a JSON object, e.g. jsonencode({ displayType = \"line\", ... })")
		return
	}
	// The API answers a PromQL config with `configType must be "sql" or
	// omitted`, which reads like a typo rather than an unsupported feature.
	var configType string
	if json.Unmarshal(obj["configType"], &configType) == nil && configType == "promql" {
		diags.AddAttributeError(p, "PromQL chart_config not supported",
			"alerts cannot be attached to PromQL charts; use a builder config or raw SQL (configType = \"sql\")")
	}
}

// validateChannels enforces the channel/channels selection rules: exactly one of
// the two, a list within the API's size limit, no duplicates, and a valid type
// with its required sub-field on every entry.
func (m *alertResourceModel) validateChannels(ctx context.Context, diags *diag.Diagnostics) {
	// Presence is decided on null alone, before any decoding: an attribute set to
	// a value Terraform has not resolved yet is still set, so the exactly-one-of
	// rule holds even when the value itself cannot be inspected.
	switch {
	case m.Channel.IsNull() && m.Channels.IsNull():
		diags.AddAttributeError(path.Root("channels"), "Notification channel required",
			"set channels, or the deprecated channel for a single target")
		return
	case !m.Channel.IsNull() && !m.Channels.IsNull():
		diags.AddAttributeError(path.Root("channels"), "Conflicting channel configuration",
			"set either channels or the deprecated channel, not both")
		return
	}

	single, singleOK, d := asChannel(ctx, m.Channel)
	diags.Append(d...)
	list, listOK, d := asChannels(ctx, m.Channels)
	diags.Append(d...)
	// Exactly one of the two is set by this point. Every remaining rule needs its
	// value, so an unresolved reference defers to the server and the post-apply
	// plan rather than guessing.
	if !singleOK || !listOK {
		return
	}

	if single != nil {
		validateAlertChannel(diags, path.Root("channel"), *single)
	}
	if list == nil {
		return
	}
	if len(list) == 0 || len(list) > client.MaxAlertChannels {
		diags.AddAttributeError(path.Root("channels"), "Invalid channels",
			fmt.Sprintf("channels must contain between 1 and %d entries, got %d", client.MaxAlertChannels, len(list)))
	}
	// The API rejects duplicates; catching them here names the offending index
	// instead of surfacing an opaque 400.
	seen := make(map[string]int, len(list))
	for i, c := range list {
		p := path.Root("channels").AtListIndex(i)
		validateAlertChannel(diags, p, c)
		// The API compares whole channel objects, so two channels on one Slack
		// API webhook with different slack_channel_id values are distinct. An
		// entry with an unknown field (e.g. a webhook created in the same apply)
		// can only be compared once Terraform resolves it; the API is the backstop.
		key, ok := channelKey(c)
		if !ok {
			continue
		}
		if first, dup := seen[key]; dup {
			diags.AddAttributeError(p, "Duplicate channel",
				fmt.Sprintf("channels[%d] duplicates channels[%d]", i, first))
			continue
		}
		seen[key] = i
	}
}

// channelKey identifies a channel by the fields the API sends. webhook_service
// is left out because the server derives it from webhook_id.
func channelKey(c alertChannelModel) (string, bool) {
	if !c.EmailRecipients.IsNull() && !known(c.EmailRecipients) {
		return "", false
	}
	parts := []string{}
	for _, v := range []types.String{c.Type, c.WebhookID, c.SlackChannelID, c.Severity} {
		if v.IsUnknown() {
			return "", false
		}
		parts = append(parts, v.ValueString())
	}
	for _, e := range c.EmailRecipients.Elements() {
		s, ok := e.(types.String)
		if !ok || s.IsUnknown() {
			return "", false
		}
		parts = append(parts, s.ValueString())
	}
	return strings.Join(parts, "\x00"), true
}

// validateAlertChannel checks one channel block: a known type, the fields that
// type requires, and no fields that belong to the other type.
func validateAlertChannel(diags *diag.Diagnostics, p path.Path, c alertChannelModel) {
	ct := c.Type
	if !known(ct) {
		return
	}
	if !slices.Contains(alertChannelTypes, ct.ValueString()) {
		diags.AddAttributeError(p.AtName("type"), "Invalid channel type",
			fmt.Sprintf("channel type must be one of %s, got %q", strings.Join(alertChannelTypes, ", "), ct.ValueString()))
		return
	}
	notAllowed := func(name string, v nullUnknown) {
		if !v.IsNull() {
			diags.AddAttributeError(p.AtName(name), "Invalid channel field",
				fmt.Sprintf("%s is not allowed when type is %q", name, ct.ValueString()))
		}
	}
	if ct.ValueString() == channelTypeEmail {
		notAllowed("webhook_id", c.WebhookID)
		notAllowed("webhook_service", c.WebhookService)
		notAllowed("slack_channel_id", c.SlackChannelID)
		notAllowed("severity", c.Severity)
		if c.EmailRecipients.IsNull() || (known(c.EmailRecipients) && len(c.EmailRecipients.Elements()) == 0) {
			diags.AddAttributeError(p.AtName("email_recipients"), "email_recipients required",
				"email_recipients needs at least one address when type is \"email\"")
		}
		return
	}
	notAllowed("email_recipients", c.EmailRecipients)
	// "" would be sent as absent and read back null, failing the apply.
	for _, f := range []struct {
		name string
		v    types.String
	}{{"slack_channel_id", c.SlackChannelID}, {"severity", c.Severity}} {
		if known(f.v) && f.v.ValueString() == "" {
			diags.AddAttributeError(p.AtName(f.name), "Invalid channel field", f.name+" must not be empty")
		}
	}
	// Empty strings are caught here rather than as an opaque API 400: the
	// client fields are omitempty, so "" would serialize as absent.
	if missingID(c.WebhookID) {
		diags.AddAttributeError(p.AtName("webhook_id"), "webhook_id required",
			"webhook_id is required and must be non-empty when type is \"webhook\"")
	}
	if !known(c.WebhookService) {
		return
	}
	switch c.WebhookService.ValueString() {
	case client.WebhookServiceSlackAPI:
		if missingID(c.SlackChannelID) {
			diags.AddAttributeError(p.AtName("slack_channel_id"), "slack_channel_id required",
				"slack_channel_id is required when webhook_service is \"slack_api\"")
		}
	case client.WebhookServicePagerDutyAPI:
		if known(c.Severity) && !slices.Contains(pagerDutySeverities, c.Severity.ValueString()) {
			diags.AddAttributeError(p.AtName("severity"), "Invalid severity",
				fmt.Sprintf("severity must be one of %s, got %q", strings.Join(pagerDutySeverities, ", "), c.Severity.ValueString()))
		} else if c.Severity.IsNull() {
			diags.AddAttributeError(p.AtName("severity"), "severity required",
				"severity is required when webhook_service is \"pagerduty_api\"")
		}
	}
}

func (r *alertResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan alertResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in, d := plan.toClient(ctx)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Tags = r.tagsToSend(in.Tags)

	al, err := r.client.WithTeam(plan.Team.ValueString()).CreateAlert(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Alert", err.Error())
		return
	}

	resp.Diagnostics.Append(plan.applyAlert(ctx, al)...)
	resp.Diagnostics.Append(plan.applyTags(ctx, al.Tags, r.defaultTags)...)
	tflog.Trace(ctx, "created alert resource")
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *alertResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state alertResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	al, err := r.client.WithTeam(state.Team.ValueString()).GetAlert(ctx, state.ID.ValueString())
	if err != nil {
		if errors.Is(err, client.ErrNotFound) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error Reading Alert", err.Error())
		return
	}

	// The API may grow sources this resource does not model. Storing one would
	// make the next plan default source to saved_search and replace the alert;
	// fail the read instead so an import of such an alert stops here with a
	// clear message.
	if al.Source != "" && !slices.Contains(alertSources, al.Source) {
		resp.Diagnostics.AddError("Unsupported alert source",
			fmt.Sprintf("alert %s has source %q, which this provider does not manage (supported: %s); "+
				"manage it outside Terraform or remove it from state", state.ID.ValueString(), al.Source,
				strings.Join(alertSources, ", ")))
		return
	}

	// An inline alert the API returns without its config has a stored chart the
	// v2 dialect cannot express (filters, having, orderBy, limit and friends).
	// Only reachable on import, since chart_config is otherwise already in
	// state. Writing empty state would plan an update that overwrites the
	// alert's query with nothing, so stop and say why.
	if al.Source == alertSourceInline && state.ChartConfig.IsNull() && len(al.ChartConfig) == 0 {
		resp.Diagnostics.AddError("Alert chart config cannot be imported",
			fmt.Sprintf("alert %s is an inline alert whose chart config the v2 API cannot represent, so it "+
				"was returned without one. This happens when the chart uses query features the API does not "+
				"expose (for example filters, having, orderBy or limit). Rebuild the chart within those "+
				"limits, or manage this alert outside Terraform.", state.ID.ValueString()))
		return
	}

	resp.Diagnostics.Append(state.applyAlert(ctx, al)...)
	resp.Diagnostics.Append(state.applyTags(ctx, al.Tags, r.defaultTags)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *alertResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan alertResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in, d := plan.toClient(ctx)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	in.Tags = r.tagsToSend(in.Tags)

	al, err := r.client.WithTeam(plan.Team.ValueString()).UpdateAlert(ctx, plan.ID.ValueString(), in)
	if err != nil {
		// The framework rejects a state removal from Update ("Missing Resource
		// State After Update"), so a vanished alert must error here, unlike Read
		// where removal is legal. Reachable with no tile_id diff at all: the
		// server deletes a tile alert once its tile stops being alertable.
		if errors.Is(err, client.ErrNotFound) {
			resp.Diagnostics.AddError("Alert No Longer Exists",
				fmt.Sprintf("alert %s no longer exists on the server: it was deleted directly, or "+
					"along with the saved search or tile it watches. The next plan recreates it, "+
					"which succeeds once its target exists again.", plan.ID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Error Updating Alert", err.Error())
		return
	}

	resp.Diagnostics.Append(plan.applyAlert(ctx, al)...)
	resp.Diagnostics.Append(plan.applyTags(ctx, al.Tags, r.defaultTags)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// tagsToSend adds the provider defaults to explicit tags. Nil stays nil:
// the server then copies the parent's tags, which already carry the defaults.
func (r *alertResource) tagsToSend(tags *[]string) *[]string {
	if tags == nil {
		return nil
	}
	merged := withDefaultTags(*tags, r.defaultTags)
	return &merged
}

// ModifyPlan plans tags_all so a change to the provider's default tags updates alerts that set tags.
func (r *alertResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var tags types.List
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("tags"), &tags)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all := types.SetNull(types.StringType)
	switch {
	case tags.IsNull():
	case !fullyKnown(tags):
		all = types.SetUnknown(types.StringType)
	default:
		var own []string
		resp.Diagnostics.Append(tags.ElementsAs(ctx, &own, false)...)
		var d diag.Diagnostics
		all, d = plannedTagsAll(own, r.defaultTags)
		resp.Diagnostics.Append(d...)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root(tagsAllAttr), all)...)
}

func (r *alertResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state alertResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.WithTeam(state.Team.ValueString()).DeleteAlert(ctx, state.ID.ValueString()); err != nil {
		if errors.Is(err, client.ErrNotFound) {
			return
		}
		resp.Diagnostics.AddError("Error Deleting Alert", err.Error())
	}
}

func (r *alertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if team, id, ok := strings.Cut(req.ID, "/"); ok {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team"), team)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- conversion helpers ---

func (m *alertResourceModel) toClient(ctx context.Context) (client.Alert, diag.Diagnostics) {
	var diags diag.Diagnostics
	al := client.Alert{
		Interval:        m.Interval.ValueString(),
		Threshold:       m.Threshold.ValueFloat64(),
		ThresholdType:   m.ThresholdType.ValueString(),
		SavedSearchID:   m.SavedSearchID.ValueString(),
		DashboardID:     m.DashboardID.ValueString(),
		TileID:          m.TileID.ValueString(),
		GroupBy:         optStringPtr(m.GroupBy),
		Name:            optStringPtr(m.Name),
		Message:         optStringPtr(m.Message),
		Note:            optStringPtr(m.Note),
		ScheduleStartAt: optStringPtr(m.ScheduleStartAt),
	}
	// Null source only happens off the plan path (unit tests, legacy state); the
	// schema default makes it saved_search everywhere else.
	al.Source, _ = m.effectiveSource()
	// Only inline alerts have a config, and the API requires the whole thing on
	// every write, so it is always sent for that source.
	if al.Source == alertSourceInline && known(m.ChartConfig) {
		al.ChartConfig = json.RawMessage(m.ChartConfig.ValueString())
	}
	// Only one of the two is ever set (ValidateConfig rejects both). The client
	// mirrors `channel` from `channels[0]` before sending. Both values are known
	// by the time this runs — Terraform resolves the plan before apply — so the
	// unknown case asChannel/asChannels guard against cannot reach here.
	single, singleOK, d := asChannel(ctx, m.Channel)
	diags.Append(d...)
	list, listOK, d := asChannels(ctx, m.Channels)
	diags.Append(d...)
	if !singleOK || !listOK {
		// Unreachable: Terraform resolves the plan before apply. Reported rather
		// than ignored so a future caller that does reach it gets this instead of
		// a request with no channel and an opaque API 400.
		diags.AddError("Unresolved notification channel",
			"the alert's channel configuration was still unknown at apply time. This is a bug in the provider.")
		return al, diags
	}
	switch {
	case list != nil:
		al.Channels = make([]client.AlertChannel, 0, len(list))
		for _, c := range list {
			ch, d := alertChannelToClient(ctx, c)
			diags.Append(d...)
			al.Channels = append(al.Channels, ch)
		}
	case single != nil:
		ch, d := alertChannelToClient(ctx, *single)
		diags.Append(d...)
		al.Channel = ch
	}
	// threshold_max is only meaningful for range types; ignore it otherwise.
	if isRangeThresholdType(m.ThresholdType.ValueString()) && known(m.ThresholdMax) {
		v := m.ThresholdMax.ValueFloat64()
		al.ThresholdMax = &v
	}
	if known(m.NumConsecutiveWindows) {
		v := int(m.NumConsecutiveWindows.ValueInt64())
		al.NumConsecutiveWindows = &v
	}
	if known(m.RenotifyIntervalMinutes) {
		v := int(m.RenotifyIntervalMinutes.ValueInt64())
		al.RenotifyIntervalMinutes = &v
	}
	if known(m.Tags) {
		tags := []string{}
		diags.Append(m.Tags.ElementsAs(ctx, &tags, false)...)
		al.Tags = &tags
	}
	// Scheduling modes are mutually exclusive. schedule_start_at is always sent
	// (nil -> JSON null clears it, and the server then forces the offset to 0).
	// Only send an explicit offset when schedule_start_at is NOT set, so:
	//   - switching modes never emits both fields (the API rejects that), and
	//   - dropping a field propagates as a clear instead of resending a stale
	//     value read back from a sticky plan.
	if !known(m.ScheduleStartAt) && known(m.ScheduleOffsetMinutes) {
		v := int(m.ScheduleOffsetMinutes.ValueInt64())
		al.ScheduleOffsetMinutes = &v
	}
	return al, diags
}

func (m *alertResourceModel) applyAlert(ctx context.Context, al *client.Alert) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(al.ID)
	// An empty source is a pre-tile-alerts server; it only ever meant saved_search.
	m.Source = types.StringValue(cmp.Or(al.Source, alertSourceSavedSearch))
	// The server returns only the target that matches the source; the other
	// pair comes back absent and must be null in state, not "".
	m.SavedSearchID = emptyToNull(al.SavedSearchID)
	m.DashboardID = emptyToNull(al.DashboardID)
	m.TileID = emptyToNull(al.TileID)
	// chart_config is the authored source of truth, like dashboard_json: the
	// echoed config has server-applied defaults and its own key order, so
	// writing it back would either contradict the plan or never stop diffing.
	// Only the import path reaches the backfill, where state has no config yet.
	// The source gate matters because chart_config is Optional, not Computed: on
	// a saved_search or tile alert the planned value is null, and adopting a
	// config the server sent anyway would fail the apply as an inconsistent
	// result. (The API omits the key rather than sending null, so a non-empty
	// value here is a real config.)
	if al.Source == alertSourceInline && m.ChartConfig.IsNull() && len(al.ChartConfig) > 0 {
		m.ChartConfig = types.StringValue(string(al.ChartConfig))
	}
	m.GroupBy = types.StringPointerValue(al.GroupBy)
	// Responses carry both `channel` and `channels`. Mirror back only the field
	// the config used, leaving the other null — writing both would show a
	// permanent diff against a config that sets one of them.
	chans := al.Channels
	if len(chans) == 0 {
		chans = []client.AlertChannel{al.Channel}
	}
	if !m.Channel.IsNull() {
		c, d := alertChannelFromClient(chans[0])
		diags.Append(d...)
		obj, d := types.ObjectValueFrom(ctx, alertChannelAttrTypes, c)
		diags.Append(d...)
		m.Channel, m.Channels = obj, types.ListNull(alertChannelObjectType)
	} else {
		models := make([]alertChannelModel, 0, len(chans))
		for _, c := range chans {
			mc, d := alertChannelFromClient(c)
			diags.Append(d...)
			models = append(models, mc)
		}
		lst, d := types.ListValueFrom(ctx, alertChannelObjectType, models)
		diags.Append(d...)
		m.Channel, m.Channels = types.ObjectNull(alertChannelAttrTypes), lst
	}
	m.Threshold = types.Float64Value(al.Threshold)
	m.ThresholdType = types.StringValue(al.ThresholdType)
	// For range types reflect the server's threshold_max; for other types the
	// server ignores it, so leave the configured value in place to avoid a
	// spurious diff (KTD3).
	if isRangeThresholdType(al.ThresholdType) {
		if al.ThresholdMax != nil {
			m.ThresholdMax = types.Float64Value(*al.ThresholdMax)
		} else {
			m.ThresholdMax = types.Float64Null()
		}
	}
	m.Interval = types.StringValue(al.Interval)
	if al.NumConsecutiveWindows != nil {
		m.NumConsecutiveWindows = types.Int64Value(int64(*al.NumConsecutiveWindows))
	} else {
		m.NumConsecutiveWindows = types.Int64Null()
	}
	if al.RenotifyIntervalMinutes != nil {
		m.RenotifyIntervalMinutes = types.Int64Value(int64(*al.RenotifyIntervalMinutes))
	} else {
		m.RenotifyIntervalMinutes = types.Int64Null()
	}
	// The server forces the offset to 0 when scheduling by start-at (or when no
	// scheduling is set). Treat a *server-forced* 0 as "unset" (null) so it does
	// not show a spurious diff against a null config — but preserve a 0 the config
	// set explicitly, so an explicit `schedule_offset_minutes = 0` round-trips
	// instead of producing an "inconsistent result after apply". Preserving the
	// explicit 0 in the nil case too means correctness does not depend on whether
	// the server echoes a zero offset as literal 0 or omits it.
	configZero := known(m.ScheduleOffsetMinutes) && m.ScheduleOffsetMinutes.ValueInt64() == 0
	switch {
	case al.ScheduleOffsetMinutes != nil && *al.ScheduleOffsetMinutes != 0:
		m.ScheduleOffsetMinutes = types.Int64Value(int64(*al.ScheduleOffsetMinutes))
	case configZero:
		m.ScheduleOffsetMinutes = types.Int64Value(0) // explicit config 0, preserved across a nil or zero server echo
	default:
		m.ScheduleOffsetMinutes = types.Int64Null() // server-forced 0 (or no scheduling)
	}
	// Keep the authored timestamp when it denotes the same instant the server
	// returned, so a server canonicalization (e.g. adding milliseconds) does not
	// diverge from the known planned value and raise "inconsistent result after
	// apply".
	keepAuthoredStartAt := known(m.ScheduleStartAt) && al.ScheduleStartAt != nil &&
		rfc3339Equal(m.ScheduleStartAt.ValueString(), *al.ScheduleStartAt)
	if !keepAuthoredStartAt {
		m.ScheduleStartAt = types.StringPointerValue(al.ScheduleStartAt)
	}
	m.Name = types.StringPointerValue(al.Name)
	m.Message = types.StringPointerValue(al.Message)
	m.Note = types.StringPointerValue(al.Note)
	return diags
}

// applyTags stores the server's tags, minus the provider defaults the alert did
// not list itself.
func (m *alertResourceModel) applyTags(ctx context.Context, server *[]string, defaultTags []string) diag.Diagnostics {
	var diags diag.Diagnostics
	// Null tags mean "copy the parent's", so the copy stays out of state;
	// otherwise every unset alert would diff on its parent's tags.
	if m.Tags.IsNull() {
		m.TagsAll = types.SetNull(types.StringType)
		return diags
	}
	// 2.38.0+ always returns the key; older servers drop tags without an error.
	if server == nil {
		diags.AddAttributeError(path.Root("tags"), "Alert tags not supported",
			"the ClickStack server did not return alert tags; setting tags requires ClickStack API 2.38.0 or later")
		return diags
	}
	var own []string
	diags.Append(m.Tags.ElementsAs(ctx, &own, false)...)
	drop, d := tagsDropList(ctx, m.TagsAll, defaultTags)
	diags.Append(d...)
	m.Tags, d = stringSliceToList(withoutDefaultTags(*server, own, drop))
	diags.Append(d...)
	m.TagsAll, d = tagsSet(*server)
	diags.Append(d...)
	return diags
}

func alertChannelToClient(ctx context.Context, c alertChannelModel) (client.AlertChannel, diag.Diagnostics) {
	ch := client.AlertChannel{
		Type:           c.Type.ValueString(),
		WebhookID:      c.WebhookID.ValueString(),
		WebhookService: c.WebhookService.ValueString(),
		SlackChannelID: c.SlackChannelID.ValueString(),
		Severity:       c.Severity.ValueString(),
	}
	var diags diag.Diagnostics
	if known(c.EmailRecipients) {
		diags = c.EmailRecipients.ElementsAs(ctx, &ch.EmailRecipients, false)
	}
	return ch, diags
}

func alertChannelFromClient(c client.AlertChannel) (alertChannelModel, diag.Diagnostics) {
	m := alertChannelModel{
		Type:            types.StringValue(c.Type),
		WebhookID:       emptyToNull(c.WebhookID),
		WebhookService:  emptyToNull(c.WebhookService),
		SlackChannelID:  emptyToNull(c.SlackChannelID),
		Severity:        emptyToNull(c.Severity),
		EmailRecipients: types.ListNull(types.StringType),
	}
	var diags diag.Diagnostics
	if len(c.EmailRecipients) > 0 {
		m.EmailRecipients, diags = stringSliceToList(c.EmailRecipients)
	}
	return m, diags
}

// nullUnknown is satisfied by every basetypes value (types.String, types.Int64,
// types.Float64, ...).
type nullUnknown interface {
	IsNull() bool
	IsUnknown() bool
}

// known reports whether a value is neither null nor unknown, i.e. safe to read.
func known(v nullUnknown) bool { return !v.IsNull() && !v.IsUnknown() }

// validateLen adds an error when a set string value is empty or exceeds max.
func validateLen(diags *diag.Diagnostics, p path.Path, v types.String, max int) {
	if !known(v) {
		return
	}
	n := len(v.ValueString())
	if n < 1 || n > max {
		diags.AddAttributeError(p, "Invalid length",
			fmt.Sprintf("value must be between 1 and %d characters", max))
	}
}
