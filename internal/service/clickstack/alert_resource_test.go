package clickstack

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickstack/client"
)

// alertChannelAttrTypes is hand-maintained alongside alertChannelAttributes();
// this pins them together so adding a schema attribute without the matching
// attr.Type fails here rather than at runtime inside ObjectValueFrom.
func TestAlertChannelAttrTypesMatchSchema(t *testing.T) {
	t.Parallel()
	schemaAttrs := alertChannelAttributes()
	if len(schemaAttrs) != len(alertChannelAttrTypes) {
		t.Fatalf("schema has %d channel attributes, alertChannelAttrTypes has %d",
			len(schemaAttrs), len(alertChannelAttrTypes))
	}
	for name, a := range schemaAttrs {
		typ, ok := alertChannelAttrTypes[name]
		if !ok {
			t.Errorf("schema attribute %q missing from alertChannelAttrTypes", name)
			continue
		}
		if got := a.GetType(); got != typ {
			t.Errorf("attribute %q: schema type %s, alertChannelAttrTypes %s", name, got, typ)
		}
	}
}

func TestAlertResource_Metadata(t *testing.T) {
	t.Parallel()
	r := NewAlertResource()
	resp := &fwresource.MetadataResponse{}
	r.Metadata(context.Background(), fwresource.MetadataRequest{ProviderTypeName: "clickhouse"}, resp)
	if resp.TypeName != "clickhouse_clickstack_alert" {
		t.Errorf("expected clickhouse_clickstack_alert, got %q", resp.TypeName)
	}
}

func TestAlertResource_Schema(t *testing.T) {
	t.Parallel()
	r := NewAlertResource()
	resp := &fwresource.SchemaResponse{}
	r.Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %s", resp.Diagnostics)
	}
	for _, attr := range []string{"id", "team", "saved_search_id", "channel", "channels", "threshold", "threshold_type", "interval"} {
		if _, ok := resp.Schema.Attributes[attr]; !ok {
			t.Errorf("expected attribute %q", attr)
		}
	}
	// channel is superseded by channels but still accepted, so it must be
	// Optional (not Required) and carry a deprecation notice.
	ch, ok := resp.Schema.Attributes["channel"].(rschema.SingleNestedAttribute)
	if !ok || ch.IsRequired() || ch.GetDeprecationMessage() == "" {
		t.Error("channel must be an Optional, deprecated single-nested attribute")
	}

	// group_by is kept-on-omit and cannot be cleared via the API, so it is
	// Optional+Computed (sticky).
	if a, ok := resp.Schema.Attributes["group_by"]; !ok || !a.IsComputed() {
		t.Error("group_by must be Optional+Computed (server keeps it on omit)")
	}
	// The mutually-exclusive schedule fields must NOT be sticky/Computed, or a
	// mode switch would resend a stale value; the client clears them explicitly.
	for _, attr := range []string{"schedule_offset_minutes", "schedule_start_at"} {
		if a, ok := resp.Schema.Attributes[attr]; !ok || a.IsComputed() {
			t.Errorf("%q must be Optional (not Computed) so mode switches clear it", attr)
		}
	}
	for _, attr := range []string{"source", "dashboard_id", "tile_id", "chart_config"} {
		if _, ok := resp.Schema.Attributes[attr]; !ok {
			t.Errorf("expected attribute %q", attr)
		}
	}
	// chart_config is the authored source of truth: Computed would let a server
	// echo overwrite it and diff forever.
	if a, ok := resp.Schema.Attributes["chart_config"]; !ok || !a.IsOptional() || a.IsComputed() {
		t.Error("chart_config must be Optional and not Computed")
	}
	// Tile alerts have no saved search, so saved_search_id can no longer be Required.
	if a := resp.Schema.Attributes["saved_search_id"]; a != nil && a.IsRequired() {
		t.Error("saved_search_id must be Optional now that tile alerts exist")
	}
	// source is Optional+Computed so the saved_search default applies at plan time
	// and existing configs that never set it see no diff.
	if a := resp.Schema.Attributes["source"]; a != nil && (!a.IsOptional() || !a.IsComputed()) {
		t.Error("source must be Optional+Computed so the default applies")
	}
	// The default has to be saved_search: it is what an existing config that never
	// mentioned source resolves to, so anything else would plan a change on upgrade.
	if sa, ok := resp.Schema.Attributes["source"].(rschema.StringAttribute); !ok || sa.Default == nil {
		t.Error("source must have a default")
	} else {
		dresp := &defaults.StringResponse{}
		sa.Default.DefaultString(context.Background(), defaults.StringRequest{}, dresp)
		if dresp.PlanValue.ValueString() != alertSourceSavedSearch {
			t.Errorf("source default = %q, want %q", dresp.PlanValue.ValueString(), alertSourceSavedSearch)
		}
	}
}

// webhookChannel builds a valid webhook channel block.
func webhookChannel(webhookID string) alertChannelModel {
	return alertChannelModel{Type: types.StringValue("webhook"), WebhookID: types.StringValue(webhookID)}
}

// emailChannel builds an email channel block.
func emailChannel(recipients ...string) alertChannelModel {
	elems := make([]attr.Value, 0, len(recipients))
	for _, r := range recipients {
		elems = append(elems, types.StringValue(r))
	}
	return alertChannelModel{Type: types.StringValue("email"), EmailRecipients: types.ListValueMust(types.StringType, elems)}
}

// The channel attributes are framework types so they can hold a wholly-unknown
// value, so tests build and read them through these helpers. They panic rather
// than take a *testing.T: the only way the conversions below can fail is a
// static mismatch between alertChannelModel and alertChannelAttrTypes, which is
// a bug in the test itself, not something a case can legitimately produce.

// withNullList turns a zero-value email_recipients (unset in a test literal)
// into a typed null, which the framework requires.
func withNullList(c alertChannelModel) alertChannelModel {
	if c.EmailRecipients.ElementType(context.Background()) == nil {
		c.EmailRecipients = types.ListNull(types.StringType)
	}
	return c
}

func chanObj(c alertChannelModel) types.Object {
	o, d := types.ObjectValueFrom(context.Background(), alertChannelAttrTypes, withNullList(c))
	if d.HasError() {
		panic(fmt.Sprintf("build channel object: %s", d))
	}
	return o
}

func chanList(cs ...alertChannelModel) types.List {
	norm := make([]alertChannelModel, 0, len(cs))
	for _, c := range cs {
		norm = append(norm, withNullList(c))
	}
	l, d := types.ListValueFrom(context.Background(), alertChannelObjectType, norm)
	if d.HasError() {
		panic(fmt.Sprintf("build channels list: %s", d))
	}
	return l
}

func nullChan() types.Object   { return types.ObjectNull(alertChannelAttrTypes) }
func nullChanList() types.List { return types.ListNull(alertChannelObjectType) }

// readChan decodes the deprecated single channel for assertions.
func readChan(t *testing.T, o types.Object) alertChannelModel {
	t.Helper()
	c, ok, d := asChannel(context.Background(), o)
	if d.HasError() || !ok || c == nil {
		t.Fatalf("decode channel (ok=%v): %s", ok, d)
	}
	return *c
}

