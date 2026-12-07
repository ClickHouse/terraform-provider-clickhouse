package resource

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/utils"
)

func byocRestrictedFactsObject(t *testing.T, mutate func(*models.ByocRestrictedFactsModel)) types.Object {
	t.Helper()
	facts := models.ByocRestrictedFactsModel{
		ClusterName:              types.StringValue("ra-cluster"),
		PlatformNodeGroup:        types.StringNull(),
		AvailabilityZones:        types.ListValueMust(types.StringType, []attr.Value{types.StringValue("us-east-1a"), types.StringValue("us-east-1b"), types.StringValue("us-east-1c")}),
		NamespacePrefix:          types.StringNull(),
		ExecutorRoleArn:          types.StringValue("arn:aws:iam::123456789012:role/executor"),
		NodeRoleArns:             types.ListValueMust(types.StringType, []attr.Value{types.StringValue("arn:aws:iam::123456789012:role/node")}),
		ImageMode:                types.StringValue(api.ByocImageModeDirect),
		ImageRegistry:            types.StringNull(),
		DataBucket:               types.StringValue("data"),
		BackupBucket:             types.StringValue("backup"),
		StorageRoleArn:           types.StringValue("arn:aws:iam::123456789012:role/storage"),
		ScraperEndpoint:          types.StringNull(),
		EnableMonitoring:         types.BoolValue(false),
		EnableSnapshotController: types.BoolNull(),
		EnableAutoscaler:         types.BoolNull(),
	}
	if mutate != nil {
		mutate(&facts)
	}
	obj, diags := types.ObjectValueFrom(context.Background(), models.ByocRestrictedFactsAttrTypes(), facts)
	if diags.HasError() {
		t.Fatalf("build restricted facts: %v", diags)
	}
	return obj
}

func byocRestrictedModel(t *testing.T) models.ByocInfrastructureResourceModel {
	model := byocInfraModel()
	model.ExternalID = types.StringNull()
	model.AccessModel = types.StringValue(api.ByocAccessModelRestricted)
	model.RestrictedFacts = byocRestrictedFactsObject(t, nil)
	return model
}

func byocRestrictedAPIFacts() *api.ByocRestrictedFacts {
	return &api.ByocRestrictedFacts{
		ClusterName:       "ra-cluster",
		AvailabilityZones: []string{"us-east-1a", "us-east-1b", "us-east-1c"},
		ExecutorRoleArn:   strPtr("arn:aws:iam::123456789012:role/executor"),
		NodeRoleArns:      []string{"arn:aws:iam::123456789012:role/node"},
		ImageMode:         api.ByocImageModeDirect,
		DataBucket:        "data",
		BackupBucket:      "backup",
		StorageRoleArn:    "arn:aws:iam::123456789012:role/storage",
		EnableMonitoring:  boolPtr(false),
	}
}

// byocRestrictedReportedFacts is the registration of byocRestrictedAPIFacts
// as the API reports it, with the namespace prefix it defaulted.
func byocRestrictedReportedFacts() *api.ByocReportedRestrictedFacts {
	return &api.ByocReportedRestrictedFacts{
		ClusterName:       strPtr("ra-cluster"),
		AvailabilityZones: []string{"us-east-1a", "us-east-1b", "us-east-1c"},
		NamespacePrefix:   strPtr("ns-"),
		ExecutorRoleArn:   strPtr("arn:aws:iam::123456789012:role/executor"),
		NodeRoleArns:      []string{"arn:aws:iam::123456789012:role/node"},
		ImageMode:         strPtr(api.ByocImageModeDirect),
		DataBucket:        strPtr("data"),
		BackupBucket:      strPtr("backup"),
		StorageRoleArn:    strPtr("arn:aws:iam::123456789012:role/storage"),
		EnableMonitoring:  boolPtr(false),
	}
}

func byocRestrictedRegisteredFacts(t *testing.T) types.Object {
	return byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.NamespacePrefix = types.StringValue("ns-") })
}

func byocRestrictedDetails(state string) *api.ByocInfrastructureDetails {
	facts := byocRestrictedReportedFacts()
	return &api.ByocInfrastructureDetails{
		Id:                byocInfraID,
		State:             state,
		AccountId:         "123456789012",
		RegionId:          "us-east-1",
		CloudProvider:     "aws",
		DisplayName:       "ra-us-east-1",
		EnablePrivateLink: boolPtr(false),
		AccessModel:       api.ByocAccessModelRestricted,
		RestrictedFacts:   facts,
	}
}

