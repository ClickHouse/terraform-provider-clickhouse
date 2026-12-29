package resource

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

const kinesisTestIAMRole = "arn:aws:iam::123456789012:role/clickpipes"

// withKinesisTimestamp switches the Kinesis source of model to AT_TIMESTAMP at timestamp.
func withKinesisTimestamp(t *testing.T, model models.ClickPipeResourceModel, timestamp string) models.ClickPipeResourceModel {
	t.Helper()
	ctx := context.Background()

	var sourceModel models.ClickPipeSourceModel
	require.False(t, model.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())

	attrs := sourceModel.Kinesis.Attributes()
	attrs["iterator_type"] = types.StringValue(api.ClickPipeKinesisAtTimestampIteratorType)
	attrs["timestamp"] = types.StringValue(timestamp)
	sourceModel.Kinesis = types.ObjectValueMust(sourceModel.Kinesis.AttributeTypes(ctx), attrs)

	model.Source = sourceModel.ObjectValue()
	return model
}

// syncedKinesisTimestamp runs syncClickPipeState against an API response carrying timestamp
// and returns the timestamp attribute that ends up in state.
func syncedKinesisTimestamp(t *testing.T, state models.ClickPipeResourceModel, timestamp *int64) types.String {
	t.Helper()
	ctx := context.Background()

	response := kinesisAPIResponse(api.ClickPipeAuthenticationIAMRole, strPtr(kinesisTestIAMRole))
	response.Source.Kinesis.IteratorType = api.ClickPipeKinesisAtTimestampIteratorType
	response.Source.Kinesis.Timestamp = timestamp

	mc := minimock.NewController(t)
	apiClientMock := api.NewClientMock(mc).
		GetClickPipeMock.
		Expect(ctx, state.ServiceID.ValueString(), state.ID.ValueString()).
		Return(response, nil)
	r := &ClickPipeResource{client: apiClientMock}

	require.NoError(t, r.syncClickPipeState(ctx, &state))

	var sourceModel models.ClickPipeSourceModel
	require.False(t, state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())
	var kinesisModel models.ClickPipeKinesisSourceModel
	require.False(t, sourceModel.Kinesis.As(ctx, &kinesisModel, basetypes.ObjectAsOptions{}).HasError())
	return kinesisModel.Timestamp
}

// Each point in time has exactly one spelling, so parsing and formatting are inverses.
func TestKinesisTimestamp_RoundTrip(t *testing.T) {
	for value, unixSeconds := range map[string]int64{
		"2026-02-24T00:00":    1771891200, // the pipe from issue #847
		"2026-02-24T00:00:30": 1771891230,
		"2021-01-01T00:00":    1609459200, // the documented example
	} {
		t.Run(value, func(t *testing.T) {
			parsed, err := parseKinesisTimestamp(value)
			require.NoError(t, err)
			assert.Equal(t, unixSeconds, parsed)
			assert.Equal(t, value, formatKinesisTimestamp(unixSeconds))
		})
	}
}

func TestParseKinesisTimestamp_Rejects(t *testing.T) {
	const notADateTime = "is not a UTC date and time in the format 2021-01-01T00:00"

	for value, wantErr := range map[string]string{
		// A second spelling of a time that already has one names the spelling to use.
		"2026-02-24T00:00:00":   `must be written as "2026-02-24T00:00"`,
		"2026-02-24T00:00:30.5": `must be written as "2026-02-24T00:00:30"`,
		// Zoned values are refused rather than silently read as UTC.
		"2026-02-24T00:00:00Z":      notADateTime,
		"2026-02-24T02:00:00+02:00": notADateTime,
		"2026-02-24 00:00":          notADateTime,
		"2026-02-30T00:00":          notADateTime,
		// The raw API value is not a valid attribute value.
		"1771891200": notADateTime,
		"":           notADateTime,
	} {
		t.Run(value, func(t *testing.T) {
			_, err := parseKinesisTimestamp(value)
			assert.ErrorContains(t, err, wantErr)
		})
	}
}

func TestKinesisTimestampValidator(t *testing.T) {
	timestampPath := path.Root("source").AtName("kinesis").AtName("timestamp")
	validate := func(value types.String) diag.Diagnostics {
		resp := &validator.StringResponse{}
		kinesisTimestampValidator{}.ValidateString(
			context.Background(),
			validator.StringRequest{Path: timestampPath, ConfigValue: value},
			resp,
		)
		return resp.Diagnostics
	}

	assert.Empty(t, validate(types.StringNull()))
	assert.Empty(t, validate(types.StringUnknown()))
	assert.Empty(t, validate(types.StringValue("2026-02-24T00:00")))

	diags := validate(types.StringValue("2026-02-24T00:00:00Z"))
	require.Len(t, diags, 1)
	assert.Equal(t, diag.NewAttributeErrorDiagnostic(
		timestampPath,
		"Invalid Kinesis timestamp",
		`"2026-02-24T00:00:00Z" is not a UTC date and time in the format 2021-01-01T00:00, or 2021-01-01T00:00:30 to include seconds`,
	), diags[0])
}

