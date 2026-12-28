package resource

import (
	"context"
	"testing"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"

	"github.com/gojuno/minimock/v3"
	"github.com/google/go-cmp/cmp"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A destination is one channel, so the rules a routing request carries name
// none. The API reads a rule's channels as the channels it applies to, so a
// channel named here would describe somewhere other than this destination.
func TestNotificationRoutingRequestNamesNoChannel(t *testing.T) {
	rules, err := notificationSettingsRequest(
		notificationRoutingResourceName,
		[]notificationRule{{
			Effect:        api.NotificationEffectEnabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1"},
		}},
		nil, nil, nil,
	)
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}

	want := []api.NotificationSettingRule{{
		Effect:        api.NotificationEffectEnabled,
		Notifications: []string{"service_backup_failed"},
		Resources:     []string{"svc-1"},
	}}
	if diff := cmp.Diff(want, rules); diff != "" {
		t.Errorf("rules mismatch (-want +got):\n%s", diff)
	}
}

// A rule the configuration no longer declares is handed back to the
// organization's default, so routing one resource stops applying when it leaves
// the configuration rather than lingering at its last value.
func TestNotificationRoutingRequestAbandonsWhatItNoLongerDeclares(t *testing.T) {
	rules, err := notificationSettingsRequest(
		notificationRoutingResourceName,
		[]notificationRule{{
			Effect:        api.NotificationEffectEnabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1"},
		}},
		[]notificationRule{{
			Effect:        api.NotificationEffectEnabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1", "svc-2"},
		}},
		nil, nil,
	)
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}

	want := []api.NotificationSettingRule{
		{
			Effect:        api.NotificationEffectEnabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1"},
		},
		{
			Effect:        api.NotificationEffectInherit,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-2"},
		},
	}
	if diff := cmp.Diff(want, rules); diff != "" {
		t.Errorf("rules mismatch (-want +got):\n%s", diff)
	}
}

// Stored routing is keyed by the type and resource alone, which is what a rule
// addresses, so a declared rule can be checked against it.
func TestStoredNotificationRouting(t *testing.T) {
	stored := storedNotificationRouting([]api.NotificationRoutingEntry{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", Effect: api.NotificationEffectEnabled},
		{Type: "billing_payment_method_updated", ResourceType: "organization", ResourceID: "org-1", Effect: api.NotificationEffectDisabled},
	})

	want := map[notificationSetting]string{
		{Notification: "service_backup_failed", Resource: "svc-1", Channel: unnamedNotificationChannel}:          api.NotificationEffectEnabled,
		{Notification: "billing_payment_method_updated", Resource: "org-1", Channel: unnamedNotificationChannel}: api.NotificationEffectDisabled,
	}
	if diff := cmp.Diff(want, stored); diff != "" {
		t.Errorf("stored routing mismatch (-want +got):\n%s", diff)
	}
}

// A rule holds while the stored routing agrees with it, and an 'inherit' rule
// holds while nothing it names is stored, which is what following the default is.
func TestNotificationRoutingRuleHolds(t *testing.T) {
	stored := storedNotificationRouting([]api.NotificationRoutingEntry{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", Effect: api.NotificationEffectEnabled},
	})

	tests := []struct {
		name string
		rule notificationRule
		want bool
	}{
		{
			name: "declared effect is the stored one",
			rule: notificationRule{Effect: api.NotificationEffectEnabled, Notifications: []string{"service_backup_failed"}, Resources: []string{"svc-1"}},
			want: true,
		},
		{
			name: "declared effect differs from the stored one",
			rule: notificationRule{Effect: api.NotificationEffectDisabled, Notifications: []string{"service_backup_failed"}, Resources: []string{"svc-1"}},
			want: false,
		},
		{
			name: "inherit over a resource nothing is stored for",
			rule: notificationRule{Effect: api.NotificationEffectInherit, Notifications: []string{"service_backup_failed"}, Resources: []string{"svc-2"}},
			want: true,
		},
		{
			name: "inherit over a resource something is stored for",
			rule: notificationRule{Effect: api.NotificationEffectInherit, Notifications: []string{"service_backup_failed"}, Resources: []string{"svc-1"}},
			want: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := notificationRuleHolds(test.rule, nil, stored); got != test.want {
				t.Errorf("notificationRuleHolds = %t, want %t", got, test.want)
			}
		})
	}
}