func byocRestrictedCreateRequest() api.ByocInfrastructureCreateRequest {
	return api.ByocInfrastructureCreateRequest{
		RegionId:        "us-east-1",
		AccountId:       "123456789012",
		AccessModel:     strPtr(api.ByocAccessModelRestricted),
		RestrictedFacts: byocRestrictedAPIFacts(),
	}
}

func TestByocInfrastructureResourceCreateRestricted(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "true")
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	model := byocRestrictedModel(t)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	// Unset mocks fail the test when called: a restricted create must not
	// wait for readiness, read tags or patch settings after create.
	mc := minimock.NewController(t)
	client := api.NewClientMock(mc)
	client.ValidateByocInfrastructureMock.
		Expect(ctx, byocValidateRequestFromCreate(byocRestrictedCreateRequest())).
		Return(passingByocValidation(), nil)
	client.CreateByocInfrastructureMock.
		Expect(ctx, byocRestrictedCreateRequest()).
		Return(&api.ByocInfrastructure{Id: byocInfraID, State: api.ByocStateAwaitingConnector, AccessModel: api.ByocAccessModelRestricted}, nil)
	client.GetByocInfrastructureMock.
		Expect(ctx, byocInfraID).
		Return(byocRestrictedDetails(api.ByocStateAwaitingConnector), nil)
	r.client = client

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Create diagnostics: %v", resp.Diagnostics)
	}

	var state models.ByocInfrastructureResourceModel
	if diags := resp.State.Get(ctx, &state); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if state.State.ValueString() != api.ByocStateAwaitingConnector {
		t.Errorf("state = %q; want %q", state.State.ValueString(), api.ByocStateAwaitingConnector)
	}
	if state.AccessModel.ValueString() != api.ByocAccessModelRestricted {
		t.Errorf("access_model = %q; want restricted", state.AccessModel.ValueString())
	}
	if want := byocRestrictedRegisteredFacts(t); !state.RestrictedFacts.Equal(want) {
		t.Errorf("restricted_facts = %v; want the registration read back: %v", state.RestrictedFacts, want)
	}
	if state.Tags.IsNull() || len(state.Tags.Elements()) != 0 {
		t.Errorf("tags = %v; want known empty map", state.Tags)
	}
}

// Tags unknown at plan time pass ValidateConfig, so Create and Update refuse
// them once they are known instead of sending them to the API.
func TestByocRestrictedRequestsRefuseTagsKnownAtApply(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "true")
	ctx := context.Background()
	tagged := byocRestrictedModel(t)
	tagged.Tags = types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringValue("byoc")})

	t.Run("create", func(t *testing.T) {
		r, schemaResp := byocInfraSchema(t)
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		if diags := plan.Set(ctx, &tagged); diags.HasError() {
			t.Fatalf("set plan: %v", diags)
		}
		// No mock is set: any API call fails the test.
		r.client = api.NewClientMock(minimock.NewController(t))

		resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Create(ctx, resource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}}, &resp)
		if !byocHasAttributeError(resp.Diagnostics, path.Root("tags")) {
			t.Fatalf("Create diagnostics = %v; want an error on tags", resp.Diagnostics)
		}
	})

	t.Run("update", func(t *testing.T) {
		state := byocRestrictedModel(t)
		_, _, diags := byocUpdateRequestFromModels(ctx, &tagged, &state)
		if !byocHasAttributeError(diags, path.Root("tags")) {
			t.Fatalf("diagnostics = %v; want an error on tags", diags)
		}
	})

	t.Run("empty tags pass", func(t *testing.T) {
		untagged := byocRestrictedModel(t)
		if _, diags := byocCreateRequestFromModel(ctx, &untagged); diags.HasError() {
			t.Fatalf("diagnostics = %v; want none for empty tags", diags)
		}
	})
}

func byocHasAttributeError(diags diag.Diagnostics, p path.Path) bool {
	for _, d := range diags.Errors() {
		if withPath, ok := d.(diag.DiagnosticWithPath); ok && withPath.Path().Equal(p) {
			return true
		}
	}
	return false
}