// The validator only helps if the schema attribute actually carries it.
func TestClickPipeSchema_KinesisTimestampIsValidated(t *testing.T) {
	schemaResponse := &resource.SchemaResponse{}
	(&ClickPipeResource{}).Schema(context.Background(), resource.SchemaRequest{}, schemaResponse)

	source := schemaResponse.Schema.Attributes["source"].(schema.SingleNestedAttribute)
	kinesis := source.Attributes["kinesis"].(schema.SingleNestedAttribute)
	timestamp := kinesis.Attributes["timestamp"].(schema.StringAttribute)

	assert.Contains(t, timestamp.Validators, kinesisTimestampValidator{})
}

// The API validates source.kinesis.timestamp as a number, so the configured date-time has to
// go out as Unix seconds, not as the string from the configuration.
func TestExtractSourceFromPlan_KinesisTimestamp(t *testing.T) {
	ctx := context.Background()
	r := &ClickPipeResource{}
	base := buildKinesisResourceModel(api.ClickPipeAuthenticationIAMRole, types.StringNull(), types.StringNull(), types.StringValue(kinesisTestIAMRole))

	t.Run("sends Unix seconds as a JSON number", func(t *testing.T) {
		diagnostics := diag.Diagnostics{}
		source := r.extractSourceFromPlan(ctx, &diagnostics, withKinesisTimestamp(t, base, "2026-02-24T00:00"), nil, false)

		require.False(t, diagnostics.HasError(), "unexpected diagnostics: %v", diagnostics.Errors())
		require.NotNil(t, source.Kinesis.Timestamp)
		assert.Equal(t, int64(1771891200), *source.Kinesis.Timestamp)

		payload, err := json.Marshal(source.Kinesis)
		require.NoError(t, err)
		assert.Contains(t, string(payload), `"timestamp":1771891200`)
	})

	t.Run("omits the timestamp when it is not configured", func(t *testing.T) {
		diagnostics := diag.Diagnostics{}
		source := r.extractSourceFromPlan(ctx, &diagnostics, base, nil, false)

		require.False(t, diagnostics.HasError(), "unexpected diagnostics: %v", diagnostics.Errors())
		assert.Nil(t, source.Kinesis.Timestamp)

		payload, err := json.Marshal(source.Kinesis)
		require.NoError(t, err)
		assert.NotContains(t, string(payload), "timestamp")
	})

	// Create and Update both stop on the diagnostic before calling the API. The source must
	// still come back non-nil, because the update paths read it before checking diagnostics.
	for name, isUpdate := range map[string]bool{"create": false, "update": true} {
		t.Run("reports a timestamp it cannot convert on "+name, func(t *testing.T) {
			diagnostics := diag.Diagnostics{}
			source := r.extractSourceFromPlan(ctx, &diagnostics, withKinesisTimestamp(t, base, "2026-02-24T00:00:00Z"), nil, isUpdate)

			require.True(t, diagnostics.HasError())
			assert.Equal(t, "Invalid Kinesis timestamp", diagnostics.Errors()[0].Summary())
			require.NotNil(t, source)
			assert.Nil(t, source.Kinesis.Timestamp)
		})
	}
}

func TestClickPipeResource_syncClickPipeState_KinesisTimestamp(t *testing.T) {
	// Import starts from a state with no source at all, which is the case from issue #847: a
	// pipe created in the console with AT_TIMESTAMP could not be read.
	t.Run("imported pipe gets the documented format", func(t *testing.T) {
		state := models.ClickPipeResourceModel{
			Timeouts:  clickPipeTimeouts("", ""),
			ID:        types.StringValue("test-pipe-id"),
			ServiceID: types.StringValue("service-123"),
			Source:    types.ObjectNull(models.ClickPipeSourceModel{}.ObjectType().AttrTypes),
		}

		timestamp := syncedKinesisTimestamp(t, state, int64Ptr(1771891200))

		assert.Equal(t, types.StringValue("2026-02-24T00:00"), timestamp)
	})

	// After create, Terraform fails the apply unless the value read back equals the planned one.
	t.Run("created pipe reads back the planned value", func(t *testing.T) {
		const planned = "2026-02-24T00:00:30"
		state := withKinesisTimestamp(t, getKinesisSyncState(
			api.ClickPipeAuthenticationIAMRole,
			types.ObjectNull(models.ClickPipeSourceAccessKeyModel{}.ObjectType().AttrTypes),
			types.StringValue(kinesisTestIAMRole),
		), planned)

		timestamp := syncedKinesisTimestamp(t, state, int64Ptr(1771891230))

		assert.Equal(t, types.StringValue(planned), timestamp)
	})

	t.Run("pipe without a timestamp keeps it null", func(t *testing.T) {
		state := getKinesisSyncState(
			api.ClickPipeAuthenticationIAMRole,
			types.ObjectNull(models.ClickPipeSourceAccessKeyModel{}.ObjectType().AttrTypes),
			types.StringValue(kinesisTestIAMRole),
		)

		timestamp := syncedKinesisTimestamp(t, state, nil)

		assert.True(t, timestamp.IsNull())
	})
}
