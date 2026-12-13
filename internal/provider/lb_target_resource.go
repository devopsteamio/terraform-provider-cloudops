package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &LBTargetResource{}
	_ resource.ResourceWithConfigure   = &LBTargetResource{}
	_ resource.ResourceWithImportState = &LBTargetResource{}
)

func init() { registerResource(NewLBTargetResource) }

// NewLBTargetResource registers cloudops_lb_target.
func NewLBTargetResource() resource.Resource {
	return &LBTargetResource{}
}

// LBTargetResource manages a backend target inside a pool.
type LBTargetResource struct {
	client *client.Client
}

type LBTargetResourceModel struct {
	ID        types.String `tfsdk:"id"`
	LBID      types.String `tfsdk:"lb_id"`
	PoolID    types.String `tfsdk:"pool_id"`
	ServerID  types.String `tfsdk:"server_id"`
	IPAddress types.String `tfsdk:"ip_address"`
	Port      types.Int64  `tfsdk:"port"`
	Weight    types.Int64  `tfsdk:"weight"`
	Enabled   types.Bool   `tfsdk:"enabled"`
}

func (r *LBTargetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lb_target"
}

func (r *LBTargetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A backend target (member) in a `cloudops_lb_backend_pool`. Provide " +
			"either `server_id` (the platform resolves the address: public IPv4 for external LBs, " +
			"Nebula IP for internal) or an explicit `ip_address`. Changes are staged in the " +
			"platform database until the next config apply. Note: an address resolved from " +
			"`server_id` is frozen at create — it does not track later changes to the server's IP.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Target identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"lb_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the load balancer that owns the pool. Changing it " +
					"forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"pool_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent backend pool. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "UUID of a tenant server to target. One of `server_id` or " +
					"`ip_address` is required. Changing it forces a new target: the API only " +
					"resolves a server's IP when a target is added, so an in-place swap would " +
					"silently keep routing to the old server's address.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ip_address": schema.StringAttribute{
				MarkdownDescription: "Target IP address. Computed from `server_id` when omitted.",
				Optional:            true,
				Computed:            true,
			},
			"port": schema.Int64Attribute{
				MarkdownDescription: "Target port (1-65535).",
				Required:            true,
			},
			"weight": schema.Int64Attribute{
				MarkdownDescription: "Load-balancing weight (0-256, default `100`).",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(100),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the target receives traffic (default `true`). " +
					"Disabled targets are omitted from the rendered HAProxy config.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
		},
	}
}

func (r *LBTargetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *LBTargetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LBTargetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ipKnown := !plan.IPAddress.IsNull() && !plan.IPAddress.IsUnknown()
	if plan.ServerID.IsNull() && !ipKnown {
		resp.Diagnostics.AddError("Missing target address",
			"One of server_id or ip_address must be set on cloudops_lb_target.")
		return
	}

	lbID := plan.LBID.ValueString()
	poolID := plan.PoolID.ValueString()
	in := client.LBTargetCreate{
		ServerID: lbStrPtr(plan.ServerID),
		Port:     int(plan.Port.ValueInt64()),
		Weight:   int(plan.Weight.ValueInt64()),
	}
	if ipKnown {
		in.IPAddress = lbStrPtr(plan.IPAddress)
	}
	created, err := r.client.AddLBTarget(ctx, lbID, poolID, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create load balancer target", err.Error())
		return
	}

	// The create schema has no enabled flag — targets start enabled. Toggle
	// with a follow-up update when the plan wants the target disabled.
	if !plan.Enabled.ValueBool() {
		updated, uerr := r.client.UpdateLBTarget(ctx, lbID, poolID, created.ID, client.LBTargetUpdate{
			Enabled: ptr(false),
		})
		if uerr != nil {
			resp.Diagnostics.AddError("Failed to disable load balancer target",
				"target "+created.ID+" was created (enabled) but disabling it failed: "+uerr.Error())
			lbSetTargetState(&plan, created)
			resp.State.Set(ctx, &plan)
			return
		}
		created = updated
	}

	lbSetTargetState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBTargetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LBTargetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lb, err := r.client.GetLoadBalancer(ctx, state.LBID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read parent load balancer", err.Error())
		return
	}
	pool := lbFindPool(lb, state.PoolID.ValueString())
	if pool == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	var target *client.LBTarget
	for i := range pool.Targets {
		if pool.Targets[i].ID == state.ID.ValueString() {
			target = &pool.Targets[i]
			break
		}
	}
	if target == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	lbSetTargetState(&state, target)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LBTargetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state LBTargetResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API skips null fields on update — server_id cannot be detached.
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_target", "server_id", state.ServerID, plan.ServerID)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.LBTargetUpdate{
		ServerID: lbStrPtr(plan.ServerID),
		Port:     lbIntPtr(plan.Port),
		Weight:   lbIntPtr(plan.Weight),
		Enabled:  plan.Enabled.ValueBoolPointer(),
	}
	if !plan.IPAddress.IsNull() && !plan.IPAddress.IsUnknown() {
		in.IPAddress = lbStrPtr(plan.IPAddress)
	}
	updated, err := r.client.UpdateLBTarget(ctx, plan.LBID.ValueString(), plan.PoolID.ValueString(),
		plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update load balancer target", err.Error())
		return
	}
	lbSetTargetState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBTargetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LBTargetResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteLBTarget(ctx, state.LBID.ValueString(), state.PoolID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsLBChildGone(err) {
		resp.Diagnostics.AddError("Failed to delete load balancer target", err.Error())
	}
}

func (r *LBTargetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := lbSplitImportID(req.ID, "<lb_id>:<pool_id>:<target_id>", 3)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("lb_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("pool_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[2])...)
}

func lbSetTargetState(m *LBTargetResourceModel, t *client.LBTarget) {
	m.ID = types.StringValue(t.ID)
	m.PoolID = types.StringValue(t.PoolID)
	m.ServerID = lbStringPtrOrNull(t.ServerID)
	m.IPAddress = types.StringValue(t.IPAddress)
	m.Port = types.Int64Value(int64(t.Port))
	m.Weight = types.Int64Value(int64(t.Weight))
	m.Enabled = types.BoolValue(t.Enabled)
}
