package resource

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &NotificationDestinationResource{}
	_ resource.ResourceWithConfigure   = &NotificationDestinationResource{}
	_ resource.ResourceWithImportState = &NotificationDestinationResource{}
)

//go:embed descriptions/notification_destination.md
var notificationDestinationResourceDescription string

const notificationDestinationResourceName = "clickhouse_notification_destination"

func NewNotificationDestinationResource() resource.Resource {
	return &NotificationDestinationResource{}
}

type NotificationDestinationResource struct {
	client api.Client
}

type NotificationDestinationModel struct {
	ID        types.String `tfsdk:"id"`
	Email     types.String `tfsdk:"email"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (r *NotificationDestinationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_destination"
}

func (r *NotificationDestinationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: notificationDestinationResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "ID of the destination, which clickhouse_notification_routing takes.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"email": schema.StringAttribute{
				Description: "Email address notifications are sent to. An organization holds one destination per address.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "When the destination was added, as an RFC 3339 timestamp. Reports the original time for an address the organization already held.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *NotificationDestinationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *service.ProviderData, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	if providerData.API == nil {
		resp.Diagnostics.AddError("ClickHouse Cloud API not configured",
			"This resource requires ClickHouse Cloud credentials. Set organization_id, token_key and token_secret on the provider (or the corresponding CLICKHOUSE_* environment variables).")
		return
	}
	r.client = providerData.API
}

func (r *NotificationDestinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	utils.BetaWarning(notificationDestinationResourceName, &resp.Diagnostics)

	var plan NotificationDestinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	destination, err := r.client.CreateNotificationDestination(ctx, plan.Email.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error creating notification destination", "Could not create notification destination: "+err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, notificationDestinationModel(*destination))...)
}

func (r *NotificationDestinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NotificationDestinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// There is no endpoint for a single destination, and an organization holds a
	// handful, so the one with this ID is picked out of the list.
	destinations, err := r.client.ListNotificationDestinations(ctx, "")
	if err != nil {
		resp.Diagnostics.AddError("Error reading notification destination", "Could not list notification destinations: "+err.Error())
		return
	}

	for _, destination := range destinations {
		if destination.ID != state.ID.ValueString() {
			continue
		}
		// An address is the only thing this resource can hold, so a destination
		// of another type must not reach state: the next apply would replace it
		// with an email one, destroying it.
		if destination.Type != api.NotificationDestinationTypeCustomEmail {
			resp.Diagnostics.AddError("Notification destination is not an email address",
				fmt.Sprintf("Destination %s is of type %q, which clickhouse_notification_destination does not manage. A Slack channel is read with the clickhouse_notification_slack_channel data source and routed to with clickhouse_notification_routing.",
					destination.ID, destination.Type))
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, notificationDestinationModel(destination))...)
		return
	}

	resp.State.RemoveResource(ctx)
}

// Update exists to satisfy the interface: every attribute of this resource
// replaces it, so a change is a create and a destroy rather than an update.
func (r *NotificationDestinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	utils.BetaWarning(notificationDestinationResourceName, &resp.Diagnostics)

	var plan NotificationDestinationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *NotificationDestinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NotificationDestinationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteNotificationDestination(ctx, state.ID.ValueString()); err != nil {
		// A destination that is already gone is what the destroy wanted.
		if api.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting notification destination", "Could not delete notification destination: "+err.Error())
	}
}

func (r *NotificationDestinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.BetaWarning(notificationDestinationResourceName, &resp.Diagnostics)

	// The import ID is the destination's ID; Read fills the address and the time
	// it was added in from the list, and refuses an ID of another type.
	resp.Diagnostics.Append(resp.State.Set(ctx, NotificationDestinationModel{
		ID:        types.StringValue(req.ID),
		Email:     types.StringNull(),
		CreatedAt: types.StringNull(),
	})...)
}

// notificationDestinationModel holds a destination as Terraform state. A
// destination the API reports without an address is reported as null rather
// than as an empty string, which no configuration can declare.
func notificationDestinationModel(destination api.NotificationDestination) NotificationDestinationModel {
	email := types.StringNull()
	if destination.Email != "" {
		email = types.StringValue(destination.Email)
	}
	return NotificationDestinationModel{
		ID:        types.StringValue(destination.ID),
		Email:     email,
		CreatedAt: types.StringValue(destination.CreatedAt),
	}
}
