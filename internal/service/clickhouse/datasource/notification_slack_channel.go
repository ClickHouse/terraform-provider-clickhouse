package datasource

import (
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

//go:embed descriptions/notification_slack_channel.md
var notificationSlackChannelDataSourceDescription string

const notificationSlackChannelDataSourceName = "clickhouse_notification_slack_channel"

var _ datasource.DataSource = &notificationSlackChannelDataSource{}

func NewNotificationSlackChannelDataSource() datasource.DataSource {
	return &notificationSlackChannelDataSource{}
}

type notificationSlackChannelDataSource struct {
	client api.Client
}

type notificationSlackChannelDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Workspace types.String `tfsdk:"workspace"`
}

func (d *notificationSlackChannelDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureNotificationClient(req, resp)
}

func (d *notificationSlackChannelDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_slack_channel"
}

func (d *notificationSlackChannelDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: notificationSlackChannelDataSourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "ID of the destination, which clickhouse_notification_routing takes.",
				Computed:    true,
			},
			"name": schema.StringAttribute{
				Description: "Name of the connected channel, as Slack reported it when it was connected, such as '#cloud-alerts'. A channel renamed in Slack afterwards is still found by the name stored here.",
				Required:    true,
			},
			"workspace": schema.StringAttribute{
				Description: "Slack workspace domain the channel belongs to, such as 'acme' for acme.slack.com. Required only when two connected workspaces hold a channel of the same name; reported either way.",
				Optional:    true,
				Computed:    true,
			},
		},
	}
}

func (d *notificationSlackChannelDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	utils.BetaWarning(notificationSlackChannelDataSourceName, &resp.Diagnostics)

	var data notificationSlackChannelDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	channels, err := listNotificationSlackChannels(ctx, d.client, data.Workspace.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading Slack channel", "Could not list notification destinations: "+err.Error())
		return
	}

	name := data.Name.ValueString()
	matches := make([]api.NotificationDestination, 0, 1)
	for _, channel := range channels {
		if channel.Channel == name {
			matches = append(matches, channel)
		}
	}

	switch len(matches) {
	case 0:
		resp.Diagnostics.AddError(
			"Slack channel not found",
			fmt.Sprintf(
				"No Slack channel named %q is connected%s. A channel is connected in the ClickHouse console, and its name is the one Slack reported at the time. Use the clickhouse_notification_slack_channels data source to see what is connected.",
				name, inNotificationWorkspace(data.Workspace.ValueString()),
			),
		)
	case 1:
		data.ID = types.StringValue(matches[0].ID)
		data.Workspace = types.StringNull()
		if matches[0].Workspace != "" {
			data.Workspace = types.StringValue(matches[0].Workspace)
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	default:
		// A channel name is unique per Slack workspace, not per organization, so
		// the candidates are named rather than one of them picked.
		resp.Diagnostics.AddError(
			"Slack channel name matches more than one channel",
			fmt.Sprintf(
				"%d connected channels are named %q%s: %s. Set workspace to the one you mean.",
				len(matches), name, inNotificationWorkspace(data.Workspace.ValueString()),
				strings.Join(describeNotificationSlackChannels(matches), ", "),
			),
		)
	}
}

// inNotificationWorkspace names the workspace a lookup was narrowed to, for an
// error that reads as a sentence either way.
func inNotificationWorkspace(workspace string) string {
	if workspace == "" {
		return ""
	}
	return fmt.Sprintf(" in workspace %q", workspace)
}

// describeNotificationSlackChannels lists candidates by the workspace that tells
// them apart, with the ID of one whose workspace was never recorded, since that
// is all a configuration could name it by.
func describeNotificationSlackChannels(channels []api.NotificationDestination) []string {
	described := make([]string, 0, len(channels))
	for _, channel := range channels {
		if channel.Workspace == "" {
			described = append(described, fmt.Sprintf("%s (no workspace recorded)", channel.ID))
			continue
		}
		described = append(described, fmt.Sprintf("%s in %s", channel.ID, channel.Workspace))
	}
	slices.Sort(described)
	return described
}