// The API trims facts, so an untrimmed one known only at apply time would
// read back different from the plan; Create refuses it before any call.
func TestByocInfrastructureResourceCreateRestrictedRefusesUntrimmedFacts(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "true")
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	model := byocRestrictedModel(t)
	model.SkipPreflightValidation = types.BoolValue(true)
	model.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
		f.ClusterName = types.StringValue(" ra-cluster ")
		f.DataBucket = types.StringValue("data\n")
		f.NodeRoleArns = types.ListValueMust(types.StringType, []attr.Value{types.StringValue(" arn:aws:iam::123456789012:role/node")})
		f.PlatformNodeGroup = types.StringValue("")
	})
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}
	r.client = api.NewClientMock(minimock.NewController(t))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}}, &resp)
	factsPath := path.Root("restricted_facts")
	for _, p := range []path.Path{
		factsPath.AtName("cluster_name"),
		factsPath.AtName("data_bucket"),
		factsPath.AtName("node_role_arns").AtListIndex(0),
		factsPath.AtName("platform_node_group"),
	} {
		if !byocHasAttributeError(resp.Diagnostics, p) {
			t.Errorf("Create diagnostics = %v; want an error on %s", resp.Diagnostics, p)
		}
	}
	if resp.Diagnostics.ErrorsCount() != 4 {
		t.Errorf("errors = %v; want one per untrimmed fact", resp.Diagnostics.Errors())
	}
}

func TestByocInfrastructureResourceCreateRestrictedConflictSuggestsImport(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "true")
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	model := byocRestrictedModel(t)
	model.SkipPreflightValidation = types.BoolValue(true)
	plan := tfsdk.Plan{Schema: schemaResp.Schema}
	if diags := plan.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set plan: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		CreateByocInfrastructureMock.
		Return(nil, errors.New("status: 409, body: already registered"))

	resp := resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	r.Create(ctx, resource.CreateRequest{Plan: plan, Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("Create should surface the conflict")
	}
	if detail := resp.Diagnostics.Errors()[0].Detail(); !strings.Contains(detail, "terraform import") {
		t.Errorf("detail = %q; want an import hint", detail)
	}
}

func TestByocInfrastructureResourceReadRestrictedSkipsTagsAndFillsFacts(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	// An imported state holds only the ID; Read must fill the registration.
	model := byocInfraModel()
	model.ID = types.StringValue(byocInfraID)
	model.ExternalID = types.StringNull()
	model.AccessModel = types.StringNull()
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).
		GetByocInfrastructureMock.
		Expect(ctx, byocInfraID).
		Return(byocRestrictedDetails(api.ByocStateReady), nil)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diagnostics: %v", resp.Diagnostics)
	}

	var got models.ByocInfrastructureResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if got.AccessModel.ValueString() != api.ByocAccessModelRestricted {
		t.Errorf("access_model = %v; want restricted", got.AccessModel)
	}
	if want := byocRestrictedRegisteredFacts(t); !got.RestrictedFacts.Equal(want) {
		t.Errorf("restricted_facts = %v; want the whole registration after import: %v", got.RestrictedFacts, want)
	}
	if warnings := resp.Diagnostics.Warnings(); len(warnings) != 0 {
		t.Errorf("warnings = %v; an import has nothing to drift from", warnings)
	}
}

func TestByocInfrastructureResourceReadRestrictedReadsFactsChangedOutsideTerraform(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	model := byocRestrictedModel(t)
	model.ID = types.StringValue(byocInfraID)
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	details := byocRestrictedDetails(api.ByocStateReady)
	details.RestrictedFacts.ExecutorRoleArn = strPtr("arn:aws:iam::123456789012:role/executor-moved")
	mc := minimock.NewController(t)
	r.client = api.NewClientMock(mc).GetByocInfrastructureMock.Return(details, nil)

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diagnostics: %v", resp.Diagnostics)
	}
	var got models.ByocInfrastructureResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	want := byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
		f.NamespacePrefix = types.StringValue("ns-")
		f.ExecutorRoleArn = types.StringValue("arn:aws:iam::123456789012:role/executor-moved")
	})
	if !got.RestrictedFacts.Equal(want) {
		t.Errorf("restricted_facts = %v; want the registration as the API reports it: %v", got.RestrictedFacts, want)
	}

	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v; want one for executor_role_arn, none for the defaulted namespace_prefix", warnings)
	}
	warning, ok := warnings[0].(diag.DiagnosticWithPath)
	if !ok || !warning.Path().Equal(path.Root("restricted_facts").AtName("executor_role_arn")) {
		t.Errorf("warning = %v; want it on restricted_facts.executor_role_arn", warnings[0])
	}
	if !strings.Contains(warnings[0].Detail(), `executor_role_arn = "arn:aws:iam::123456789012:role/executor-moved" instead of "arn:aws:iam::123456789012:role/executor"`) {
		t.Errorf("warning detail = %q; want the registered and the prior value", warnings[0].Detail())
	}
}

