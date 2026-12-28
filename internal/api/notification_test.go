package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const memberSettingsPath = "/organizations/" + testOrgID + "/members/user-1/notificationSettings"

// notificationSettingsPage is one page of the cursor-paginated settings list.
type notificationSettingsPage struct {
	Result     []NotificationSetting `json:"result"`
	NextCursor *string               `json:"nextCursor"`
}

func TestListMemberNotificationSettingsFollowsTheCursor(t *testing.T) {
	firstPage := []NotificationSetting{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", ChannelType: "email", Effect: NotificationEffectDisabled},
	}
	secondPage := []NotificationSetting{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-2", ChannelType: "ui", Effect: NotificationEffectEnabled},
	}

	var cursors []string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != memberSettingsPath {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		cursor := r.URL.Query().Get("cursor")
		cursors = append(cursors, cursor)

		page := notificationSettingsPage{Result: secondPage}
		if cursor == "" {
			next := "page-2"
			page = notificationSettingsPage{Result: firstPage, NextCursor: &next}
		}
		if err := json.NewEncoder(w).Encode(page); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	})

	settings, err := client.ListMemberNotificationSettings(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("ListMemberNotificationSettings: %v", err)
	}

	if diff := cmp.Diff(append(append([]NotificationSetting{}, firstPage...), secondPage...), settings); diff != "" {
		t.Errorf("settings mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"", "page-2"}, cursors); diff != "" {
		t.Errorf("requested cursors mismatch (-want +got):\n%s", diff)
	}
}

// A cursor that comes back a second time would page forever, so the client stops
// and says so rather than collecting the same settings until the context ends.
func TestListMemberNotificationSettingsStopsOnARepeatedCursor(t *testing.T) {
	requests := 0
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		next := "page-2"
		page := notificationSettingsPage{
			Result: []NotificationSetting{
				{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", ChannelType: "email", Effect: NotificationEffectDisabled},
			},
			NextCursor: &next,
		}
		if err := json.NewEncoder(w).Encode(page); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	})

	_, err := client.ListMemberNotificationSettings(context.Background(), "user-1")
	if err == nil {
		t.Fatal("ListMemberNotificationSettings succeeded, want an error naming the repeated cursor")
	}
	if !strings.Contains(err.Error(), "page-2") {
		t.Errorf("error = %q, want it to name the repeated cursor", err.Error())
	}
	if requests != 2 {
		t.Errorf("made %d requests, want 2: the first page and the one that repeats its cursor", requests)
	}
}

func TestUpdateMemberNotificationSettingsSendsRules(t *testing.T) {
	rules := []NotificationSettingRule{
		{
			Effect:        NotificationEffectDisabled,
			Notifications: []string{"service_backup_failed"},
			Resources:     []string{"svc-1"},
			Channels:      []string{"email", "ui"},
		},
	}
	written := []NotificationSetting{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", ChannelType: "email", Effect: NotificationEffectDisabled},
	}

	var got notificationSettingsUpdateRequest
	var method string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		if r.URL.Path != memberSettingsPath {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		response := ResponseWithResult[notificationSettingsUpdateResponse]{
			Result: notificationSettingsUpdateResponse{Settings: written},
		}
		if err := json.NewEncoder(w).Encode(response); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	})

	settings, err := client.UpdateMemberNotificationSettings(context.Background(), "user-1", rules)
	if err != nil {
		t.Fatalf("UpdateMemberNotificationSettings: %v", err)
	}

	if method != http.MethodPatch {
		t.Errorf("method = %q, want PATCH", method)
	}
	if diff := cmp.Diff(rules, got.Rules); diff != "" {
		t.Errorf("sent rules mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(written, settings); diff != "" {
		t.Errorf("returned settings mismatch (-want +got):\n%s", diff)
	}
}

