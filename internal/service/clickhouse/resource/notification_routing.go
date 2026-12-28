package resource

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &NotificationRoutingResource{}
	_ resource.ResourceWithConfigure   = &NotificationRoutingResource{}
	_ resource.ResourceWithImportState = &NotificationRoutingResource{}
)

//go:embed descriptions/notification_routing.md
var notificationRoutingResourceDescription string

const notificationRoutingResourceName = "clickhouse_notification_routing"

func NewNotificationRoutingResource() resource.Resource {
	return &NotificationRoutingResource{}
}

type NotificationRoutingResource struct {
	client api.Client
}

type NotificationRoutingModel struct {
	ID            types.String `tfsdk:"id"`
	DestinationID types.String `tfsdk:"destination_id"`
	Rules         types.Set    `tfsdk:"rules"`
}

func (r *NotificationRoutingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_routing"
}

func (r *NotificationRoutingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: notificationRoutingResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same as destination_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"destination_id": schema.StringAttribute{
				Description: "ID of the destination this routing is for. Use clickhouse_notification_destination for an email address, or the clickhouse_notification_slack_channel data source for a channel connected in the console.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"rules": schema.SetNestedAttribute{
				Description: "Rules to apply. Each one applies its effect to every combination of the notification types and resources it names. The destination is the delivery channel, so a rule names none.",
				Required:    true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"effect": schema.StringAttribute{
							Description: "What the rule does to the routing it names. 'enabled' and 'disabled' store an explicit choice; 'inherit' removes it, so the notification follows the organization's default for this destination again, whoever set it.",
							Required:    true,
							Validators: []validator.String{
								stringvalidator.OneOf(api.NotificationRuleEffects...),
							},
						},
						"notifications": schema.SetAttribute{
							Description: "Notification types the rule applies to. Use the clickhouse_notification_types data source to discover them; new types are added over time.",
							Required:    true,
							ElementType: types.StringType,
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
							},
						},
						"resources": schema.SetAttribute{
							Description: "IDs of the resources the rule applies to, of the kind each notification type reports as its resource_type. There are no wildcards: name every ID, and a rule covers no resource created afterwards. Notification types about the organization itself, such as billing, take the organization ID.",
							Required:    true,
							ElementType: types.StringType,
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
							},
						},
					},
				},
			},
		},
	}
}

