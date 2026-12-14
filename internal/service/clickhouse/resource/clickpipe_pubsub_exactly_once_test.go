package resource

import (
	"context"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// withPubSubExactlyOnce returns the model with source.pubsub.exactly_once set to the given value.
func withPubSubExactlyOnce(t *testing.T, model models.ClickPipeResourceModel, exactlyOnce types.Bool) models.ClickPipeResourceModel {
	t.Helper()
	ctx := context.Background()
	var sourceModel models.ClickPipeSourceModel
	require.False(t, model.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())
	var pubsubModel models.ClickPipePubSubSourceModel
	require.False(t, sourceModel.PubSub.As(ctx, &pubsubModel, basetypes.ObjectAsOptions{}).HasError())
	pubsubModel.ExactlyOnce = exactlyOnce
	sourceModel.PubSub = pubsubModel.ObjectValue()
	model.Source = sourceModel.ObjectValue()
	return model
}

// buildPubSubDeliveryPlan returns a minimal Pub/Sub plan with the given create-only delivery settings.
func buildPubSubDeliveryPlan(t *testing.T, exactlyOnce, enableOrdering types.Bool) models.ClickPipeResourceModel {
	t.Helper()
	plan := buildPubSubPlan(
		api.ClickPipeJSONEachRowFormat,
		"my-gcp-project",
		"events",
		api.ClickPipePubSubSeekTypeLatest,
		types.StringNull(),
		types.StringNull(),
		enableOrdering,
		types.Int64Null(),
		types.StringValue("base64-encoded-key"),
	)
	plan.Scaling = types.ObjectNull(models.ClickPipeScalingModel{}.ObjectType().AttrTypes)
	plan.State = types.StringNull()
	plan.Stopped = types.BoolNull()
	plan.Destination = types.ObjectNull(models.ClickPipeDestinationModel{}.ObjectType().AttrTypes)
	plan.FieldMappings = types.ListNull(models.ClickPipeFieldMappingModel{}.ObjectType())
	plan.Settings = types.DynamicNull()
	plan.TriggerResync = types.BoolNull()
	return withPubSubExactlyOnce(t, plan, exactlyOnce)
}

func TestExtractSourceFromPlan_PubSub_ExactlyOnceEnabled(t *testing.T) {
	plan := buildPubSubDeliveryPlan(t, types.BoolValue(true), types.BoolNull())

	diagnostics := diag.Diagnostics{}
	source := (&ClickPipeResource{}).extractSourceFromPlan(context.Background(), &diagnostics, plan, nil, false)

	require.False(t, diagnostics.HasError(), "unexpected errors: %v", diagnostics.Errors())
	require.NotNil(t, source.PubSub.ExactlyOnce)
	assert.True(t, *source.PubSub.ExactlyOnce)
}

func TestExtractSourceFromPlan_PubSub_ExactlyOnceNull(t *testing.T) {
	plan := buildPubSubDeliveryPlan(t, types.BoolNull(), types.BoolNull())

	diagnostics := diag.Diagnostics{}
	source := (&ClickPipeResource{}).extractSourceFromPlan(context.Background(), &diagnostics, plan, nil, false)

	require.False(t, diagnostics.HasError(), "unexpected errors: %v", diagnostics.Errors())
	assert.Nil(t, source.PubSub.ExactlyOnce)
}

// exactly_once is create-only: the API rejects it on PATCH even when unchanged, so Update must not send it.
func TestClickPipeUpdate_PubSubExactlyOnceOmitted(t *testing.T) {
	state := withPubSubExactlyOnce(t,
		pubsubUpdateModel(api.ClickPipeAuthenticationServiceAccount, types.StringValue("same-key"), types.Int64Value(60)),
		types.BoolValue(true),
	)
	plan := withPubSubExactlyOnce(t,
		pubsubUpdateModel(api.ClickPipeAuthenticationServiceAccount, types.StringValue("same-key"), types.Int64Value(120)),
		types.BoolValue(true),
	)

	body := driveClickPipePubSubUpdate(t, state, plan)

	assert.JSONEq(t, `{"source":{"pubsub":{"authentication":"SERVICE_ACCOUNT","ackDeadline":120}}}`, body)
}

func TestClickPipeResource_syncClickPipeState_PubSubExactlyOnce(t *testing.T) {
	enabled := true
	tests := []struct {
		name     string
		returned *bool
		state    types.Bool
		want     types.Bool
	}{
		{name: "returned as enabled", returned: &enabled, state: types.BoolNull(), want: types.BoolValue(true)},
		{name: "omitted and not configured", state: types.BoolNull(), want: types.BoolNull()},
		{name: "omitted and configured as false", state: types.BoolValue(false), want: types.BoolValue(false)},
		{name: "omitted although the state says enabled", state: types.BoolValue(true), want: types.BoolNull()},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			state := buildPubSubDeliveryPlan(t, test.state, types.BoolNull())

			mc := minimock.NewController(t)
			apiClientMock := api.NewClientMock(mc).
				GetClickPipeMock.
				Expect(ctx, state.ServiceID.ValueString(), state.ID.ValueString()).
				Return(&api.ClickPipe{
					ID:    "test-pipe-id",
					Name:  "test-pubsub",
					State: api.ClickPipeRunningState,
					Source: api.ClickPipeSource{
						PubSub: &api.ClickPipePubSubSource{
							Format:         api.ClickPipeJSONEachRowFormat,
							ProjectID:      "my-gcp-project",
							Topic:          "events",
							Authentication: api.ClickPipeAuthenticationServiceAccount,
							SeekType:       api.ClickPipePubSubSeekTypeLatest,
							ExactlyOnce:    test.returned,
						},
					},
					Destination: api.ClickPipeDestination{Database: "default"},
				}, nil)

			r := &ClickPipeResource{client: apiClientMock}
			require.NoError(t, r.syncClickPipeState(ctx, &state))

			var sourceModel models.ClickPipeSourceModel
			require.False(t, state.Source.As(ctx, &sourceModel, basetypes.ObjectAsOptions{}).HasError())
			var pubsubModel models.ClickPipePubSubSourceModel
			require.False(t, sourceModel.PubSub.As(ctx, &pubsubModel, basetypes.ObjectAsOptions{}).HasError())
			assert.Equal(t, test.want, pubsubModel.ExactlyOnce)
		})
	}
}

