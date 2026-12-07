package resource

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

// The Cloud API accepts these formats for object storage ClickPipes
// (ClickPipeObjectStorageSource.format in the OpenAPI spec). The provider used
// to reject JSONAsObject, TabSeparated and TabSeparatedWithNames at validation
// time, which also made existing pipes using them impossible to import.
func TestClickPipeObjectStorageFormatAcceptsAPIFormats(t *testing.T) {
	ctx := context.Background()

	var resp resource.SchemaResponse
	(&ClickPipeResource{}).Schema(ctx, resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	source, ok := resp.Schema.Attributes["source"].(schema.SingleNestedAttribute)
	require.True(t, ok, "source must be a nested attribute")
	objectStorage, ok := source.Attributes["object_storage"].(schema.SingleNestedAttribute)
	require.True(t, ok, "source.object_storage must be a nested attribute")
	format, ok := objectStorage.Attributes["format"].(schema.StringAttribute)
	require.True(t, ok, "source.object_storage.format must be a string attribute")

	validate := func(value string) bool {
		for _, v := range format.Validators {
			req := validator.StringRequest{ConfigValue: types.StringValue(value)}
			var out validator.StringResponse
			v.ValidateString(ctx, req, &out)
			if out.Diagnostics.HasError() {
				return false
			}
		}
		return true
	}

	for _, accepted := range []string{
		"JSONEachRow", "JSONAsObject", "CSV", "CSVWithNames",
		"TabSeparated", "TabSeparatedWithNames", "Parquet", "Avro",
	} {
		require.True(t, validate(accepted), "format %q must be accepted", accepted)
	}
	require.False(t, validate("Protobuf"), "Protobuf is not an object storage format")
	require.Contains(t, format.MarkdownDescription, "`JSONAsObject`")
}