// readNotificationRouting drives the resource's Read against a client answering
// with the given stored routing, and returns the rules left in state.
func readNotificationRouting(t *testing.T, state NotificationRoutingModel, stored []api.NotificationRoutingEntry) types.Set {
	t.Helper()
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationRoutingMock.
		Expect(ctx, state.DestinationID.ValueString()).
		Return(stored, nil)

	r := &NotificationRoutingResource{client: client}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema: %v", schemaResp.Diagnostics.Errors())
	}

	priorState := tfsdk.State{Schema: schemaResp.Schema}
	if diags := priorState.Set(ctx, state); diags.HasError() {
		t.Fatalf("seeding state: %v", diags.Errors())
	}

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: priorState.Raw}}
	r.Read(ctx, resource.ReadRequest{State: priorState}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var got NotificationRoutingModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	return got.Rules
}

// A rule over several resources can drift on some of them. Recording one effect
// for the whole rule would make a configuration that then declares that effect
// match state, so the resources still stored at another effect would be left
// there: the plan would be empty when there is work to do.
func TestNotificationRoutingReadRecordsEveryResourceOfAPartlyDriftedRule(t *testing.T) {
	declared := notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-1", "svc-2"})

	state := NotificationRoutingModel{
		ID:            types.StringValue("d-email"),
		DestinationID: types.StringValue("d-email"),
		Rules:         notificationRulesValue(t, declared),
	}

	// Someone removed svc-1's entry in the console; svc-2 is still enabled.
	gotRules := readNotificationRouting(t, state, []api.NotificationRoutingEntry{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-2", Effect: api.NotificationEffectEnabled},
	})

	want := notificationRulesValue(t,
		notificationRuleValue(t, api.NotificationEffectInherit, []string{"service_backup_failed"}, []string{"svc-1"}),
		notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-2"}),
	)
	if diff := cmp.Diff(want, gotRules); diff != "" {
		t.Errorf("rules left in state mismatch (-want +got):\n%s", diff)
	}

	// The configuration now asks for inherit, which the refreshed state must not
	// already claim: svc-2 is still enabled and has to be handed back.
	state.Rules = gotRules
	configured := []notificationRule{{
		Effect:        api.NotificationEffectInherit,
		Notifications: []string{"service_backup_failed"},
		Resources:     []string{"svc-1", "svc-2"},
	}}
	if notificationRulesValue(t, notificationRuleValue(t, api.NotificationEffectInherit, []string{"service_backup_failed"}, []string{"svc-1", "svc-2"})).Equal(gotRules) {
		t.Error("refreshed state equals the configuration, so Terraform would plan no change while svc-2 is still enabled")
	}

	// And the update that plan produces hands both resources back.
	updated := updateNotificationRouting(t, state, NotificationRoutingModel{
		ID:            types.StringValue("d-email"),
		DestinationID: types.StringValue("d-email"),
		Rules: notificationRulesValue(t, notificationRuleValue(t,
			configured[0].Effect, configured[0].Notifications, configured[0].Resources)),
	}, []api.NotificationSettingRule{{
		Effect:        api.NotificationEffectInherit,
		Notifications: []string{"service_backup_failed"},
		Resources:     []string{"svc-1", "svc-2"},
	}})

	// State carries what the configuration declares once the update has run, so
	// the next refresh checks the rule rather than the split it replaced.
	wantState := notificationRulesValue(t, notificationRuleValue(t, api.NotificationEffectInherit, []string{"service_backup_failed"}, []string{"svc-1", "svc-2"}))
	if diff := cmp.Diff(wantState, updated); diff != "" {
		t.Errorf("rules in state after the update mismatch (-want +got):\n%s", diff)
	}
}

