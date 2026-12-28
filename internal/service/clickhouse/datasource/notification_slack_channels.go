package datasource

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

//go:embed descriptions/notification_slack_channels.md
var notificationSlackChannelsDataSourceDescription string

const notificationSlackChannelsDataSourceName = "clickhouse_notification_slack_channels"

var _ datasource.DataSource = &notificationSlackChannelsDataSource{}

func NewNotificationSlackChannelsDataSource() datasource.DataSource {
	return &notificationSlackChannelsDataSource{}
}

type notificationSlackChannelsDataSource struct {
	client api.Client
}

type notificationSlackChannelsDataSourceModel struct {
	Workspace types.String `tfsdk:"workspace"`
	Channels  types.List   `tfsdk:"channels"`
}

var notificationSlackChannelAttrTypes = map[string]attr.Type{
	"id":        types.StringType,
	"name":      types.StringType,
	"workspace": types.StringType,
}

func (d *notificationSlackChannelsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureNotificationClient(req, resp)
}

func (d *notificationSlackChannelsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_slack_channels"
}

func (d *notificationSlackChannelsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: notificationSlackChannelsDataSourceDescription,
		Attributes: map[string]schema.Attribute{
			"workspace": schema.StringAttribute{
				Description: "Slack workspace domain to list the channels of, such as 'acme' for acme.slack.com. Every connected channel is listed when this is not given.",
				Optional:    true,
			},
			"channels": schema.ListNestedAttribute{
				Description: "Slack channels connected to the organization, oldest connection first.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "ID of the destination, which clickhouse_notification_routing takes.",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "Name of the channel, as Slack reported it when it was connected, such as '#cloud-alerts'. A channel renamed in Slack afterwards keeps the name stored here.",
							Computed:    true,
						},
						"workspace": schema.StringAttribute{
							Description: "Slack workspace domain the channel belongs to, such as 'acme' for acme.slack.com. Null for a connection stored before the workspace was recorded.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *notificationSlackChannelsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	utils.BetaWarning(notificationSlackChannelsDataSourceName, &resp.Diagnostics)

	var data notificationSlackChannelsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	channels, err := listNotificationSlackChannels(ctx, d.client, data.Workspace.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing Slack channels", "Could not list notification destinations: "+err.Error())
		return
	}

	values := make([]attr.Value, len(channels))
	for i, channel := range channels {
		object, diags := notificationSlackChannelObject(channel)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		values[i] = object
	}

	list, diags := types.ListValue(types.ObjectType{AttrTypes: notificationSlackChannelAttrTypes}, values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Channels = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// listNotificationSlackChannels returns the organization's Slack destinations.
// A workspace is passed to the API, which answers with that workspace's channels
// alone; without one every destination is listed and the email ones are dropped
// here.
func listNotificationSlackChannels(ctx context.Context, client api.Client, workspace string) ([]api.NotificationDestination, error) {
	destinations, err := client.ListNotificationDestinations(ctx, workspace)
	if err != nil {
		return nil, err
	}

	channels := make([]api.NotificationDestination, 0, len(destinations))
	for _, destination := range destinations {
		if destination.Type == api.NotificationDestinationTypeSlack {
			channels = append(channels, destination)
		}
	}
	return channels, nil
}

// notificationSlackChannelObject holds a Slack destination as Terraform data. A
// connection stored before the workspace was recorded reports it as null rather
// than as an empty string, so a configuration can tell the two apart.
func notificationSlackChannelObject(channel api.NotificationDestination) (attr.Value, diag.Diagnostics) {
	workspace := types.StringNull()
	if channel.Workspace != "" {
		workspace = types.StringValue(channel.Workspace)
	}
	return types.ObjectValue(notificationSlackChannelAttrTypes, map[string]attr.Value{
		"id":        types.StringValue(channel.ID),
		"name":      types.StringValue(channel.Channel),
		"workspace": workspace,
	})
}

// configureNotificationClient reports the API client the provider configured, or
// the reason a data source cannot run without it.
func configureNotificationClient(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) api.Client {
	if req.ProviderData == nil {
		return nil
	}
	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *service.ProviderData, got %T. This is a bug in the provider.", req.ProviderData))
		return nil
	}
	if providerData.API == nil {
		resp.Diagnostics.AddError("ClickHouse Cloud API not configured",
			"This resource requires ClickHouse Cloud credentials. Set organization_id, token_key and token_secret on the provider (or the corresponding CLICKHOUSE_* environment variables).")
		return nil
	}
	return providerData.API
}
