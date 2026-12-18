package resource

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

var _ provider.Provider = (*serviceTestProvider)(nil)

// serviceTestProvider serves only clickhouse_service, backed by a mocked API client.
type serviceTestProvider struct {
	client api.Client
}

func (p *serviceTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "clickhouse"
}

func (p *serviceTestProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {
}

func (p *serviceTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = &service.ProviderData{API: p.client}
}

func (p *serviceTestProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewServiceResource}
}

func (p *serviceTestProvider) DataSources(context.Context) []func() datasource.DataSource {
	return nil
}

// serviceProtocol drives clickhouse_service through the framework's protocol server, so config validation,
// attribute plan modifiers and ModifyPlan run as they do under Terraform.
type serviceProtocol struct {
	ctx     context.Context
	t       *testing.T
	server  tfprotov6.ProviderServer
	sch     schema.Schema
	objType tftypes.Object
}

const serviceTypeName = "clickhouse_service"

func newServiceProtocol(ctx context.Context, t *testing.T, client api.Client) *serviceProtocol {
	t.Helper()
	server, err := providerserver.NewProtocol6WithError(&serviceTestProvider{client: client})()
	if err != nil {
		t.Fatalf("starting provider server: %v", err)
	}
	r, ok := NewServiceResource().(*ServiceResource)
	if !ok {
		t.Fatalf("NewServiceResource returned %T, want *ServiceResource", NewServiceResource())
	}
	p := &serviceProtocol{ctx: ctx, t: t, server: server, sch: buildServiceSchema(t, ctx, r)}
	objType, ok := p.sch.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatalf("service schema type is %T, want tftypes.Object", p.sch.Type().TerraformType(ctx))
	}
	p.objType = objType

	empty := tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}
	resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.11.0",
		Config:           p.encode(tftypes.NewValue(empty, map[string]tftypes.Value{})),
	})
	p.rpcOK("ConfigureProvider", err)
	p.mustSucceed("ConfigureProvider", resp.Diagnostics)
	return p
}

func (p *serviceProtocol) encode(v tftypes.Value) *tfprotov6.DynamicValue {
	p.t.Helper()
	dv, err := tfprotov6.NewDynamicValue(v.Type(), v)
	if err != nil {
		p.t.Fatalf("encoding %s: %v", v.Type(), err)
	}
	return &dv
}

func (p *serviceProtocol) decode(dv *tfprotov6.DynamicValue) tftypes.Value {
	p.t.Helper()
	if dv == nil {
		p.t.Fatal("the provider returned no state value")
	}
	v, err := dv.Unmarshal(p.objType)
	if err != nil {
		p.t.Fatalf("decoding state: %v", err)
	}
	return v
}

func (p *serviceProtocol) null() tftypes.Value {
	return tftypes.NewValue(p.objType, nil)
}

// attrType is the Terraform type of a top-level clickhouse_service attribute, for building config values.
func (p *serviceProtocol) attrType(name string) tftypes.Type {
	p.t.Helper()
	typ, ok := p.objType.AttributeTypes[name]
	if !ok {
		p.t.Fatalf("clickhouse_service has no attribute %q", name)
	}
	return typ
}

func protocolErrors(diags []*tfprotov6.Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			out = append(out, d.Summary+": "+d.Detail)
		}
	}
	return out
}

// rpcOK fails on a protocol error; call it before reading the response, which may be nil then.
func (p *serviceProtocol) rpcOK(call string, err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatalf("%s: %v", call, err)
	}
}

func (p *serviceProtocol) mustSucceed(call string, diags []*tfprotov6.Diagnostic) {
	p.t.Helper()
	if errs := protocolErrors(diags); len(errs) > 0 {
		p.t.Fatalf("%s returned errors: %v", call, errs)
	}
}

// config builds a clickhouse_service configuration: the given arguments are set and every other attribute is null.
func (p *serviceProtocol) config(args map[string]tftypes.Value) tftypes.Value {
	p.t.Helper()
	vals := make(map[string]tftypes.Value, len(p.objType.AttributeTypes))
	for name, typ := range p.objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range args {
		p.attrType(name)
		vals[name] = v
	}
	return tftypes.NewValue(p.objType, vals)
}

