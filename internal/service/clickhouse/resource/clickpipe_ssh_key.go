package resource

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// Ensure provider defined types fully satisfy framework interfaces
var (
	_ resource.Resource                = &ClickPipeSSHKeyResource{}
	_ resource.ResourceWithConfigure   = &ClickPipeSSHKeyResource{}
	_ resource.ResourceWithImportState = &ClickPipeSSHKeyResource{}
)

//go:embed descriptions/clickpipes_ssh_key.md
var clickPipeSSHKeyResourceDescription string

func NewClickPipeSSHKeyResource() resource.Resource {
	return &ClickPipeSSHKeyResource{}
}

// ClickPipeSSHKeyResource defines the resource implementation.
type ClickPipeSSHKeyResource struct {
	client api.Client
}

func (r *ClickPipeSSHKeyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_clickpipes_ssh_key"
}

func (r *ClickPipeSSHKeyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: clickPipeSSHKeyResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Unique identifier for the SSH key resource",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"service_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The ID of the ClickHouse service this SSH key resource belongs to",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the SSH key resource. Unique per service and immutable; changing it forces resource replacement.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Description of the SSH key resource, at most 255 characters. Immutable; changing it forces resource replacement (the public API has no update operation for SSH key resources).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					// The API caps description at 255 characters and rejects longer values
					// with a 400; catching it at plan time is friendlier than at apply time.
					stringvalidator.LengthAtMost(255),
				},
			},
			"host": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Hostname or IP address of the SSH bastion. Immutable; changing it forces resource replacement.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"port": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(22),
				MarkdownDescription: "Port of the SSH bastion. Defaults to 22. Immutable; changing it forces resource replacement.",
				Validators: []validator.Int64{
					int64validator.Between(1, 65535),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"username": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Username to authenticate with on the SSH bastion. Immutable; changing it forces resource replacement.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"key_type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Algorithm of the generated keypair: `ed25519` (the server default), `ecdsa` (ECDSA on NIST P-256), `ecdsa-p384` (ECDSA on NIST P-384) or `mldsa44-ed25519` (post-quantum composite of ML-DSA-44 and Ed25519). Use `ecdsa` or `ecdsa-p384` for bastions running in FIPS mode, which reject Ed25519 keys; `mldsa44-ed25519` keys contain an Ed25519 key too, so don't use them there either. `mldsa44-ed25519` needs a bastion running OpenSSH 10.6 or later. Read from `public_key`, so existing and imported keys report their type. Immutable; changing it forces resource replacement, which generates a new keypair. Set it explicitly to keep a type other than `ed25519`: when it is omitted, a replacement forced by another attribute generates an Ed25519 key.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(api.SSHKeyTypes...),
				},
			},
			"public_key": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The OpenSSH public key generated by the server. Install this in the bastion's `authorized_keys` before validating connectivity.",
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Validation lifecycle status of the SSH key resource (pending, active, or failed).",
			},
			"status_message": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Human-readable detail about the current status, e.g. the reason a validation failed.",
			},
			"last_validated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp of the last connectivity validation, if any.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the SSH key resource was created.",
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the SSH key resource was last updated.",
			},
		},
	}
}