// updateNotificationRouting drives the resource's Update from the given state to
// the given plan against a client that accepts exactly wantRules, and returns the
// rules left in state. A call with any other rules fails the test.
func updateNotificationRouting(t *testing.T, state, plan NotificationRoutingModel, wantRules []api.NotificationSettingRule) types.Set {
	t.Helper()
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		UpdateNotificationRoutingMock.
		Expect(ctx, plan.DestinationID.ValueString(), wantRules).
		Return(nil, nil)

	r := &NotificationRoutingResource{client: client}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema: %v", schemaResp.Diagnostics.Errors())
	}

	priorState := tfsdk.State{Schema: schemaResp.Schema}
	if diags := priorState.Set(ctx, state); diags.HasError() {
		t.Fatalf("seeding state: %v", diags.Errors())
	}
	plannedState := tfsdk.State{Schema: schemaResp.Schema}
	if diags := plannedState.Set(ctx, plan); diags.HasError() {
		t.Fatalf("seeding plan: %v", diags.Errors())
	}

	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: priorState.Raw}}
	r.Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schemaResp.Schema, Raw: plannedState.Raw},
		State: priorState,
	}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", resp.Diagnostics.Errors())
	}

	var got NotificationRoutingModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	return got.Rules
}

// A configuration asking two effects of one entry can never be applied, so it is
// refused while it is validated rather than at the apply that would build the
// request.
func TestNotificationRoutingValidateConfigReportsConflictingRules(t *testing.T) {
	ctx := context.Background()

	r := &NotificationRoutingResource{}
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema: %v", schemaResp.Diagnostics.Errors())
	}

	seeded := tfsdk.State{Schema: schemaResp.Schema}
	if diags := seeded.Set(ctx, NotificationRoutingModel{
		ID:            types.StringValue("d-email"),
		DestinationID: types.StringValue("d-email"),
		Rules: notificationRulesValue(t,
			notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-1", "svc-2"}),
			notificationRuleValue(t, api.NotificationEffectDisabled, []string{"service_backup_failed"}, []string{"svc-2"}),
		),
	}); diags.HasError() {
		t.Fatalf("seeding config: %v", diags.Errors())
	}

	resp := &resource.ValidateConfigResponse{}
	r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: seeded.Raw}}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("validation reported nothing for two rules asking different effects of svc-2")
	}
	if got := resp.Diagnostics.Errors()[0].Summary(); got != "Conflicting notification rules" {
		t.Errorf("summary = %q, want %q", got, "Conflicting notification rules")
	}
}

// State is what says which entries this resource wrote. A configuration that
// drops a resource from a rule has nothing left naming it, so only the prior
// state can tell the update to hand that entry back.
func TestNotificationRoutingUpdateAbandonsAResourceTheRuleNoLongerNames(t *testing.T) {
	declared := notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-1", "svc-2"})

	state := NotificationRoutingModel{
		ID:            types.StringValue("d-email"),
		DestinationID: types.StringValue("d-email"),
		Rules:         notificationRulesValue(t, declared),
	}

	// Someone removed svc-1's entry in the console, so the refresh splits the rule.
	state.Rules = readNotificationRouting(t, state, []api.NotificationRoutingEntry{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-2", Effect: api.NotificationEffectEnabled},
	})

	// The configuration now names svc-1 alone.
	updated := updateNotificationRouting(t, state, NotificationRoutingModel{
		ID:            types.StringValue("d-email"),
		DestinationID: types.StringValue("d-email"),
		Rules: notificationRulesValue(t,
			notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-1"})),
	}, []api.NotificationSettingRule{
		{
			Effect:        api.NotificationEffectEnabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1"},
		},
		{
			Effect:        api.NotificationEffectInherit,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-2"},
		},
	})

	want := notificationRulesValue(t, notificationRuleValue(t, api.NotificationEffectEnabled, []string{"service_backup_failed"}, []string{"svc-1"}))
	if diff := cmp.Diff(want, updated); diff != "" {
		t.Errorf("rules in state after the update mismatch (-want +got):\n%s", diff)
	}
}
