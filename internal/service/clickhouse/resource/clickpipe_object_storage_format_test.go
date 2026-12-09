package resource

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func objectStorageSchemaAttributes(t *testing.T) map[string]schema.Attribute {
	t.Helper()

	var resp resource.SchemaResponse
	(&ClickPipeResource{}).Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	source, ok := resp.Schema.Attributes["source"].(schema.SingleNestedAttribute)
	require.True(t, ok, "source must be a nested attribute")
	objectStorage, ok := source.Attributes["object_storage"].(schema.SingleNestedAttribute)
	require.True(t, ok, "source.object_storage must be a nested attribute")
	return objectStorage.Attributes
}

// The Cloud API accepts these values for object storage ClickPipes
// (ClickPipeObjectStorageSource in the OpenAPI spec). Rejecting one of them at
// validation time also makes existing pipes that use it impossible to import.
func TestClickPipeObjectStorageAcceptsAPIEnumValues(t *testing.T) {
	ctx := context.Background()
	attributes := objectStorageSchemaAttributes(t)

	tests := []struct {
		attribute string
		accepted  []string
		rejected  []string
	}{
		{
			attribute: "type",
			accepted:  []string{"s3", "gcs", "dospaces", "azureblobstorage", "cloudflarer2", "ovhobjectstorage"},
			rejected:  []string{"minio", "S3"},
		},
		{
			attribute: "format",
			accepted: []string{
				"JSONEachRow", "JSONAsObject", "CSV", "CSVWithNames",
				"TabSeparated", "TabSeparatedWithNames", "Parquet", "Avro",
			},
			rejected: []string{"Protobuf"},
		},
		{
			attribute: "compression",
			accepted:  []string{"none", "gzip", "gz", "brotli", "br", "xz", "LZMA", "zstd", "auto"},
			rejected:  []string{"snappy", "GZ"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.attribute, func(t *testing.T) {
			attribute, ok := attributes[tt.attribute].(schema.StringAttribute)
			require.True(t, ok, "source.object_storage.%s must be a string attribute", tt.attribute)

			validate := func(value string) bool {
				for _, v := range attribute.Validators {
					req := validator.StringRequest{ConfigValue: types.StringValue(value)}
					var out validator.StringResponse
					v.ValidateString(ctx, req, &out)
					if out.Diagnostics.HasError() {
						return false
					}
				}
				return true
			}

			for _, value := range tt.accepted {
				assert.True(t, validate(value), "%s %q must be accepted", tt.attribute, value)
				assert.Contains(t, attribute.MarkdownDescription, "`"+value+"`", "%s %q must be documented", tt.attribute, value)
			}
			for _, value := range tt.rejected {
				assert.False(t, validate(value), "%s %q must be rejected", tt.attribute, value)
			}
		})
	}
}

func TestClickPipeObjectStorageSkipFirstLinesSchema(t *testing.T) {
	ctx := context.Background()
	skipFirstLines, ok := objectStorageSchemaAttributes(t)["skip_first_lines"].(schema.Int64Attribute)
	require.True(t, ok, "source.object_storage.skip_first_lines must be an int64 attribute")

	// The API omits the field when it was not set, so a computed value would never settle.
	assert.True(t, skipFirstLines.Optional)
	assert.False(t, skipFirstLines.Computed)

	t.Run("range", func(t *testing.T) {
		tests := []struct {
			name     string
			value    int64
			accepted bool
		}{
			{name: "zero", value: 0, accepted: true},
			{name: "one", value: 1, accepted: true},
			{name: "maximum", value: 100, accepted: true},
			{name: "negative", value: -1, accepted: false},
			{name: "above maximum", value: 101, accepted: false},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				hasError := false
				for _, v := range skipFirstLines.Validators {
					req := validator.Int64Request{ConfigValue: types.Int64Value(tt.value)}
					var out validator.Int64Response
					v.ValidateInt64(ctx, req, &out)
					hasError = hasError || out.Diagnostics.HasError()
				}
				assert.Equal(t, tt.accepted, !hasError)
			})
		}
	})

	// The API rejects skipFirstLines in a PATCH, so a change has to recreate the pipe.
	t.Run("change forces replacement", func(t *testing.T) {
		tests := []struct {
			name  string
			state types.Int64
			plan  types.Int64
		}{
			{name: "value changed", state: types.Int64Value(1), plan: types.Int64Value(2)},
			{name: "value added", state: types.Int64Null(), plan: types.Int64Value(1)},
			{name: "value removed", state: types.Int64Value(1), plan: types.Int64Null()},
		}

		existingResource := tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{})
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				req := planmodifier.Int64Request{
					State:       tfsdk.State{Raw: existingResource},
					Plan:        tfsdk.Plan{Raw: existingResource},
					StateValue:  tt.state,
					PlanValue:   tt.plan,
					ConfigValue: tt.plan,
				}
				resp := planmodifier.Int64Response{PlanValue: tt.plan}
				for _, m := range skipFirstLines.PlanModifiers {
					m.PlanModifyInt64(ctx, req, &resp)
				}
				assert.True(t, resp.RequiresReplace)
			})
		}
	})
}
