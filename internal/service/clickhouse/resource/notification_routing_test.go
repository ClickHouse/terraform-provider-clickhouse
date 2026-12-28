package resource

import (
	"testing"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"

	"github.com/google/go-cmp/cmp"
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
