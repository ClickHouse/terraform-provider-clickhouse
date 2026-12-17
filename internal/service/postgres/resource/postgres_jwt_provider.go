package resource

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/postgres/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

const (
	postgresJWTProviderResourceName = "clickhouse_postgres_jwt_provider"

	postgresJWTClaimMaxLen   = 255
	postgresJWTJWKSURLMaxLen = 2048
	postgresJWTMaxSubjects   = 100
)

var (
	postgresJWTPrintablePattern = regexp.MustCompile(`^[\x21-\x7E]+$`)
	// Postgres limits role names to 63 bytes.
	postgresJWTRolePattern = regexp.MustCompile(`^[!-~]([ -~]{0,61}[!-~])?$`)

	postgresJWTReservedRoles = []string{
		"postgres", "pgbouncer", "ubi_replication", "ubi_monitoring", "ubi_wal_listener",
		"chpg_console_admin", "chpg_console_readonly", "chpg_jwt",
	}

	postgresJWTClaimValidators = []validator.String{
		stringvalidator.LengthAtMost(postgresJWTClaimMaxLen),
		stringvalidator.RegexMatches(postgresJWTPrintablePattern, "must be printable ASCII without whitespace"),
	}
)

var (
	_ resource.Resource                = &PostgresJWTProviderResource{}
	_ resource.ResourceWithConfigure   = &PostgresJWTProviderResource{}
	_ resource.ResourceWithImportState = &PostgresJWTProviderResource{}
)

//go:embed descriptions/postgres_jwt_provider.md
var postgresJWTProviderResourceDescription string

func NewPostgresJWTProviderResource() resource.Resource {
	return &PostgresJWTProviderResource{}
}

// PostgresJWTProviderResource owns one issuer and audience pair of a Postgres
// service.
type PostgresJWTProviderResource struct {
	client api.Client
}

func (r *PostgresJWTProviderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_postgres_jwt_provider"
}

func (r *PostgresJWTProviderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: postgresJWTProviderResourceDescription,
		Attributes: map[string]schema.Attribute{
			"postgres_id": schema.StringAttribute{
				Description:   "ID of the Postgres service the JWT provider belongs to. Must be a primary, not a read replica. Changing it replaces the provider.",
				Required:      true,
				Validators:    postgresIDValidators,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"id": computedStringAttribute("ID of the JWT provider."),
			"issuer": schema.StringAttribute{
				Description:   fmt.Sprintf("Expected `iss` claim of the tokens, matched exactly, including any trailing slash. Printable ASCII without whitespace, at most %d characters. Changing it replaces the provider.", postgresJWTClaimMaxLen),
				Required:      true,
				Validators:    postgresJWTClaimValidators,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"audience": schema.StringAttribute{
				Description: fmt.Sprintf("Expected `aud` claim of the tokens. Printable ASCII without whitespace, at most %d characters. Use the ID of the Postgres service unless the identity provider cannot issue tokens with a custom audience.", postgresJWTClaimMaxLen),
				Required:    true,
				Validators:  postgresJWTClaimValidators,
			},
			"jwks_url": schema.StringAttribute{
				Description: fmt.Sprintf("Public `https://` URL of the JSON Web Key Set used to verify token signatures, at most %d characters, without credentials or a fragment. It must serve an RS256, ES256 or ES384 signing key.", postgresJWTJWKSURLMaxLen),
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(postgresJWTJWKSURLMaxLen),
					postgresJWKSURLValidator{},
				},
			},
			"subjects": schema.MapAttribute{
				Description: fmt.Sprintf("Map of token subject (`sub` claim) to the database role it logs in as. A subject that is not listed is denied. "+
					"Between 1 and %d entries; omit the attribute to have no map, in which case the token subject must be the role name. "+
					"A subject is printable ASCII without whitespace, at most %d characters. "+
					"A role name is at most 63 printable ASCII characters, cannot start or end with a space, and cannot be one of: `%s`.",
					postgresJWTMaxSubjects, postgresJWTClaimMaxLen, strings.Join(postgresJWTReservedRoles, "`, `")),
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Map{
					mapvalidator.SizeBetween(1, postgresJWTMaxSubjects),
					mapvalidator.NoNullValues(),
					// The server drops a __proto__ key, so the result would not match the plan.
					mapvalidator.KeysAre(append([]validator.String{stringvalidator.NoneOf("__proto__")}, postgresJWTClaimValidators...)...),
					mapvalidator.ValueStringsAre(
						stringvalidator.RegexMatches(postgresJWTRolePattern, "must be a role name of 1 to 63 printable ASCII characters that does not start or end with a space"),
						stringvalidator.NoneOf(postgresJWTReservedRoles...),
					),
				},
			},
			"created_at": computedStringAttribute("Creation timestamp of the JWT provider, in ISO-8601 format."),
		},
	}
}

