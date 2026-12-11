package clickstack

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestRFC3339Equal(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, a, b string
		want       bool
	}{
		{"identical", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", true},
		{"same instant with milliseconds", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00.000Z", true},
		{"same instant different offset", "2026-01-01T00:00:00Z", "2026-01-01T01:00:00+01:00", true},
		{"different instant", "2026-01-01T00:00:00Z", "2026-01-01T00:00:01Z", false},
		{"left unparseable", "not-a-time", "2026-01-01T00:00:00Z", false},
		{"right unparseable", "2026-01-01T00:00:00Z", "not-a-time", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := rfc3339Equal(tc.a, tc.b); got != tc.want {
				t.Errorf("rfc3339Equal(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestRFC3339EqualPlanModifier(t *testing.T) {
	t.Parallel()
	str := types.StringValue
	cases := []struct {
		name         string
		state, cfg   types.String
		wantSuppress bool // true => plan set to state (no diff)
	}{
		{"same instant with milliseconds", str("2026-01-01T00:00:00.000Z"), str("2026-01-01T00:00:00Z"), true},
		{"identical", str("2026-01-01T00:00:00Z"), str("2026-01-01T00:00:00Z"), true},
		{"different instant", str("2026-01-01T00:00:00Z"), str("2026-01-01T00:00:01Z"), false},
		{"null state", types.StringNull(), str("2026-01-01T00:00:00Z"), false},
		{"unknown config", str("2026-01-01T00:00:00Z"), types.StringUnknown(), false},
		{"null config", str("2026-01-01T00:00:00Z"), types.StringNull(), false},
		{"unparseable leaves plan unchanged", str("garbage"), str("2026-01-01T00:00:00Z"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Default plan value is the config value; suppression rewrites it to state.
			resp := planmodifier.StringResponse{PlanValue: tc.cfg}
			rfc3339EqualPlanModifier{}.PlanModifyString(context.Background(),
				planmodifier.StringRequest{StateValue: tc.state, ConfigValue: tc.cfg}, &resp)
			suppressed := resp.PlanValue.Equal(tc.state)
			if suppressed != tc.wantSuppress {
				t.Errorf("suppress=%v, want %v (plan=%v)", suppressed, tc.wantSuppress, resp.PlanValue)
			}
		})
	}
}

func TestJSONEqualPlanModifier(t *testing.T) {
	t.Parallel()
	str := types.StringValue
	cases := []struct {
		name         string
		state, cfg   types.String
		wantSuppress bool // true => plan set to state (no diff)
	}{
		{"equal after key reorder", str(`{"a":1,"b":2}`), str(`{"b":2,"a":1}`), true},
		{"equal after reformat", str(`[{"type":"sql","expr":"x"}]`), str("[ {\n  \"expr\": \"x\", \"type\": \"sql\" } ]"), true},
		{"genuine change", str(`[{"type":"sql"}]`), str(`[{"type":"lucene"}]`), false},
		{"null state", types.StringNull(), str(`[]`), false},
		{"unknown config", str(`[]`), types.StringUnknown(), false},
		{"null config", str(`[]`), types.StringNull(), false},
		{"invalid JSON leaves plan unchanged", str(`[bad`), str(`[]`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resp := planmodifier.StringResponse{PlanValue: tc.cfg}
			jsonEqualPlanModifier{}.PlanModifyString(context.Background(),
				planmodifier.StringRequest{StateValue: tc.state, ConfigValue: tc.cfg}, &resp)
			suppressed := resp.PlanValue.Equal(tc.state)
			if suppressed != tc.wantSuppress {
				t.Errorf("suppress=%v, want %v (plan=%v)", suppressed, tc.wantSuppress, resp.PlanValue)
			}
		})
	}
}

func TestTeamRequiresReplace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// A non-null object in Plan and State means "the resource exists", so the
	// modifier does not short-circuit as create or destroy.
	exists := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})

	cases := []struct {
		name        string
		state, plan types.String
		want        bool
	}{
		{"set where unset, as after a bare-ID import", types.StringNull(), types.StringValue("t1"), false},
		{"unset to unknown", types.StringNull(), types.StringUnknown(), false},
		{"unchanged", types.StringValue("t1"), types.StringValue("t1"), false},
		{"changed", types.StringValue("t1"), types.StringValue("t2"), true},
		{"removed", types.StringValue("t1"), types.StringNull(), true},
		{"set to unknown", types.StringValue("t1"), types.StringUnknown(), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := planmodifier.StringRequest{
				Path:        path.Root(teamAttr),
				StateValue:  tc.state,
				PlanValue:   tc.plan,
				ConfigValue: tc.plan,
				State:       tfsdk.State{Raw: exists},
				Plan:        tfsdk.Plan{Raw: exists},
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			teamRequiresReplace().PlanModifyString(ctx, req, resp)
			if resp.RequiresReplace != tc.want {
				t.Errorf("RequiresReplace=%v, want %v", resp.RequiresReplace, tc.want)
			}
		})
	}
}

// team_member and team keep a plain RequiresReplace: their Update cannot move
// an invite or a team in place.
func TestTeamAttribute_PlanModifiers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	inPlace := teamRequiresReplace().Description(ctx)
	replace := stringplanmodifier.RequiresReplace().Description(ctx)
	cases := map[string]struct {
		r    fwresource.Resource
		want string
	}{
		"alert":        {NewAlertResource(), inPlace},
		"app":          {NewAppResource(), inPlace},
		"connection":   {NewConnectionResource(), inPlace},
		"dashboard":    {NewDashboardResource(), inPlace},
		"role":         {NewRoleResource(), inPlace},
		"saved_search": {NewSavedSearchResource(), inPlace},
		"source":       {NewSourceResource(), inPlace},
		"webhook":      {NewWebhookResource(), inPlace},
		"team_member":  {NewTeamMemberResource(), replace},
		"team":         {NewTeamResource(), replace},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resp := &fwresource.SchemaResponse{}
			tc.r.Schema(ctx, fwresource.SchemaRequest{}, resp)
			team, ok := resp.Schema.Attributes[teamAttr].(rschema.StringAttribute)
			if !ok {
				t.Fatalf("team attribute missing or not a string")
			}
			var got []string
			for _, m := range team.PlanModifiers {
				got = append(got, m.Description(ctx))
			}
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("team plan modifiers = %q, want [%q]", got, tc.want)
			}
		})
	}
}