// readChanList decodes the channels list for assertions.
func readChanList(t *testing.T, l types.List) []alertChannelModel {
	t.Helper()
	cs, ok, d := asChannels(context.Background(), l)
	if d.HasError() || !ok {
		t.Fatalf("decode channels (ok=%v): %s", ok, d)
	}
	return cs
}

// mkAlert builds a valid saved-search alert model; mods tweaks it per case.
func mkAlert(mods func(*alertResourceModel)) alertResourceModel {
	m := alertResourceModel{
		Source:                  types.StringValue(alertSourceSavedSearch),
		SavedSearchID:           types.StringValue("ss1"),
		DashboardID:             types.StringNull(),
		TileID:                  types.StringNull(),
		ChartConfig:             types.StringNull(),
		GroupBy:                 types.StringNull(),
		Channel:                 chanObj(webhookChannel("wh1")),
		Channels:                nullChanList(),
		Threshold:               types.Float64Value(100),
		ThresholdType:           types.StringValue(thresholdTypeAbove),
		ThresholdMax:            types.Float64Null(),
		Interval:                types.StringValue("5m"),
		NumConsecutiveWindows:   types.Int64Null(),
		RenotifyIntervalMinutes: types.Int64Null(),
		ScheduleOffsetMinutes:   types.Int64Null(),
		ScheduleStartAt:         types.StringNull(),
		Name:                    types.StringNull(),
		Message:                 types.StringNull(),
		Note:                    types.StringNull(),
		Tags:                    types.ListNull(types.StringType),
		TagsAll:                 types.SetNull(types.StringType),
	}
	if mods != nil {
		mods(&m)
	}
	return m
}

// asTile turns the mkAlert saved-search model into a valid tile alert.
func asTile(m *alertResourceModel) {
	m.Source = types.StringValue(alertSourceTile)
	m.SavedSearchID = types.StringNull()
	m.DashboardID = types.StringValue("d1")
	m.TileID = types.StringValue("t1")
}

// inlineChartConfig is a minimal builder config the API would accept.
const inlineChartConfig = `{"displayType":"line","sourceId":"s1","select":[{"aggFn":"count"}]}`

// asInline turns the mkAlert saved-search model into a valid inline alert.
func asInline(m *alertResourceModel) {
	m.Source = types.StringValue(alertSourceInline)
	m.SavedSearchID = types.StringNull()
	m.ChartConfig = types.StringValue(inlineChartConfig)
}

func TestAlertResource_SourceRequiresReplace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// A non-null tftypes value stands in for "the resource exists" in both Plan
	// and State, so the modifier does not short-circuit as create or destroy.
	exists := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})

	cases := []struct {
		name  string
		state types.String
		plan  types.String
		want  bool
	}{
		{"legacy null state to default is an upgrade, not a change", types.StringNull(), types.StringValue(alertSourceSavedSearch), false},
		{"unchanged source", types.StringValue(alertSourceSavedSearch), types.StringValue(alertSourceSavedSearch), false},
		{"saved_search to tile replaces", types.StringValue(alertSourceSavedSearch), types.StringValue(alertSourceTile), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := planmodifier.StringRequest{
				Path:       path.Root("source"),
				StateValue: tc.state,
				PlanValue:  tc.plan,
				State:      tfsdk.State{Raw: exists},
				Plan:       tfsdk.Plan{Raw: exists},
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			sourceRequiresReplace().PlanModifyString(ctx, req, resp)
			if resp.RequiresReplace != tc.want {
				t.Errorf("RequiresReplace=%v, want %v", resp.RequiresReplace, tc.want)
			}
		})
	}
}

// TestAlertResource_TargetRequiresReplace drives the target ids through the
// real schema, because the two differ on the unknown case. An unknown tile_id
// must not replace: tile_ids goes unknown whenever the dashboard body is
// unknown at plan, and replacing on that would destroy every tile alert on the
// dashboard. An unknown dashboard_id must replace: dashboard id only goes
// unknown when the dashboard is being replaced, and the server deletes its tile
// alerts with it, so an in-place update would 404 and fail the apply.
func TestAlertResource_TargetRequiresReplace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	exists := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})
	schema := alertSchema(t)

	cases := []struct {
		name     string
		attrName string
		state    types.String
		plan     types.String
		want     bool
	}{
		{"different known tile_id replaces", tileIDAttr, types.StringValue("t1"), types.StringValue("t2"), true},
		{"same tile_id does not replace", tileIDAttr, types.StringValue("t1"), types.StringValue("t1"), false},
		{"unknown tile_id does not replace", tileIDAttr, types.StringValue("t1"), types.StringUnknown(), false},
		{"different known dashboard_id replaces", dashboardIDAttr, types.StringValue("d1"), types.StringValue("d2"), true},
		{"same dashboard_id does not replace", dashboardIDAttr, types.StringValue("d1"), types.StringValue("d1"), false},
		{"unknown dashboard_id replaces", dashboardIDAttr, types.StringValue("d1"), types.StringUnknown(), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			attr, ok := schema.Attributes[tc.attrName].(rschema.StringAttribute)
			if !ok {
				t.Fatalf("%s is not a StringAttribute", tc.attrName)
			}
			if len(attr.PlanModifiers) != 1 {
				t.Fatalf("%s has %d plan modifiers, want 1", tc.attrName, len(attr.PlanModifiers))
			}
			req := planmodifier.StringRequest{
				Path:       path.Root(tc.attrName),
				StateValue: tc.state,
				PlanValue:  tc.plan,
				State:      tfsdk.State{Raw: exists},
				Plan:       tfsdk.Plan{Raw: exists},
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			attr.PlanModifiers[0].PlanModifyString(ctx, req, resp)
			if resp.RequiresReplace != tc.want {
				t.Errorf("RequiresReplace=%v, want %v", resp.RequiresReplace, tc.want)
			}
		})
	}
}

