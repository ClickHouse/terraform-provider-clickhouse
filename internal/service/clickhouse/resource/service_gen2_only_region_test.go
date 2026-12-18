package resource

import (
	"context"
	"errors"
	"maps"
	"math/big"
	"strings"
	"testing"

	"github.com/gojuno/minimock/v3"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

// gen2OnlyRegion is a placeholder: the provider has no list of Gen 2-only regions, so any name exercises the same path.
const gen2OnlyRegion = "gen2-only-region-1"

// gen2OnlyRegionArgs builds a service configuration with equal memory bounds. It leaves profile, replica count and
// idling unset unless an override in extra supplies them; extra replaces any default with the same name.
func gen2OnlyRegionArgs(p *serviceProtocol, extra map[string]tftypes.Value) map[string]tftypes.Value {
	ipAccessList, ok := p.attrType("ip_access").(tftypes.List)
	if !ok {
		p.t.Fatalf("ip_access type is %T, want tftypes.List", p.attrType("ip_access"))
	}
	args := map[string]tftypes.Value{
		"name":           tftypes.NewValue(tftypes.String, "gen2-only"),
		"cloud_provider": tftypes.NewValue(tftypes.String, "aws"),
		"region":         tftypes.NewValue(tftypes.String, gen2OnlyRegion),
		"ip_access": tftypes.NewValue(ipAccessList, []tftypes.Value{
			tftypes.NewValue(ipAccessList.ElementType, map[string]tftypes.Value{
				"source":      tftypes.NewValue(tftypes.String, "0.0.0.0/0"),
				"description": tftypes.NewValue(tftypes.String, "Anywhere"),
			}),
		}),
		"release_channel": tftypes.NewValue(tftypes.String, api.ReleaseChannelDefault),
		// An empty password_wo keeps the API-generated password and avoids a password-update mock.
		"password_wo":           tftypes.NewValue(tftypes.String, ""),
		"password_wo_version":   tftypes.NewValue(tftypes.Number, big.NewFloat(1)),
		"min_replica_memory_gb": tftypes.NewValue(tftypes.Number, big.NewFloat(16)),
		"max_replica_memory_gb": tftypes.NewValue(tftypes.Number, big.NewFloat(16)),
	}
	maps.Copy(args, extra)
	return args
}

// gen2OnlyRegionService is what the API returns for gen2OnlyRegionArgs in a Gen 2-only region: v2-default, vertical
// scaling with the default replica count, and the default 15-minute idle timeout even though idling is off.
func gen2OnlyRegionService() api.Service {
	profile := api.ProfileGen2
	memory := 16
	replicas := 3
	idleTimeout := 15
	warehouseID := "wh-gen2-only"
	s := getBaseResponse("svc-new")
	s.Name = "gen2-only"
	s.Provider = "aws"
	s.Region = gen2OnlyRegion
	s.Tier = api.TierPPv2
	s.State = api.StateRunning
	s.Profile = &profile
	s.MinReplicaMemoryGb = &memory
	s.MaxReplicaMemoryGb = &memory
	s.AutoscalingMode = api.AutoscalingModeVertical
	s.NumReplicas = &replicas
	s.IdleScaling = false
	s.IdleTimeoutMinutes = &idleTimeout
	s.IpAccessList = []api.IpAccess{{Source: "0.0.0.0/0", Description: "Anywhere"}}
	s.DataWarehouseId = &warehouseID
	return s
}

func assertGen2OnlyRegionState(t *testing.T, stage string, got models.ServiceResourceModel) {
	t.Helper()
	if !got.Profile.Equal(types.StringValue(api.ProfileGen2)) {
		t.Errorf("%s: profile = %v, want %q", stage, got.Profile, api.ProfileGen2)
	}
	if !got.AutoscalingMode.Equal(types.StringValue(api.AutoscalingModeVertical)) {
		t.Errorf("%s: autoscaling_mode = %v, want %q", stage, got.AutoscalingMode, api.AutoscalingModeVertical)
	}
	if !got.NumReplicas.Equal(types.Int64Value(3)) {
		t.Errorf("%s: num_replicas = %v, want 3", stage, got.NumReplicas)
	}
	if !got.IdleScaling.Equal(types.BoolValue(false)) {
		t.Errorf("%s: idle_scaling = %v, want false", stage, got.IdleScaling)
	}
	if !got.IdleTimeoutMinutes.IsNull() {
		t.Errorf("%s: idle_timeout_minutes = %v, want null while idling is off", stage, got.IdleTimeoutMinutes)
	}
	if !got.MinReplicaMemoryGb.Equal(types.Int64Value(16)) || !got.MaxReplicaMemoryGb.Equal(types.Int64Value(16)) {
		t.Errorf("%s: replica memory = %v/%v, want 16/16", stage, got.MinReplicaMemoryGb, got.MaxReplicaMemoryGb)
	}
}

// When the configuration leaves out profile in a Gen 2-only region, the API assigns v2-default. After the create
// and a refresh, planning the same configuration again proposes no change.
func TestServiceResource_Create_gen2OnlyRegionWithoutProfile(t *testing.T) {
	ctx := context.Background()
	const createdRole, refreshedRole = "arn:aws:iam::000000000000:role/created", "arn:aws:iam::000000000000:role/refreshed"
	created := gen2OnlyRegionService()
	created.IAMRole = createdRole
	// The refresh response differs in a computed-only attribute, so the test can tell that the refresh read the API.
	refreshedService := created
	refreshedService.IAMRole = refreshedRole

	var sent api.Service
	refreshing, refreshCalls := false, 0
	client := api.NewClientMock(minimock.NewController(t)).
		CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
		sent = s
		resp := created
		return &resp, "api-generated-secret", nil
	}).
		WaitForServiceStateMock.Return(nil).
		GetServiceMock.Set(func(_ context.Context, id string) (*api.Service, error) {
		if id != created.Id {
			t.Errorf("read service %q, want %q", id, created.Id)
		}
		resp := created
		if refreshing {
			refreshCalls++
			resp = refreshedService
		}
		return &resp, nil
	})
	p := newServiceProtocol(ctx, t, client)

	config := p.config(gen2OnlyRegionArgs(p, nil))
	p.validate(config)
	planned := p.plan(p.null(), config, nil)
	plannedState := p.decode(planned.PlannedState)
	if got := p.model(plannedState); !got.Profile.IsUnknown() || !got.NumReplicas.IsUnknown() {
		t.Errorf("planned profile = %v, num_replicas = %v, want both unknown until the API sets them", got.Profile, got.NumReplicas)
	}
	applied := p.apply(p.null(), config, planned)
	p.mustSucceed("ApplyResourceChange", applied.Diagnostics)
	p.assertApplyKeepsPlan(plannedState, p.decode(applied.NewState))

	// The API supplies the profile and replica count; the provider sends vertical scaling and idling off.
	if sent.Profile != nil {
		t.Errorf("profile sent to API = %q, want omitted", *sent.Profile)
	}
	if sent.AutoscalingMode != api.AutoscalingModeVertical {
		t.Errorf("autoscaling_mode sent to API = %q, want %q", sent.AutoscalingMode, api.AutoscalingModeVertical)
	}
	if sent.NumReplicas != nil || sent.MinReplicas != nil || sent.MaxReplicas != nil {
		t.Errorf("replicas sent to API = num %s, min %s, max %s, want all omitted",
			fmtPtr(sent.NumReplicas), fmtPtr(sent.MinReplicas), fmtPtr(sent.MaxReplicas))
	}
	if sent.IdleScaling {
		t.Error("idle_scaling sent to API = true, want false")
	}
	if sent.IdleTimeoutMinutes != nil {
		t.Errorf("idle_timeout_minutes sent to API = %d, want omitted", *sent.IdleTimeoutMinutes)
	}
	if sent.MinReplicaMemoryGb == nil || *sent.MinReplicaMemoryGb != 16 || sent.MaxReplicaMemoryGb == nil || *sent.MaxReplicaMemoryGb != 16 {
		t.Errorf("replica memory sent to API = %s/%s, want 16/16", fmtPtr(sent.MinReplicaMemoryGb), fmtPtr(sent.MaxReplicaMemoryGb))
	}

	afterCreate := p.model(p.decode(applied.NewState))
	assertGen2OnlyRegionState(t, "state after create", afterCreate)
	if !afterCreate.IAMRole.Equal(types.StringValue(createdRole)) {
		t.Errorf("state after create: iam_role = %v, want %q", afterCreate.IAMRole, createdRole)
	}

	refreshing = true
	refreshed := p.read(p.decode(applied.NewState), applied.Private)
	if refreshCalls != 1 {
		t.Errorf("the refresh read the service from the API %d times, want 1", refreshCalls)
	}
	state := p.decode(refreshed.NewState)
	afterRefresh := p.model(state)
	assertGen2OnlyRegionState(t, "state after refresh", afterRefresh)
	if !afterRefresh.IAMRole.Equal(types.StringValue(refreshedRole)) {
		t.Errorf("state after refresh: iam_role = %v, want %q from the API", afterRefresh.IAMRole, refreshedRole)
	}

	next := p.plan(state, config, refreshed.Private)
	if len(next.RequiresReplace) > 0 {
		t.Errorf("the next plan replaces the service: %v", next.RequiresReplace)
	}
	if changed := p.changedPaths(p.decode(next.PlannedState), state); len(changed) > 0 {
		t.Errorf("the next plan differs from the refreshed state (drift) at: %v", changed)
	}

	// An unrelated change takes the plan path that marks unset computed values unknown; profile and replica count
	// still keep the values the API assigned.
	renamed := p.config(gen2OnlyRegionArgs(p, map[string]tftypes.Value{
		"name": tftypes.NewValue(tftypes.String, "gen2-only-renamed"),
	}))
	update := p.plan(state, renamed, refreshed.Private)
	if len(update.RequiresReplace) > 0 {
		t.Errorf("renaming replaces the service: %v", update.RequiresReplace)
	}
	if got := p.model(p.decode(update.PlannedState)); !got.Profile.Equal(types.StringValue(api.ProfileGen2)) || !got.NumReplicas.Equal(types.Int64Value(3)) {
		t.Errorf("rename plan: profile = %v, num_replicas = %v, want %q and 3 kept from state", got.Profile, got.NumReplicas, api.ProfileGen2)
	}
}

