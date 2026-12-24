package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &LoadBalancerResource{}
	_ resource.ResourceWithConfigure   = &LoadBalancerResource{}
	_ resource.ResourceWithImportState = &LoadBalancerResource{}
)

func init() { registerResource(NewLoadBalancerResource) }

// lbDefaultBootstrapPort is bootstrap_port's default. The API has no such
// field (the port is only the provider's temporary create-time listener), so
// an imported load balancer reads it as this default: what a configuration
// that leaves it out plans, and what every load balancer created with the
// default has in state.
const lbDefaultBootstrapPort = 65535

// NewLoadBalancerResource registers cloudops_load_balancer.
func NewLoadBalancerResource() resource.Resource {
	return &LoadBalancerResource{}
}

// LoadBalancerResource manages an HAProxy load balancer instance on a tenant
// server. Listeners, pools, targets, and rules are separate sub-resources.
type LoadBalancerResource struct {
	client *client.Client
}

type LoadBalancerResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	ServerID             types.String `tfsdk:"server_id"`
	LBType               types.String `tfsdk:"lb_type"`
	StatsPort            types.Int64  `tfsdk:"stats_port"`
	BootstrapPort        types.Int64  `tfsdk:"bootstrap_port"`
	Status               types.String `tfsdk:"status"`
	StatusMessage        types.String `tfsdk:"status_message"`
	BindAddress          types.String `tfsdk:"bind_address"`
	TenantID             types.String `tfsdk:"tenant_id"`
	CreateTimeoutMinutes types.Int64  `tfsdk:"create_timeout_minutes"`
	DeleteTimeoutMinutes types.Int64  `tfsdk:"delete_timeout_minutes"`
}

func (r *LoadBalancerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (r *LoadBalancerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An HAProxy load balancer instance provisioned on a tenant bare-metal " +
			"server. Provisioning is asynchronous — the resource waits until the platform reports " +
			"`active`. Manage frontends and backends with the `cloudops_lb_listener`, " +
			"`cloudops_lb_backend_pool`, `cloudops_lb_target`, and `cloudops_lb_rule` sub-resources. " +
			"NOTE: sub-resource changes are staged in the platform database only; they reach the " +
			"running HAProxy when the load balancer's configuration is applied " +
			"(`POST /api/load-balancers/{id}/apply` — not yet modeled in Terraform). " +
			"Because the create API requires at least one inline listener and pool, the provider " +
			"creates a temporary `tf-bootstrap` listener/pool pair and removes it automatically " +
			"once provisioning settles.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Load balancer identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Load balancer name (`^[a-zA-Z0-9_-]+$`, unique per tenant). " +
					"Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Removing it clears the description. " +
					"Must not be `\"\"` — omit the attribute instead.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the bare-metal server that hosts HAProxy. The server " +
					"must be at management level `managed`. Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"lb_type": schema.StringAttribute{
				MarkdownDescription: "`external` (binds the server's public IPv4) or `internal` " +
					"(binds its Nebula mesh IP). Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"stats_port": schema.Int64Attribute{
				MarkdownDescription: "HAProxy stats/metrics port (1024-65535, default `8404`). " +
					"Checked for collisions against every port on the server at create. Changes " +
					"are DB-only until the next config apply.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(8404),
			},
			"bootstrap_port": schema.Int64Attribute{
				MarkdownDescription: "Port used by the temporary `tf-bootstrap` listener during " +
					"creation only (default `65535`). Set this if another load balancer on the " +
					"same server already occupies it. Has no effect after create. Not in the " +
					"API: an imported load balancer reads it as `65535`.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(lbDefaultBootstrapPort),
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `pending` → `provisioning` → `active` | " +
					"`error`; `updating`, `deleting` while transitioning.",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Failure detail (last lines of the provisioning job output) " +
					"when `status` is `error`.",
				Computed: true,
			},
			"bind_address": schema.StringAttribute{
				MarkdownDescription: "Address all listeners bind to, resolved from the server at " +
					"create (`ipv4` for external, `nebula_ip` for internal).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for provisioning to reach `active` " +
					"(default 20 minutes).",
				Optional: true,
			},
			"delete_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the decommission job to finish " +
					"(default 20 minutes).",
				Optional: true,
			},
		},
	}
}