func TestAlertResource_Validate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		mod     func(*alertResourceModel)
		wantErr bool
	}{
		{"valid saved-search alert", nil, false},
		{"invalid threshold_type", func(m *alertResourceModel) { m.ThresholdType = types.StringValue("bogus") }, true},
		{"invalid interval", func(m *alertResourceModel) { m.Interval = types.StringValue("2m") }, true},
		{
			"between without threshold_max",
			func(m *alertResourceModel) { m.ThresholdType = types.StringValue(thresholdTypeBetween) },
			true,
		},
		{
			"between with threshold_max < threshold",
			func(m *alertResourceModel) {
				m.ThresholdType = types.StringValue(thresholdTypeBetween)
				m.ThresholdMax = types.Float64Value(50)
			},
			true,
		},
		{
			"between with valid threshold_max",
			func(m *alertResourceModel) {
				m.ThresholdType = types.StringValue(thresholdTypeBetween)
				m.ThresholdMax = types.Float64Value(200)
			},
			false,
		},
		{
			"above with threshold_max set is accepted",
			func(m *alertResourceModel) { m.ThresholdMax = types.Float64Value(200) },
			false,
		},
		{
			"start_at and non-zero offset conflict",
			func(m *alertResourceModel) {
				m.ScheduleStartAt = types.StringValue("2026-01-01T00:00:00Z")
				m.ScheduleOffsetMinutes = types.Int64Value(5)
			},
			true,
		},
		{
			"start_at with zero offset is fine",
			func(m *alertResourceModel) {
				m.ScheduleStartAt = types.StringValue("2026-01-01T00:00:00Z")
				m.ScheduleOffsetMinutes = types.Int64Value(0)
			},
			false,
		},
		{
			"offset >= interval",
			func(m *alertResourceModel) { m.ScheduleOffsetMinutes = types.Int64Value(10) }, // interval 5m
			true,
		},
		{
			"offset < interval",
			func(m *alertResourceModel) {
				m.Interval = types.StringValue("1h")
				m.ScheduleOffsetMinutes = types.Int64Value(10)
			},
			false,
		},
		{
			"offset out of range",
			func(m *alertResourceModel) {
				m.Interval = types.StringValue("1d")
				m.ScheduleOffsetMinutes = types.Int64Value(2000)
			},
			true,
		},
		{
			"num_consecutive_windows below 1",
			func(m *alertResourceModel) { m.NumConsecutiveWindows = types.Int64Value(0) },
			true,
		},
		{
			"renotify_interval_minutes below 1",
			func(m *alertResourceModel) { m.RenotifyIntervalMinutes = types.Int64Value(0) },
			true,
		},
		{
			"renotify_interval_minutes set",
			func(m *alertResourceModel) { m.RenotifyIntervalMinutes = types.Int64Value(60) },
			false,
		},
		{
			"channel webhook without webhook_id",
			func(m *alertResourceModel) {
				m.Channel = chanObj(alertChannelModel{Type: types.StringValue("webhook"), WebhookID: types.StringNull()})
			},
			true,
		},
		{
			"invalid channel type",
			func(m *alertResourceModel) {
				m.Channel = chanObj(alertChannelModel{Type: types.StringValue("sms"), WebhookID: types.StringValue("wh1")})
			},
			true,
		},
		{
			"email channel",
			func(m *alertResourceModel) { m.Channel = chanObj(emailChannel("a@example.com")) },
			false,
		},
		{
			"email channel without recipients",
			func(m *alertResourceModel) { m.Channel = chanObj(emailChannel()) },
			true,
		},
		{
			"email channel with webhook_id",
			func(m *alertResourceModel) {
				c := emailChannel("a@example.com")
				c.WebhookID = types.StringValue("wh1")
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"webhook channel with email_recipients",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.EmailRecipients = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a@example.com")})
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"slack_api without slack_channel_id",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.WebhookService = types.StringValue(client.WebhookServiceSlackAPI)
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"slack_api with slack_channel_id",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.WebhookService = types.StringValue(client.WebhookServiceSlackAPI)
				c.SlackChannelID = types.StringValue("C123")
				m.Channel = chanObj(c)
			},
			false,
		},
		{
			// The server derives the service, so an unset one cannot be checked.
			"slack_channel_id without webhook_service",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.SlackChannelID = types.StringValue("C123")
				m.Channel = chanObj(c)
			},
			false,
		},
		{
			"pagerduty_api without severity",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.WebhookService = types.StringValue(client.WebhookServicePagerDutyAPI)
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"pagerduty_api with invalid severity",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.WebhookService = types.StringValue(client.WebhookServicePagerDutyAPI)
				c.Severity = types.StringValue("urgent")
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"pagerduty_api with severity",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.WebhookService = types.StringValue(client.WebhookServicePagerDutyAPI)
				c.Severity = types.StringValue("critical")
				m.Channel = chanObj(c)
			},
			false,
		},
		{
			"empty slack_channel_id",
			func(m *alertResourceModel) {
				c := webhookChannel("wh1")
				c.SlackChannelID = types.StringValue("")
				m.Channel = chanObj(c)
			},
			true,
		},
		{
			"same webhook and slack channel twice",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				a := webhookChannel("wh1")
				a.SlackChannelID = types.StringValue("C1")
				m.Channels = chanList(a, a)
			},
			true,
		},
		{
			"same email recipients twice",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(emailChannel("a@example.com"), emailChannel("a@example.com"))
			},
			true,
		},
		{
			"different email recipients",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(emailChannel("a@example.com"), emailChannel("b@example.com"))
			},
			false,
		},
		{
			"unknown email recipient is not a duplicate",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				unknown := alertChannelModel{
					Type:            types.StringValue("email"),
					EmailRecipients: types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()}),
				}
				m.Channels = chanList(unknown, unknown)
			},
			false,
		},
		{
			// One Slack API webhook posting to two channels is the point of the feature.
			"same webhook, different slack channels",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				a, b := webhookChannel("wh1"), webhookChannel("wh1")
				a.SlackChannelID, b.SlackChannelID = types.StringValue("C1"), types.StringValue("C2")
				m.Channels = chanList(a, b)
			},
			false,
		},
		{
			"neither channel nor channels",
			func(m *alertResourceModel) { m.Channel = nullChan() },
			true,
		},
		{
			"both channel and channels",
			func(m *alertResourceModel) { m.Channels = chanList(webhookChannel("wh2")) },
			true,
		},
		{
			"channels only, several targets",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(webhookChannel("wh1"), webhookChannel("wh2"))
			},
			false,
		},
		{
			"empty channels list",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList()
			},
			true,
		},
		{
			"channels over the limit",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				over := make([]alertChannelModel, 0, client.MaxAlertChannels+1)
				for i := range client.MaxAlertChannels + 1 {
					over = append(over, webhookChannel(fmt.Sprintf("wh%d", i)))
				}
				m.Channels = chanList(over...)
			},
			true,
		},
		{
			// Regression: two channels referencing webhooks created in the same
			// apply both have an unknown webhook_id. They must not read as
			// duplicates of each other.
			"channels with unknown webhook_ids are not duplicates",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(
					alertChannelModel{Type: types.StringValue("webhook"), WebhookID: types.StringUnknown()},
					alertChannelModel{Type: types.StringValue("webhook"), WebhookID: types.StringUnknown()},
				)
			},
			false,
		},
		{
			"duplicate channels",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(webhookChannel("wh1"), webhookChannel("wh1"))
			},
			true,
		},
		{
			"channels entry without webhook_id",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = chanList(alertChannelModel{Type: types.StringValue("webhook"), WebhookID: types.StringNull()})
			},
			true,
		},
		{
			// Regression: a channels value taken from a module output or data
			// source is unknown as a whole until Terraform resolves it. It must
			// not fail Config.Get with a "always an error in the provider"
			// diagnostic, and no channel rule can be evaluated against it.
			"wholly unknown channels list",
			func(m *alertResourceModel) {
				m.Channel = nullChan()
				m.Channels = types.ListUnknown(alertChannelObjectType)
			},
			false,
		},
		{
			"wholly unknown deprecated channel",
			func(m *alertResourceModel) {
				m.Channel = types.ObjectUnknown(alertChannelAttrTypes)
				m.Channels = nullChanList()
			},
			false,
		},
		{
			// An attribute set to an unresolved reference is still set, so the
			// exactly-one-of rule must fire even though neither value can be read.
			"both set, channels wholly unknown",
			func(m *alertResourceModel) {
				m.Channels = types.ListUnknown(alertChannelObjectType)
			},
			true,
		},
		{
			"both set, channel wholly unknown",
			func(m *alertResourceModel) {
				m.Channel = types.ObjectUnknown(alertChannelAttrTypes)
				m.Channels = chanList(webhookChannel("wh1"))
			},
			true,
		},
		{
			"name too long",
			func(m *alertResourceModel) { m.Name = types.StringValue(string(make([]byte, 513))) },
			true,
		},
		{"null source is treated as saved_search", func(m *alertResourceModel) { m.Source = types.StringNull() }, false},
		{"unknown source skips the shape rules", func(m *alertResourceModel) { m.Source = types.StringUnknown() }, false},
		{"invalid source", func(m *alertResourceModel) { m.Source = types.StringValue("promql") }, true},
		{"saved_search without saved_search_id", func(m *alertResourceModel) { m.SavedSearchID = types.StringNull() }, true},
		{"saved_search with empty saved_search_id", func(m *alertResourceModel) { m.SavedSearchID = types.StringValue("") }, true},
		{"saved_search with dashboard_id", func(m *alertResourceModel) { m.DashboardID = types.StringValue("d1") }, true},
		{"saved_search with tile_id", func(m *alertResourceModel) { m.TileID = types.StringValue("t1") }, true},
		{"valid tile alert", asTile, false},
		{
			"tile with unknown dashboard_id is accepted at plan time",
			func(m *alertResourceModel) { asTile(m); m.DashboardID = types.StringUnknown() },
			false,
		},
		{"tile without dashboard_id", func(m *alertResourceModel) { asTile(m); m.DashboardID = types.StringNull() }, true},
		{"tile with empty dashboard_id", func(m *alertResourceModel) { asTile(m); m.DashboardID = types.StringValue("") }, true},
		{"tile without tile_id", func(m *alertResourceModel) { asTile(m); m.TileID = types.StringNull() }, true},
		{"tile with empty tile_id", func(m *alertResourceModel) { asTile(m); m.TileID = types.StringValue("") }, true},
		{"tile with saved_search_id", func(m *alertResourceModel) { asTile(m); m.SavedSearchID = types.StringValue("ss1") }, true},
		{"tile with group_by", func(m *alertResourceModel) { asTile(m); m.GroupBy = types.StringValue("svc") }, true},
		{"saved_search with chart_config", func(m *alertResourceModel) { m.ChartConfig = types.StringValue(inlineChartConfig) }, true},
		{"tile with chart_config", func(m *alertResourceModel) { asTile(m); m.ChartConfig = types.StringValue(inlineChartConfig) }, true},
		{"valid inline alert", asInline, false},
		{"inline without chart_config", func(m *alertResourceModel) { asInline(m); m.ChartConfig = types.StringNull() }, true},
		{"inline with malformed chart_config", func(m *alertResourceModel) { asInline(m); m.ChartConfig = types.StringValue("{nope") }, true},
		{"inline with non-object chart_config", func(m *alertResourceModel) { asInline(m); m.ChartConfig = types.StringValue(`["line"]`) }, true},
		{"inline with null chart_config document", func(m *alertResourceModel) { asInline(m); m.ChartConfig = types.StringValue("null") }, true},
		{"inline with promql chart_config", func(m *alertResourceModel) {
			asInline(m)
			m.ChartConfig = types.StringValue(`{"configType":"promql","displayType":"line","sourceId":"s1","expressions":[{"expression":"up"}]}`)
		}, true},
		{"inline with sql chart_config", func(m *alertResourceModel) {
			asInline(m)
			m.ChartConfig = types.StringValue(`{"configType":"sql","displayType":"line","connectionId":"c1","sqlTemplate":"SELECT 1"}`)
		}, false},
		{
			// A config built from another resource's attributes is unknown until
			// Terraform resolves it, so no syntax rule can run against it.
			"inline with unknown chart_config",
			func(m *alertResourceModel) { asInline(m); m.ChartConfig = types.StringUnknown() },
			false,
		},
		{"inline with saved_search_id", func(m *alertResourceModel) { asInline(m); m.SavedSearchID = types.StringValue("ss1") }, true},
		{"inline with dashboard_id", func(m *alertResourceModel) { asInline(m); m.DashboardID = types.StringValue("d1") }, true},
		{"inline with tile_id", func(m *alertResourceModel) { asInline(m); m.TileID = types.StringValue("t1") }, true},
		{"inline with group_by", func(m *alertResourceModel) { asInline(m); m.GroupBy = types.StringValue("svc") }, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := mkAlert(tc.mod)
			diags := m.validate(context.Background())
			if diags.HasError() != tc.wantErr {
				t.Fatalf("HasError()=%v, want %v: %s", diags.HasError(), tc.wantErr, diags)
			}
		})
	}
}