// A rule naming no channel must leave the field out rather than send an empty
// array, which the API would read as "no channels" instead of "every channel".
func TestUpdateMemberNotificationSettingsOmitsEmptyChannels(t *testing.T) {
	var body map[string]any
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if err := json.NewEncoder(w).Encode(ResponseWithResult[notificationSettingsUpdateResponse]{}); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	})

	_, err := client.UpdateMemberNotificationSettings(context.Background(), "user-1", []NotificationSettingRule{
		{Effect: NotificationEffectInherit, Notifications: []string{"service_backup_failed"}, Resources: []string{"svc-1"}},
	})
	if err != nil {
		t.Fatalf("UpdateMemberNotificationSettings: %v", err)
	}

	rule := body["rules"].([]any)[0].(map[string]any)
	if _, present := rule["channels"]; present {
		t.Errorf("rule carries channels %v, want the field omitted", rule["channels"])
	}
}

func TestListNotificationTypes(t *testing.T) {
	want := []NotificationType{
		{
			Name:           "service_backup_failed",
			Title:          "Backup failed",
			Description:    "A backup of the service did not complete.",
			Category:       "service",
			Severity:       "warning",
			ResourceType:   "service",
			IsConfigurable: true,
			IsAvailable:    true,
		},
	}

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/organizations/"+testOrgID+"/notificationTypes" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		if err := json.NewEncoder(w).Encode(ResponseWithResult[[]NotificationType]{Result: want}); err != nil {
			t.Fatalf("encode response: %v", err)
		}
	})

	got, err := client.ListNotificationTypes(context.Background())
	if err != nil {
		t.Fatalf("ListNotificationTypes: %v", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("notification types mismatch (-want +got):\n%s", diff)
	}
}

const destinationsPath = "/organizations/" + testOrgID + "/notificationDestinations"

// notificationDestinationsPage is one page of the cursor-paginated destinations
// list.
type notificationDestinationsPage struct {
	Result     []NotificationDestination `json:"result"`
	NextCursor *string                   `json:"nextCursor"`
}

// notificationRoutingPage is one page of the cursor-paginated routing list.
type notificationRoutingPage struct {
	Result     []NotificationRoutingEntry `json:"result"`
	NextCursor *string                    `json:"nextCursor"`
}

// A workspace narrows the list at the API. Without one the parameter is absent
// rather than empty, which would be a workspace no destination has.
func TestListNotificationDestinationsPassesTheWorkspaceWhenGiven(t *testing.T) {
	tests := []struct {
		name      string
		workspace string
		want      []string
	}{
		{name: "no workspace", workspace: "", want: nil},
		{name: "a workspace", workspace: "acme", want: []string{"acme"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var seen []string
			client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if got, want := r.URL.Path, destinationsPath; got != want {
					t.Errorf("path = %q, want %q", got, want)
				}
				seen = r.URL.Query()["workspace"]
				_ = json.NewEncoder(w).Encode(notificationDestinationsPage{Result: []NotificationDestination{}})
			})

			if _, err := client.ListNotificationDestinations(context.Background(), test.workspace); err != nil {
				t.Fatalf("ListNotificationDestinations: %v", err)
			}
			if diff := cmp.Diff(test.want, seen); diff != "" {
				t.Errorf("workspace parameter mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestListNotificationDestinationsReadsEveryField(t *testing.T) {
	listed := []NotificationDestination{
		{ID: "d-slack", Type: NotificationDestinationTypeSlack, Channel: "#cloud-alerts", Workspace: "acme", CreatedAt: "2026-12-01T10:00:00.000Z"},
		{ID: "d-email", Type: NotificationDestinationTypeCustomEmail, Email: "oncall@example.com", CreatedAt: "2026-12-02T10:00:00.000Z"},
	}

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(notificationDestinationsPage{Result: listed})
	})

	got, err := client.ListNotificationDestinations(context.Background(), "")
	if err != nil {
		t.Fatalf("ListNotificationDestinations: %v", err)
	}
	if diff := cmp.Diff(listed, got); diff != "" {
		t.Errorf("destinations mismatch (-want +got):\n%s", diff)
	}
}

// Only an email address can be created, so the type is the provider's to send
// rather than the configuration's to choose.
func TestCreateNotificationDestinationSendsACustomEmail(t *testing.T) {
	var body notificationDestinationCreateRequest
	var method, path string

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding the request body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[NotificationDestination]{
			Result: NotificationDestination{
				ID:        "d-email",
				Type:      NotificationDestinationTypeCustomEmail,
				Email:     "oncall@example.com",
				CreatedAt: "2026-12-01T10:00:00.000Z",
			},
		})
	})

	destination, err := client.CreateNotificationDestination(context.Background(), "oncall@example.com")
	if err != nil {
		t.Fatalf("CreateNotificationDestination: %v", err)
	}

	if method != http.MethodPost || path != destinationsPath {
		t.Errorf("request = %s %s, want POST %s", method, path, destinationsPath)
	}
	want := notificationDestinationCreateRequest{Type: NotificationDestinationTypeCustomEmail, Email: "oncall@example.com"}
	if diff := cmp.Diff(want, body); diff != "" {
		t.Errorf("request body mismatch (-want +got):\n%s", diff)
	}
	if destination.ID != "d-email" || destination.CreatedAt != "2026-12-01T10:00:00.000Z" {
		t.Errorf("destination = %+v, want the one the API reported", destination)
	}
}

