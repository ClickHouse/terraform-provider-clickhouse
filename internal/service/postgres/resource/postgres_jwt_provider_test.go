package resource

import (
	"errors"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/postgres/resource/models"
)

const (
	testJWTPostgresID = "1b4e28ba-2fa1-4d3b-a3f5-ef19b5a7633b"
	testJWTProviderID = "964f3abc-1baa-8a56-9631-81503e5de265"
	testJWTIssuer     = "https://auth.example.com"
	testJWTJWKSURL    = "https://auth.example.com/.well-known/jwks.json"
)

var testJWTSubjects = map[string]string{"service-account-1": "app_role"}

func jwtSubjects(t *testing.T, subjects map[string]string) types.Map {
	t.Helper()
	m, diags := types.MapValueFrom(t.Context(), types.StringType, subjects)
	require.False(t, diags.HasError(), "%v", diags)
	return m
}

func jwtProviderModel(t *testing.T, subjects map[string]string) models.PostgresJWTProviderResourceModel {
	t.Helper()
	return models.PostgresJWTProviderResourceModel{
		PostgresID: types.StringValue(testJWTPostgresID),
		ID:         types.StringValue(testJWTProviderID),
		Issuer:     types.StringValue(testJWTIssuer),
		Audience:   types.StringValue(testJWTPostgresID),
		JWKSURL:    types.StringValue(testJWTJWKSURL),
		Subjects:   jwtSubjects(t, subjects),
		CreatedAt:  types.StringValue("2026-12-15T00:00:00Z"),
	}
}

func jwtProviderResponse(model models.PostgresJWTProviderResourceModel, subjects map[string]string) *api.PostgresJWTProvider {
	return &api.PostgresJWTProvider{
		ID: testJWTProviderID, Issuer: testJWTIssuer,
		Audience: model.Audience.ValueString(), JWKSURL: model.JWKSURL.ValueString(),
		Subjects: subjects, CreatedAt: "2026-12-15T00:00:00Z",
	}
}

func TestPostgresJWTProviderStringValidators(t *testing.T) {
	ctx := t.Context()
	s := resourceSchema(ctx, t, &PostgresJWTProviderResource{})
	validate := func(attribute, value string) validator.StringResponse {
		var resp validator.StringResponse
		for _, v := range s.Schema.Attributes[attribute].(schema.StringAttribute).Validators {
			v.ValidateString(ctx, validator.StringRequest{Path: path.Root(attribute), ConfigValue: types.StringValue(value)}, &resp)
		}
		return resp
	}

	for _, attribute := range []string{"issuer", "audience"} {
		for _, ok := range []string{testJWTIssuer, "my-audience", strings.Repeat("a", 255)} {
			require.False(t, validate(attribute, ok).Diagnostics.HasError(), "%s %q", attribute, ok)
		}
		for _, bad := range []string{"", "has space", " leading", "caf\u00e9", strings.Repeat("a", 256)} {
			require.True(t, validate(attribute, bad).Diagnostics.HasError(), "%s %q", attribute, bad)
		}
	}

	for _, ok := range []string{
		testJWTJWKSURL, "https://auth.example.com", "https://auth.example.com:8443/keys?tenant=a", "https://[2001:db8::1]/keys",
	} {
		require.False(t, validate("jwks_url", ok).Diagnostics.HasError(), ok)
	}
	for _, bad := range []string{
		"", "https://", "http://auth.example.com/keys", "auth.example.com/keys",
		"https://auth.example.com/keys#fragment", "https://auth.example.com/ keys",
		"https://:443/keys", "https://auth.example.com:65536/keys", "https://auth.example.com:/keys",
		"https://auth.example.com:not-a-port/keys", "https:///keys",
		"https://auth.example.com/%zz",
		"https://auth.example.com/" + strings.Repeat("a", 2048),
	} {
		require.True(t, validate("jwks_url", bad).Diagnostics.HasError(), bad)
	}

	withCredentials := validate("jwks_url", "https://user:hunter2@auth.example.com/keys")
	require.True(t, withCredentials.Diagnostics.HasError())
	for _, d := range withCredentials.Diagnostics {
		require.NotContains(t, d.Summary()+d.Detail(), "hunter2")
	}
}