func TestAlertResource_ToClient(t *testing.T) {
	t.Parallel()

	t.Run("non-range omits threshold_max, forces channel", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) { m.ThresholdMax = types.Float64Value(999) })
		al, _ := m.toClient(context.Background())
		if al.ThresholdMax != nil {
			t.Errorf("expected threshold_max omitted for non-range type, got %v", *al.ThresholdMax)
		}
		if al.Channel.Type != "webhook" || al.Channel.WebhookID != "wh1" {
			t.Errorf("unexpected channel: %+v", al.Channel)
		}
		if al.SavedSearchID != "ss1" {
			t.Errorf("expected savedSearchId ss1, got %q", al.SavedSearchID)
		}
	})

	t.Run("range sends threshold_max", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) {
			m.ThresholdType = types.StringValue(thresholdTypeBetween)
			m.ThresholdMax = types.Float64Value(200)
		})
		al, _ := m.toClient(context.Background())
		if al.ThresholdMax == nil || *al.ThresholdMax != 200 {
			t.Errorf("expected threshold_max 200, got %v", al.ThresholdMax)
		}
	})

	t.Run("optional pointers omitted when null", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(nil)
		al, _ := m.toClient(context.Background())
		if al.GroupBy != nil || al.Name != nil || al.ScheduleStartAt != nil || al.NumConsecutiveWindows != nil ||
			al.RenotifyIntervalMinutes != nil {
			t.Errorf("expected nil optional pointers, got groupBy=%v name=%v startAt=%v ncw=%v renotify=%v",
				al.GroupBy, al.Name, al.ScheduleStartAt, al.NumConsecutiveWindows, al.RenotifyIntervalMinutes)
		}
	})

	t.Run("renotify_interval_minutes is sent when set", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) { m.RenotifyIntervalMinutes = types.Int64Value(60) })
		al, _ := m.toClient(context.Background())
		if al.RenotifyIntervalMinutes == nil || *al.RenotifyIntervalMinutes != 60 {
			t.Errorf("expected renotifyIntervalMinutes 60, got %v", al.RenotifyIntervalMinutes)
		}
	})

	t.Run("tile alert sends dashboard and tile ids, no saved search", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(asTile)
		al, _ := m.toClient(context.Background())
		if al.Source != client.AlertSourceTile || al.DashboardID != "d1" || al.TileID != "t1" {
			t.Errorf("tile fields not sent: %+v", al)
		}
		if al.SavedSearchID != "" {
			t.Errorf("expected empty savedSearchId for a tile alert, got %q", al.SavedSearchID)
		}
	})

	t.Run("null source sends saved_search", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) { m.Source = types.StringNull() })
		al, _ := m.toClient(context.Background())
		if al.Source != client.AlertSourceSavedSearch || al.SavedSearchID != "ss1" {
			t.Errorf("null source must mean saved_search: %+v", al)
		}
	})
	t.Run("inline alert sends the chart config, no target ids", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(asInline)
		al, _ := m.toClient(context.Background())
		if al.Source != client.AlertSourceInline || string(al.ChartConfig) != inlineChartConfig {
			t.Errorf("inline fields not sent: %+v", al)
		}
		if al.SavedSearchID != "" || al.DashboardID != "" || al.TileID != "" {
			t.Errorf("expected no target ids on an inline alert: %+v", al)
		}
	})

	t.Run("chart config is not sent for other sources", func(t *testing.T) {
		t.Parallel()
		// Only reachable off the plan path: ValidateConfig rejects the pairing.
		// The API would 400 on it, so the client must drop it rather than relay it.
		m := mkAlert(func(m *alertResourceModel) { m.ChartConfig = types.StringValue(inlineChartConfig) })
		al, _ := m.toClient(context.Background())
		if al.ChartConfig != nil {
			t.Errorf("expected no chartConfig for a saved_search alert, got %s", al.ChartConfig)
		}
	})
}