func TestDeleteNotificationDestination(t *testing.T) {
	var method, path string

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewEncoder(w).Encode(ResponseWithResult[struct{}]{})
	})

	if err := client.DeleteNotificationDestination(context.Background(), "d-email"); err != nil {
		t.Fatalf("DeleteNotificationDestination: %v", err)
	}
	if method != http.MethodDelete || path != destinationsPath+"/d-email" {
		t.Errorf("request = %s %s, want DELETE %s/d-email", method, path, destinationsPath)
	}
}

func TestListNotificationRouting(t *testing.T) {
	entries := []NotificationRoutingEntry{
		{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", Effect: NotificationEffectEnabled},
	}

	var path string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewEncoder(w).Encode(notificationRoutingPage{Result: entries})
	})

	got, err := client.ListNotificationRouting(context.Background(), "d-email")
	if err != nil {
		t.Fatalf("ListNotificationRouting: %v", err)
	}
	if want := destinationsPath + "/d-email/routing"; path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if diff := cmp.Diff(entries, got); diff != "" {
		t.Errorf("routing mismatch (-want +got):\n%s", diff)
	}
}

// A destination is one channel, so a routing rule carries no channels key at
// all; one would name a channel other than the destination's.
func TestUpdateNotificationRoutingSendsRulesWithoutChannels(t *testing.T) {
	var raw map[string]any
	var method, path string

	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			t.Errorf("decoding the request body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(ResponseWithResult[notificationRoutingUpdateResponse]{
			Result: notificationRoutingUpdateResponse{Routing: []NotificationRoutingEntry{
				{Type: "service_backup_failed", ResourceType: "service", ResourceID: "svc-1", Effect: NotificationEffectEnabled},
			}},
		})
	})

	routing, err := client.UpdateNotificationRouting(context.Background(), "d-email", []NotificationSettingRule{{
		Effect:        NotificationEffectEnabled,
		Notifications: []string{"service_backup_failed"},
		Resources:     []string{"svc-1"},
	}})
	if err != nil {
		t.Fatalf("UpdateNotificationRouting: %v", err)
	}

	if method != http.MethodPatch || path != destinationsPath+"/d-email/routing" {
		t.Errorf("request = %s %s, want PATCH %s/d-email/routing", method, path, destinationsPath)
	}
	rules, ok := raw["rules"].([]any)
	if !ok || len(rules) != 1 {
		t.Fatalf("request body = %v, want one rule", raw)
	}
	if _, present := rules[0].(map[string]any)["channels"]; present {
		t.Errorf("rule = %v, want no channels key", rules[0])
	}
	if len(routing) != 1 || routing[0].Effect != NotificationEffectEnabled {
		t.Errorf("routing = %+v, want the entry the API reported", routing)
	}
}
