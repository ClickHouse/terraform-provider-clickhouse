package resource

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

const byocAccessModelReplaceDescription = "Requires replacement when the access model changes; a state without a recorded access model (written by an older provider version) is standard and is not replaced."

// byocAccessModelRequiresReplace replaces only on a real change: states
// written before access_model existed hold null, which is standard.
func byocAccessModelRequiresReplace() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if !isKnown(req.PlanValue) {
				return
			}
			prior := req.StateValue.ValueString()
			if req.StateValue.IsNull() {
				prior = api.ByocAccessModelStandard
			}
			resp.RequiresReplace = prior != req.PlanValue.ValueString()
		},
		byocAccessModelReplaceDescription, byocAccessModelReplaceDescription,
	)
}

const byocFactOptionalSuffix = " Omitting it keeps the registered value (the API default on create)."

const byocFactKeepStateDescription = "Keeps the prior value, null included, when the configuration omits the fact."

// byocFactKeepState is UseStateForUnknown that also keeps a null prior
// value: an omitted fact the registration leaves unset is null in state, and
// UseStateForUnknown would plan it unknown on every run.
type byocFactKeepState struct{}

func (byocFactKeepState) Description(context.Context) string {
	return byocFactKeepStateDescription
}

func (byocFactKeepState) MarkdownDescription(context.Context) string {
	return byocFactKeepStateDescription
}

func byocFactKeepsState(state tfsdk.State, config attr.Value) bool {
	return !state.Raw.IsNull() && config.IsNull()
}

func (byocFactKeepState) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if byocFactKeepsState(req.State, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (byocFactKeepState) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if byocFactKeepsState(req.State, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

func (byocFactKeepState) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if byocFactKeepsState(req.State, req.ConfigValue) {
		resp.PlanValue = req.StateValue
	}
}

// The API trims every fact and treats an empty one as absent, so either
// would read back different from the configuration.
var byocFactPattern = regexp.MustCompile(`^\S(?s:.*\S)?$`)

const byocFactPatternMessage = "must not be empty or have surrounding whitespace"

var byocFactTrimmed = stringvalidator.RegexMatches(byocFactPattern, byocFactPatternMessage)

// byocRejectUntrimmedFacts repeats byocFactTrimmed when Create builds its
// request: a fact unknown at plan time skips the validator.
func byocRejectUntrimmedFacts(facts types.Object, diags *diag.Diagnostics) {
	if !isKnown(facts) {
		return
	}
	factsPath := path.Root("restricted_facts")
	check := func(p path.Path, value attr.Value) {
		if s, ok := value.(types.String); ok && isKnown(s) && !byocFactPattern.MatchString(s.ValueString()) {
			diags.AddAttributeError(p, "Invalid restricted_facts value", fmt.Sprintf("%s %s, got %q.", p, byocFactPatternMessage, s.ValueString()))
		}
	}
	for name, value := range facts.Attributes() {
		if list, ok := value.(types.List); ok && isKnown(list) {
			for i, element := range list.Elements() {
				check(factsPath.AtName(name).AtListIndex(i), element)
			}
			continue
		}
		check(factsPath.AtName(name), value)
	}
}

func byocRequiredFactString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: description,
		Required:    true,
		Validators:  []validator.String{byocFactTrimmed},
	}
}

// Optional facts are computed so an omitted value keeps the registered one
// (API defaults, or values set when registered outside Terraform and
// imported).
func byocOptionalFactString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Description:   description + byocFactOptionalSuffix,
		Optional:      true,
		Computed:      true,
		Validators:    []validator.String{byocFactTrimmed},
		PlanModifiers: []planmodifier.String{byocFactKeepState{}},
	}
}

func byocOptionalFactList(description string, validators ...validator.List) schema.ListAttribute {
	return schema.ListAttribute{
		Description:   description + byocFactOptionalSuffix,
		Optional:      true,
		Computed:      true,
		ElementType:   types.StringType,
		Validators:    append(validators, listvalidator.ValueStringsAre(byocFactTrimmed)),
		PlanModifiers: []planmodifier.List{byocFactKeepState{}},
	}
}

func byocOptionalFactBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Description:   description + byocFactOptionalSuffix,
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.Bool{byocFactKeepState{}},
	}
}