func validatePubSubExactlyOnceConfig(t *testing.T, configModel models.ClickPipeResourceModel) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	clickPipeResource := &ClickPipeResource{}
	schemaResponse := &resource.SchemaResponse{}
	clickPipeResource.Schema(ctx, resource.SchemaRequest{}, schemaResponse)
	require.False(t, schemaResponse.Diagnostics.HasError(), "building resource schema failed: %v", schemaResponse.Diagnostics.Errors())

	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	setDiagnostics := plan.Set(ctx, &configModel)
	require.False(t, setDiagnostics.HasError(), "encoding config failed: %v", setDiagnostics.Errors())
	config := tfsdk.Config{Schema: schemaResponse.Schema, Raw: plan.Raw}
	validationResponse := &resource.ValidateConfigResponse{}
	pubsubExactlyOnceValidator{}.ValidateResource(ctx, resource.ValidateConfigRequest{Config: config}, validationResponse)

	return validationResponse.Diagnostics
}

func TestClickPipeResource_ValidatesPubSubExactlyOnceWithOrdering(t *testing.T) {
	tests := []struct {
		name           string
		exactlyOnce    types.Bool
		enableOrdering types.Bool
		wantError      bool
	}{
		{
			name:           "exactly-once with ordering",
			exactlyOnce:    types.BoolValue(true),
			enableOrdering: types.BoolValue(true),
			wantError:      true,
		},
		{
			name:           "exactly-once without ordering",
			exactlyOnce:    types.BoolValue(true),
			enableOrdering: types.BoolNull(),
		},
		{
			name:           "exactly-once with ordering disabled",
			exactlyOnce:    types.BoolValue(true),
			enableOrdering: types.BoolValue(false),
		},
		{
			name:           "ordering without exactly-once",
			exactlyOnce:    types.BoolNull(),
			enableOrdering: types.BoolValue(true),
		},
		{
			name:           "ordering with exactly-once disabled",
			exactlyOnce:    types.BoolValue(false),
			enableOrdering: types.BoolValue(true),
		},
		{
			name:           "unknown exactly-once is deferred",
			exactlyOnce:    types.BoolUnknown(),
			enableOrdering: types.BoolValue(true),
		},
		{
			name:           "unknown ordering is deferred",
			exactlyOnce:    types.BoolValue(true),
			enableOrdering: types.BoolUnknown(),
		},
		{
			name:           "neither set",
			exactlyOnce:    types.BoolNull(),
			enableOrdering: types.BoolNull(),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diagnostics := validatePubSubExactlyOnceConfig(t, buildPubSubDeliveryPlan(t, test.exactlyOnce, test.enableOrdering))
			assert.Equal(t, test.wantError, diagnostics.HasError())
			if test.wantError {
				assert.Contains(t, diagnostics.Errors()[0].Detail(), "exactly_once = true cannot be combined with enable_ordering = true")
			}
		})
	}
}

func TestClickPipeResource_RegistersPubSubExactlyOnceValidator(t *testing.T) {
	validators := (&ClickPipeResource{}).ConfigValidators(context.Background())

	assert.Contains(t, validators, pubsubExactlyOnceValidator{})
}