func TestByocWarnRestrictedFactsDrift(t *testing.T) {
	prior := byocRestrictedFactsObject(t, nil)
	tests := []struct {
		name      string
		prior     types.Object
		refreshed types.Object
		want      []string
	}{
		{
			name:      "unchanged",
			prior:     prior,
			refreshed: prior,
		},
		{
			name:      "defaulted fact is not drift",
			prior:     prior,
			refreshed: byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.NamespacePrefix = types.StringValue("ns-") }),
		},
		{
			name:  "changed facts warn in name order",
			prior: prior,
			refreshed: byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
				f.StorageRoleArn = types.StringValue("arn:aws:iam::123456789012:role/other")
				f.BackupBucket = types.StringValue("other-backup")
			}),
			want: []string{"backup_bucket", "storage_role_arn"},
		},
		{
			name:      "import has no prior to compare",
			prior:     types.ObjectNull(models.ByocRestrictedFactsAttrTypes()),
			refreshed: prior,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.Diagnostics
			byocWarnRestrictedFactsDrift(tt.prior, tt.refreshed, &diags)
			if diags.HasError() {
				t.Fatalf("diagnostics = %v; want warnings only", diags)
			}
			var got []string
			for _, d := range diags.Warnings() {
				got = append(got, strings.TrimSuffix(strings.TrimPrefix(d.Summary(), "restricted_facts."), " was changed outside Terraform"))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("warned facts = %v; want %v", got, tt.want)
			}
		})
	}
}

func TestByocRestrictedFactsFromReported(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		reported *api.ByocReportedRestrictedFacts
		want     types.Object
	}{
		{name: "standard", want: types.ObjectNull(models.ByocRestrictedFactsAttrTypes())},
		{name: "whole registration", reported: byocRestrictedReportedFacts(), want: byocRestrictedRegisteredFacts(t)},
		{
			name:     "unset facts are null",
			reported: &api.ByocReportedRestrictedFacts{ClusterName: strPtr("ra-cluster")},
			want: types.ObjectValueMust(models.ByocRestrictedFactsAttrTypes(), map[string]attr.Value{
				"cluster_name":               types.StringValue("ra-cluster"),
				"platform_node_group":        types.StringNull(),
				"availability_zones":         types.ListNull(types.StringType),
				"namespace_prefix":           types.StringNull(),
				"executor_role_arn":          types.StringNull(),
				"node_role_arns":             types.ListNull(types.StringType),
				"image_mode":                 types.StringNull(),
				"image_registry":             types.StringNull(),
				"data_bucket":                types.StringNull(),
				"backup_bucket":              types.StringNull(),
				"storage_role_arn":           types.StringNull(),
				"scraper_endpoint":           types.StringNull(),
				"enable_monitoring":          types.BoolNull(),
				"enable_snapshot_controller": types.BoolNull(),
				"enable_autoscaler":          types.BoolNull(),
			}),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, diags := models.ByocRestrictedFactsFromReported(ctx, tc.reported)
			if diags.HasError() {
				t.Fatalf("diagnostics: %v", diags)
			}
			if !got.Equal(tc.want) {
				t.Errorf("got %v; want %v", got, tc.want)
			}
		})
	}
}

func TestByocFactTrimmed(t *testing.T) {
	ctx := context.Background()
	for value, wantError := range map[string]bool{"data": false, "a b": false, "d": false, " data ": true, "data\n": true, "\tdata": true, "": true, " \t\n": true} {
		resp := validator.StringResponse{}
		byocFactTrimmed.ValidateString(ctx, validator.StringRequest{Path: path.Root("data_bucket"), ConfigValue: types.StringValue(value)}, &resp)
		if resp.Diagnostics.HasError() != wantError {
			t.Errorf("%q: diagnostics %v; want error %v", value, resp.Diagnostics, wantError)
		}
	}
}