func TestPostgresJWKSURLValidatorSkipsNullAndUnknown(t *testing.T) {
	v := postgresJWKSURLValidator{}
	require.Equal(t, v.Description(t.Context()), v.MarkdownDescription(t.Context()))
	for _, value := range []types.String{types.StringNull(), types.StringUnknown()} {
		var resp validator.StringResponse
		v.ValidateString(t.Context(), validator.StringRequest{Path: path.Root("jwks_url"), ConfigValue: value}, &resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", value)
	}
}

func TestPostgresJWTProviderMetadataAndConfigure(t *testing.T) {
	ctx := t.Context()
	var meta resource.MetadataResponse
	NewPostgresJWTProviderResource().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "clickhouse"}, &meta)
	require.Equal(t, postgresJWTProviderResourceName, meta.TypeName)

	client := api.NewClientMock(minimock.NewController(t))
	for _, tc := range []struct {
		name       string
		data       any
		wantErr    string
		wantClient bool
	}{
		{name: "before the provider is configured"},
		{name: "wrong provider data", data: "not provider data", wantErr: "Unexpected provider data"},
		{name: "no API credentials", data: &service.ProviderData{}, wantErr: "ClickHouse Cloud API not configured"},
		{name: "configured", data: &service.ProviderData{API: client}, wantClient: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &PostgresJWTProviderResource{}
			var resp resource.ConfigureResponse
			r.Configure(ctx, resource.ConfigureRequest{ProviderData: tc.data}, &resp)
			if tc.wantErr == "" {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			} else {
				require.Len(t, resp.Diagnostics.Errors(), 1)
				require.Equal(t, tc.wantErr, resp.Diagnostics.Errors()[0].Summary())
			}
			require.Equal(t, tc.wantClient, r.client != nil)
		})
	}
}

func TestPostgresJWTProviderSubjectsValidators(t *testing.T) {
	ctx := t.Context()
	s := resourceSchema(ctx, t, &PostgresJWTProviderResource{})
	hasError := func(subjects types.Map) bool {
		var resp validator.MapResponse
		for _, v := range s.Schema.Attributes["subjects"].(schema.MapAttribute).Validators {
			v.ValidateMap(ctx, validator.MapRequest{Path: path.Root("subjects"), ConfigValue: subjects}, &resp)
		}
		return resp.Diagnostics.HasError()
	}
	elements := func(values map[string]attr.Value) types.Map {
		return types.MapValueMust(types.StringType, values)
	}

	tooMany := map[string]string{}
	for i := range 101 {
		tooMany[strings.Repeat("s", i+1)] = "app_role"
	}
	for name, tc := range map[string]struct {
		subjects types.Map
		wantErr  bool
	}{
		"valid":           {subjects: jwtSubjects(t, map[string]string{"service-account-1": "app_role", "sub": "role with space"})},
		"null map":        {subjects: types.MapNull(types.StringType)},
		"unknown map":     {subjects: types.MapUnknown(types.StringType)},
		"unknown element": {subjects: elements(map[string]attr.Value{"sub": types.StringUnknown()})},
		"null element":    {subjects: elements(map[string]attr.Value{"sub": types.StringNull()}), wantErr: true},
		"empty":           {subjects: jwtSubjects(t, map[string]string{}), wantErr: true},
		"too many":        {subjects: jwtSubjects(t, tooMany), wantErr: true},
		"subject space":   {subjects: jwtSubjects(t, map[string]string{"has space": "app_role"}), wantErr: true},
		"dropped subject": {subjects: jwtSubjects(t, map[string]string{"__proto__": "app_role", "sub": "app_role"}), wantErr: true},
		"reserved role":   {subjects: jwtSubjects(t, map[string]string{"sub": "postgres"}), wantErr: true},
		"jwt group":       {subjects: jwtSubjects(t, map[string]string{"sub": "chpg_jwt"}), wantErr: true},
		"empty role":      {subjects: jwtSubjects(t, map[string]string{"sub": ""}), wantErr: true},
		"trailing space":  {subjects: jwtSubjects(t, map[string]string{"sub": "app_role "}), wantErr: true},
		"long role":       {subjects: jwtSubjects(t, map[string]string{"sub": strings.Repeat("r", 64)}), wantErr: true},
	} {
		require.Equal(t, tc.wantErr, hasError(tc.subjects), name)
	}
}