func TestAlertResource_ApplyAlert(t *testing.T) {
	t.Parallel()

	t.Run("range reflects threshold_max and maps pointers", func(t *testing.T) {
		t.Parallel()
		max, ncw, off, renotify := 200.0, 3, 7, 60
		gb, name := "svc", "n"
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{
			ID: "al1", SavedSearchID: "ss1",
			Channel:  client.AlertChannel{Type: "webhook", WebhookID: "wh1"},
			Interval: "1h", Threshold: 100, ThresholdType: thresholdTypeBetween, ThresholdMax: &max,
			GroupBy: &gb, Name: &name, NumConsecutiveWindows: &ncw, ScheduleOffsetMinutes: &off,
			RenotifyIntervalMinutes: &renotify,
		})
		if m.ThresholdMax.ValueFloat64() != 200 {
			t.Errorf("threshold_max = %v, want 200", m.ThresholdMax.ValueFloat64())
		}
		// The model had neither channel nor channels set (as on import), so the
		// response lands in channels.
		cs := readChanList(t, m.Channels)
		if m.GroupBy.ValueString() != "svc" || len(cs) != 1 || cs[0].WebhookID.ValueString() != "wh1" {
			t.Errorf("group_by/webhook_id not mapped: %+v", m)
		}
		if m.NumConsecutiveWindows.ValueInt64() != 3 || m.ScheduleOffsetMinutes.ValueInt64() != 7 ||
			m.RenotifyIntervalMinutes.ValueInt64() != 60 {
			t.Errorf("numeric pointers not mapped: %+v", m)
		}
	})

	t.Run("non-range preserves configured threshold_max", func(t *testing.T) {
		t.Parallel()
		m := alertResourceModel{ThresholdMax: types.Float64Value(999)}
		m.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}})
		if m.ThresholdMax.ValueFloat64() != 999 {
			t.Errorf("non-range threshold_max should be left as configured, got %v", m.ThresholdMax.ValueFloat64())
		}
	})

	t.Run("zero offset from server maps to null", func(t *testing.T) {
		t.Parallel()
		zero := 0
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleOffsetMinutes: &zero})
		if !m.ScheduleOffsetMinutes.IsNull() {
			t.Errorf("server offset 0 must map to null, got %v", m.ScheduleOffsetMinutes.ValueInt64())
		}
	})

	t.Run("nil optionals map to null", func(t *testing.T) {
		t.Parallel()
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}})
		if !m.GroupBy.IsNull() || !m.Name.IsNull() || !m.ScheduleStartAt.IsNull() || !m.NumConsecutiveWindows.IsNull() ||
			!m.RenotifyIntervalMinutes.IsNull() {
			t.Errorf("nil server optionals must map to null: %+v", m)
		}
	})

	t.Run("tile response maps ids and nulls saved_search_id", func(t *testing.T) {
		t.Parallel()
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{
			ID: "al2", Source: client.AlertSourceTile, DashboardID: "d1", TileID: "t1",
			ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"},
		})
		if m.Source.ValueString() != alertSourceTile || m.DashboardID.ValueString() != "d1" || m.TileID.ValueString() != "t1" {
			t.Errorf("tile fields not mapped: %+v", m)
		}
		if !m.SavedSearchID.IsNull() {
			t.Errorf("saved_search_id must be null for a tile alert, got %q", m.SavedSearchID.ValueString())
		}
	})

	t.Run("saved-search response nulls dashboard_id and tile_id", func(t *testing.T) {
		t.Parallel()
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{
			ID: "al1", Source: client.AlertSourceSavedSearch, SavedSearchID: "ss1",
			ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"},
		})
		if m.Source.ValueString() != alertSourceSavedSearch || m.SavedSearchID.ValueString() != "ss1" {
			t.Errorf("saved-search fields not mapped: %+v", m)
		}
		if !m.DashboardID.IsNull() || !m.TileID.IsNull() {
			t.Errorf("dashboard_id/tile_id must be null for a saved-search alert: %+v", m)
		}
	})

	t.Run("empty source from server maps to saved_search", func(t *testing.T) {
		t.Parallel()
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}})
		if m.Source.ValueString() != alertSourceSavedSearch {
			t.Errorf("empty source must map to saved_search, got %q", m.Source.ValueString())
		}
	})
}