func TestByocCheckRestrictedFactsUnchanged(t *testing.T) {
	facts := byocRestrictedFactsObject(t, nil)
	null := types.ObjectNull(models.ByocRestrictedFactsAttrTypes())

	cases := []struct {
		name         string
		planned      types.Object
		prior        types.Object
		wantSummary  string
		wantAttrPath string
	}{
		{name: "unchanged", planned: facts, prior: facts},
		{name: "unknown fact", planned: byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.DataBucket = types.StringUnknown() }), prior: facts},

		{
			name:         "changed fact",
			planned:      byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.ClusterName = types.StringValue("other") }),
			prior:        facts,
			wantSummary:  "restricted_facts.cluster_name can't change after create",
			wantAttrPath: "restricted_facts.cluster_name",
		},
		{
			name: "changed list",
			planned: byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
				f.NodeRoleArns = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("arn:aws:iam::123456789012:role/other")})
			}),
			prior:        facts,
			wantSummary:  "restricted_facts.node_role_arns can't change after create",
			wantAttrPath: "restricted_facts.node_role_arns",
		},
		{
			name:         "fact added after a create that left it out",
			planned:      byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.PlatformNodeGroup = types.StringValue("system") }),
			prior:        facts,
			wantSummary:  "restricted_facts.platform_node_group can't change after create",
			wantAttrPath: "restricted_facts.platform_node_group",
		},
		{name: "removed", planned: null, prior: facts, wantSummary: "restricted_facts can't be removed", wantAttrPath: "restricted_facts"},
		{name: "added", planned: facts, prior: null, wantSummary: "restricted_facts can't be added after create", wantAttrPath: "restricted_facts"},
		{name: "standard", planned: null, prior: null},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			byocCheckRestrictedFactsUnchanged(tc.planned, tc.prior, &diags)
			if tc.wantSummary == "" {
				if diags.HasError() {
					t.Fatalf("diagnostics: %v", diags)
				}
				return
			}
			if diags.ErrorsCount() != 1 {
				t.Fatalf("errors = %v; want one", diags.Errors())
			}
			got := diags.Errors()[0]
			if got.Summary() != tc.wantSummary {
				t.Errorf("summary = %q; want %q", got.Summary(), tc.wantSummary)
			}
			withPath, ok := got.(diag.DiagnosticWithPath)
			if !ok || withPath.Path().String() != tc.wantAttrPath {
				t.Errorf("diagnostic %v; want it at %s", got, tc.wantAttrPath)
			}
			if !strings.Contains(got.Detail(), "terraform destroy -target") {
				t.Errorf("detail = %q; want the way to register the cluster again", got.Detail())
			}
		})
	}
}

func TestByocInfrastructureResourceModifyPlanRestricted(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	prior := byocRestrictedModel(t)
	prior.ID = types.StringValue(byocInfraID)

	cases := []struct {
		name      string
		mutate    func(*models.ByocInfrastructureResourceModel)
		wantError bool
	}{
		{name: "renamed", mutate: func(m *models.ByocInfrastructureResourceModel) { m.DisplayName = types.StringValue("renamed") }},
		{
			name: "fact changed",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.DataBucket = types.StringValue("other") })
			},
			wantError: true,
		},
		{
			name: "fact changed with the region, which replaces",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RegionID = types.StringValue("us-west-2")
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.DataBucket = types.StringValue("other") })
			},
		},
		{
			name: "switched to standard, which replaces",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.AccessModel = types.StringValue(api.ByocAccessModelStandard)
				m.RestrictedFacts = types.ObjectNull(models.ByocRestrictedFactsAttrTypes())
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			planned := prior
			tc.mutate(&planned)
			state := tfsdk.State{Schema: schemaResp.Schema}
			if diags := state.Set(ctx, &prior); diags.HasError() {
				t.Fatalf("set state: %v", diags)
			}
			plan := tfsdk.Plan{Schema: schemaResp.Schema}
			if diags := plan.Set(ctx, &planned); diags.HasError() {
				t.Fatalf("set plan: %v", diags)
			}

			resp := resource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{State: state, Plan: plan, Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: plan.Raw}}, &resp)
			if resp.Diagnostics.HasError() != tc.wantError {
				t.Errorf("diagnostics = %v; want error %v", resp.Diagnostics, tc.wantError)
			}
		})
	}
}

