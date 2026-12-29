package resource

import (
	"context"
	_ "embed"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ClickHouse/terraform-provider-clickhouse/internal/api"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service"
	"github.com/ClickHouse/terraform-provider-clickhouse/internal/service/clickhouse/resource/models"
)

var (
	_ resource.Resource                = &ClickPipeCdcInfrastructureResource{}
	_ resource.ResourceWithConfigure   = &ClickPipeCdcInfrastructureResource{}
	_ resource.ResourceWithImportState = &ClickPipeCdcInfrastructureResource{}
)

// clickPipeCdcInfrastructureMaxWait is the default for each wait. Scaling
// typically takes 2-5 minutes to be applied.
const clickPipeCdcInfrastructureMaxWait = 10 * time.Minute

//go:embed descriptions/clickpipe_cdc_infrastructure.md
var clickPipeCdcInfrastructureResourceDescription string

func NewClickPipeCdcInfrastructureResource() resource.Resource {
	return &ClickPipeCdcInfrastructureResource{}
}

type ClickPipeCdcInfrastructureResource struct {
	client api.Client
}

func (r *ClickPipeCdcInfrastructureResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_clickpipe_cdc_infrastructure"
}

func (r *ClickPipeCdcInfrastructureResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: clickPipeCdcInfrastructureResourceDescription,
		Attributes: map[string]schema.Attribute{
			"service_id": schema.StringAttribute{
				MarkdownDescription: "ClickHouse Cloud service ID where the CDC infrastructure is located.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"replica_cpu_millicores": schema.Int64Attribute{
				MarkdownDescription: "CPU in millicores for DB ClickPipes. Must be a multiple of 1000, between 1000 and 24000.",
				Required:            true,
				Validators: []validator.Int64{
					int64validator.Between(1000, 24000),
				},
			},
			"replica_memory_gb": schema.Float64Attribute{
				MarkdownDescription: "Memory in GiB for DB ClickPipes. Must be a multiple of 4, between 4 and 96. Must be 4× the CPU core count.",
				Required:            true,
				Validators: []validator.Float64{
					float64validator.Between(4, 96),
				},
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create:            true,
				Update:            true,
				CreateDescription: "How long to wait for the CDC infrastructure to become available and then, separately, for the scaling to be applied, as a duration such as `90s`, `10m` or `1h`. Defaults to `10m`.",
				UpdateDescription: "How long to wait for a scaling change to be applied, as a duration such as `90s`, `10m` or `1h`. Defaults to `10m`.",
			}),
		},
	}
}

func (r *ClickPipeCdcInfrastructureResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	providerData, ok := req.ProviderData.(*service.ProviderData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *service.ProviderData, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	if providerData.API == nil {
		resp.Diagnostics.AddError("ClickHouse Cloud API not configured",
			"This resource requires ClickHouse Cloud credentials. Set organization_id, token_key and token_secret on the provider (or the corresponding CLICKHOUSE_* environment variables).")
		return
	}
	r.client = providerData.API
}

func (r *ClickPipeCdcInfrastructureResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan models.ClickPipeCdcInfrastructureModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	maxWait, diags := plan.Timeouts.Create(ctx, clickPipeCdcInfrastructureMaxWait)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := plan.ServiceID.ValueString()

	// Poll for CDC scaling endpoint to become available
	if err := api.PollClickPipe(ctx, maxWait, func(ctx context.Context) error {
		_, err := r.client.GetClickPipeCdcScaling(ctx, serviceID)
		return err
	}); err != nil {
		resp.Diagnostics.AddError(
			"CDC Infrastructure Not Available",
			fmt.Sprintf("The CDC infrastructure endpoint did not become available within %s. ", maxWait)+
				"This endpoint becomes available once at least one DB ClickPipe has been provisioned. "+
				"Please create a Postgres CDC ClickPipe first, then try creating this resource again.\n\n"+
				fmt.Sprintf("Error: %s", err.Error()),
		)
		return
	}

	// Update the scaling settings
	scalingReq := api.ClickPipeCdcScalingRequest{
		ReplicaCpuMillicores: plan.ReplicaCpuMillicores.ValueInt64(),
		ReplicaMemoryGb:      plan.ReplicaMemoryGb.ValueFloat64(),
	}

	_, err := r.client.UpdateClickPipeCdcScaling(ctx, serviceID, scalingReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Creating CDC Infrastructure",
			fmt.Sprintf("Could not create CDC infrastructure: %s", err.Error()),
		)
		return
	}

	// Wait for the scaling to be applied
	scaling, err := r.client.WaitForClickPipeCdcScaling(ctx, serviceID, plan.ReplicaCpuMillicores.ValueInt64(), plan.ReplicaMemoryGb.ValueFloat64(), maxWait)
	if err != nil {
		resp.Diagnostics.Append(cdcScalingNotConfirmed(ctx, maxWait, err))
		// Still set the state to the desired values since API accepted them
		plan.ReplicaCpuMillicores = types.Int64Value(plan.ReplicaCpuMillicores.ValueInt64())
		plan.ReplicaMemoryGb = types.Float64Value(plan.ReplicaMemoryGb.ValueFloat64())
	} else {
		// Update plan with actual applied values from API
		plan.ReplicaCpuMillicores = types.Int64Value(scaling.ReplicaCpuMillicores)
		plan.ReplicaMemoryGb = types.Float64Value(scaling.ReplicaMemoryGb)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// cdcScalingNotConfirmed is the warning for a scaling change that the API
// accepted, but that was not seen to be applied. It is not an error: the change
// is under way, and the next refresh reads the actual values.
func cdcScalingNotConfirmed(ctx context.Context, maxWait time.Duration, err error) diag.Diagnostic {
	if ctx.Err() != nil {
		return diag.NewWarningDiagnostic(
			"CDC scaling change accepted but not confirmed",
			"The CDC scaling change was accepted by the API, but the apply was interrupted before it was confirmed. "+
				"The next plan will show whether it was applied.",
		)
	}
	return diag.NewWarningDiagnostic(
		"CDC scaling change accepted but not yet applied",
		fmt.Sprintf("CDC scaling change was accepted by the API but hasn't been fully applied after %v. "+
			"The infrastructure will eventually reach the desired state. Error: %s", maxWait, err),
	)
}

func (r *ClickPipeCdcInfrastructureResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state models.ClickPipeCdcInfrastructureModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := state.ServiceID.ValueString()

	scaling, err := r.client.GetClickPipeCdcScaling(ctx, serviceID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading CDC Infrastructure",
			fmt.Sprintf("Could not read CDC infrastructure: %s", err.Error()),
		)
		return
	}

	// Update state with API values
	state.ReplicaCpuMillicores = types.Int64Value(scaling.ReplicaCpuMillicores)
	state.ReplicaMemoryGb = types.Float64Value(scaling.ReplicaMemoryGb)

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ClickPipeCdcInfrastructureResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state models.ClickPipeCdcInfrastructureModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only the timeouts changed, so there is nothing to send.
	if plan.ReplicaCpuMillicores.Equal(state.ReplicaCpuMillicores) && plan.ReplicaMemoryGb.Equal(state.ReplicaMemoryGb) {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}

	maxWait, diags := plan.Timeouts.Update(ctx, clickPipeCdcInfrastructureMaxWait)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	serviceID := plan.ServiceID.ValueString()

	// Update the scaling settings
	scalingReq := api.ClickPipeCdcScalingRequest{
		ReplicaCpuMillicores: plan.ReplicaCpuMillicores.ValueInt64(),
		ReplicaMemoryGb:      plan.ReplicaMemoryGb.ValueFloat64(),
	}

	_, err := r.client.UpdateClickPipeCdcScaling(ctx, serviceID, scalingReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Updating CDC Infrastructure",
			fmt.Sprintf("Could not update CDC infrastructure: %s", err.Error()),
		)
		return
	}

	// Wait for the scaling to be applied
	scaling, err := r.client.WaitForClickPipeCdcScaling(ctx, serviceID, plan.ReplicaCpuMillicores.ValueInt64(), plan.ReplicaMemoryGb.ValueFloat64(), maxWait)
	if err != nil {
		resp.Diagnostics.Append(cdcScalingNotConfirmed(ctx, maxWait, err))
		// Still set the state to the desired values since API accepted them
		plan.ReplicaCpuMillicores = types.Int64Value(plan.ReplicaCpuMillicores.ValueInt64())
		plan.ReplicaMemoryGb = types.Float64Value(plan.ReplicaMemoryGb.ValueFloat64())
	} else {
		// Update plan with actual applied values from API
		plan.ReplicaCpuMillicores = types.Int64Value(scaling.ReplicaCpuMillicores)
		plan.ReplicaMemoryGb = types.Float64Value(scaling.ReplicaMemoryGb)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *ClickPipeCdcInfrastructureResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state models.ClickPipeCdcInfrastructureModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// CDC infrastructure is shared and cannot be explicitly deleted
	// Just remove from state - the infrastructure will remain until all CDC pipes are deleted
	resp.Diagnostics.AddWarning(
		"CDC Infrastructure Deletion",
		"CDC infrastructure is shared across all DB ClickPipes in the service and cannot be explicitly deleted. "+
			"The infrastructure will automatically be removed when all DB ClickPipes are deleted. "+
			"This resource has been removed from Terraform state only.",
	)
}

// ImportState imports CDC infrastructure scaling settings for a service.
// Import using the service ID: terraform import clickhouse_clickpipe_cdc_infrastructure.example <service_id>
func (r *ClickPipeCdcInfrastructureResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("service_id"), req, resp)
}

func (r *ClickPipeCdcInfrastructureResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// If we're destroying, no validation needed
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan models.ClickPipeCdcInfrastructureModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Validate CPU is a multiple of 1000
	cpuMillicores := plan.ReplicaCpuMillicores.ValueInt64()
	if cpuMillicores%1000 != 0 {
		resp.Diagnostics.AddError(
			"Invalid Configuration",
			fmt.Sprintf("replica_cpu_millicores must be a multiple of 1000, got %d", cpuMillicores),
		)
		return
	}

	// Validate memory is a multiple of 4
	memoryGb := plan.ReplicaMemoryGb.ValueFloat64()
	if int(memoryGb)%4 != 0 {
		resp.Diagnostics.AddError(
			"Invalid Configuration",
			fmt.Sprintf("replica_memory_gb must be a multiple of 4, got %.1f", memoryGb),
		)
		return
	}

	// Validate memory is 4x CPU cores
	cpuCores := float64(cpuMillicores) / 1000.0
	expectedMemory := cpuCores * 4
	if memoryGb != expectedMemory {
		resp.Diagnostics.AddError(
			"Invalid Configuration",
			fmt.Sprintf("replica_memory_gb must be 4× the CPU core count. With %d millicores (%.1f cores), memory must be %.1f GB, but got %.1f GB",
				cpuMillicores, cpuCores, expectedMemory, memoryGb),
		)
		return
	}
}