// TestAlertResource_ToClient_ScheduleModes guards the mutual-exclusivity fix:
// when schedule_start_at is set, toClient must NOT also emit schedule_offset_minutes
// (which the API rejects and which a sticky plan value would otherwise leak).
func TestAlertResource_ToClient_ScheduleModes(t *testing.T) {
	t.Parallel()

	t.Run("offset mode sends offset, no start_at", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) { m.ScheduleOffsetMinutes = types.Int64Value(5) })
		al, _ := m.toClient(context.Background())
		if al.ScheduleOffsetMinutes == nil || *al.ScheduleOffsetMinutes != 5 {
			t.Errorf("expected offset 5, got %v", al.ScheduleOffsetMinutes)
		}
		if al.ScheduleStartAt != nil {
			t.Errorf("expected start_at nil (sent as null), got %q", *al.ScheduleStartAt)
		}
	})

	t.Run("start_at mode omits offset even when a stale offset is present", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) {
			m.ScheduleStartAt = types.StringValue("2026-01-01T00:00:00Z")
			m.ScheduleOffsetMinutes = types.Int64Value(5) // simulates a leftover value
		})
		al, _ := m.toClient(context.Background())
		if al.ScheduleOffsetMinutes != nil {
			t.Errorf("offset must be omitted when schedule_start_at is set, got %v", *al.ScheduleOffsetMinutes)
		}
		if al.ScheduleStartAt == nil || *al.ScheduleStartAt != "2026-01-01T00:00:00Z" {
			t.Errorf("expected start_at sent, got %v", al.ScheduleStartAt)
		}
	})
}

func TestAlertResource_ApplyAlert_OffsetZero(t *testing.T) {
	t.Parallel()

	// Explicit config offset 0 must round-trip (not be nulled) — otherwise apply
	// reports "inconsistent result after apply".
	explicit := alertResourceModel{ScheduleOffsetMinutes: types.Int64Value(0)}
	zero := 0
	explicit.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleOffsetMinutes: &zero})
	if explicit.ScheduleOffsetMinutes.IsNull() || explicit.ScheduleOffsetMinutes.ValueInt64() != 0 {
		t.Errorf("explicit offset 0 must be preserved, got %v", explicit.ScheduleOffsetMinutes)
	}

	// A server-forced 0 with no configured offset stays null (no spurious diff).
	forced := alertResourceModel{ScheduleOffsetMinutes: types.Int64Null()}
	forced.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleOffsetMinutes: &zero})
	if !forced.ScheduleOffsetMinutes.IsNull() {
		t.Errorf("server-forced 0 with null config must stay null, got %v", forced.ScheduleOffsetMinutes.ValueInt64())
	}

	// Explicit config 0 must round-trip even if the server OMITS the offset field
	// (returns nil) — so correctness does not depend on the server echoing 0.
	omitted := alertResourceModel{ScheduleOffsetMinutes: types.Int64Value(0)}
	omitted.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleOffsetMinutes: nil})
	if omitted.ScheduleOffsetMinutes.IsNull() || omitted.ScheduleOffsetMinutes.ValueInt64() != 0 {
		t.Errorf("explicit config 0 must be preserved when server omits offset, got %v", omitted.ScheduleOffsetMinutes)
	}
}

func alertSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &fwresource.SchemaResponse{}
	(&alertResource{}).Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema: %s", resp.Diagnostics)
	}
	return resp.Schema
}

