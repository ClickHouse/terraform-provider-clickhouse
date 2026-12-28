package datasource

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
)

func TestNotificationSlackChannelsDataSourceMetadata(t *testing.T) {
	resp := datasource.MetadataResponse{}
	NewNotificationSlackChannelsDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "clickhouse"}, &resp)
	if got, want := resp.TypeName, "clickhouse_notification_slack_channels"; got != want {
		t.Fatalf("type name = %q; want %q", got, want)
	}
}

func TestNotificationSlackChannelsDataSourceSchema(t *testing.T) {
	ctx := context.Background()

	resp := datasource.SchemaResponse{}
	NewNotificationSlackChannelsDataSource().Schema(ctx, datasource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema: %v", resp.Diagnostics.Errors())
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("invalid schema implementation: %v", diags.Errors())
	}
}

// readSlackChannels drives the data source's Read against a client that answers
// with the given destinations, and returns the state it produced.
func readSlackChannels(t *testing.T, workspace string, listed []api.NotificationDestination, listErr error) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	d := NewNotificationSlackChannelsDataSource().(*notificationSlackChannelsDataSource)
	d.client = api.NewClientMock(minimock.NewController(t)).
		ListNotificationDestinationsMock.
		Expect(ctx, workspace).
		Return(listed, listErr)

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
		"workspace": workspaceValue,
		"channels":  tftypes.NewValue(schemaResp.Schema.Attributes["channels"].GetType().TerraformType(ctx), nil),
	})
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: raw}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw}}, resp)
	return resp
}

// Only Slack channels are listed: an email address is a
// clickhouse_notification_destination resource, not something connected in Slack.
func TestNotificationSlackChannelsDataSourceReadListsSlackChannelsOnly(t *testing.T) {
	resp := readSlackChannels(t, "", []api.NotificationDestination{
		{ID: "d-email", Type: api.NotificationDestinationTypeCustomEmail, Email: "oncall@example.com"},
		slackChannel("d-alerts", "#cloud-alerts", "acme"),
	}, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelsDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if n := len(state.Channels.Elements()); n != 1 {
		t.Fatalf("channels length = %d, want 1", n)
	}

	got := state.Channels.Elements()[0].(types.Object).Attributes()
	for name, want := range map[string]string{
		"id":        "d-alerts",
		"name":      "#cloud-alerts",
		"workspace": "acme",
	} {
		if value := got[name].(types.String).ValueString(); value != want {
			t.Errorf("%s = %q, want %q", name, value, want)
		}
	}
}

// An organization with no Slack channels connected reports an empty list rather
// than null, so a for expression over it plans rather than failing.
func TestNotificationSlackChannelsDataSourceReadReportsNoChannelsAsEmpty(t *testing.T) {
	resp := readSlackChannels(t, "", nil, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelsDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if state.Channels.IsNull() {
		t.Fatal("channels = null, want an empty list")
	}
	if n := len(state.Channels.Elements()); n != 0 {
		t.Errorf("channels length = %d, want 0", n)
	}
}

// The workspace reaches the API, which answers with that workspace's channels
// alone. The mock answers only a call that names it.
func TestNotificationSlackChannelsDataSourceReadPassesTheWorkspaceToTheAPI(t *testing.T) {
	resp := readSlackChannels(t, "acme", []api.NotificationDestination{
		slackChannel("d-alerts", "#cloud-alerts", "acme"),
	}, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", resp.Diagnostics.Errors())
	}

	var state notificationSlackChannelsDataSourceModel
	if diags := resp.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("reading state back: %v", diags.Errors())
	}
	if n := len(state.Channels.Elements()); n != 1 {
		t.Errorf("channels length = %d, want 1", n)
	}
}

func TestNotificationSlackChannelsDataSourceReadReportsAFailedList(t *testing.T) {
	resp := readSlackChannels(t, "", nil, errors.New("status: 403, body: forbidden"))
	if !resp.Diagnostics.HasError() {
		t.Fatal("Read accepted a failed list")
	}

	err := resp.Diagnostics.Errors()[0]
	if got, want := err.Summary(), "Error listing Slack channels"; got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
	if !strings.Contains(err.Detail(), "forbidden") {
		t.Errorf("detail %q does not carry what the API said", err.Detail())
	}
}