// hasComputedChild reports whether a nested attribute has a computed attribute at any depth.
func hasComputedChild(a schema.Attribute) bool {
	var children map[string]schema.Attribute
	switch n := a.(type) {
	case schema.SingleNestedAttribute:
		children = n.Attributes
	case schema.ListNestedAttribute:
		children = n.NestedObject.Attributes
	case schema.SetNestedAttribute:
		children = n.NestedObject.Attributes
	case schema.MapNestedAttribute:
		children = n.NestedObject.Attributes
	}
	for _, c := range children {
		if c.IsComputed() || hasComputedChild(c) {
			return true
		}
	}
	return false
}

// priorHasConfiguredChild reports whether a prior nested value holds a non-null non-computed attribute at any
// depth, which tells Terraform the config once set it (optionalValueNotComputable in Terraform's objchange.go).
func priorHasConfiguredChild(a schema.Attribute, v tftypes.Value) bool {
	if v.IsNull() || !v.IsKnown() {
		return false
	}
	var children map[string]schema.Attribute
	var objects []tftypes.Value
	switch n := a.(type) {
	case schema.SingleNestedAttribute:
		children, objects = n.Attributes, []tftypes.Value{v}
	case schema.ListNestedAttribute:
		children = n.NestedObject.Attributes
		_ = v.As(&objects)
	case schema.SetNestedAttribute:
		children = n.NestedObject.Attributes
		_ = v.As(&objects)
	case schema.MapNestedAttribute:
		children = n.NestedObject.Attributes
		var m map[string]tftypes.Value
		_ = v.As(&m)
		for _, o := range m {
			objects = append(objects, o)
		}
	default:
		return false
	}
	for _, o := range objects {
		var vals map[string]tftypes.Value
		if o.IsNull() || !o.IsKnown() || o.As(&vals) != nil {
			continue
		}
		for name, c := range children {
			cv, ok := vals[name]
			if !ok || cv.IsNull() {
				continue
			}
			if !c.IsComputed() || priorHasConfiguredChild(c, cv) {
				return true
			}
		}
	}
	return false
}

// proposedNew is Terraform's proposed new state for this config: write-only values are dropped, a computed
// attribute the config leaves null keeps its prior value unless it is an optional nested attribute whose prior
// value has a configured child (then it stays null), and every other value comes from the config. It merges
// top-level attributes only, so it refuses a config that sets a nested attribute with computed children.
func (p *serviceProtocol) proposedNew(prior, config tftypes.Value) tftypes.Value {
	p.t.Helper()
	var configVals, priorVals map[string]tftypes.Value
	if err := config.As(&configVals); err != nil {
		p.t.Fatalf("reading config: %v", err)
	}
	if !prior.IsNull() {
		if err := prior.As(&priorVals); err != nil {
			p.t.Fatalf("reading prior state: %v", err)
		}
	}
	out := make(map[string]tftypes.Value, len(configVals))
	for name, v := range configVals {
		a, ok := p.sch.Attributes[name]
		if !ok {
			p.t.Fatalf("clickhouse_service has no attribute %q", name)
		}
		if !v.IsNull() && hasComputedChild(a) {
			p.t.Fatalf("proposedNew can't merge %q: it has computed nested attributes", name)
		}
		switch {
		case a.IsWriteOnly():
			out[name] = tftypes.NewValue(v.Type(), nil)
		case v.IsNull() && a.IsComputed() && priorVals != nil:
			out[name] = priorVals[name]
			if a.IsOptional() && priorHasConfiguredChild(a, priorVals[name]) {
				out[name] = v
			}
		default:
			out[name] = v
		}
	}
	return tftypes.NewValue(p.objType, out)
}

func (p *serviceProtocol) validate(config tftypes.Value) {
	p.t.Helper()
	resp, err := p.server.ValidateResourceConfig(p.ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName:           serviceTypeName,
		Config:             p.encode(config),
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: true},
	})
	p.rpcOK("ValidateResourceConfig", err)
	p.mustSucceed("ValidateResourceConfig", resp.Diagnostics)
}

