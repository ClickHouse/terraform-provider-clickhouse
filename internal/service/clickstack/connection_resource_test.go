package clickstack

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickstack/client"
)

func TestConnectionResource_Schema(t *testing.T) {
	t.Parallel()

	r := NewConnectionResource()
	resp := &fwresource.SchemaResponse{}
	r.Schema(context.Background(), fwresource.SchemaRequest{}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected schema diagnostics: %s", resp.Diagnostics)
	}

	for _, attr := range []string{"id", "team", "name", "host", "username", "password", "hyperdx_setting_prefix", "is_prometheus_endpoint", "is_agent_access_disabled"} {
		if _, ok := resp.Schema.Attributes[attr]; !ok {
			t.Errorf("expected resource schema to contain attribute %q", attr)
		}
	}

	password, ok := resp.Schema.Attributes["password"]
	if !ok {
		t.Fatal("password attribute missing")
	}
	if !password.IsSensitive() {
		t.Error("expected password attribute to be sensitive")
	}
}

// The API omits isPrometheusEndpoint for a connection that never set it. It
// must read as false, the attribute's default, so the connection does not plan
// a change.
func TestConnectionResource_ApplyIsPrometheusEndpoint(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	for name, tc := range map[string]struct {
		in   *bool
		want bool
	}{
		"absent": {nil, false},
		"false":  {&no, false},
		"true":   {&yes, true},
	} {
		var m connectionResourceModel
		m.applyConnection(&client.Connection{IsPrometheusEndpoint: tc.in})
		if !m.IsPrometheusEndpoint.Equal(types.BoolValue(tc.want)) {
			t.Errorf("%s: is_prometheus_endpoint=%s, want %v", name, m.IsPrometheusEndpoint, tc.want)
		}
	}
}

// The API omits isAgentAccessDisabled when the server has no value for it. It
// must read as false.
func TestConnectionResource_ApplyIsAgentAccessDisabled(t *testing.T) {
	t.Parallel()

	yes, no := true, false
	for name, tc := range map[string]struct {
		in   *bool
		want bool
	}{
		"absent": {nil, false},
		"false":  {&no, false},
		"true":   {&yes, true},
	} {
		var m connectionResourceModel
		m.applyConnection(&client.Connection{IsAgentAccessDisabled: tc.in})
		if !m.IsAgentAccessDisabled.Equal(types.BoolValue(tc.want)) {
			t.Errorf("%s: is_agent_access_disabled=%s, want %v", name, m.IsAgentAccessDisabled, tc.want)
		}
	}
}

func connectionSchema(t *testing.T) rschema.Schema {
	t.Helper()
	resp := &fwresource.SchemaResponse{}
	(&connectionResource{}).Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema: %s", resp.Diagnostics)
	}
	return resp.Schema
}

func connectionModel(isAgentAccessDisabled types.Bool) connectionResourceModel {
	return connectionResourceModel{
		ID: types.StringValue("abc123"), Team: types.StringNull(),
		Name: types.StringValue("n"), Host: types.StringValue("http://ch:8123"), Username: types.StringValue("default"),
		Password: types.StringNull(), HyperdxSettingPrefix: types.StringNull(),
		IsPrometheusEndpoint:  types.BoolValue(false),
		IsAgentAccessDisabled: isAgentAccessDisabled,
	}
}

// connectionCaptureClient records the isAgentAccessDisabled request field ("" when
// omitted) and responds with the given stored value (omitted when nil).
func connectionCaptureClient(t *testing.T, sent *string, stored *bool) *client.Client {
	t.Helper()
	return dashboardTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		*sent = string(body["isAgentAccessDisabled"])
		conn := client.Connection{ID: "abc123", Name: "n", Host: "http://ch:8123", Username: "default", IsAgentAccessDisabled: stored}
		out, _ := json.Marshal(map[string]any{"data": conn})
		_, _ = w.Write(out)
	}))
}

// Create sends is_agent_access_disabled only when it is known in the plan; an
// unset attribute is unknown there, and the server picks the default.
func TestConnectionResource_CreateIsAgentAccessDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sch := connectionSchema(t)
	yes := true

	for name, tc := range map[string]struct {
		plan     types.Bool
		stored   *bool
		wantSent string
		want     bool
	}{
		"unset, server default hides": {types.BoolUnknown(), &yes, "", true},
		"unset, server omits":         {types.BoolUnknown(), nil, "", false},
		"true":                        {types.BoolValue(true), &yes, "true", true},
		"false":                       {types.BoolValue(false), nil, "false", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var sent string
			r := &connectionResource{client: connectionCaptureClient(t, &sent, tc.stored)}

			plan := tfsdk.Plan{Schema: sch}
			if d := plan.Set(ctx, connectionModel(tc.plan)); d.HasError() {
				t.Fatalf("plan.Set: %s", d)
			}
			resp := &fwresource.CreateResponse{State: tfsdk.State{Schema: sch}}
			r.Create(ctx, fwresource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: sch, Raw: plan.Raw}}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Create: %s", resp.Diagnostics)
			}
			if sent != tc.wantSent {
				t.Errorf("sent isAgentAccessDisabled=%q, want %q", sent, tc.wantSent)
			}
			var got connectionResourceModel
			resp.State.Get(ctx, &got)
			if !got.IsAgentAccessDisabled.Equal(types.BoolValue(tc.want)) {
				t.Errorf("state is_agent_access_disabled=%s, want %v", got.IsAgentAccessDisabled, tc.want)
			}
		})
	}
}

// Update sends is_agent_access_disabled only when it is configured. When it is
// not, the plan still holds the prior state value (UseStateForUnknown), which
// must not be sent back.
func TestConnectionResource_UpdateIsAgentAccessDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	sch := connectionSchema(t)
	yes, no := true, false

	for name, tc := range map[string]struct {
		config   types.Bool
		plan     types.Bool
		stored   *bool
		wantSent string
	}{
		"unset keeps stored": {types.BoolNull(), types.BoolValue(true), &yes, ""},
		"true":               {types.BoolValue(true), types.BoolValue(true), &yes, "true"},
		"false":              {types.BoolValue(false), types.BoolValue(false), &no, "false"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var sent string
			r := &connectionResource{client: connectionCaptureClient(t, &sent, tc.stored)}

			plan := tfsdk.Plan{Schema: sch}
			if d := plan.Set(ctx, connectionModel(tc.plan)); d.HasError() {
				t.Fatalf("plan.Set: %s", d)
			}
			// tfsdk.Config has no Set; build its raw value through a plan.
			cfgPlan := tfsdk.Plan{Schema: sch}
			if d := cfgPlan.Set(ctx, connectionModel(tc.config)); d.HasError() {
				t.Fatalf("config Set: %s", d)
			}
			resp := &fwresource.UpdateResponse{State: tfsdk.State{Schema: sch}}
			r.Update(ctx, fwresource.UpdateRequest{Plan: plan, Config: tfsdk.Config{Schema: sch, Raw: cfgPlan.Raw}}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("Update: %s", resp.Diagnostics)
			}
			if sent != tc.wantSent {
				t.Errorf("sent isAgentAccessDisabled=%q, want %q", sent, tc.wantSent)
			}
			var got connectionResourceModel
			resp.State.Get(ctx, &got)
			if !got.IsAgentAccessDisabled.Equal(tc.plan) {
				t.Errorf("state is_agent_access_disabled=%s, want %s", got.IsAgentAccessDisabled, tc.plan)
			}
		})
	}
}