// byocRestrictedReplaced reports whether the plan replaces a restricted
// infrastructure, which registers the facts again. Resource-level ModifyPlan
// doesn't see the attributes' RequiresReplace, and the standard-only
// attributes that also replace are null on both sides of a restricted plan.
func byocRestrictedReplaced(plan, state *models.ByocInfrastructureResourceModel) bool {
	return !isKnown(plan.AccessModel) || !isKnown(plan.RegionID) || !isKnown(plan.AccountID) ||
		byocAccessModelOrStandard(plan.AccessModel.ValueString()) != byocAccessModelOrStandard(state.AccessModel.ValueString()) ||
		!plan.RegionID.Equal(state.RegionID) ||
		!plan.AccountID.Equal(state.AccountID)
}

// byocWarnRestrictedFactsDrift warns about each fact a refresh found changed
// outside Terraform (for example through the data plane), so the plan error
// that follows names who changed it. A fact null in prior was left to the API
// default and is not drift.
func byocWarnRestrictedFactsDrift(prior, refreshed types.Object, diags *diag.Diagnostics) {
	if !isKnown(prior) || !isKnown(refreshed) {
		return
	}
	priorValues := prior.Attributes()
	refreshedValues := refreshed.Attributes()
	names := make([]string, 0, len(priorValues))
	for name := range priorValues {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		priorValue, refreshedValue := priorValues[name], refreshedValues[name]
		if priorValue.IsNull() || priorValue.IsUnknown() || refreshedValue == nil || priorValue.Equal(refreshedValue) {
			continue
		}
		diags.AddAttributeWarning(path.Root("restricted_facts").AtName(name),
			fmt.Sprintf("restricted_facts.%s was changed outside Terraform", name),
			fmt.Sprintf("The registration now has %s = %s instead of %s. Set restricted_facts.%s to %s in the configuration; the API accepts no change to a registration, so Terraform can't set it back.", name, refreshedValue, priorValue, name, refreshedValue))
	}
}

// byocCheckRestrictedFactsUnchanged fails a plan that changes the
// registration: the API accepts no change after create, and replacing would
// register the cluster again.
func byocCheckRestrictedFactsUnchanged(planned, prior types.Object, diags *diag.Diagnostics) {
	factsPath := path.Root("restricted_facts")
	const changeHint = " To register the cluster again, destroy the infrastructure first (for example with 'terraform destroy -target=<resource address>'), then apply."
	if planned.IsUnknown() || (planned.IsNull() && prior.IsNull()) {
		return
	}
	if prior.IsNull() {
		diags.AddAttributeError(factsPath, "restricted_facts can't be added after create", "The registration is set when the infrastructure is created, and the API accepts no change to it."+changeHint)
		return
	}
	if planned.IsNull() {
		diags.AddAttributeError(factsPath, "restricted_facts can't be removed", "A restricted-access infrastructure keeps its registration, and the API accepts no change to it. Restore restricted_facts."+changeHint)
		return
	}
	priorValues := prior.Attributes()
	for name, value := range planned.Attributes() {
		priorValue := priorValues[name]
		if value.IsUnknown() || value.Equal(priorValue) {
			continue
		}
		detail := fmt.Sprintf("The registration has %s = %s, and the API accepts no change to a registration after create. Set it back to the registered value.", name, priorValue)
		if priorValue.IsNull() {
			detail = fmt.Sprintf("The registration leaves %s unset, and the API accepts no change to a registration after create. Remove it from restricted_facts.", name)
		}
		diags.AddAttributeError(factsPath.AtName(name), fmt.Sprintf("restricted_facts.%s can't change after create", name), detail+changeHint)
	}
}

func byocAccessModelSchema() schema.StringAttribute {
	return schema.StringAttribute{
		Description: "Access model of the infrastructure: 'standard' (ClickHouse provisions and operates the data plane through the onboarding role) or 'restricted' (the customer provisions the Kubernetes cluster, IAM and storage; ClickHouse operates it only through the connector the customer installs). Defaults to 'standard'. Changing it requires replacement.",
		Optional:    true,
		Computed:    true,
		Default:     stringdefault.StaticString(api.ByocAccessModelStandard),
		Validators: []validator.String{
			stringvalidator.OneOf(api.ByocAccessModelStandard, api.ByocAccessModelRestricted),
		},
		PlanModifiers: []planmodifier.String{
			byocAccessModelRequiresReplace(),
		},
	}
}

func byocRestrictedFactsSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Description: "Restricted access only (AWS only), and required then: registration of the customer-provisioned cluster. The API accepts no change after registration, so changing an attribute, or adding or removing the block, fails the plan. Each refresh reads the registration from the API, so a fact changed outside Terraform shows in the next plan, and import fills the block from the registration.",
		Optional:    true,
		Attributes: map[string]schema.Attribute{
			"cluster_name":        byocRequiredFactString("Name of the customer-provisioned EKS cluster."),
			"platform_node_group": byocOptionalFactString("Node group the platform components run on. The API defaults to 'system'."),
			"availability_zones": byocOptionalFactList(
				"At least three distinct availability zones of the region (e.g. ['us-east-1a', 'us-east-1b', 'us-east-1c']). If omitted, the connector uses the zones of the cluster's private subnets, which it reads when installed.",
				listvalidator.SizeAtLeast(3),
				listvalidator.UniqueValues(),
			),
			"namespace_prefix":  byocOptionalFactString("Prefix of the namespace each service runs in; must match the connector executor configuration. The API defaults to 'ns-'."),
			"executor_role_arn": byocOptionalFactString("Direct image mode only, and required then: IAM role ARN of the connector executor, in 'account_id'."),
			"node_role_arns": byocOptionalFactList(
				"Direct image mode only, and required then: IAM role ARNs of the cluster nodes, in 'account_id'.",
				listvalidator.SizeAtLeast(1),
				listvalidator.UniqueValues(),
			),
			"image_mode": schema.StringAttribute{
				Description: "Where the cluster pulls platform images from: 'direct' (the ClickHouse registry) or 'bundle' (a customer registry mirrored from the ClickHouse image bundle).",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.OneOf(api.ByocImageModeDirect, api.ByocImageModeBundle),
				},
			},
			"image_registry":             byocOptionalFactString("Bundle image mode only, and required then: OCI repository root holding the platform images."),
			"data_bucket":                byocRequiredFactString("S3 bucket services store data in."),
			"backup_bucket":              byocRequiredFactString("S3 bucket services store backups in."),
			"storage_role_arn":           byocRequiredFactString("IAM role ARN, in 'account_id', services assume to reach the buckets."),
			"scraper_endpoint":           byocOptionalFactString("Remote-write URL of the connector scraper. Required unless 'enable_monitoring' is false."),
			"enable_monitoring":          byocOptionalFactBool("Install the monitoring components. The API defaults to true."),
			"enable_snapshot_controller": byocOptionalFactBool("Install the volume snapshot controller. The API defaults to true."),
			"enable_autoscaler":          byocOptionalFactBool("Install the ClickHouse autoscaler. The API defaults to false."),
		},
	}
}

// byocStandardOnlyAttributes are rejected for restricted access: the API
// refuses them on create, and the customer owns the network and the cluster.
func byocStandardOnlyAttributes(model *models.ByocInfrastructureResourceModel) []struct {
	name  string
	value knowable
} {
	return []struct {
		name  string
		value knowable
	}{
		{"external_id", model.ExternalID},
		{"tenant_id", model.TenantID},
		{"service_principal_client_id", model.ServicePrincipalClientID},
		{"vpc_cidr_range", model.VpcCidrRange},
		{"availability_zone_suffixes", model.AvailabilityZoneSuffixes},
		{"vpc_id", model.VpcID},
		{"private_subnet_ids", model.PrivateSubnetIDs},
		{"public_subnet_ids", model.PublicSubnetIDs},
		{"gcp_pod_cidr_range_names", model.GcpPodCidrRangeNames},
		{"gcp_shared_vpc_host_project_id", model.GcpSharedVpcHostProjectID},
		{"enable_private_link", model.EnablePrivateLink},
		{"enable_private_load_balancer", model.EnablePrivateLoadBalancer},
		{"enable_public_load_balancer", model.EnablePublicLoadBalancer},
		{"gcp_psc_subnet_id", model.GcpPscSubnetID},
		{"customer_authorized_access", model.CustomerAuthorizedAccess},
	}
}

