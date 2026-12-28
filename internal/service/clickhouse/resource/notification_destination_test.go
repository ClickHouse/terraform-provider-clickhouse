package resource

import (
	"context"
	"strings"
	"testing"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestNotificationDestinationResourceMetadata(t *testing.T) {
	resp := &resource.MetadataResponse{}
	(&NotificationDestinationResource{}).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "clickhouse"}, resp)

	if resp.TypeName != notificationDestinationResourceName {
		t.Errorf("type name = %q, want %q", resp.TypeName, notificationDestinationResourceName)
	}
}

// notificationDestinationState seeds prior state for a Read or a Delete.
func notificationDestinationState(t *testing.T, r *NotificationDestinationResource, state NotificationDestinationModel) tfsdk.State {
	t.Helper()

	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building resource schema: %v", schemaResp.Diagnostics.Errors())
	}

	priorState := tfsdk.State{Schema: schemaResp.Schema}
	if diags := priorState.Set(context.Background(), state); diags.HasError() {
		t.Fatalf("seeding state: %v", diags.Errors())
	}
	return priorState
}

// There is no endpoint for a single destination, so a read has to find its own
// in a list that holds every destination the organization has.
func TestNotificationDestinationReadPicksItsOwnOutOfTheList(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Expect(ctx, "").
		Return([]api.NotificationDestination{
			{ID: "d-other", Type: api.NotificationDestinationTypeCustomEmail, Email: "someone@example.com", CreatedAt: "2026-11-01T10:00:00.000Z"},
			{ID: "d-mine", Type: api.NotificationDestinationTypeCustomEmail, Email: "oncall@example.com", CreatedAt: "2026-12-01T10:00:00.000Z"},
		}, nil)

	r := &NotificationDestinationResource{client: client}
	priorState := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringValue("d-mine"),
		Email:     types.StringValue("stale@example.com"),
		CreatedAt: types.StringNull(),
	})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: priorState.Schema, Raw: priorState.Raw}}
	r.Read(ctx, resource.ReadRequest{State: priorState}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var got NotificationDestinationModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if got.Email.ValueString() != "oncall@example.com" {
		t.Errorf("email = %q, want the address of the destination with this ID", got.Email.ValueString())
	}
	if got.CreatedAt.ValueString() != "2026-12-01T10:00:00.000Z" {
		t.Errorf("created_at = %q, want the time this destination was added", got.CreatedAt.ValueString())
	}
}

// A destination deleted in the console leaves the list without it, which means
// the resource is gone rather than that the read failed.
func TestNotificationDestinationReadRemovesResourceWhenItIsGone(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Return([]api.NotificationDestination{
			{ID: "d-other", Type: api.NotificationDestinationTypeCustomEmail, Email: "someone@example.com"},
		}, nil)

	r := &NotificationDestinationResource{client: client}
	priorState := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringValue("d-mine"),
		Email:     types.StringValue("oncall@example.com"),
		CreatedAt: types.StringValue("2026-12-01T10:00:00.000Z"),
	})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: priorState.Schema, Raw: priorState.Raw}}
	r.Read(ctx, resource.ReadRequest{State: priorState}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Read reported an error instead of dropping the resource: %v", resp.Diagnostics.Errors())
	}
	if !resp.State.Raw.IsNull() {
		t.Errorf("state = %v, want it removed so Terraform plans the destination again", resp.State.Raw)
	}
}

// A read that put an empty string in state would show a diff against a
// configuration that cannot declare one.
func TestNotificationDestinationReadReportsAnAddresslessDestinationAsNull(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Return([]api.NotificationDestination{
			{ID: "d-mine", Type: api.NotificationDestinationTypeCustomEmail, CreatedAt: "2026-12-01T10:00:00.000Z"},
		}, nil)

	r := &NotificationDestinationResource{client: client}
	priorState := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringValue("d-mine"),
		Email:     types.StringNull(),
		CreatedAt: types.StringNull(),
	})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: priorState.Schema, Raw: priorState.Raw}}
	r.Read(ctx, resource.ReadRequest{State: priorState}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var got NotificationDestinationModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if !got.Email.IsNull() {
		t.Errorf("email = %v, want null for a destination that has no address", got.Email)
	}
}

// Importing a Slack destination's ID would hand this resource something it can
// only replace with an email destination, destroying the Slack one, so the read
// that import ends with has to refuse it.
func TestNotificationDestinationReadRefusesADestinationOfAnotherType(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Return([]api.NotificationDestination{
			{ID: "d-slack", Type: api.NotificationDestinationTypeSlack, Channel: "#cloud-alerts", Workspace: "acme", CreatedAt: "2026-12-01T10:00:00.000Z"},
		}, nil)

	r := &NotificationDestinationResource{client: client}
	priorState := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringValue("d-slack"),
		Email:     types.StringNull(),
		CreatedAt: types.StringNull(),
	})

	resp := &resource.ReadResponse{State: tfsdk.State{Schema: priorState.Schema, Raw: priorState.Raw}}
	r.Read(ctx, resource.ReadRequest{State: priorState}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatalf("Read accepted a Slack destination, so an apply would destroy it")
	}
	if summary := resp.Diagnostics.Errors()[0].Summary(); summary != "Notification destination is not an email address" {
		t.Errorf("error = %q, want one that says the destination is not an email address", summary)
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "clickhouse_notification_slack_channel") {
		t.Errorf("detail = %q, want it to name the data source that reads a Slack channel", detail)
	}
}

// A destination already deleted elsewhere is what the destroy wanted, so a 404
// must not fail the apply that is tearing the configuration down.
func TestNotificationDestinationDeleteToleratesOneAlreadyGone(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		DeleteNotificationDestinationMock.
		Expect(ctx, "d-mine").
		Return(errNotFound)

	r := &NotificationDestinationResource{client: client}
	state := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringValue("d-mine"),
		Email:     types.StringValue("oncall@example.com"),
		CreatedAt: types.StringValue("2026-12-01T10:00:00.000Z"),
	})

	resp := &resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Errorf("Delete reported an error for a destination that is already gone: %v", resp.Diagnostics.Errors())
	}
}

// Creating a destination for an address the organization already holds returns
// the destination it has, so the ID and the original time it was added are the
// values that must reach state.
func TestNotificationDestinationCreateStoresWhatTheAPIReports(t *testing.T) {
	ctx := context.Background()

	client := api.NewClientMock(minimock.NewController(t)).
		CreateNotificationDestinationMock.
		Expect(ctx, "oncall@example.com").
		Return(&api.NotificationDestination{
			ID:        "d-existing",
			Type:      api.NotificationDestinationTypeCustomEmail,
			Email:     "oncall@example.com",
			CreatedAt: "2026-11-01T10:00:00.000Z",
		}, nil)

	r := &NotificationDestinationResource{client: client}
	plan := notificationDestinationState(t, r, NotificationDestinationModel{
		ID:        types.StringUnknown(),
		Email:     types.StringValue("oncall@example.com"),
		CreatedAt: types.StringUnknown(),
	})

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan(plan)}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", resp.Diagnostics.Errors())
	}

	var got NotificationDestinationModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if got.ID.ValueString() != "d-existing" {
		t.Errorf("id = %q, want the ID the API reported", got.ID.ValueString())
	}
	if got.CreatedAt.ValueString() != "2026-11-01T10:00:00.000Z" {
		t.Errorf("created_at = %q, want the time the API reported", got.CreatedAt.ValueString())
	}
}