func TestAlertResource_CRUD(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sch := alertSchema(t)

	t.Run("create maps server id into state", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al1","source":"saved_search","savedSearchId":"ss1","interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		plan := tfsdk.Plan{Schema: sch}
		if d := plan.Set(ctx, mkAlert(nil)); d.HasError() {
			t.Fatalf("plan.Set: %s", d)
		}
		resp := &fwresource.CreateResponse{State: tfsdk.State{Schema: sch}}
		r.Create(ctx, fwresource.CreateRequest{Plan: plan}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Create: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.ID.ValueString() != "al1" {
			t.Errorf("id=%q, want al1", got.ID.ValueString())
		}
	})

	t.Run("create inline alert maps the chart config into state", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al6","source":"inline","chartConfig":`+inlineChartConfig+
				`,"interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		plan := tfsdk.Plan{Schema: sch}
		if d := plan.Set(ctx, mkAlert(asInline)); d.HasError() {
			t.Fatalf("plan.Set: %s", d)
		}
		resp := &fwresource.CreateResponse{State: tfsdk.State{Schema: sch}}
		r.Create(ctx, fwresource.CreateRequest{Plan: plan}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Create: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.ID.ValueString() != "al6" || got.Source.ValueString() != alertSourceInline ||
			got.ChartConfig.ValueString() != inlineChartConfig || !got.SavedSearchID.IsNull() {
			t.Errorf("inline alert state = %+v", got)
		}
	})

	t.Run("create tile alert maps ids into state", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al2","source":"tile","dashboardId":"d1","tileId":"t1","interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		plan := tfsdk.Plan{Schema: sch}
		if d := plan.Set(ctx, mkAlert(asTile)); d.HasError() {
			t.Fatalf("plan.Set: %s", d)
		}
		resp := &fwresource.CreateResponse{State: tfsdk.State{Schema: sch}}
		r.Create(ctx, fwresource.CreateRequest{Plan: plan}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Create: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.ID.ValueString() != "al2" || got.Source.ValueString() != alertSourceTile ||
			got.DashboardID.ValueString() != "d1" || got.TileID.ValueString() != "t1" || !got.SavedSearchID.IsNull() {
			t.Errorf("tile alert state = %+v", got)
		}
	})

	t.Run("read rejects an alert source the provider does not model", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al3","source":"promql","interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		state := tfsdk.State{Schema: sch}
		m := mkAlert(func(m *alertResourceModel) { m.ID = types.StringValue("al3") })
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.ReadResponse{State: state}
		r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error for source inline, got none")
		}
		// State is left as it was: the default would otherwise plan a replacement.
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.Source.ValueString() != alertSourceSavedSearch {
			t.Errorf("state source = %q, want the prior %q left untouched", got.Source.ValueString(), alertSourceSavedSearch)
		}
	})

	t.Run("import fills chart_config from the server", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al4","source":"inline","chartConfig":`+inlineChartConfig+
				`,"interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		state := tfsdk.State{Schema: sch}
		// Import leaves everything but the id unset.
		m := mkAlert(func(m *alertResourceModel) {
			m.ID = types.StringValue("al4")
			m.ChartConfig = types.StringNull()
		})
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.ReadResponse{State: state}
		r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Read: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.Source.ValueString() != alertSourceInline || got.ChartConfig.ValueString() != inlineChartConfig {
			t.Errorf("imported inline alert = %+v", got)
		}
	})

	t.Run("read keeps the authored chart_config over the server echo", func(t *testing.T) {
		t.Parallel()
		// The echoed config is semantically the same with server defaults applied
		// and keys reordered. Adopting it would diff forever against the config.
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al4","source":"inline","chartConfig":`+
				`{"select":[{"aggFn":"count","aggConditionLanguage":"lucene"}],"sourceId":"s1","displayType":"line","granularity":"auto"}`+
				`,"interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		state := tfsdk.State{Schema: sch}
		m := mkAlert(func(m *alertResourceModel) { asInline(m); m.ID = types.StringValue("al4") })
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.ReadResponse{State: state}
		r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Read: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.ChartConfig.ValueString() != inlineChartConfig {
			t.Errorf("chart_config = %s, want the authored value kept", got.ChartConfig.ValueString())
		}
	})

	t.Run("import fails when the server cannot express the chart config", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al5","source":"inline","interval":"5m","threshold":100,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		state := tfsdk.State{Schema: sch}
		m := mkAlert(func(m *alertResourceModel) {
			m.ID = types.StringValue("al5")
			m.ChartConfig = types.StringNull()
		})
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.ReadResponse{State: state}
		r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error for an inline alert returned without a chart config, got none")
		}
		if got := resp.Diagnostics.Errors()[0].Summary(); got != "Alert chart config cannot be imported" {
			t.Errorf("error summary = %q", got)
		}
	})

	t.Run("read removes resource on cascade-delete 404", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))}
		state := tfsdk.State{Schema: sch}
		m := mkAlert(func(m *alertResourceModel) { m.ID = types.StringValue("al1") })
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.ReadResponse{State: state}
		r.Read(ctx, fwresource.ReadRequest{State: state}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Read: %s", resp.Diagnostics)
		}
		if !resp.State.Raw.IsNull() {
			t.Error("expected resource removed from state on 404")
		}
	})

	t.Run("update maps server response into state", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"data":{"id":"al1","source":"saved_search","savedSearchId":"ss1","interval":"5m","threshold":250,"thresholdType":"above","channel":{"type":"webhook","webhookId":"wh1"}}}`)
		}))}
		plan := tfsdk.Plan{Schema: sch}
		if d := plan.Set(ctx, mkAlert(func(m *alertResourceModel) {
			m.ID = types.StringValue("al1")
			m.Threshold = types.Float64Value(250)
		})); d.HasError() {
			t.Fatalf("plan.Set: %s", d)
		}
		resp := &fwresource.UpdateResponse{State: tfsdk.State{Schema: sch}}
		r.Update(ctx, fwresource.UpdateRequest{Plan: plan}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Update: %s", resp.Diagnostics)
		}
		var got alertResourceModel
		resp.State.Get(ctx, &got)
		if got.Threshold.ValueFloat64() != 250 {
			t.Errorf("threshold=%v, want 250", got.Threshold.ValueFloat64())
		}
	})

	// Update must not clear state on a 404: the framework fails the apply with
	// "Missing Resource State After Update" rather than accepting the removal.
	// Prior state has to survive so the next refresh converges through Read.
	// Both sources are covered: the tile flavor is what the server cascade-deletes,
	// the saved-search flavor is what an out-of-band delete hits.
	for _, tc := range []struct {
		name string
		mods func(*alertResourceModel)
	}{
		{"saved_search", nil},
		{"tile", asTile},
	} {
		t.Run("update errors on 404 and keeps state ("+tc.name+")", func(t *testing.T) {
			t.Parallel()
			r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			}))}
			mk := func(threshold float64) alertResourceModel {
				return mkAlert(func(m *alertResourceModel) {
					if tc.mods != nil {
						tc.mods(m)
					}
					m.ID = types.StringValue("al1")
					m.Threshold = types.Float64Value(threshold)
				})
			}
			state := tfsdk.State{Schema: sch}
			if d := state.Set(ctx, mk(100)); d.HasError() {
				t.Fatalf("state.Set: %s", d)
			}
			// A different planned threshold makes a stray state write detectable.
			plan := tfsdk.Plan{Schema: sch}
			if d := plan.Set(ctx, mk(250)); d.HasError() {
				t.Fatalf("plan.Set: %s", d)
			}
			resp := &fwresource.UpdateResponse{State: state}
			r.Update(ctx, fwresource.UpdateRequest{Plan: plan}, resp)
			if !resp.Diagnostics.HasError() {
				t.Fatal("expected an error when update hits 404, got none")
			}
			if got := resp.Diagnostics.Errors()[0].Summary(); got != "Alert No Longer Exists" {
				t.Errorf("error summary = %q, want %q", got, "Alert No Longer Exists")
			}
			var got alertResourceModel
			resp.State.Get(ctx, &got)
			if got.Threshold.ValueFloat64() != 100 {
				t.Errorf("threshold=%v, want the prior 100 left untouched", got.Threshold.ValueFloat64())
			}
		})
	}

	t.Run("delete treats 404 as a no-op", func(t *testing.T) {
		t.Parallel()
		r := &alertResource{client: dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))}
		state := tfsdk.State{Schema: sch}
		m := mkAlert(func(m *alertResourceModel) { m.ID = types.StringValue("al1") })
		if d := state.Set(ctx, m); d.HasError() {
			t.Fatalf("state.Set: %s", d)
		}
		resp := &fwresource.DeleteResponse{State: state}
		r.Delete(ctx, fwresource.DeleteRequest{State: state}, resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("expected 404 delete to be a no-op, got %s", resp.Diagnostics)
		}
	})
}

// chart_config is Optional, not Computed, so a planned null has to survive
// apply. Adopting a config the server sent on a non-inline alert would fail the
// apply with "Provider produced inconsistent result after apply".
func TestAlertResource_ApplyAlert_ChartConfigOnlyForInline(t *testing.T) {
	t.Parallel()

	for _, src := range []string{alertSourceSavedSearch, alertSourceTile} {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			m := alertResourceModel{ChartConfig: types.StringNull()}
			m.applyAlert(context.Background(), &client.Alert{
				Source:        src,
				ThresholdType: thresholdTypeAbove,
				Channel:       client.AlertChannel{Type: "webhook"},
				ChartConfig:   []byte(inlineChartConfig),
			})
			if !m.ChartConfig.IsNull() {
				t.Errorf("chart_config = %q, want null for a %s alert", m.ChartConfig.ValueString(), src)
			}
		})
	}

	// The update path echoes the config back canonicalized; the planned value
	// has to win there too, for the same reason.
	t.Run("inline keeps the planned value over the echo", func(t *testing.T) {
		t.Parallel()
		m := alertResourceModel{ChartConfig: types.StringValue(inlineChartConfig)}
		m.applyAlert(context.Background(), &client.Alert{
			Source:        alertSourceInline,
			ThresholdType: thresholdTypeAbove,
			Channel:       client.AlertChannel{Type: "webhook"},
			ChartConfig:   []byte(`{"displayType":"line","granularity":"auto","sourceId":"s1","select":[{"aggFn":"count"}]}`),
		})
		if m.ChartConfig.ValueString() != inlineChartConfig {
			t.Errorf("chart_config = %s, want the planned value kept", m.ChartConfig.ValueString())
		}
	})
}

func TestAlertResource_Tags(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	inherited := &client.Alert{ThresholdType: thresholdTypeAbove, Tags: &[]string{"from-parent"}}

	unset := mkAlert(nil)
	if al, _ := unset.toClient(ctx); al.Tags != nil {
		t.Errorf("unset tags sent %v, want nil so the server inherits", al.Tags)
	}
	unset.applyTags(ctx, inherited.Tags, nil)
	if !unset.Tags.IsNull() {
		t.Errorf("unset tags = %v after read, want null", unset.Tags)
	}

	empty := mkAlert(func(m *alertResourceModel) { m.Tags = types.ListValueMust(types.StringType, nil) })
	if al, _ := empty.toClient(ctx); al.Tags == nil || len(*al.Tags) != 0 {
		t.Errorf("tags = [] sent %v, want an explicit empty list", al.Tags)
	}

	set := mkAlert(func(m *alertResourceModel) {
		m.Tags = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("mine")})
	})
	set.applyTags(ctx, inherited.Tags, nil)
	var got []string
	set.Tags.ElementsAs(ctx, &got, false)
	if !slices.Equal(got, []string{"from-parent"}) {
		t.Errorf("set tags = %v after read, want the server value so drift shows", got)
	}

	if d := set.applyTags(ctx, nil, nil); !d.HasError() {
		t.Error("a response without tags must fail when tags are set, not store []")
	}
}