func TestPostgresJWTProviderCreate(t *testing.T) {
	for name, subjects := range map[string]map[string]string{"with subjects": testJWTSubjects, "without subjects": nil} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			client := api.NewClientMock(minimock.NewController(t))
			r := &PostgresJWTProviderResource{client: client}
			s := resourceSchema(ctx, t, r)
			want := jwtProviderModel(t, subjects)
			client.CreatePostgresJWTProviderMock.Expect(ctx, testJWTPostgresID, api.PostgresJWTProviderCreate{
				Issuer: testJWTIssuer, Audience: testJWTPostgresID, JWKSURL: testJWTJWKSURL, Subjects: subjects,
			}).Return(jwtProviderResponse(want, subjects), nil)

			planned := want
			planned.ID, planned.CreatedAt = types.StringUnknown(), types.StringUnknown()
			plan := encodeState(ctx, t, s, planned)
			resp := resource.CreateResponse{State: emptyState(ctx, s)}
			r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: plan.Raw}}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got models.PostgresJWTProviderResourceModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			require.Equal(t, want, got)
		})
	}
}

func TestPostgresJWTProviderCreateErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		existing   []api.PostgresJWTProvider
		listErr    error
		wantDetail string
		noDetail   string
	}{
		{
			name: "conflict names the provider to import",
			err:  errors.New("status: 409, body: conflict"),
			existing: []api.PostgresJWTProvider{
				{ID: "other", Issuer: testJWTIssuer, Audience: "other-audience"},
				{ID: testJWTProviderID, Issuer: testJWTIssuer, Audience: testJWTPostgresID},
			},
			wantDetail: "terraform import clickhouse_postgres_jwt_provider.<name> " + testJWTPostgresID + ":" + testJWTProviderID,
		},
		{
			name:       "conflict without a readable list",
			err:        errors.New("status: 409, body: conflict"),
			listErr:    errors.New("status: 500, body: boom"),
			wantDetail: "already has a JWT provider with issuer",
			noDetail:   "terraform import",
		},
		{
			name:       "forbidden names the plan",
			err:        errors.New("status: 403, body: forbidden"),
			wantDetail: "included in its plan, and the API key needs permission to manage",
		},
		{
			name:       "bad request keeps the server message",
			err:        errors.New(`status: 400, body: {"error":"BAD_REQUEST: Could not reach the JWKS URL"}`),
			wantDetail: "Could not reach the JWKS URL",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			client := api.NewClientMock(minimock.NewController(t))
			r := &PostgresJWTProviderResource{client: client}
			s := resourceSchema(ctx, t, r)
			client.CreatePostgresJWTProviderMock.Return(nil, tc.err)
			if api.IsConflict(tc.err) {
				client.ListPostgresJWTProvidersMock.Expect(ctx, testJWTPostgresID).Return(tc.existing, tc.listErr)
			}

			planned := jwtProviderModel(t, nil)
			planned.ID, planned.CreatedAt = types.StringUnknown(), types.StringUnknown()
			plan := encodeState(ctx, t, s, planned)
			resp := resource.CreateResponse{State: emptyState(ctx, s)}
			r.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: plan.Raw}}, &resp)

			require.True(t, resp.State.Raw.IsNull())
			errs := resp.Diagnostics.Errors()
			require.Len(t, errs, 1)
			require.Contains(t, errs[0].Detail(), tc.wantDetail)
			if tc.noDetail != "" {
				require.NotContains(t, errs[0].Detail(), tc.noDetail)
			}
		})
	}
}