func byocConfigIsRestricted(model *models.ByocInfrastructureResourceModel) bool {
	return isKnown(model.AccessModel) && api.IsRestrictedAccess(model.AccessModel.ValueString())
}

// byocRejectRestrictedTags runs at plan time and again when Create and Update
// build their requests: tags unknown at plan time pass ValidateConfig, and the
// API refuses any tags on a restricted-access infrastructure.
func byocRejectRestrictedTags(model *models.ByocInfrastructureResourceModel, diags *diag.Diagnostics) {
	if !byocConfigIsRestricted(model) || !isKnown(model.Tags) || len(model.Tags.Elements()) == 0 {
		return
	}
	diags.AddAttributeError(
		path.Root("tags"),
		"tags is not supported with access_model = \"restricted\"",
		"ClickHouse cannot tag cloud resources in a restricted-access account. Tag them in the configuration that provisions them.",
	)
}

// byocValidateAccessModel checks the restricted / standard split at plan
// time, so a configuration the API would refuse fails before any call.
func byocValidateAccessModel(ctx context.Context, model *models.ByocInfrastructureResourceModel, diags *diag.Diagnostics) {
	if model.AccessModel.IsUnknown() {
		return
	}
	if !byocConfigIsRestricted(model) {
		if !model.RestrictedFacts.IsNull() {
			diags.AddAttributeError(
				path.Root("restricted_facts"),
				"restricted_facts requires access_model = \"restricted\"",
				"The registration of a customer-provisioned cluster only applies to restricted-access infrastructures. Set access_model = \"restricted\" or remove restricted_facts.",
			)
		}
		return
	}

	if model.RestrictedFacts.IsNull() {
		diags.AddAttributeError(
			path.Root("restricted_facts"),
			"Missing restricted_facts",
			"A restricted-access infrastructure registers a customer-provisioned cluster. Set restricted_facts.",
		)
	}
	for _, attribute := range byocStandardOnlyAttributes(model) {
		if !attribute.value.IsNull() {
			diags.AddAttributeError(
				path.Root(attribute.name),
				fmt.Sprintf("%s is not supported with access_model = \"restricted\"", attribute.name),
				"The customer provisions the network and the cluster of a restricted-access infrastructure, and ClickHouse cannot change cloud resources in the account. Remove the attribute.",
			)
		}
	}
	byocRejectRestrictedTags(model, diags)

	if !isKnown(model.RestrictedFacts) {
		return
	}
	var facts models.ByocRestrictedFactsModel
	diags.Append(model.RestrictedFacts.As(ctx, &facts, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || !isKnown(facts.ImageMode) {
		return
	}
	factPath := path.Root("restricted_facts")
	switch facts.ImageMode.ValueString() {
	case api.ByocImageModeDirect:
		if facts.ExecutorRoleArn.IsNull() {
			diags.AddAttributeError(factPath.AtName("executor_role_arn"), "Missing executor_role_arn", "Direct image mode pulls platform images with the connector executor role. Set executor_role_arn.")
		}
		if facts.NodeRoleArns.IsNull() {
			diags.AddAttributeError(factPath.AtName("node_role_arns"), "Missing node_role_arns", "Direct image mode pulls platform images with the cluster node roles. Set node_role_arns.")
		}
	case api.ByocImageModeBundle:
		if facts.ImageRegistry.IsNull() {
			diags.AddAttributeError(factPath.AtName("image_registry"), "Missing image_registry", "Bundle image mode pulls platform images from the customer registry. Set image_registry.")
		}
	}
	monitoringOff := isKnown(facts.EnableMonitoring) && !facts.EnableMonitoring.ValueBool()
	if !facts.EnableMonitoring.IsUnknown() && !monitoringOff && facts.ScraperEndpoint.IsNull() {
		diags.AddAttributeError(factPath.AtName("scraper_endpoint"), "Missing scraper_endpoint", "Monitoring is enabled by default and ships metrics through the connector scraper. Set scraper_endpoint, or set enable_monitoring = false.")
	}
}
