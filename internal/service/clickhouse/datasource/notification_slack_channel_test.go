package datasource

import (
	"context"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

func TestNotificationSlackChannelDataSourceMetadata(t *testing.T) {
	resp := datasource.MetadataResponse{}
	NewNotificationSlackChannelDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "clickhouse"}, &resp)
	if got, want := resp.TypeName, "clickhouse_notification_slack_channel"; got != want {
		t.Fatalf("type name = %q; want %q", got, want)
	}
}

func TestNotificationSlackChannelDataSourceSchema(t *testing.T) {
	ctx := context.Background()

	resp := datasource.SchemaResponse{}
	NewNotificationSlackChannelDataSource().Schema(ctx, datasource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema: %v", resp.Diagnostics.Errors())
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("invalid schema implementation: %v", diags.Errors())
	}
}

// readSlackChannel drives the data source's Read for a name and workspace
// against a client that answers with the given destinations, and returns the
// state it produced.
func readSlackChannel(t *testing.T, name, workspace string, listed []api.NotificationDestination, listErr error) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	// Expect pins the arguments: a Read that listed another workspace, or none,
	// fails the call rather than answering with these destinations.
	client := api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Expect(ctx, workspace).
		Return(listed, listErr)

	d := NewNotificationSlackChannelDataSource().(*notificationSlackChannelDataSource)
	d.client = client

	schemaResp := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("building the schema: %v", schemaResp.Diagnostics.Errors())
	}

	workspaceValue := tftypes.NewValue(tftypes.String, nil)
	if workspace != "" {
		workspaceValue = tftypes.NewValue(tftypes.String, workspace)
	}
	raw := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, nil),
		"name":      tftypes.NewValue(tftypes.String, name),
		"workspace": workspaceValue,
	})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

func slackChannel(id, name, workspace string) api.NotificationDestination {
	return api.NotificationDestination{ID: id, Type: api.NotificationDestinationTypeSlack, Channel: name, Workspace: workspace}
}

func TestNotificationSlackChannelDataSourceReadFindsOneChannel(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "", []api.NotificationDestination{
		slackChannel("d-other", "#deploys", "acme"),
		slackChannel("d-alerts", "#cloud-alerts", "acme"),
	}, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if got, want := state.ID.ValueString(), "d-alerts"; got != want {
		t.Errorf("id = %q, want %q", got, want)
	}
	if got, want := state.Workspace.ValueString(), "acme"; got != want {
		t.Errorf("workspace = %q, want %q", got, want)
	}
}

// An email destination is not a channel, and its name attribute is empty, so a
// lookup never reports one however it is named.
func TestNotificationSlackChannelDataSourceReadIgnoresEmailDestinations(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "", []api.NotificationDestination{
		{ID: "d-email", Type: api.NotificationDestinationTypeCustomEmail, Email: "#cloud-alerts"},
	}, nil)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Read reported an email destination as a Slack channel")
	}
	if got, want := resp.Diagnostics.Errors()[0].Summary(), "Slack channel not found"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

// The workspace a connection was stored before recording is reported as null,
// which a configuration can tell from a workspace that is known.
func TestNotificationSlackChannelDataSourceReadReportsAnUnrecordedWorkspaceAsNull(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "", []api.NotificationDestination{
		slackChannel("d-alerts", "#cloud-alerts", ""),
	}, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if !state.Workspace.IsNull() {
		t.Errorf("workspace = %v, want null", state.Workspace)
	}
}

// A channel name is unique per Slack workspace, not per organization. Picking
// one of two would route notifications somewhere the configuration never named,
// so the lookup fails and says what to choose between.
func TestNotificationSlackChannelDataSourceReadNamesTheCandidatesWhenAmbiguous(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "", []api.NotificationDestination{
		slackChannel("d-acme", "#cloud-alerts", "acme"),
		slackChannel("d-other", "#cloud-alerts", "other-corp"),
	}, nil)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Read picked one of two channels of the same name")
	}

	err := resp.Diagnostics.Errors()[0]
	if got, want := err.Summary(), "Slack channel name matches more than one channel"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	for _, want := range []string{"d-acme in acme", "d-other in other-corp", "Set workspace"} {
		if !strings.Contains(err.Detail(), want) {
			t.Errorf("detail %q does not name %q", err.Detail(), want)
		}
	}
}

// The workspace narrows the lookup at the API, so a channel of the same name in
// another workspace is never a candidate. The mock answers only a call that
// names this workspace, so a lookup that dropped it reports an error instead.
func TestNotificationSlackChannelDataSourceReadPassesTheWorkspaceToTheAPI(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "acme", []api.NotificationDestination{
		slackChannel("d-acme", "#cloud-alerts", "acme"),
	}, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if got, want := state.ID.ValueString(), "d-acme"; got != want {
		t.Errorf("id = %q, want %q", got, want)
	}
}

// The workspace the lookup was narrowed to belongs in the error, or it reads as
// though no such channel is connected anywhere.
func TestNotificationSlackChannelDataSourceReadNamesTheWorkspaceItSearched(t *testing.T) {
	resp := readSlackChannel(t, "#cloud-alerts", "acme", nil, nil)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Read found a channel among none")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, `in workspace "acme"`) {
		t.Errorf("detail %q does not name the workspace searched", detail)
	}
}