// A fact unknown at plan time passes ModifyPlan, so Update has to catch an
// apply-time value that differs from the registration before writing state.
func TestByocInfrastructureResourceUpdateRestrictedRechecksFacts(t *testing.T) {
	t.Setenv(utils.SuppressBetaWarningsEnvVar, "true")
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	prior := byocRestrictedModel(t)
	prior.ID = types.StringValue(byocInfraID)
	prior.State = types.StringValue(api.ByocStateReady)
	prior.CloudProvider = types.StringValue("aws")

	t.Run("a fact changed at apply time fails without calling the API", func(t *testing.T) {
		planned := prior
		planned.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
			f.ExecutorRoleArn = types.StringValue("arn:aws:iam::123456789012:role/executor-replaced")
		})
		state := tfsdk.State{Schema: schemaResp.Schema}
		if diags := state.Set(ctx, &prior); diags.HasError() {
			t.Fatalf("set state: %v", diags)
		}
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		if diags := plan.Set(ctx, &planned); diags.HasError() {
			t.Fatalf("set plan: %v", diags)
		}
		r.client = api.NewClientMock(minimock.NewController(t))

		resp := resource.UpdateResponse{State: state}
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("Update should fail when a restricted fact changes")
		}
		if !strings.Contains(resp.Diagnostics.Errors()[0].Summary(), "restricted_facts.executor_role_arn can't change after create") {
			t.Errorf("diagnostics = %v; want the executor_role_arn change error", resp.Diagnostics)
		}
		var got models.ByocInfrastructureResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatalf("read state: %v", diags)
		}
		if !got.RestrictedFacts.Equal(prior.RestrictedFacts) {
			t.Errorf("state restricted_facts = %v; want the registered %v", got.RestrictedFacts, prior.RestrictedFacts)
		}
	})

	t.Run("unchanged facts update the rest", func(t *testing.T) {
		planned := prior
		planned.DisplayName = types.StringValue("renamed")
		state := tfsdk.State{Schema: schemaResp.Schema}
		if diags := state.Set(ctx, &prior); diags.HasError() {
			t.Fatalf("set state: %v", diags)
		}
		plan := tfsdk.Plan{Schema: schemaResp.Schema}
		if diags := plan.Set(ctx, &planned); diags.HasError() {
			t.Fatalf("set plan: %v", diags)
		}
		details := byocRestrictedDetails(api.ByocStateReady)
		details.DisplayName = "renamed"
		client := api.NewClientMock(minimock.NewController(t))
		client.UpdateByocInfrastructureMock.
			Expect(ctx, byocInfraID, api.ByocInfrastructureUpdateRequest{DisplayName: strPtr("renamed")}).
			Return(&api.ByocInfrastructure{Id: byocInfraID, State: api.ByocStateReady}, nil)
		client.GetByocInfrastructureMock.Expect(ctx, byocInfraID).Return(details, nil)
		r.client = client

		resp := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("Update diagnostics: %v", resp.Diagnostics)
		}
	})
}

func TestByocFactKeepState(t *testing.T) {
	ctx := context.Background()
	_, schemaResp := byocInfraSchema(t)
	existing := byocInfraState(t, schemaResp)
	creating := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}

	cases := []struct {
		name   string
		state  tfsdk.State
		config types.String
		prior  types.String
		want   types.String
	}{
		{name: "omitted keeps a null prior", state: existing, config: types.StringNull(), prior: types.StringNull(), want: types.StringNull()},
		{name: "omitted keeps the prior value", state: existing, config: types.StringNull(), prior: types.StringValue("system"), want: types.StringValue("system")},
		{name: "configured is planned", state: existing, config: types.StringValue("other"), prior: types.StringValue("system"), want: types.StringValue("other")},
		{name: "omitted on create stays unknown", state: creating, config: types.StringNull(), prior: types.StringNull(), want: types.StringUnknown()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			planned := tc.config
			if planned.IsNull() {
				planned = types.StringUnknown()
			}
			req := planmodifier.StringRequest{State: tc.state, ConfigValue: tc.config, StateValue: tc.prior, PlanValue: planned}
			resp := &planmodifier.StringResponse{PlanValue: planned}
			byocFactKeepState{}.PlanModifyString(ctx, req, resp)
			if !resp.PlanValue.Equal(tc.want) {
				t.Errorf("plan = %v; want %v", resp.PlanValue, tc.want)
			}
		})
	}
}