func TestAlertResource_ApplyAlert_ScheduleStartAtCanonicalization(t *testing.T) {
	t.Parallel()

	// Server canonicalizes the timestamp (adds milliseconds); the authored value
	// denotes the same instant, so it must be kept to avoid an inconsistent result.
	authored := "2026-01-01T00:00:00Z"
	server := "2026-01-01T00:00:00.000Z"
	m := alertResourceModel{ScheduleStartAt: types.StringValue(authored)}
	m.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleStartAt: &server})
	if m.ScheduleStartAt.ValueString() != authored {
		t.Errorf("expected authored timestamp kept on canonicalization, got %q", m.ScheduleStartAt.ValueString())
	}

	// A genuinely different instant is adopted from the server.
	other := "2027-06-15T12:00:00Z"
	m2 := alertResourceModel{ScheduleStartAt: types.StringValue(authored)}
	m2.applyAlert(context.Background(), &client.Alert{ThresholdType: thresholdTypeAbove, Channel: client.AlertChannel{Type: "webhook"}, ScheduleStartAt: &other})
	if m2.ScheduleStartAt.ValueString() != other {
		t.Errorf("expected differing server instant adopted, got %q", m2.ScheduleStartAt.ValueString())
	}
}

// A config using one of channel/channels must never get the other one back, or
// it would show a permanent diff.
func TestAlertResource_ChannelsRoundTrip(t *testing.T) {
	t.Parallel()

	t.Run("channels config sends and reads back the whole list", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(func(m *alertResourceModel) {
			m.Channel = nullChan()
			m.Channels = chanList(webhookChannel("wh1"), webhookChannel("wh2"))
		})
		al, _ := m.toClient(context.Background())
		if len(al.Channels) != 2 || al.Channels[1].WebhookID != "wh2" {
			t.Fatalf("channels not sent: %+v", al.Channels)
		}

		m.applyAlert(context.Background(), &client.Alert{
			ThresholdType: thresholdTypeAbove,
			Channel:       client.AlertChannel{Type: "webhook", WebhookID: "wh1"},
			Channels: []client.AlertChannel{
				{Type: "webhook", WebhookID: "wh1"}, {Type: "webhook", WebhookID: "wh2"},
			},
		})
		if !m.Channel.IsNull() {
			t.Errorf("channel must stay null for a channels config, got %+v", m.Channel)
		}
		if cs := readChanList(t, m.Channels); len(cs) != 2 || cs[1].WebhookID.ValueString() != "wh2" {
			t.Errorf("channels not read back: %+v", m.Channels)
		}
	})

	t.Run("deprecated channel config keeps channels null", func(t *testing.T) {
		t.Parallel()
		m := mkAlert(nil)
		al, _ := m.toClient(context.Background())
		if al.Channels != nil || al.Channel.WebhookID != "wh1" {
			t.Fatalf("expected channel only, got channel=%+v channels=%+v", al.Channel, al.Channels)
		}

		// The server echoes both fields even for a single-channel alert.
		m.applyAlert(context.Background(), &client.Alert{
			ThresholdType: thresholdTypeAbove,
			Channel:       client.AlertChannel{Type: "webhook", WebhookID: "wh1"},
			Channels:      []client.AlertChannel{{Type: "webhook", WebhookID: "wh1"}},
		})
		if !m.Channels.IsNull() {
			t.Errorf("channels must stay null for a channel config, got %+v", m.Channels)
		}
		if readChan(t, m.Channel).WebhookID.ValueString() != "wh1" {
			t.Errorf("channel not read back: %+v", m.Channel)
		}
	})

	// A deployment that predates multi-channel returns only `channel`.
	t.Run("response without channels falls back to channel", func(t *testing.T) {
		t.Parallel()
		var m alertResourceModel
		m.applyAlert(context.Background(), &client.Alert{
			ThresholdType: thresholdTypeAbove,
			Channel:       client.AlertChannel{Type: "webhook", WebhookID: "wh1"},
		})
		if cs := readChanList(t, m.Channels); len(cs) != 1 || cs[0].WebhookID.ValueString() != "wh1" {
			t.Errorf("expected channel mirrored into channels, got %+v", m.Channels)
		}
	})
}

// Slack API, PagerDuty API and email fields must survive a write and read back,
// or an update would wipe them and drift would go unseen.
func TestAlertResource_ChannelFieldsRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	slack := webhookChannel("wh1")
	slack.SlackChannelID = types.StringValue("C123")
	pd := webhookChannel("wh2")
	pd.WebhookService = types.StringValue(client.WebhookServicePagerDutyAPI)
	pd.Severity = types.StringValue("critical")
	m := mkAlert(func(m *alertResourceModel) {
		m.Channel = nullChan()
		m.Channels = chanList(slack, pd, emailChannel("a@example.com", "b@example.com"))
	})

	al, d := m.toClient(ctx)
	if d.HasError() {
		t.Fatalf("toClient: %s", d)
	}
	want := []client.AlertChannel{
		{Type: "webhook", WebhookID: "wh1", SlackChannelID: "C123"},
		{Type: "webhook", WebhookID: "wh2", WebhookService: client.WebhookServicePagerDutyAPI, Severity: "critical"},
		{Type: "email", EmailRecipients: []string{"a@example.com", "b@example.com"}},
	}
	if !reflect.DeepEqual(al.Channels, want) {
		t.Fatalf("sent channels = %+v, want %+v", al.Channels, want)
	}

	// The server fills webhookService from the webhook on every write.
	want[0].WebhookService = client.WebhookServiceSlackAPI
	if d := m.applyAlert(ctx, &client.Alert{ThresholdType: thresholdTypeAbove, Channel: want[0], Channels: want}); d.HasError() {
		t.Fatalf("applyAlert: %s", d)
	}
	cs := readChanList(t, m.Channels)
	if cs[0].WebhookService.ValueString() != client.WebhookServiceSlackAPI || cs[0].SlackChannelID.ValueString() != "C123" {
		t.Errorf("slack channel read back as %+v", cs[0])
	}
	if cs[1].Severity.ValueString() != "critical" || !cs[1].EmailRecipients.IsNull() {
		t.Errorf("pagerduty channel read back as %+v", cs[1])
	}
	if cs[2].EmailRecipients.String() != `["a@example.com","b@example.com"]` || !cs[2].WebhookID.IsNull() || !cs[2].WebhookService.IsNull() {
		t.Errorf("email channel read back as %+v", cs[2])
	}
}