func TestPostgresJWTProviderRead(t *testing.T) {
	drifted := jwtProviderResponse(jwtProviderModel(t, nil), nil)
	drifted.Audience = "changed"
	for _, tc := range []struct {
		name       string
		got        *api.PostgresJWTProvider
		err        error
		removed    bool
		wantDetail string
	}{
		{name: "refreshes drift", got: drifted},
		{name: "removed when gone", err: errors.New("status: 404, body: not found"), removed: true},
		{name: "API error", err: errors.New("status: 500, body: boom"), wantDetail: "status: 500"},
		{
			name:       "forbidden names view permission, not the plan",
			err:        errors.New("status: 403, body: forbidden"),
			wantDetail: "enabled for the organization, and the API key needs permission to view",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			client := api.NewClientMock(minimock.NewController(t))
			r := &PostgresJWTProviderResource{client: client}
			s := resourceSchema(ctx, t, r)
			client.GetPostgresJWTProviderMock.Expect(ctx, testJWTPostgresID, testJWTProviderID).Return(tc.got, tc.err)

			state := encodeState(ctx, t, s, jwtProviderModel(t, testJWTSubjects))
			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			require.Equal(t, tc.removed, resp.State.Raw.IsNull())
			if tc.wantDetail != "" {
				errs := resp.Diagnostics.Errors()
				require.Len(t, errs, 1)
				require.Contains(t, errs[0].Detail(), tc.wantDetail)
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.got != nil {
				var got models.PostgresJWTProviderResourceModel
				require.False(t, resp.State.Get(ctx, &got).HasError())
				require.Equal(t, "changed", got.Audience.ValueString())
				require.True(t, got.Subjects.IsNull())
			}
		})
	}
}

func TestPostgresJWTProviderUpdateSendsOnlyChanges(t *testing.T) {
	audience, jwksURL := "other", "https://auth.example.com/keys"
	var noSubjects map[string]string
	otherSubjects := map[string]string{"other-sub": "other_role"}

	for _, tc := range []struct {
		name     string
		change   func(*models.PostgresJWTProviderResourceModel)
		subjects map[string]string
		want     api.PostgresJWTProviderUpdate
	}{
		{
			name:     "audience",
			change:   func(m *models.PostgresJWTProviderResourceModel) { m.Audience = types.StringValue(audience) },
			subjects: testJWTSubjects,
			want:     api.PostgresJWTProviderUpdate{Audience: &audience},
		},
		{
			name:     "JWKS URL",
			change:   func(m *models.PostgresJWTProviderResourceModel) { m.JWKSURL = types.StringValue(jwksURL) },
			subjects: testJWTSubjects,
			want:     api.PostgresJWTProviderUpdate{JWKSURL: &jwksURL},
		},
		{
			name:     "subjects replaced",
			change:   func(m *models.PostgresJWTProviderResourceModel) { m.Subjects = jwtSubjects(t, otherSubjects) },
			subjects: otherSubjects,
			want:     api.PostgresJWTProviderUpdate{Subjects: &otherSubjects},
		},
		{
			name:   "subjects removed",
			change: func(m *models.PostgresJWTProviderResourceModel) { m.Subjects = types.MapNull(types.StringType) },
			want:   api.PostgresJWTProviderUpdate{Subjects: &noSubjects},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			client := api.NewClientMock(minimock.NewController(t))
			r := &PostgresJWTProviderResource{client: client}
			s := resourceSchema(ctx, t, r)

			prior := jwtProviderModel(t, testJWTSubjects)
			planned := prior
			tc.change(&planned)
			client.UpdatePostgresJWTProviderMock.Expect(ctx, testJWTPostgresID, testJWTProviderID, tc.want).
				Return(jwtProviderResponse(planned, tc.subjects), nil)

			state := encodeState(ctx, t, s, prior)
			plan := encodeState(ctx, t, s, planned)
			resp := resource.UpdateResponse{State: state}
			r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: plan.Raw}, State: state}, &resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

			var got models.PostgresJWTProviderResourceModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			require.Equal(t, planned, got)
		})
	}
}

