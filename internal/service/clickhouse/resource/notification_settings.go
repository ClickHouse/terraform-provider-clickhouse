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
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &NotificationSettingsResource{}
	_ resource.ResourceWithConfigure      = &NotificationSettingsResource{}
	_ resource.ResourceWithValidateConfig = &NotificationSettingsResource{}
	_ resource.ResourceWithImportState    = &NotificationSettingsResource{}
)

//go:embed descriptions/notification_settings.md
var notificationSettingsResourceDescription string

const notificationSettingsResourceName = "clickhouse_notification_settings"

func NewNotificationSettingsResource() resource.Resource {
	return &NotificationSettingsResource{}
}

type NotificationSettingsResource struct {
	client api.Client
}

type NotificationSettingsModel struct {
	ID       types.String `tfsdk:"id"`
	UserID   types.String `tfsdk:"user_id"`
	Channels types.Set    `tfsdk:"channels"`
	Rules    types.Set    `tfsdk:"rules"`
}

type NotificationSettingsRuleModel struct {
	Effect        types.String `tfsdk:"effect"`
	Notifications types.Set    `tfsdk:"notifications"`
	Resources     types.Set    `tfsdk:"resources"`
}

var notificationSettingsRuleAttrTypes = map[string]attr.Type{
	"effect":        types.StringType,
	"notifications": types.SetType{ElemType: types.StringType},
	"resources":     types.SetType{ElemType: types.StringType},
}

func notificationSettingsRuleObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: notificationSettingsRuleAttrTypes}
}

func (r *NotificationSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_settings"
}

