package resource

import (
	"context"
	"testing"
	"time"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// withPostgresAttribute returns a copy of the model with one Postgres source attribute replaced.
func withPostgresAttribute(ctx context.Context, t *testing.T, m models.ClickPipeResourceModel, name string, value attr.Value) models.ClickPipeResourceModel {
	t.Helper()

	var src models.ClickPipeSourceModel
	require.False(t, m.Source.As(ctx, &src, basetypes.ObjectAsOptions{}).HasError())
	attrs := src.Postgres.Attributes()
	attrs[name] = value
	src.Postgres = types.ObjectValueMust(models.ClickPipePostgresSourceModel{}.ObjectType().AttrTypes, attrs)
	m.Source = src.ObjectValue()
	return m
}

// capturePostgresUpdate drives Update from state to plan and returns the single PATCH payload sent.
func capturePostgresUpdate(ctx context.Context, t *testing.T, state, plan models.ClickPipeResourceModel) api.ClickPipeUpdate {
	t.Helper()

	apiPipe := postgresAPIPipe(api.ClickPipeRunningState, "users")
	var captured []api.ClickPipeUpdate
	mock := api.NewClientMock(minimock.NewController(t))
	mock.UpdateClickPipeMock.Set(func(_ context.Context, _, _ string, update api.ClickPipeUpdate) (*api.ClickPipe, error) {
		captured = append(captured, update)
		return apiPipe, nil
	})
	mock.WaitForClickPipeStateMock.Set(func(_ context.Context, _, _ string, _ func(string) bool, _ time.Duration) (*api.ClickPipe, error) {
		return apiPipe, nil
	})
	mock.GetClickPipeMock.Set(func(_ context.Context, _, _ string) (*api.ClickPipe, error) {
		return apiPipe, nil
	})

	resp := driveClickPipeUpdate(ctx, t, &ClickPipeResource{client: mock}, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "update failed: %v", resp.Diagnostics.Errors())
	require.Len(t, captured, 1, "all changes must go in one PATCH")
	require.NotNil(t, captured[0].Source)
	require.NotNil(t, captured[0].Source.Postgres, "update payload carries no postgres source")
	return captured[0]
}

// The API rejects a connection change that doesn't resend credentials, so unchanged credentials must be sent with it.
func TestClickPipeUpdate_PostgresConnectionChangeResendsCredentials(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		attribute string
		value     attr.Value
	}{
		{attribute: "host", value: types.StringValue("new-host.example.com")},
		{attribute: "port", value: types.Int64Value(6543)},
		{attribute: "tls_host", value: types.StringValue("tls.example.com")},
		{attribute: "ca_certificate", value: types.StringValue("PEM-CA")},
		{attribute: "disable_tls", value: types.BoolValue(true)},
		{attribute: "skip_cert_verification", value: types.BoolValue(true)},
	}
	for _, tt := range tests {
		t.Run(tt.attribute, func(t *testing.T) {
			state := postgresUpdateModel(ctx, t, "users")
			plan := withPostgresAttribute(ctx, t, postgresUpdateModel(ctx, t, "users"), tt.attribute, tt.value)

			pg := capturePostgresUpdate(ctx, t, state, plan).Source.Postgres

			require.NotNil(t, pg.Credentials, "credentials must be resent when %s changes", tt.attribute)
			assert.Equal(t, "user", pg.Credentials.Username)
			assert.Equal(t, "pass", pg.Credentials.Password)
		})
	}
}

func TestClickPipeUpdate_PostgresNonConnectionChangeOmitsCredentials(t *testing.T) {
	ctx := context.Background()
	state := postgresUpdateModel(ctx, t, "users")
	plan := withPostgresAttribute(ctx, t, postgresUpdateModel(ctx, t, "users"), "database", types.StringValue("otherdb"))

	pg := capturePostgresUpdate(ctx, t, state, plan).Source.Postgres

	assert.Equal(t, "otherdb", pg.Database)
	assert.Nil(t, pg.Credentials, "unchanged credentials must be omitted when the connection is unchanged")
}