func (p *serviceProtocol) plan(prior, config tftypes.Value, priorPrivate []byte) *tfprotov6.PlanResourceChangeResponse {
	p.t.Helper()
	resp, err := p.server.PlanResourceChange(p.ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         serviceTypeName,
		PriorState:       p.encode(prior),
		ProposedNewState: p.encode(p.proposedNew(prior, config)),
		Config:           p.encode(config),
		PriorPrivate:     priorPrivate,
	})
	p.rpcOK("PlanResourceChange", err)
	p.mustSucceed("PlanResourceChange", resp.Diagnostics)
	return resp
}

func (p *serviceProtocol) apply(prior, config tftypes.Value, planned *tfprotov6.PlanResourceChangeResponse) *tfprotov6.ApplyResourceChangeResponse {
	p.t.Helper()
	resp, err := p.server.ApplyResourceChange(p.ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:       serviceTypeName,
		PriorState:     p.encode(prior),
		PlannedState:   planned.PlannedState,
		Config:         p.encode(config),
		PlannedPrivate: planned.PlannedPrivate,
	})
	p.rpcOK("ApplyResourceChange", err)
	return resp
}

func (p *serviceProtocol) read(state tftypes.Value, private []byte) *tfprotov6.ReadResourceResponse {
	p.t.Helper()
	resp, err := p.server.ReadResource(p.ctx, &tfprotov6.ReadResourceRequest{
		TypeName:     serviceTypeName,
		CurrentState: p.encode(state),
		Private:      private,
	})
	p.rpcOK("ReadResource", err)
	p.mustSucceed("ReadResource", resp.Diagnostics)
	return resp
}

func (p *serviceProtocol) model(v tftypes.Value) models.ServiceResourceModel {
	p.t.Helper()
	var m models.ServiceResourceModel
	if d := (tfsdk.State{Schema: p.sch, Raw: v}).Get(p.ctx, &m); d.HasError() {
		p.t.Fatalf("decoding state: %v", d.Errors())
	}
	return m
}

// changedPaths lists the attribute paths where two values of the same type differ, without their values (some
// attributes are sensitive).
func (p *serviceProtocol) changedPaths(a, b tftypes.Value) []string {
	p.t.Helper()
	diffs, err := a.Diff(b)
	if err != nil {
		p.t.Fatalf("diffing values: %v", err)
	}
	paths := make([]string, 0, len(diffs))
	for _, d := range diffs {
		paths = append(paths, d.Path.String())
	}
	return paths
}

// assertApplyKeepsPlan checks Terraform's apply contract, which the protocol server doesn't enforce: the applied
// state is fully known, and only values that were unknown in the plan may differ from it.
func (p *serviceProtocol) assertApplyKeepsPlan(planned, applied tftypes.Value) {
	p.t.Helper()
	if !applied.IsFullyKnown() {
		p.t.Error("the applied state still has unknown values")
	}
	diffs, err := planned.Diff(applied)
	if err != nil {
		p.t.Fatalf("diffing planned and applied state: %v", err)
	}
	for _, d := range diffs {
		if !plannedUnknownAt(planned, d.Path) {
			p.t.Errorf("apply changed a known planned value at %s", d.Path)
		}
	}
}

// plannedUnknownAt reports whether the planned value at path, or at any attribute above it, is unknown.
func plannedUnknownAt(planned tftypes.Value, path *tftypes.AttributePath) bool {
	for ; path != nil; path = path.WithoutLastStep() {
		if v, _, err := tftypes.WalkAttributePath(planned, path); err == nil {
			if tv, ok := v.(tftypes.Value); ok && !tv.IsKnown() {
				return true
			}
		}
		if len(path.Steps()) == 0 {
			return false
		}
	}
	return false
}

// fmtPtr formats a pointer's value for a failure message.
func fmtPtr[T any](v *T) string {
	if v == nil {
		return "<nil>"
	}
	return fmt.Sprint(*v)
}