func (r *NotificationRoutingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *NotificationRoutingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	utils.BetaWarning(notificationRoutingResourceName, &resp.Diagnostics)

	var plan NotificationRoutingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rules, d := readNotificationRoutingModel(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyNotificationRouting(ctx, plan.DestinationID.ValueString(), rules, nil, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = types.StringValue(plan.DestinationID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *NotificationRoutingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NotificationRoutingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An imported resource declares nothing yet, so there is nothing to check it
	// against; the first plan after the import applies what the configuration says.
	if state.Rules.IsNull() {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}

	rules, d := readNotificationRoutingModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	routing, err := r.client.ListNotificationRouting(ctx, state.DestinationID.ValueString())
	if err != nil {
		// The destination is gone, and its routing went with it.
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification routing", "Could not read notification routing: "+err.Error())
		return
	}

	// Only the declared rules are reconciled: a rule the stored routing no longer
	// agrees with is recorded at the effect it reports, so the next plan re-applies
	// that rule and nothing else. Routing this resource never declared is left
	// alone.
	stored := storedNotificationRouting(routing)
	elements := state.Rules.Elements()
	reconciled := make([]attr.Value, 0, len(rules))
	for i, rule := range rules {
		if notificationRuleHolds(rule, nil, stored) {
			// Read back the stored element rather than rebuilding it, so a rule that
			// still holds keeps the exact value Terraform planned.
			reconciled = append(reconciled, elements[i])
			continue
		}
		// A drifted rule stays in state rather than being dropped, because state is
		// also what says which routing this resource wrote: a rule that vanished
		// here would leave its entries behind when the configuration stops declaring
		// it.
		element, d := notificationRuleWithEffect(elements[i], driftedNotificationEffect(rule, nil, stored))
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		reconciled = append(reconciled, element)
	}

	reconciledSet, d := types.SetValue(notificationSettingsRuleObjectType(), reconciled)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Rules = reconciledSet

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *NotificationRoutingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	utils.BetaWarning(notificationRoutingResourceName, &resp.Diagnostics)

	var plan NotificationRoutingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state NotificationRoutingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	desired, d := readNotificationRoutingModel(ctx, plan)
	resp.Diagnostics.Append(d...)
	prior, d := readNotificationRoutingModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyNotificationRouting(ctx, plan.DestinationID.ValueString(), desired, prior, false, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = types.StringValue(plan.DestinationID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *NotificationRoutingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NotificationRoutingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.Rules.IsNull() {
		return
	}

	prior, d := readNotificationRoutingModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Declaring nothing hands every entry this resource wrote back to the
	// organization's default, rather than leaving the destination opted out of
	// what the configuration merely stopped mentioning.
	r.applyNotificationRouting(ctx, state.DestinationID.ValueString(), nil, prior, true, &resp.Diagnostics)
}

func (r *NotificationRoutingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.BetaWarning(notificationRoutingResourceName, &resp.Diagnostics)

	// The import ID is the destination's ID. Which rules the configuration
	// declares is not something the stored routing can answer, so they arrive null
	// and the first apply after the import writes them; the write is idempotent,
	// so it changes nothing that already matches.
	resp.Diagnostics.Append(resp.State.Set(ctx, NotificationRoutingModel{
		ID:            types.StringValue(req.ID),
		DestinationID: types.StringValue(req.ID),
		Rules:         types.SetNull(notificationSettingsRuleObjectType()),
	})...)
}

// applyNotificationRouting sends the one request that moves a destination from
// what prior declared to what desired declares, reporting a request the API
// would reject as a configuration error rather than splitting it and giving up
// atomicity. missingDestinationIsDone treats a destination that is gone as its
// routing already being gone, which a destroy wants and a write does not.
func (r *NotificationRoutingResource) applyNotificationRouting(ctx context.Context, destinationID string, desired, prior []notificationRule, missingDestinationIsDone bool, diags *diag.Diagnostics) {
	rules, err := notificationSettingsRequest(notificationRoutingResourceName, desired, prior, nil, nil)
	if err != nil {
		summary := "Invalid notification routing request"
		var requestErr *notificationSettingsError
		if errors.As(err, &requestErr) {
			summary = requestErr.summary
		}
		diags.AddError(summary, err.Error())
		return
	}
	if len(rules) == 0 {
		return
	}

	if _, err := r.client.UpdateNotificationRouting(ctx, destinationID, rules); err != nil {
		if missingDestinationIsDone && api.IsNotFound(err) {
			return
		}
		diags.AddError("Error updating notification routing", "Could not update notification routing: "+err.Error())
	}
}

// storedNotificationRouting keys a destination's routing by what addresses it,
// so a declared rule can be checked without scanning the list per entry. A
// destination is one channel, so the entries carry no channel of their own.
func storedNotificationRouting(routing []api.NotificationRoutingEntry) map[notificationSetting]string {
	stored := make(map[notificationSetting]string, len(routing))
	for _, entry := range routing {
		stored[notificationSetting{
			Notification: entry.Type,
			Resource:     entry.ResourceID,
			Channel:      unnamedNotificationChannel,
		}] = entry.Effect
	}
	return stored
}

// readNotificationRoutingModel converts the Terraform model into the plain rules
// the decision works on.
func readNotificationRoutingModel(ctx context.Context, model NotificationRoutingModel) ([]notificationRule, diag.Diagnostics) {
	var diags diag.Diagnostics

	var ruleModels []NotificationSettingsRuleModel
	if !model.Rules.IsNull() && !model.Rules.IsUnknown() {
		diags.Append(model.Rules.ElementsAs(ctx, &ruleModels, false)...)
	}
	if diags.HasError() {
		return nil, diags
	}

	rules := make([]notificationRule, 0, len(ruleModels))
	for _, ruleModel := range ruleModels {
		var notifications, resources []string
		diags.Append(ruleModel.Notifications.ElementsAs(ctx, &notifications, false)...)
		diags.Append(ruleModel.Resources.ElementsAs(ctx, &resources, false)...)
		if diags.HasError() {
			return nil, diags
		}
		rules = append(rules, notificationRule{
			Effect:        ruleModel.Effect.ValueString(),
			Notifications: notifications,
			Resources:     resources,
		})
	}

	return rules, diags
}