func (r *NotificationSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: notificationSettingsResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same as user_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"user_id": schema.StringAttribute{
				Description: "ID of the organization member whose settings these are. Use the clickhouse_user data source to look one up by email.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"channels": schema.SetAttribute{
				Description: "Delivery channels every rule in this resource applies to, such as 'ui' or 'email'. Slack is configured for the whole organization and is never a member setting.",
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					// A request carrying no channel applies to every channel the
					// member can hold, which is what an empty name would become.
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"rules": schema.SetNestedAttribute{
				Description: "Rules to apply. Each one applies its effect to every combination of the notification types and resources it names, on every channel in channels. Two rules may not ask different effects of one combination.",
				Required:    true,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"effect": schema.StringAttribute{
							Description: "What the rule does to the settings it names. 'enabled' and 'disabled' store an explicit choice; 'inherit' removes the setting, so the notification follows the platform default for the member's role again, whoever set it.",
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

func (r *NotificationSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *NotificationSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	utils.BetaWarning(notificationSettingsResourceName, &resp.Diagnostics)

	var plan NotificationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rules, channels, d := readNotificationSettingsModel(ctx, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyNotificationSettings(ctx, applyNotificationSettingsArgs{
		UserID:          plan.UserID.ValueString(),
		Desired:         rules,
		DesiredChannels: channels,
	}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = types.StringValue(plan.UserID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *NotificationSettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config NotificationSettingsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(validateNotificationRuleConflicts(config.Rules)...)
}

func (r *NotificationSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NotificationSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An imported resource declares nothing yet, so there is nothing to check it
	// against; the first plan after the import applies what the configuration says.
	if state.Rules.IsNull() || state.Channels.IsNull() {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}

	rules, channels, d := readNotificationSettingsModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings, err := r.client.ListMemberNotificationSettings(ctx, state.UserID.ValueString())
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading notification settings", "Could not read notification settings: "+err.Error())
		return
	}

	// Only the declared rules are reconciled: settings this resource never
	// declared are left alone.
	reconciled, d := reconcileNotificationRules(state.Rules.Elements(), rules, channels, storedNotificationSettings(settings))
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.Rules = reconciled

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *NotificationSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	utils.BetaWarning(notificationSettingsResourceName, &resp.Diagnostics)

	var plan NotificationSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var state NotificationSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	desired, desiredChannels, d := readNotificationSettingsModel(ctx, plan)
	resp.Diagnostics.Append(d...)
	prior, priorChannels, d := readNotificationSettingsModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applyNotificationSettings(ctx, applyNotificationSettingsArgs{
		UserID:          plan.UserID.ValueString(),
		Desired:         desired,
		DesiredChannels: desiredChannels,
		Prior:           prior,
		PriorChannels:   priorChannels,
	}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ID = types.StringValue(plan.UserID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *NotificationSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NotificationSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.Rules.IsNull() || state.Channels.IsNull() {
		return
	}

	prior, priorChannels, d := readNotificationSettingsModel(ctx, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Declaring nothing hands every setting this resource held back to the
	// platform default, rather than leaving the member opted out of what the
	// configuration merely stopped mentioning.
	r.applyNotificationSettings(ctx, applyNotificationSettingsArgs{
		UserID:              state.UserID.ValueString(),
		Prior:               prior,
		PriorChannels:       priorChannels,
		MissingMemberIsDone: true,
	}, &resp.Diagnostics)
}

func (r *NotificationSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.BetaWarning(notificationSettingsResourceName, &resp.Diagnostics)

	// The import ID is the member's ID. Which rules the configuration declares is
	// not something the stored settings can answer, so they arrive null and the
	// first apply after the import writes them; the write is idempotent, so it
	// changes nothing that already matches.
	resp.Diagnostics.Append(resp.State.Set(ctx, NotificationSettingsModel{
		ID:       types.StringValue(req.ID),
		UserID:   types.StringValue(req.ID),
		Channels: types.SetNull(types.StringType),
		Rules:    types.SetNull(notificationSettingsRuleObjectType()),
	})...)
}

// applyNotificationSettingsArgs describes one move from what the prior state
// declared to what the configuration declares, on each one's channels.
type applyNotificationSettingsArgs struct {
	UserID string
	// Desired and DesiredChannels are empty on a destroy, which declares nothing.
	Desired         []notificationRule
	DesiredChannels []string
	// Prior and PriorChannels are empty on a create, which has nothing to abandon.
	Prior         []notificationRule
	PriorChannels []string
	// MissingMemberIsDone treats a member who is gone as the settings already
	// being gone, which a destroy wants and a write does not.
	MissingMemberIsDone bool
}

// applyNotificationSettings sends the one request that carries out the move,
// reporting a request the API would reject as a configuration error rather than
// splitting it and giving up atomicity.
func (r *NotificationSettingsResource) applyNotificationSettings(ctx context.Context, args applyNotificationSettingsArgs, diags *diag.Diagnostics) {
	// A rule carrying no channel is read by the API as every channel a member can
	// hold, which would widen the write well past what the configuration names.
	if len(args.Desired) > 0 && len(args.DesiredChannels) == 0 {
		diags.AddError(
			"Notification rules with no channels",
			"The rules name no delivery channel, so the API would apply them to every channel. This is a bug in the provider.",
		)
		return
	}

	rules, err := notificationSettingsRequest(notificationSettingsResourceName, args.Desired, args.Prior, args.DesiredChannels, args.PriorChannels)
	if err != nil {
		summary := "Invalid notification settings request"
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

	if _, err := r.client.UpdateMemberNotificationSettings(ctx, args.UserID, rules); err != nil {
		if args.MissingMemberIsDone && api.IsNotFound(err) {
			return
		}
		diags.AddError("Error updating notification settings", "Could not update notification settings: "+err.Error())
	}
}

// reconcileNotificationRules records what the API stores for the settings the
// declared rules address. A rule the stored settings agree with keeps the value
// Terraform planned. A rule they disagree with is replaced by one element per
// setting it addresses, carrying the effect that setting is stored at, so a plan
// re-applies the rule whatever the configuration declares and state still names
// every setting this resource wrote.
func reconcileNotificationRules(elements []attr.Value, rules []notificationRule, channels []string, stored map[notificationSetting]string) (types.Set, diag.Diagnostics) {
	var diags diag.Diagnostics

	reconciled := make([]attr.Value, 0, len(rules))
	seen := make(map[string]struct{}, len(rules))
	add := func(element attr.Value) {
		// Two rules can address one setting, and a set holds an element once.
		key := element.String()
		if _, duplicate := seen[key]; duplicate {
			return
		}
		seen[key] = struct{}{}
		reconciled = append(reconciled, element)
	}

	for i, rule := range rules {
		if notificationRuleHolds(rule, channels, stored) {
			// Read back the stored element rather than rebuilding it, so a rule that
			// still holds keeps the exact value Terraform planned.
			add(elements[i])
			continue
		}
		for _, addressed := range storedNotificationRuleSettings(rule, channels, stored) {
			element, d := notificationSettingElement(addressed)
			diags.Append(d...)
			if diags.HasError() {
				return types.SetNull(notificationSettingsRuleObjectType()), diags
			}
			add(element)
		}
	}

	set, d := types.SetValue(notificationSettingsRuleObjectType(), reconciled)
	diags.Append(d...)
	return set, diags
}

// notificationSettingElement holds one stored setting as a rules element, which
// names the single notification and the single resource that address it.
func notificationSettingElement(addressed notificationSettingEffect) (attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	notifications, d := types.SetValue(types.StringType, []attr.Value{types.StringValue(addressed.Setting.Notification)})
	diags.Append(d...)
	resources, d := types.SetValue(types.StringType, []attr.Value{types.StringValue(addressed.Setting.Resource)})
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(notificationSettingsRuleAttrTypes), diags
	}

	element, d := types.ObjectValue(notificationSettingsRuleAttrTypes, map[string]attr.Value{
		"effect":        types.StringValue(addressed.Effect),
		"notifications": notifications,
		"resources":     resources,
	})
	diags.Append(d...)
	return element, diags
}

// validateNotificationRuleConflicts reports a configuration the API would reject
// whole: two rules asking different effects of one setting. The request builder
// reports it too, but only when a request is built, and a refresh can leave
// state equal to a conflicting configuration, which plans no request at all. A
// rule naming something that does not exist yet is unknown here and is left to
// the request builder.
func validateNotificationRuleConflicts(declared types.Set) diag.Diagnostics {
	var diags diag.Diagnostics

	if declared.IsNull() || declared.IsUnknown() {
		return diags
	}

	rules := make([]notificationRule, 0, len(declared.Elements()))
	for _, element := range declared.Elements() {
		rule, known := knownNotificationRule(element)
		if !known {
			continue
		}
		rules = append(rules, rule)
	}

	conflict := conflictingNotificationRule(rules)
	if conflict == nil {
		return diags
	}

	diags.AddAttributeError(
		path.Root("rules"),
		"Conflicting notification rules",
		fmt.Sprintf(
			"Two rules ask for different effects on %q for resource %q. A setting may be named by only one rule, because the request that would apply both is rejected whole. Narrow the resources or notification types one of the rules names.",
			conflict.Notification, conflict.Resource,
		),
	)
	return diags
}

// knownNotificationRule reads a rules element whose every value is known, which
// is what a conflict can be decided on.
func knownNotificationRule(element attr.Value) (notificationRule, bool) {
	object, ok := element.(types.Object)
	if !ok || object.IsNull() || object.IsUnknown() {
		return notificationRule{}, false
	}

	attributes := object.Attributes()
	effect, ok := attributes["effect"].(types.String)
	if !ok || effect.IsNull() || effect.IsUnknown() {
		return notificationRule{}, false
	}
	notifications, known := knownStringSet(attributes["notifications"])
	if !known {
		return notificationRule{}, false
	}
	resources, known := knownStringSet(attributes["resources"])
	if !known {
		return notificationRule{}, false
	}

	return notificationRule{Effect: effect.ValueString(), Notifications: notifications, Resources: resources}, true
}

// knownStringSet reads a set whose every element is a known string.
func knownStringSet(value attr.Value) ([]string, bool) {
	set, ok := value.(types.Set)
	if !ok || set.IsNull() || set.IsUnknown() {
		return nil, false
	}

	values := make([]string, 0, len(set.Elements()))
	for _, element := range set.Elements() {
		s, ok := element.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, false
		}
		values = append(values, s.ValueString())
	}
	return values, true
}

// readNotificationSettingsModel converts the Terraform model into the plain
// rules and channels the decision works on.
func readNotificationSettingsModel(ctx context.Context, model NotificationSettingsModel) ([]notificationRule, []string, diag.Diagnostics) {
	var diags diag.Diagnostics

	var channels []string
	if !model.Channels.IsNull() && !model.Channels.IsUnknown() {
		diags.Append(model.Channels.ElementsAs(ctx, &channels, false)...)
	}

	var ruleModels []NotificationSettingsRuleModel
	if !model.Rules.IsNull() && !model.Rules.IsUnknown() {
		diags.Append(model.Rules.ElementsAs(ctx, &ruleModels, false)...)
	}
	if diags.HasError() {
		return nil, nil, diags
	}

	rules := make([]notificationRule, 0, len(ruleModels))
	for _, ruleModel := range ruleModels {
		var notifications, resources []string
		diags.Append(ruleModel.Notifications.ElementsAs(ctx, &notifications, false)...)
		diags.Append(ruleModel.Resources.ElementsAs(ctx, &resources, false)...)
		if diags.HasError() {
			return nil, nil, diags
		}
		rules = append(rules, notificationRule{
			Effect:        ruleModel.Effect.ValueString(),
			Notifications: notifications,
			Resources:     resources,
		})
	}

	return rules, channels, diags
}