func TestPostgresJWTProviderUpdateConflict(t *testing.T) {
	ctx := t.Context()
	client := api.NewClientMock(minimock.NewController(t))
	r := &PostgresJWTProviderResource{client: client}
	s := resourceSchema(ctx, t, r)
	taken := "taken"
	client.UpdatePostgresJWTProviderMock.Expect(ctx, testJWTPostgresID, testJWTProviderID, api.PostgresJWTProviderUpdate{Audience: &taken}).
		Return(nil, errors.New("status: 409, body: conflict"))

	prior := jwtProviderModel(t, nil)
	planned := prior
	planned.Audience = types.StringValue(taken)
	state := encodeState(ctx, t, s, prior)
	plan := encodeState(ctx, t, s, planned)
	resp := resource.UpdateResponse{State: state}
	r.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s.Schema, Raw: plan.Raw}, State: state}, &resp)

	errs := resp.Diagnostics.Errors()
	require.Len(t, errs, 1)
	require.Contains(t, errs[0].Detail(), `already has another JWT provider with issuer "https://auth.example.com" and audience "taken"`)
	var got models.PostgresJWTProviderResourceModel
	require.False(t, resp.State.Get(ctx, &got).HasError())
	require.Equal(t, prior, got, "a failed update keeps the prior state")
}

func TestPostgresJWTProviderDelete(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		wantDetail string
	}{
		{name: "deleted"},
		{name: "API error", err: errors.New("status: 400, body: read replica"), wantDetail: "read replica"},
		{
			name:       "forbidden names manage permission, not the plan",
			err:        errors.New("status: 403, body: forbidden"),
			wantDetail: "enabled for the organization, and the API key needs permission to manage",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			client := api.NewClientMock(minimock.NewController(t))
			r := &PostgresJWTProviderResource{client: client}
			s := resourceSchema(ctx, t, r)
			client.DeletePostgresJWTProviderMock.Expect(ctx, testJWTPostgresID, testJWTProviderID).Return(tc.err)

			state := encodeState(ctx, t, s, jwtProviderModel(t, nil))
			resp := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
			if tc.wantDetail == "" {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				return
			}
			errs := resp.Diagnostics.Errors()
			require.Len(t, errs, 1)
			require.Contains(t, errs[0].Detail(), tc.wantDetail)
		})
	}
}

func TestPostgresJWTProviderImportState(t *testing.T) {
	ctx := t.Context()
	r := &PostgresJWTProviderResource{}
	s := resourceSchema(ctx, t, r)
	for _, tc := range []struct {
		id      string
		wantErr bool
	}{
		{id: testJWTPostgresID + ":" + testJWTProviderID},
		{id: testJWTPostgresID, wantErr: true},
		{id: testJWTPostgresID + ":my-provider", wantErr: true},
		{id: "pg-1:" + testJWTProviderID, wantErr: true},
		{id: testJWTPostgresID + ":" + testJWTProviderID + "?x=", wantErr: true},
	} {
		t.Run(tc.id, func(t *testing.T) {
			resp := resource.ImportStateResponse{State: emptyState(ctx, s)}
			r.ImportState(ctx, resource.ImportStateRequest{ID: tc.id}, &resp)
			require.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			if tc.wantErr {
				return
			}
			var got models.PostgresJWTProviderResourceModel
			require.False(t, resp.State.Get(ctx, &got).HasError())
			require.Equal(t, testJWTPostgresID, got.PostgresID.ValueString())
			require.Equal(t, testJWTProviderID, got.ID.ValueString())
		})
	}
}