// postgresJWKSURLValidator never puts the value in a diagnostic, because a
// rejected URL can carry credentials.
type postgresJWKSURLValidator struct{}

func (postgresJWKSURLValidator) Description(context.Context) string {
	return "must be an https:// URL with a host, without whitespace, credentials or a fragment"
}

func (v postgresJWKSURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v postgresJWKSURLValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !isPostgresJWKSURL(req.ConfigValue.ValueString()) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JWKS URL", "Attribute "+req.Path.String()+" "+v.Description(ctx)+".")
	}
}

func isPostgresJWKSURL(value string) bool {
	if !postgresJWTPrintablePattern.MatchString(value) || strings.Contains(value, "#") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		return err == nil && n <= 65535
	}
	return true
}

func (r *PostgresJWTProviderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func syncPostgresJWTProvider(ctx context.Context, p *api.PostgresJWTProvider, model *models.PostgresJWTProviderResourceModel) diag.Diagnostics {
	model.ID = types.StringValue(p.ID)
	model.Issuer = types.StringValue(p.Issuer)
	model.Audience = types.StringValue(p.Audience)
	model.JWKSURL = types.StringValue(p.JWKSURL)
	model.CreatedAt = types.StringValue(p.CreatedAt)
	var diags diag.Diagnostics
	model.Subjects, diags = types.MapValueFrom(ctx, types.StringType, p.Subjects)
	return diags
}

func (r *PostgresJWTProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	utils.BetaWarning(postgresJWTProviderResourceName, &resp.Diagnostics)

	var plan models.PostgresJWTProviderResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var subjects map[string]string
	resp.Diagnostics.Append(plan.Subjects.ElementsAs(ctx, &subjects, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	postgresID := plan.PostgresID.ValueString()
	body := api.PostgresJWTProviderCreate{
		Issuer:   plan.Issuer.ValueString(),
		Audience: plan.Audience.ValueString(),
		JWKSURL:  plan.JWKSURL.ValueString(),
		Subjects: subjects,
	}
	provider, err := r.client.CreatePostgresJWTProvider(ctx, postgresID, body)
	if err != nil {
		if api.IsConflict(err) {
			resp.Diagnostics.AddError("Postgres JWT provider already exists", r.conflictDetail(ctx, postgresID, body, err))
			return
		}
		addPostgresJWTProviderError(&resp.Diagnostics, "creating", postgresID, err)
		return
	}

	resp.Diagnostics.Append(syncPostgresJWTProvider(ctx, provider, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// A lost create response requires looking up the provider ID for import.
func (r *PostgresJWTProviderResource) conflictDetail(ctx context.Context, postgresID string, body api.PostgresJWTProviderCreate, err error) string {
	detail := fmt.Sprintf("Postgres service %s already has a JWT provider with issuer %q and audience %q.", postgresID, body.Issuer, body.Audience)
	existing, listErr := r.client.ListPostgresJWTProviders(ctx, postgresID)
	if listErr == nil {
		for _, p := range existing {
			if p.Issuer == body.Issuer && p.Audience == body.Audience {
				detail += fmt.Sprintf(" If no other resource manages it, import it with: terraform import %s.<name> %s:%s. Otherwise remove this resource or choose another issuer and audience.", postgresJWTProviderResourceName, postgresID, p.ID)
				break
			}
		}
	}
	return detail + "\n\n" + err.Error()
}

func (r *PostgresJWTProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state models.PostgresJWTProviderResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	postgresID := state.PostgresID.ValueString()
	provider, err := r.client.GetPostgresJWTProvider(ctx, postgresID, state.ID.ValueString())
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addPostgresJWTProviderError(&resp.Diagnostics, "reading", postgresID, err)
		return
	}

	resp.Diagnostics.Append(syncPostgresJWTProvider(ctx, provider, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PostgresJWTProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	utils.BetaWarning(postgresJWTProviderResourceName, &resp.Diagnostics)

	var plan, state models.PostgresJWTProviderResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var body api.PostgresJWTProviderUpdate
	if !plan.Audience.Equal(state.Audience) {
		body.Audience = plan.Audience.ValueStringPointer()
	}
	if !plan.JWKSURL.Equal(state.JWKSURL) {
		body.JWKSURL = plan.JWKSURL.ValueStringPointer()
	}
	if !plan.Subjects.Equal(state.Subjects) {
		var subjects map[string]string
		resp.Diagnostics.Append(plan.Subjects.ElementsAs(ctx, &subjects, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		body.Subjects = &subjects
	}

	postgresID := plan.PostgresID.ValueString()
	provider, err := r.client.UpdatePostgresJWTProvider(ctx, postgresID, state.ID.ValueString(), body)
	if err != nil {
		if api.IsConflict(err) {
			resp.Diagnostics.AddError("Postgres JWT provider already exists",
				fmt.Sprintf("Postgres service %s already has another JWT provider with issuer %q and audience %q.\n\n%s", postgresID, plan.Issuer.ValueString(), plan.Audience.ValueString(), err.Error()))
			return
		}
		addPostgresJWTProviderError(&resp.Diagnostics, "updating", postgresID, err)
		return
	}

	resp.Diagnostics.Append(syncPostgresJWTProvider(ctx, provider, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *PostgresJWTProviderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state models.PostgresJWTProviderResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	postgresID := state.PostgresID.ValueString()
	if err := r.client.DeletePostgresJWTProvider(ctx, postgresID, state.ID.ValueString()); err != nil {
		addPostgresJWTProviderError(&resp.Diagnostics, "deleting", postgresID, err)
	}
}

func (r *PostgresJWTProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.BetaWarning(postgresJWTProviderResourceName, &resp.Diagnostics)

	postgresID, providerID, ok := strings.Cut(req.ID, ":")
	if !ok || !postgresIDPattern.MatchString(postgresID) || !postgresIDPattern.MatchString(providerID) {
		resp.Diagnostics.AddError(
			"Invalid Postgres JWT provider import ID",
			fmt.Sprintf("Expected postgres_id:id, the UUIDs of a Postgres service and of its JWT provider, got %q.", req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("postgres_id"), postgresID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), providerID)...)
}

// What a 403 can mean depends on the operation: only create and update need
// the plan, and only read works with view permission.
var postgresJWTProviderForbiddenHints = map[string]string{
	"creating": "JWT providers must be enabled for the organization and included in its plan, and the API key needs permission to manage",
	"updating": "JWT providers must be enabled for the organization and included in its plan, and the API key needs permission to manage",
	"reading":  "JWT providers must be enabled for the organization, and the API key needs permission to view",
	"deleting": "JWT providers must be enabled for the organization, and the API key needs permission to manage",
}

func addPostgresJWTProviderError(diags *diag.Diagnostics, verb, postgresID string, err error) {
	if api.IsForbidden(err) {
		diags.AddError(
			fmt.Sprintf("Error %s Postgres JWT provider: forbidden", verb),
			fmt.Sprintf("%s Postgres service %s.\n\n%s", postgresJWTProviderForbiddenHints[verb], postgresID, err.Error()),
		)
		return
	}
	diags.AddError(fmt.Sprintf("Error %s Postgres JWT provider", verb),
		fmt.Sprintf("Postgres service %s: %s", postgresID, err.Error()))
}