func TestByocInfrastructureResourceReadStandardDefaultsAccessModel(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)
	model := byocInfraModel()
	model.ID = types.StringValue(byocInfraID)
	model.AccessModel = types.StringNull()
	state := tfsdk.State{Schema: schemaResp.Schema}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	mc := minimock.NewController(t)
	client := api.NewClientMock(mc)
	client.GetByocInfrastructureMock.Return(byocInfraDetails(api.ByocStateReady), nil)
	client.GetByocInfrastructureTagsMock.Return(map[string]string{}, nil)
	r.client = client

	resp := resource.ReadResponse{State: state}
	r.Read(ctx, resource.ReadRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Read diagnostics: %v", resp.Diagnostics)
	}
	var got models.ByocInfrastructureResourceModel
	if diags := resp.State.Get(ctx, &got); diags.HasError() {
		t.Fatalf("read state: %v", diags)
	}
	if got.AccessModel.ValueString() != api.ByocAccessModelStandard {
		t.Errorf("access_model = %v; an absent API access model must read back as standard", got.AccessModel)
	}
	if !got.RestrictedFacts.IsNull() {
		t.Errorf("restricted_facts = %v; want null for standard", got.RestrictedFacts)
	}
}

func TestByocInfrastructureResourceValidateConfigAccessModel(t *testing.T) {
	ctx := context.Background()
	r, schemaResp := byocInfraSchema(t)

	cases := []struct {
		name      string
		mutate    func(*models.ByocInfrastructureResourceModel)
		wantError string
	}{
		{
			name:   "valid restricted",
			mutate: func(*models.ByocInfrastructureResourceModel) {},
		},
		{
			name: "restricted without facts",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = types.ObjectNull(models.ByocRestrictedFactsAttrTypes())
			},
			wantError: "Missing restricted_facts",
		},
		{
			name:      "restricted with external_id",
			mutate:    func(m *models.ByocInfrastructureResourceModel) { m.ExternalID = types.StringValue("x") },
			wantError: "external_id is not supported",
		},
		{
			name:      "restricted with vpc_cidr_range",
			mutate:    func(m *models.ByocInfrastructureResourceModel) { m.VpcCidrRange = types.StringValue("10.0.0.0/16") },
			wantError: "vpc_cidr_range is not supported",
		},
		{
			name:      "restricted with enable_private_link",
			mutate:    func(m *models.ByocInfrastructureResourceModel) { m.EnablePrivateLink = types.BoolValue(false) },
			wantError: "enable_private_link is not supported",
		},
		{
			name: "restricted with tags",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.Tags = types.MapValueMust(types.StringType, map[string]attr.Value{"team": types.StringValue("data")})
			},
			wantError: "tags is not supported",
		},
		{
			name: "restricted with empty tags",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.Tags = types.MapValueMust(types.StringType, map[string]attr.Value{})
			},
		},
		{
			name: "direct mode without executor role",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.ExecutorRoleArn = types.StringNull() })
			},
			wantError: "Missing executor_role_arn",
		},
		{
			name: "direct mode without node roles",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.NodeRoleArns = types.ListNull(types.StringType) })
			},
			wantError: "Missing node_role_arns",
		},
		{
			name: "bundle mode without registry",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.ImageMode = types.StringValue(api.ByocImageModeBundle) })
			},
			wantError: "Missing image_registry",
		},
		{
			name: "monitoring by default without scraper endpoint",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) { f.EnableMonitoring = types.BoolNull() })
			},
			wantError: "Missing scraper_endpoint",
		},
		{
			name: "monitoring with scraper endpoint",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
					f.EnableMonitoring = types.BoolValue(true)
					f.ScraperEndpoint = types.StringValue("http://scraper:9093/api/v1/write")
				})
			},
		},
		{
			name: "standard with facts",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.AccessModel = types.StringValue(api.ByocAccessModelStandard)
			},
			wantError: "restricted_facts requires access_model",
		},
		{
			name: "omitted access model with facts",
			mutate: func(m *models.ByocInfrastructureResourceModel) {
				m.AccessModel = types.StringNull()
			},
			wantError: "restricted_facts requires access_model",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := byocRestrictedModel(t)
			tc.mutate(&model)
			cfg := byocInfraConfig(t, schemaResp, &model)

			resp := resource.ValidateConfigResponse{}
			r.ValidateConfig(ctx, resource.ValidateConfigRequest{Config: cfg}, &resp)
			if tc.wantError == "" {
				if resp.Diagnostics.HasError() {
					t.Fatalf("ValidateConfig diagnostics: %v", resp.Diagnostics)
				}
				return
			}
			found := false
			for _, d := range resp.Diagnostics.Errors() {
				if strings.Contains(d.Summary(), tc.wantError) {
					found = true
				}
			}
			if !found {
				t.Errorf("errors = %v; want one containing %q", resp.Diagnostics.Errors(), tc.wantError)
			}
		})
	}
}