// A Gen 2-only region refuses Gen 1 profiles on create. The provider plans v1-default without knowing the region's
// rule, sends it unchanged, and surfaces the API's refusal at apply.
func TestServiceResource_Create_gen2OnlyRegionRejectsGen1Profile(t *testing.T) {
	ctx := context.Background()

	var sentProfile *string
	client := api.NewClientMock(minimock.NewController(t)).
		CreateServiceMock.Set(func(_ context.Context, s api.Service) (*api.Service, string, error) {
		sentProfile = s.Profile
		return nil, "", errors.New("status: 400, body: This region only offers Gen 2 hardware. Use the v2-default profile or leave the profile out.")
	})
	p := newServiceProtocol(ctx, t, client)

	const gen1Profile = "v1-default"
	config := p.config(gen2OnlyRegionArgs(p, map[string]tftypes.Value{
		"profile": tftypes.NewValue(tftypes.String, gen1Profile),
	}))
	p.validate(config)
	planned := p.plan(p.null(), config, nil)
	applied := p.apply(p.null(), config, planned)

	if sentProfile == nil || *sentProfile != gen1Profile {
		t.Errorf("profile sent to API = %s, want %q", fmtPtr(sentProfile), gen1Profile)
	}
	found := false
	for _, e := range protocolErrors(applied.Diagnostics) {
		if strings.Contains(e, "This region only offers Gen 2 hardware") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the API's 400 to surface at apply, got: %v", protocolErrors(applied.Diagnostics))
	}
	if !p.decode(applied.NewState).IsNull() {
		t.Error("a refused create must not write state")
	}
}