func TestClickPipeUpdate_PostgresConnectionChangeResendsWriteOnlyPassword(t *testing.T) {
	ctx := context.Background()
	state := postgresWriteOnlyModel(ctx, t, postgresWriteOnlyModelArgs{
		username:          "user",
		passwordWO:        types.StringNull(),
		passwordWOVersion: 1,
		caCertificate:     types.StringNull(),
	})
	plan := withPostgresAttribute(ctx, t, postgresWriteOnlyModel(ctx, t, postgresWriteOnlyModelArgs{
		username:          "user",
		passwordWO:        types.StringValue("secret"),
		passwordWOVersion: 1,
		caCertificate:     types.StringNull(),
	}), "host", types.StringValue("new-host.example.com"))

	pg := capturePostgresUpdate(ctx, t, state, plan).Source.Postgres

	require.NotNil(t, pg.Credentials, "credentials must be resent when the host changes")
	assert.Equal(t, "secret", pg.Credentials.Password, "password_wo from config must be sent as password")
}

// nullSourceObject returns an object of the given type with every attribute null, except the overrides.
func nullSourceObject(ctx context.Context, t *testing.T, attrTypes map[string]attr.Type, overrides map[string]attr.Value) types.Object {
	t.Helper()

	attrs := make(map[string]attr.Value, len(attrTypes))
	for name, attrType := range attrTypes {
		value, err := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), nil))
		require.NoError(t, err)
		attrs[name] = value
	}
	for name, value := range overrides {
		attrs[name] = value
	}
	return types.ObjectValueMust(attrTypes, attrs)
}

func TestDBConnectionChanged(t *testing.T) {
	ctx := context.Background()
	mysql := models.ClickPipeMySQLSourceModel{}.ObjectType().AttrTypes
	mongodb := models.ClickPipeMongoDBSourceModel{}.ObjectType().AttrTypes
	tests := []struct {
		name      string
		attrTypes map[string]attr.Type
		attribute string
		value     attr.Value
		expected  bool
	}{
		{name: "MySQL host", attrTypes: mysql, attribute: "host", value: types.StringValue("mysql.example.com"), expected: true},
		{name: "MySQL port", attrTypes: mysql, attribute: "port", value: types.Int64Value(3307), expected: true},
		{name: "MySQL tls_host", attrTypes: mysql, attribute: "tls_host", value: types.StringValue("tls.example.com"), expected: true},
		{name: "MySQL ca_certificate", attrTypes: mysql, attribute: "ca_certificate", value: types.StringValue("PEM-CA"), expected: true},
		{name: "MySQL disable_tls", attrTypes: mysql, attribute: "disable_tls", value: types.BoolValue(true), expected: true},
		{name: "MySQL skip_cert_verification", attrTypes: mysql, attribute: "skip_cert_verification", value: types.BoolValue(true), expected: true},
		{name: "MySQL authentication", attrTypes: mysql, attribute: "authentication", value: types.StringValue("IAM_ROLE"), expected: true},
		{name: "MySQL server_id", attrTypes: mysql, attribute: "server_id", value: types.Int64Value(42), expected: false},
		{name: "MongoDB uri", attrTypes: mongodb, attribute: "uri", value: types.StringValue("mongodb+srv://other.example.net/db"), expected: true},
		{name: "MongoDB tls_host", attrTypes: mongodb, attribute: "tls_host", value: types.StringValue("tls.example.com"), expected: true},
		{name: "MongoDB ca_certificate", attrTypes: mongodb, attribute: "ca_certificate", value: types.StringValue("PEM-CA"), expected: true},
		{name: "MongoDB disable_tls", attrTypes: mongodb, attribute: "disable_tls", value: types.BoolValue(true), expected: true},
		{name: "MongoDB skip_cert_verification", attrTypes: mongodb, attribute: "skip_cert_verification", value: types.BoolValue(true), expected: true},
		{name: "MongoDB read_preference", attrTypes: mongodb, attribute: "read_preference", value: types.StringValue("secondary"), expected: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := nullSourceObject(ctx, t, tt.attrTypes, nil)
			plan := nullSourceObject(ctx, t, tt.attrTypes, map[string]attr.Value{tt.attribute: tt.value})

			assert.Equal(t, tt.expected, dbConnectionChanged(plan, state))
			assert.False(t, dbConnectionChanged(state, state), "identical objects must not count as a connection change")
		})
	}
}
