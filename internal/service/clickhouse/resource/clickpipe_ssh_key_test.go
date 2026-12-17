package resource

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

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