func TestByocAccessModelRequiresReplace(t *testing.T) {
	ctx := context.Background()
	_, schemaResp := byocInfraSchema(t)
	raw := byocInfraState(t, schemaResp).Raw
	modifier := byocAccessModelRequiresReplace()

	cases := []struct {
		name  string
		state types.String
		plan  types.String
		want  bool
	}{
		{name: "pre-upgrade null state planned standard", state: types.StringNull(), plan: types.StringValue(api.ByocAccessModelStandard), want: false},
		{name: "pre-upgrade null state planned restricted", state: types.StringNull(), plan: types.StringValue(api.ByocAccessModelRestricted), want: true},
		{name: "unchanged", state: types.StringValue(api.ByocAccessModelRestricted), plan: types.StringValue(api.ByocAccessModelRestricted), want: false},
		{name: "standard to restricted", state: types.StringValue(api.ByocAccessModelStandard), plan: types.StringValue(api.ByocAccessModelRestricted), want: true},
		{name: "unknown plan", state: types.StringValue(api.ByocAccessModelStandard), plan: types.StringUnknown(), want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := planmodifier.StringRequest{
				State:      tfsdk.State{Schema: schemaResp.Schema, Raw: raw},
				Plan:       tfsdk.Plan{Schema: schemaResp.Schema, Raw: raw},
				StateValue: tc.state,
				PlanValue:  tc.plan,
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			modifier.PlanModifyString(ctx, req, resp)
			if resp.RequiresReplace != tc.want {
				t.Errorf("RequiresReplace = %v; want %v", resp.RequiresReplace, tc.want)
			}
		})
	}
}

func TestByocResolveUnknownRestrictedFacts(t *testing.T) {
	ctx := context.Background()
	planned := byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
		f.PlatformNodeGroup = types.StringUnknown()
		f.EnableAutoscaler = types.BoolUnknown()
		f.AvailabilityZones = types.ListUnknown(types.StringType)
	})
	got, diags := models.ByocResolveUnknownRestrictedFacts(ctx, planned)
	if diags.HasError() {
		t.Fatalf("resolve: %v", diags)
	}
	var facts models.ByocRestrictedFactsModel
	if diags := got.As(ctx, &facts, basetypes.ObjectAsOptions{}); diags.HasError() {
		t.Fatalf("read facts: %v", diags)
	}
	if !facts.PlatformNodeGroup.IsNull() || !facts.EnableAutoscaler.IsNull() || !facts.AvailabilityZones.IsNull() {
		t.Errorf("facts = %+v; want unknowns resolved to null", facts)
	}
	if facts.ClusterName.ValueString() != "ra-cluster" {
		t.Errorf("cluster_name = %v; known values must be kept", facts.ClusterName)
	}
}

func TestResolveUnknownComputedFromStateRestoresEachFact(t *testing.T) {
	ctx := context.Background()
	state := byocRestrictedModel(t)
	state.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
		f.PlatformNodeGroup = types.StringValue("system")
		f.EnableAutoscaler = types.BoolValue(false)
	})
	plan := state
	plan.DisplayName = types.StringValue("renamed")
	plan.RestrictedFacts = byocRestrictedFactsObject(t, func(f *models.ByocRestrictedFactsModel) {
		f.PlatformNodeGroup = types.StringUnknown()
		f.ImageRegistry = types.StringUnknown()
		f.EnableAutoscaler = types.BoolUnknown()
	})

	if diags := resolveUnknownComputedFromState(ctx, &plan, &state); diags.HasError() {
		t.Fatalf("resolve: %v", diags)
	}
	if !plan.RestrictedFacts.Equal(state.RestrictedFacts) {
		t.Errorf("restricted_facts = %v; want each unknown fact restored from state, null included: %v", plan.RestrictedFacts, state.RestrictedFacts)
	}
	if plan.DisplayName.ValueString() != "renamed" {
		t.Errorf("display_name = %v; planned values must be kept", plan.DisplayName)
	}
}
