package resource

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/path"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// mldsa44Ed25519PublicKey is a full-size ssh-mldsa44-ed25519 authorized_keys
// line: the wire blob is the 19-byte algorithm name plus a 1312-byte ML-DSA-44
// and a 32-byte Ed25519 public key, 1828 base64 characters in total.
var mldsa44Ed25519PublicKey = "ssh-mldsa44-ed25519 AAAAE3NzaC1tbGRzYTQ0LWVkMjU1MTkAAAVA" + strings.Repeat("A", 1792) + " clickpipes@production-bastion"

func sshKeyPlan(keyType types.String) models.ClickPipeSSHKeyResourceModel {
	return models.ClickPipeSSHKeyResourceModel{
		ServiceID:   types.StringValue("service-1"),
		Name:        types.StringValue("production-bastion"),
		Description: types.StringNull(),
		Host:        types.StringValue("bastion.example.com"),
		Port:        types.Int64Value(22),
		Username:    types.StringValue("clickpipes"),
		KeyType:     keyType,
	}
}

func TestSSHKeyCreateRequest_KeyType(t *testing.T) {
	tests := []struct {
		name    string
		keyType types.String
		want    string
	}{
		{name: "ecdsa-p384", keyType: types.StringValue(api.SSHKeyTypeECDSAP384), want: `"keyType":"ecdsa-p384"`},
		{name: "ecdsa", keyType: types.StringValue(api.SSHKeyTypeECDSA), want: `"keyType":"ecdsa"`},
		{name: "ed25519", keyType: types.StringValue(api.SSHKeyTypeEd25519), want: `"keyType":"ed25519"`},
		{name: "mldsa44-ed25519", keyType: types.StringValue(api.SSHKeyTypeMLDSA44Ed25519), want: `"keyType":"mldsa44-ed25519"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(sshKeyCreateRequest(sshKeyPlan(tt.keyType)))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if !strings.Contains(string(body), tt.want) {
				t.Errorf("request body = %s; want it to contain %s", body, tt.want)
			}
		})
	}
}

func TestSSHKeyCreateRequest_UnsetKeyTypeIsOmitted(t *testing.T) {
	for name, keyType := range map[string]types.String{"null": types.StringNull(), "unknown": types.StringUnknown()} {
		t.Run(name, func(t *testing.T) {
			body, err := json.Marshal(sshKeyCreateRequest(sshKeyPlan(keyType)))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if strings.Contains(string(body), "keyType") {
				t.Errorf("request body = %s; want no keyType so the server default applies", body)
			}
		})
	}
}

func TestApplySSHKeyToModel_KeyType(t *testing.T) {
	tests := []struct {
		name      string
		publicKey string
		before    types.String
		want      types.String
	}{
		{
			name:      "ed25519 key created before key_type existed",
			publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB4o clickpipes@production-bastion",
			before:    types.StringNull(),
			want:      types.StringValue(api.SSHKeyTypeEd25519),
		},
		{
			name:      "ecdsa P-256 key",
			publicKey: "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAI clickpipes@production-bastion",
			before:    types.StringUnknown(),
			want:      types.StringValue(api.SSHKeyTypeECDSA),
		},
		{
			name:      "ecdsa P-384 key",
			publicKey: "ecdsa-sha2-nistp384 AAAAE2VjZHNhLXNoYTItbmlzdHAzODQAAAAI clickpipes@production-bastion",
			before:    types.StringValue(api.SSHKeyTypeECDSAP384),
			want:      types.StringValue(api.SSHKeyTypeECDSAP384),
		},
		{
			name:      "mldsa44-ed25519 key",
			publicKey: "ssh-mldsa44-ed25519 AAAAE3NzaC1tbGRzYTQ0LWVkMjU1MTkAAAVA clickpipes@production-bastion",
			before:    types.StringUnknown(),
			want:      types.StringValue(api.SSHKeyTypeMLDSA44Ed25519),
		},
		{
			name:      "imported mldsa44-ed25519 key",
			publicKey: "ssh-mldsa44-ed25519 AAAAE3NzaC1tbGRzYTQ0LWVkMjU1MTkAAAVA clickpipes@production-bastion",
			before:    types.StringNull(),
			want:      types.StringValue(api.SSHKeyTypeMLDSA44Ed25519),
		},
		{
			name:      "full-size mldsa44-ed25519 key with surrounding whitespace",
			publicKey: "  " + mldsa44Ed25519PublicKey + "\n",
			before:    types.StringNull(),
			want:      types.StringValue(api.SSHKeyTypeMLDSA44Ed25519),
		},
		{
			name:      "experimental OpenSSH mldsa44-ed25519 variant is not recognised",
			publicKey: "ssh-mldsa44-ed25519@openssh.com AAAAH3NzaC1tbGRzYTQ0LWVkMjU1MTlAb3BlbnNzaC5jb20 clickpipes@production-bastion",
			before:    types.StringUnknown(),
			want:      types.StringNull(),
		},
		{
			name:      "state value that disagrees with the key is corrected",
			publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB4o clickpipes@production-bastion",
			before:    types.StringValue(api.SSHKeyTypeECDSAP384),
			want:      types.StringValue(api.SSHKeyTypeEd25519),
		},
		{
			name:      "unrecognised key keeps the configured value",
			publicKey: "ssh-rsa AAAAB3NzaC1yc2E clickpipes@production-bastion",
			before:    types.StringValue(api.SSHKeyTypeECDSA),
			want:      types.StringValue(api.SSHKeyTypeECDSA),
		},
		{
			name:      "unrecognised key with no configured value is null",
			publicKey: "",
			before:    types.StringUnknown(),
			want:      types.StringNull(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := sshKeyPlan(tt.before)
			sshKey := &api.SSHKey{
				ID:        "key-1",
				Name:      "production-bastion",
				Host:      "bastion.example.com",
				Port:      22,
				Username:  "clickpipes",
				PublicKey: tt.publicKey,
				Status:    api.SSHKeyStatusPending,
			}

			applySSHKeyToModel("service-1", sshKey, &data)

			if !data.KeyType.Equal(tt.want) {
				t.Errorf("key_type = %s; want %s", data.KeyType, tt.want)
			}
		})
	}
}

func TestClickPipeSSHKeySchema_KeyTypeValidator(t *testing.T) {
	ctx := context.Background()
	var schemaResp frameworkresource.SchemaResponse
	(&ClickPipeSSHKeyResource{}).Schema(ctx, frameworkresource.SchemaRequest{}, &schemaResp)
	keyType := schemaResp.Schema.Attributes["key_type"].(schema.StringAttribute)

	tests := []struct {
		value     string
		wantError bool
	}{
		{value: "ed25519"},
		{value: "ecdsa"},
		{value: "ecdsa-p384"},
		{value: "mldsa44-ed25519"},
		{value: "ssh-mldsa44-ed25519", wantError: true},
		{value: "rsa", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			var resp validator.StringResponse
			for _, v := range keyType.Validators {
				v.ValidateString(ctx, validator.StringRequest{
					Path:        path.Root("key_type"),
					ConfigValue: types.StringValue(tt.value),
				}, &resp)
			}

			if resp.Diagnostics.HasError() != tt.wantError {
				t.Fatalf("diagnostics = %v; want error %t", resp.Diagnostics, tt.wantError)
			}
		})
	}
}

func TestClickPipeSSHKeyResource_ImportReadsMLDSA44Ed25519KeyType(t *testing.T) {
	ctx := context.Background()
	var schemaResp frameworkresource.SchemaResponse
	(&ClickPipeSSHKeyResource{}).Schema(ctx, frameworkresource.SchemaRequest{}, &schemaResp)
	emptyState := func() tfsdk.State {
		return tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	}

	mc := minimock.NewController(t)
	client := api.NewClientMock(mc).
		GetSSHKeyMock.
		Expect(minimock.AnyContext, "service-1", "key-1").
		Return(&api.SSHKey{
			ID:        "key-1",
			ServiceID: "service-1",
			Name:      "production-bastion",
			Host:      "bastion.example.com",
			Port:      22,
			Username:  "clickpipes",
			PublicKey: mldsa44Ed25519PublicKey,
			Status:    api.SSHKeyStatusPending,
		}, nil)
	r := &ClickPipeSSHKeyResource{client: client}

	importResp := frameworkresource.ImportStateResponse{State: emptyState()}
	r.ImportState(ctx, frameworkresource.ImportStateRequest{ID: "service-1:key-1"}, &importResp)
	if importResp.Diagnostics.HasError() {
		t.Fatalf("import: %v", importResp.Diagnostics)
	}

	readResp := frameworkresource.ReadResponse{State: emptyState()}
	r.Read(ctx, frameworkresource.ReadRequest{State: importResp.State}, &readResp)
	if readResp.Diagnostics.HasError() {
		t.Fatalf("read: %v", readResp.Diagnostics)
	}

	var got models.ClickPipeSSHKeyResourceModel
	if diags := readResp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	if want := types.StringValue(api.SSHKeyTypeMLDSA44Ed25519); !got.KeyType.Equal(want) {
		t.Errorf("key_type = %s; want %s", got.KeyType, want)
	}
	if got.PublicKey.ValueString() != mldsa44Ed25519PublicKey {
		t.Errorf("public_key = %q; want the full key returned by the API", got.PublicKey.ValueString())
	}
}

func TestClickPipeSSHKeyResource_CreateSendsAndReadsBackMLDSA44Ed25519KeyType(t *testing.T) {
	ctx := context.Background()
	var schemaResp frameworkresource.SchemaResponse
	(&ClickPipeSSHKeyResource{}).Schema(ctx, frameworkresource.SchemaRequest{}, &schemaResp)

	planned := sshKeyPlan(types.StringValue(api.SSHKeyTypeMLDSA44Ed25519))
	planned.ID = types.StringUnknown()
	planned.PublicKey = types.StringUnknown()
	planned.Status = types.StringUnknown()
	planned.StatusMessage = types.StringUnknown()
	planned.LastValidatedAt = types.StringUnknown()
	planned.CreatedAt = types.StringUnknown()
	planned.UpdatedAt = types.StringUnknown()
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &planned); diags.HasError() {
		t.Fatalf("plan: %v", diags)
	}

	mc := minimock.NewController(t)
	client := api.NewClientMock(mc).
		CreateSSHKeyMock.
		Expect(minimock.AnyContext, "service-1", api.CreateSSHKey{
			Name:     "production-bastion",
			Host:     "bastion.example.com",
			Port:     22,
			Username: "clickpipes",
			KeyType:  api.SSHKeyTypeMLDSA44Ed25519,
		}).
		Return(&api.SSHKey{
			ID:        "key-1",
			ServiceID: "service-1",
			Name:      "production-bastion",
			Host:      "bastion.example.com",
			Port:      22,
			Username:  "clickpipes",
			PublicKey: mldsa44Ed25519PublicKey,
			Status:    api.SSHKeyStatusPending,
		}, nil)
	r := &ClickPipeSSHKeyResource{client: client}

	resp := frameworkresource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, frameworkresource.CreateRequest{Plan: plan}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("create: %v", resp.Diagnostics)
	}

	var got models.ClickPipeSSHKeyResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}
	if got.ID.ValueString() != "key-1" {
		t.Errorf("id = %s; want key-1", got.ID)
	}
	if want := types.StringValue(api.SSHKeyTypeMLDSA44Ed25519); !got.KeyType.Equal(want) {
		t.Errorf("key_type = %s; want %s", got.KeyType, want)
	}
	if got.PublicKey.ValueString() != mldsa44Ed25519PublicKey {
		t.Errorf("public_key = %q; want the full key returned by the API", got.PublicKey.ValueString())
	}
}

func TestClickPipeSSHKeySchema_KeyTypeChangeRequiresReplace(t *testing.T) {
	ctx := context.Background()
	var schemaResp frameworkresource.SchemaResponse
	(&ClickPipeSSHKeyResource{}).Schema(ctx, frameworkresource.SchemaRequest{}, &schemaResp)
	keyType := schemaResp.Schema.Attributes["key_type"].(schema.StringAttribute)

	existing := sshKeyPlan(types.StringValue(api.SSHKeyTypeECDSAP384))
	existing.ID = types.StringValue("key-1")
	existing.PublicKey = types.StringValue("ecdsa-sha2-nistp384 AAAAE2VjZHNhLXNoYTItbmlzdHAzODQ= clickpipes@production-bastion")
	existing.Status = types.StringValue(api.SSHKeyStatusPending)
	existing.StatusMessage = types.StringValue("")
	existing.LastValidatedAt = types.StringNull()
	existing.CreatedAt = types.StringValue("2026-12-17T00:00:00Z")
	existing.UpdatedAt = types.StringValue("2026-12-17T00:00:00Z")
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &existing); diags.HasError() {
		t.Fatalf("state: %v", diags)
	}

	tests := []struct {
		name        string
		config      string
		wantReplace bool
	}{
		{name: "ecdsa-p384 to mldsa44-ed25519", config: api.SSHKeyTypeMLDSA44Ed25519, wantReplace: true},
		{name: "ecdsa-p384 unchanged", config: api.SSHKeyTypeECDSAP384, wantReplace: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			planned := existing
			planned.KeyType = types.StringValue(tt.config)
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			if diags := plan.Set(ctx, &planned); diags.HasError() {
				t.Fatalf("plan: %v", diags)
			}

			req := planmodifier.StringRequest{
				Path:        path.Root("key_type"),
				State:       state,
				Plan:        plan,
				StateValue:  existing.KeyType,
				PlanValue:   planned.KeyType,
				ConfigValue: planned.KeyType,
			}
			resp := planmodifier.StringResponse{PlanValue: req.PlanValue}
			for _, m := range keyType.PlanModifiers {
				m.PlanModifyString(ctx, req, &resp)
				req.PlanValue = resp.PlanValue
			}

			if resp.Diagnostics.HasError() {
				t.Fatalf("plan modifiers: %v", resp.Diagnostics)
			}
			if resp.RequiresReplace != tt.wantReplace {
				t.Errorf("RequiresReplace = %t; want %t", resp.RequiresReplace, tt.wantReplace)
			}
		})
	}
}