func (r *ClickPipeSSHKeyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	// Prevent panic if the provider has not been configured.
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

// sshKeyTypeFromPublicKey maps an OpenSSH public key to the key type that
// generated it. The API does not return the key type, so the public key is the
// only record of it.
func sshKeyTypeFromPublicKey(publicKey string) (string, bool) {
	algorithm, _, _ := strings.Cut(strings.TrimSpace(publicKey), " ")
	switch algorithm {
	case "ssh-ed25519":
		return api.SSHKeyTypeEd25519, true
	case "ecdsa-sha2-nistp256":
		return api.SSHKeyTypeECDSA, true
	case "ecdsa-sha2-nistp384":
		return api.SSHKeyTypeECDSAP384, true
	case "ssh-mldsa44-ed25519":
		return api.SSHKeyTypeMLDSA44Ed25519, true
	default:
		return "", false
	}
}

func sshKeyCreateRequest(data models.ClickPipeSSHKeyResourceModel) api.CreateSSHKey {
	return api.CreateSSHKey{
		Name:        data.Name.ValueString(),
		Description: data.Description.ValueString(),
		Host:        data.Host.ValueString(),
		Port:        int(data.Port.ValueInt64()),
		Username:    data.Username.ValueString(),
		KeyType:     data.KeyType.ValueString(),
	}
}

func applySSHKeyToModel(serviceID string, sshKey *api.SSHKey, data *models.ClickPipeSSHKeyResourceModel) {
	data.ID = types.StringValue(sshKey.ID)
	data.ServiceID = types.StringValue(serviceID)
	data.Name = types.StringValue(sshKey.Name)
	data.Description = types.StringValue(sshKey.Description)
	data.Host = types.StringValue(sshKey.Host)
	data.Username = types.StringValue(sshKey.Username)
	data.PublicKey = types.StringValue(sshKey.PublicKey)
	if keyType, ok := sshKeyTypeFromPublicKey(sshKey.PublicKey); ok {
		data.KeyType = types.StringValue(keyType)
	} else if data.KeyType.IsUnknown() {
		data.KeyType = types.StringNull()
	}
	data.Status = types.StringValue(sshKey.Status)
	data.StatusMessage = types.StringValue(sshKey.StatusMessage)
	data.CreatedAt = types.StringValue(sshKey.CreatedAt)
	data.UpdatedAt = types.StringValue(sshKey.UpdatedAt)

	data.Port = types.Int64Value(int64(sshKey.Port))

	if sshKey.LastValidatedAt != nil {
		data.LastValidatedAt = types.StringValue(*sshKey.LastValidatedAt)
	} else {
		data.LastValidatedAt = types.StringNull()
	}
}

func (r *ClickPipeSSHKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data models.ClickPipeSSHKeyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := data.ServiceID.ValueString()

	createReq := sshKeyCreateRequest(data)

	tflog.Debug(ctx, "Creating ClickPipe SSH key resource", map[string]interface{}{
		"service_id": serviceID,
		"name":       createReq.Name,
		"key_type":   createReq.KeyType,
	})

	sshKey, err := r.client.CreateSSHKey(ctx, serviceID, createReq)
	if err != nil {
		resp.Diagnostics.AddError("Error creating ClickPipe SSH key resource", err.Error())
		return
	}

	applySSHKeyToModel(serviceID, sshKey, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ClickPipeSSHKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data models.ClickPipeSSHKeyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := data.ServiceID.ValueString()
	sshKeyID := data.ID.ValueString()

	tflog.Debug(ctx, "Reading ClickPipe SSH key resource", map[string]interface{}{
		"service_id": serviceID,
		"ssh_key_id": sshKeyID,
	})

	sshKey, err := r.client.GetSSHKey(ctx, serviceID, sshKeyID)
	if err != nil {
		if api.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading ClickPipe SSH key resource", err.Error())
		return
	}

	applySSHKeyToModel(serviceID, sshKey, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update is never called: every configurable attribute carries RequiresReplace
// because the public API exposes no update operation for SSH key resources.
func (r *ClickPipeSSHKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"ClickPipe SSH key resources cannot be updated in place",
		"All attributes are immutable; changes require resource replacement. This is a bug in the provider.",
	)
}

func (r *ClickPipeSSHKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data models.ClickPipeSSHKeyResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := data.ServiceID.ValueString()
	sshKeyID := data.ID.ValueString()

	tflog.Debug(ctx, "Deleting ClickPipe SSH key resource", map[string]interface{}{
		"service_id": serviceID,
		"ssh_key_id": sshKeyID,
	})

	err := r.client.DeleteSSHKey(ctx, serviceID, sshKeyID)
	if err != nil {
		if api.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting ClickPipe SSH key resource", err.Error())
		return
	}
}

// ImportState imports a ClickPipe SSH key resource into the state.
func (r *ClickPipeSSHKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	idParts := strings.Split(req.ID, ":")

	if len(idParts) != 2 {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected import identifier with format: service_id:id. Got: %q", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_id"), idParts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), idParts[1])...)
}