func (r *LoadBalancerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *LoadBalancerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LoadBalancerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API requires >=1 inline listener and pool; create a bootstrap pair
	// and remove it below once the LB leaves its transitional state.
	in := client.LoadBalancerCreate{
		Name:      plan.Name.ValueString(),
		ServerID:  plan.ServerID.ValueString(),
		LBType:    plan.LBType.ValueString(),
		StatsPort: lbIntPtr(plan.StatsPort),
		Listeners: []client.LBListenerInline{{
			Name:            lbBootstrapName,
			Port:            int(plan.BootstrapPort.ValueInt64()),
			Protocol:        "TCP",
			DefaultPoolName: lbBootstrapName,
		}},
		BackendPools: []client.LBBackendPoolInline{{Name: lbBootstrapName}},
	}
	if !plan.Description.IsNull() {
		in.Description = lbStrPtr(plan.Description)
	}

	created, err := r.client.CreateLoadBalancer(ctx, in)
	if err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
			resp.Diagnostics.AddError("Load balancer name already exists",
				fmt.Sprintf("A non-deleted load balancer named %q already exists in this tenant "+
					"(names are unique per tenant): %s", plan.Name.ValueString(), err))
			return
		}
		resp.Diagnostics.AddError("Failed to create load balancer", err.Error())
		return
	}

	// Record state immediately: the row exists even if the wait below fails
	// (Terraform will taint it instead of leaking it).
	lbSetLoadBalancerState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	final, err := r.waitSettled(ctx, created.ID, lbTimeout(plan.CreateTimeoutMinutes, 20*time.Minute))
	if err != nil {
		resp.Diagnostics.AddError("Load balancer did not finish provisioning",
			fmt.Sprintf("load balancer %s: %s. The resource is recorded in state and will be "+
				"replaced on the next apply.", created.ID, err))
		return
	}

	// Remove the bootstrap listener/pool (listener first — pools cannot be
	// deleted while a listener still uses them as default backend).
	for _, l := range final.Listeners {
		if l.Name == lbBootstrapName {
			if derr := r.client.DeleteLBListener(ctx, final.ID, l.ID); derr != nil && !client.IsLBChildGone(derr) {
				resp.Diagnostics.AddWarning("Could not remove bootstrap listener",
					fmt.Sprintf("listener %s: %s — delete it manually.", l.ID, derr))
			}
		}
	}
	for _, p := range final.BackendPools {
		if p.Name == lbBootstrapName {
			if derr := r.client.DeleteLBPool(ctx, final.ID, p.ID); derr != nil && !client.IsLBChildGone(derr) {
				resp.Diagnostics.AddWarning("Could not remove bootstrap pool",
					fmt.Sprintf("pool %s: %s — delete it manually.", p.ID, derr))
			}
		}
	}

	// The bootstrap removal above is DB-only; without an apply the provisioned
	// haproxy.cfg keeps an orphan tf-bootstrap frontend bound on bind_address.
	// Push the cleaned config to the host so DB and HAProxy converge.
	if final.Status == "active" {
		if _, aerr := r.client.ApplyLoadBalancer(ctx, final.ID); aerr != nil {
			resp.Diagnostics.AddWarning("Could not apply cleaned HAProxy config",
				fmt.Sprintf("the temporary tf-bootstrap frontend may still be bound on port %d "+
					"until the next config apply: %s", plan.BootstrapPort.ValueInt64(), aerr))
		}
	}

	if final.Status == "error" {
		lbSetLoadBalancerState(&plan, final)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		msg := ""
		if final.StatusMessage != nil {
			msg = *final.StatusMessage
		}
		resp.Diagnostics.AddError("Load balancer provisioning failed",
			fmt.Sprintf("load balancer %s ended in status \"error\": %s", final.ID, msg))
		return
	}

	// Re-read so counts/status reflect the bootstrap cleanup.
	refreshed, err := r.client.GetLoadBalancer(ctx, final.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read load balancer after create", err.Error())
		return
	}
	lbSetLoadBalancerState(&plan, refreshed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LoadBalancerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lb, err := r.client.GetLoadBalancer(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// DELETE hard-deletes on success, so a vanished row means gone.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read load balancer", err.Error())
		return
	}
	lbSetLoadBalancerState(&state, lb)
	// bootstrap_port is not in the API: keep the value in state, and give an
	// import (null) the default, or a config without it would plan an update.
	if state.BootstrapPort.IsNull() {
		state.BootstrapPort = types.Int64Value(lbDefaultBootstrapPort)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LoadBalancerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LoadBalancerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only description and stats_port are updatable (DB-only until the next
	// config apply). Removing description clears it via an empty string —
	// the API skips nulls in partial updates.
	desc := ""
	if !plan.Description.IsNull() {
		desc = plan.Description.ValueString()
	}
	updated, err := r.client.UpdateLoadBalancer(ctx, plan.ID.ValueString(), client.LoadBalancerUpdate{
		Description: &desc,
		StatsPort:   lbIntPtr(plan.StatsPort),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update load balancer",
			err.Error()+" (updates are rejected while the load balancer is provisioning/updating/deleting)")
		return
	}
	lbSetLoadBalancerState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LoadBalancerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueString()
	if err := r.client.DeleteLoadBalancer(ctx, id, false); err != nil {
		if client.IsLBChildGone(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to delete load balancer",
			err.Error()+" (deletes are rejected while the load balancer is provisioning/updating/deleting)")
		return
	}

	// The DELETE is async: status flips to "deleting" and the reconciler
	// hard-deletes the row when the host-side decommission succeeds.
	timeout := lbTimeout(state.DeleteTimeoutMinutes, 20*time.Minute)
	err := client.WaitFor(ctx, timeout, 2*time.Second,
		fmt.Sprintf("load balancer %s to finish deleting", id),
		func(ctx context.Context) (client.WaitState, error) {
			lb, gerr := r.client.GetLoadBalancer(ctx, id)
			if gerr != nil {
				if client.IsNotFound(gerr) {
					return client.WaitState{Done: true}, nil
				}
				return client.WaitState{}, gerr
			}
			if lb.Status == "error" {
				msg := ""
				if lb.StatusMessage != nil {
					msg = *lb.StatusMessage
				}
				return client.WaitState{}, fmt.Errorf("decommission failed: %s", msg)
			}
			return client.WaitState{Status: lb.Status}, nil
		})
	if err != nil {
		resp.Diagnostics.AddError("Load balancer deletion did not complete", err.Error())
	}
}

func (r *LoadBalancerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// waitSettled polls until the LB leaves pending/provisioning.
func (r *LoadBalancerResource) waitSettled(ctx context.Context, id string, timeout time.Duration) (*client.LoadBalancer, error) {
	var last *client.LoadBalancer
	err := client.WaitFor(ctx, timeout, 2*time.Second,
		fmt.Sprintf("load balancer %s to finish provisioning", id),
		func(ctx context.Context) (client.WaitState, error) {
			lb, err := r.client.GetLoadBalancer(ctx, id)
			if err != nil {
				return client.WaitState{}, err
			}
			last = lb
			done := lb.Status != "pending" && lb.Status != "provisioning"
			return client.WaitState{Done: done, Status: lb.Status}, nil
		})
	if err != nil {
		return nil, err
	}
	return last, nil
}

func lbSetLoadBalancerState(m *LoadBalancerResourceModel, lb *client.LoadBalancer) {
	m.ID = types.StringValue(lb.ID)
	m.Name = types.StringValue(lb.Name)
	m.Description = lbStringPtrOrNull(lb.Description)
	m.ServerID = types.StringValue(lb.ServerID)
	m.LBType = types.StringValue(lb.LBType)
	m.StatsPort = types.Int64Value(int64(lb.StatsPort))
	m.Status = types.StringValue(lb.Status)
	m.StatusMessage = lbStringPtrOrNull(lb.StatusMessage)
	m.BindAddress = lbStringPtrOrNull(lb.BindAddress)
	m.TenantID = types.StringValue(lb.TenantID)
}
