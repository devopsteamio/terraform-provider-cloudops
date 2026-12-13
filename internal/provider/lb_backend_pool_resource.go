package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &LBBackendPoolResource{}
	_ resource.ResourceWithConfigure   = &LBBackendPoolResource{}
	_ resource.ResourceWithImportState = &LBBackendPoolResource{}
)

func init() { registerResource(NewLBBackendPoolResource) }

// NewLBBackendPoolResource registers cloudops_lb_backend_pool.
func NewLBBackendPoolResource() resource.Resource {
	return &LBBackendPoolResource{}
}

// LBBackendPoolResource manages a backend pool on a load balancer.
type LBBackendPoolResource struct {
	client *client.Client
}

type LBBackendPoolResourceModel struct {
	ID                            types.String `tfsdk:"id"`
	LBID                          types.String `tfsdk:"lb_id"`
	Name                          types.String `tfsdk:"name"`
	Algorithm                     types.String `tfsdk:"algorithm"`
	HealthCheckEnabled            types.Bool   `tfsdk:"health_check_enabled"`
	HealthCheckType               types.String `tfsdk:"health_check_type"`
	HealthCheckPath               types.String `tfsdk:"health_check_path"`
	HealthCheckInterval           types.Int64  `tfsdk:"health_check_interval"`
	HealthCheckTimeout            types.Int64  `tfsdk:"health_check_timeout"`
	HealthCheckHealthyThreshold   types.Int64  `tfsdk:"health_check_healthy_threshold"`
	HealthCheckUnhealthyThreshold types.Int64  `tfsdk:"health_check_unhealthy_threshold"`
	HealthCheckExpectedStatus     types.String `tfsdk:"health_check_expected_status"`
	StickyEnabled                 types.Bool   `tfsdk:"sticky_enabled"`
	StickyType                    types.String `tfsdk:"sticky_type"`
	StickyCookieName              types.String `tfsdk:"sticky_cookie_name"`
	StickyTTL                     types.Int64  `tfsdk:"sticky_ttl"`
	ConnectionLimit               types.Int64  `tfsdk:"connection_limit"`
}

func (r *LBBackendPoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lb_backend_pool"
}

func (r *LBBackendPoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A backend pool (target group) on a `cloudops_load_balancer`. Add " +
			"members with `cloudops_lb_target` — the API silently ignores inline targets on this " +
			"endpoint. Changes are staged in the platform database until the next config apply. " +
			"Pools referenced by a listener's `default_pool_id` or by a rule cannot be deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Pool identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"lb_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent load balancer. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Pool name (`^[a-zA-Z0-9_-]+$`, rendered into the HAProxy " +
					"backend name).",
				Required: true,
			},
			"algorithm": schema.StringAttribute{
				MarkdownDescription: "Balancing algorithm: `roundrobin` (default), `leastconn`, " +
					"or `source`.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("roundrobin"),
			},
			"health_check_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether to health-check targets (default `true`).",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"health_check_type": schema.StringAttribute{
				MarkdownDescription: "`tcp` (default) or `http`. `http` requires `health_check_path`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("tcp"),
			},
			"health_check_path": schema.StringAttribute{
				MarkdownDescription: "Absolute request path for HTTP health checks (no whitespace). " +
					"Must not be `\"\"` — omit the attribute instead.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"health_check_interval": schema.Int64Attribute{
				MarkdownDescription: "Seconds between checks (2-300, default `10`).",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(10),
			},
			"health_check_timeout": schema.Int64Attribute{
				MarkdownDescription: "Check timeout in seconds (1-60, default `5`).",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(5),
			},
			"health_check_healthy_threshold": schema.Int64Attribute{
				MarkdownDescription: "Consecutive successes before a target is healthy (1-20, " +
					"default `3`).",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(3),
			},
			"health_check_unhealthy_threshold": schema.Int64Attribute{
				MarkdownDescription: "Consecutive failures before a target is unhealthy (1-20, " +
					"default `3`).",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(3),
			},
			"health_check_expected_status": schema.StringAttribute{
				MarkdownDescription: "Expected HTTP status codes: digits, ranges, or commas " +
					"(e.g. `200`, `200-299`, `200,204`). Default `200`.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("200"),
			},
			"sticky_enabled": schema.BoolAttribute{
				MarkdownDescription: "Enable session stickiness (default `false`). Requires " +
					"`sticky_type` when `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"sticky_type": schema.StringAttribute{
				MarkdownDescription: "`cookie` or `source_ip`.",
				Optional:            true,
			},
			"sticky_cookie_name": schema.StringAttribute{
				MarkdownDescription: "Cookie name for `cookie` stickiness (`[a-zA-Z0-9_.-]`, " +
					"max 100 chars). Must not be `\"\"` — omit the attribute instead.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"sticky_ttl": schema.Int64Attribute{
				MarkdownDescription: "Stickiness TTL in seconds (0-86400).",
				Optional:            true,
			},
			"connection_limit": schema.Int64Attribute{
				MarkdownDescription: "Maximum concurrent connections to the pool (1-1000000).",
				Optional:            true,
			},
		},
	}
}

func (r *LBBackendPoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *LBBackendPoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LBBackendPoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.AddLBPool(ctx, plan.LBID.ValueString(), client.LBBackendPoolCreate{
		Name:                          plan.Name.ValueString(),
		Algorithm:                     plan.Algorithm.ValueString(),
		HealthCheckEnabled:            plan.HealthCheckEnabled.ValueBool(),
		HealthCheckType:               plan.HealthCheckType.ValueString(),
		HealthCheckPath:               lbStrPtr(plan.HealthCheckPath),
		HealthCheckInterval:           int(plan.HealthCheckInterval.ValueInt64()),
		HealthCheckTimeout:            int(plan.HealthCheckTimeout.ValueInt64()),
		HealthCheckHealthyThreshold:   int(plan.HealthCheckHealthyThreshold.ValueInt64()),
		HealthCheckUnhealthyThreshold: int(plan.HealthCheckUnhealthyThreshold.ValueInt64()),
		HealthCheckExpectedStatus:     plan.HealthCheckExpectedStatus.ValueString(),
		StickyEnabled:                 plan.StickyEnabled.ValueBool(),
		StickyType:                    lbStrPtr(plan.StickyType),
		StickyCookieName:              lbStrPtr(plan.StickyCookieName),
		StickyTTL:                     lbIntPtr(plan.StickyTTL),
		ConnectionLimit:               lbIntPtr(plan.ConnectionLimit),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create load balancer backend pool", err.Error())
		return
	}
	lbSetPoolState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBBackendPoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LBBackendPoolResourceModel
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
	pool := lbFindPool(lb, state.ID.ValueString())
	if pool == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	lbSetPoolState(&state, pool)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LBBackendPoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state LBBackendPoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// sticky_type is pattern-validated server-side ("" is rejected) and int
	// fields skip nulls — none of these can be cleared once set.
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_backend_pool", "sticky_type", state.StickyType, plan.StickyType)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_backend_pool", "sticky_ttl", state.StickyTTL, plan.StickyTTL)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_backend_pool", "connection_limit", state.ConnectionLimit, plan.ConnectionLimit)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.LBBackendPoolUpdate{
		Name:                          lbStrPtr(plan.Name),
		Algorithm:                     lbStrPtr(plan.Algorithm),
		HealthCheckEnabled:            plan.HealthCheckEnabled.ValueBoolPointer(),
		HealthCheckType:               lbStrPtr(plan.HealthCheckType),
		HealthCheckPath:               lbStrPtr(plan.HealthCheckPath),
		HealthCheckInterval:           lbIntPtr(plan.HealthCheckInterval),
		HealthCheckTimeout:            lbIntPtr(plan.HealthCheckTimeout),
		HealthCheckHealthyThreshold:   lbIntPtr(plan.HealthCheckHealthyThreshold),
		HealthCheckUnhealthyThreshold: lbIntPtr(plan.HealthCheckUnhealthyThreshold),
		HealthCheckExpectedStatus:     lbStrPtr(plan.HealthCheckExpectedStatus),
		StickyEnabled:                 plan.StickyEnabled.ValueBoolPointer(),
		StickyType:                    lbStrPtr(plan.StickyType),
		StickyCookieName:              lbStrPtr(plan.StickyCookieName),
		StickyTTL:                     lbIntPtr(plan.StickyTTL),
		ConnectionLimit:               lbIntPtr(plan.ConnectionLimit),
	}
	// String fields whose validators accept "" can be cleared that way.
	if plan.HealthCheckPath.IsNull() && !state.HealthCheckPath.IsNull() {
		in.HealthCheckPath = ptr("")
	}
	if plan.StickyCookieName.IsNull() && !state.StickyCookieName.IsNull() {
		in.StickyCookieName = ptr("")
	}

	updated, err := r.client.UpdateLBPool(ctx, plan.LBID.ValueString(), plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update load balancer backend pool", err.Error())
		return
	}
	lbSetPoolState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBBackendPoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LBBackendPoolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteLBPool(ctx, state.LBID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsLBChildGone(err) {
		resp.Diagnostics.AddError("Failed to delete load balancer backend pool",
			err.Error()+" (pools referenced by a listener's default_pool_id or a rule cannot be deleted)")
	}
}

func (r *LBBackendPoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := lbSplitImportID(req.ID, "<lb_id>:<pool_id>", 2)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("lb_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// lbFindPool locates a pool by id inside the parent LB's embedded array.
func lbFindPool(lb *client.LoadBalancer, id string) *client.LBBackendPool {
	for i := range lb.BackendPools {
		if lb.BackendPools[i].ID == id {
			return &lb.BackendPools[i]
		}
	}
	return nil
}

func lbSetPoolState(m *LBBackendPoolResourceModel, p *client.LBBackendPool) {
	m.ID = types.StringValue(p.ID)
	m.LBID = types.StringValue(p.LBID)
	m.Name = types.StringValue(p.Name)
	m.Algorithm = types.StringValue(p.Algorithm)
	m.HealthCheckEnabled = types.BoolValue(p.HealthCheckEnabled)
	m.HealthCheckType = types.StringValue(p.HealthCheckType)
	m.HealthCheckPath = lbStringPtrOrNull(p.HealthCheckPath)
	m.HealthCheckInterval = types.Int64Value(int64(p.HealthCheckInterval))
	m.HealthCheckTimeout = types.Int64Value(int64(p.HealthCheckTimeout))
	m.HealthCheckHealthyThreshold = types.Int64Value(int64(p.HealthCheckHealthyThreshold))
	m.HealthCheckUnhealthyThreshold = types.Int64Value(int64(p.HealthCheckUnhealthyThreshold))
	m.HealthCheckExpectedStatus = types.StringValue(p.HealthCheckExpectedStatus)
	m.StickyEnabled = types.BoolValue(p.StickyEnabled)
	m.StickyType = lbStringPtrOrNull(p.StickyType)
	m.StickyCookieName = lbStringPtrOrNull(p.StickyCookieName)
	m.StickyTTL = int64OrNull(p.StickyTTL)
	m.ConnectionLimit = int64OrNull(p.ConnectionLimit)
}
