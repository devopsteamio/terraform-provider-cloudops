package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &LBListenerResource{}
	_ resource.ResourceWithConfigure   = &LBListenerResource{}
	_ resource.ResourceWithImportState = &LBListenerResource{}
)

func init() { registerResource(NewLBListenerResource) }

// NewLBListenerResource registers cloudops_lb_listener.
func NewLBListenerResource() resource.Resource {
	return &LBListenerResource{}
}

// LBListenerResource manages a frontend listener on a load balancer.
type LBListenerResource struct {
	client *client.Client
}

type LBListenerResourceModel struct {
	ID               types.String `tfsdk:"id"`
	LBID             types.String `tfsdk:"lb_id"`
	Name             types.String `tfsdk:"name"`
	Port             types.Int64  `tfsdk:"port"`
	Protocol         types.String `tfsdk:"protocol"`
	SSLCert          types.String `tfsdk:"ssl_cert"`
	SSLKey           types.String `tfsdk:"ssl_key"`
	SSLCertificateID types.String `tfsdk:"ssl_certificate_id"`
	DefaultPoolID    types.String `tfsdk:"default_pool_id"`
	MaxConnections   types.Int64  `tfsdk:"max_connections"`
	RateLimitRPS     types.Int64  `tfsdk:"rate_limit_rps"`
	RateLimitBurst   types.Int64  `tfsdk:"rate_limit_burst"`
	HasTLS           types.Bool   `tfsdk:"has_tls"`
}

func (r *LBListenerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lb_listener"
}

func (r *LBListenerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A frontend listener (port + protocol) on a `cloudops_load_balancer`. " +
			"Changes are staged in the platform database and reach HAProxy on the next config " +
			"apply. There is no per-listener GET endpoint — reads go through the parent load " +
			"balancer.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Listener identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"lb_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent load balancer. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Listener name (rendered into the HAProxy frontend name).",
				Required:            true,
			},
			"port": schema.Int64Attribute{
				MarkdownDescription: "Bind port (1-65535, unique per load balancer). The API cannot " +
					"change a listener's port — changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"protocol": schema.StringAttribute{
				MarkdownDescription: "`HTTP`, `HTTPS`, or `TCP`. Not updatable — changing it forces " +
					"replacement. `HTTPS` requires either `ssl_certificate_id` or `ssl_cert`+`ssl_key`.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"ssl_cert": schema.StringAttribute{
				MarkdownDescription: "Inline PEM certificate (chain) for HTTPS. Write-only: the API " +
					"seals it at rest and never returns it, so Terraform cannot detect out-of-band " +
					"changes to it.",
				Optional:  true,
				Sensitive: true,
			},
			"ssl_key": schema.StringAttribute{
				MarkdownDescription: "Inline PEM private key for HTTPS. Write-only and sealed at " +
					"rest — never returned by the API.",
				Optional:  true,
				Sensitive: true,
			},
			"ssl_certificate_id": schema.StringAttribute{
				MarkdownDescription: "UUID of a managed SSL certificate (preferred over inline " +
					"`ssl_cert`/`ssl_key`).",
				Optional: true,
			},
			"default_pool_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the backend pool that receives traffic not matched " +
					"by any rule.",
				Required: true,
			},
			"max_connections": schema.Int64Attribute{
				MarkdownDescription: "Maximum concurrent connections (1-1000000).",
				Optional:            true,
			},
			"rate_limit_rps": schema.Int64Attribute{
				MarkdownDescription: "Requests-per-second rate limit (HTTP/HTTPS only).",
				Optional:            true,
			},
			"rate_limit_burst": schema.Int64Attribute{
				MarkdownDescription: "Burst allowance for the rate limit.",
				Optional:            true,
			},
			"has_tls": schema.BoolAttribute{
				MarkdownDescription: "Whether the listener terminates TLS (protocol == HTTPS).",
				Computed:            true,
			},
		},
	}
}

func (r *LBListenerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *LBListenerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LBListenerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lbID := plan.LBID.ValueString()
	created, err := r.client.AddLBListener(ctx, lbID, client.LBListenerCreate{
		Name:             plan.Name.ValueString(),
		Port:             int(plan.Port.ValueInt64()),
		Protocol:         plan.Protocol.ValueString(),
		SSLCert:          lbStrPtr(plan.SSLCert),
		SSLKey:           lbStrPtr(plan.SSLKey),
		SSLCertificateID: lbStrPtr(plan.SSLCertificateID),
		DefaultPoolID:    plan.DefaultPoolID.ValueString(),
		MaxConnections:   lbIntPtr(plan.MaxConnections),
		RateLimitRPS:     lbIntPtr(plan.RateLimitRPS),
		RateLimitBurst:   lbIntPtr(plan.RateLimitBurst),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create load balancer listener", err.Error())
		return
	}

	lbSetListenerState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBListenerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LBListenerResourceModel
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
	listener := lbFindListener(lb, state.ID.ValueString())
	if listener == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	// ssl_cert/ssl_key are write-only; keep the last applied values in state.
	lbSetListenerState(&state, listener)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LBListenerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state LBListenerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API's partial update skips null fields — these cannot be unset.
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "ssl_cert", state.SSLCert, plan.SSLCert)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "ssl_key", state.SSLKey, plan.SSLKey)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "ssl_certificate_id", state.SSLCertificateID, plan.SSLCertificateID)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "max_connections", state.MaxConnections, plan.MaxConnections)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "rate_limit_rps", state.RateLimitRPS, plan.RateLimitRPS)
	lbCheckUnset(&resp.Diagnostics, "cloudops_lb_listener", "rate_limit_burst", state.RateLimitBurst, plan.RateLimitBurst)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateLBListener(ctx, plan.LBID.ValueString(), plan.ID.ValueString(),
		client.LBListenerUpdate{
			Name:             lbStrPtr(plan.Name),
			SSLCert:          lbStrPtr(plan.SSLCert),
			SSLKey:           lbStrPtr(plan.SSLKey),
			SSLCertificateID: lbStrPtr(plan.SSLCertificateID),
			DefaultPoolID:    lbStrPtr(plan.DefaultPoolID),
			MaxConnections:   lbIntPtr(plan.MaxConnections),
			RateLimitRPS:     lbIntPtr(plan.RateLimitRPS),
			RateLimitBurst:   lbIntPtr(plan.RateLimitBurst),
		})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update load balancer listener", err.Error())
		return
	}
	lbSetListenerState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBListenerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LBListenerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteLBListener(ctx, state.LBID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsLBChildGone(err) {
		resp.Diagnostics.AddError("Failed to delete load balancer listener", err.Error())
	}
}

func (r *LBListenerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := lbSplitImportID(req.ID, "<lb_id>:<listener_id>", 2)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("lb_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// lbFindListener locates a listener by id inside the parent LB's embedded array.
func lbFindListener(lb *client.LoadBalancer, id string) *client.LBListener {
	for i := range lb.Listeners {
		if lb.Listeners[i].ID == id {
			return &lb.Listeners[i]
		}
	}
	return nil
}

// lbSetListenerState maps the API listener onto the model. ssl_cert/ssl_key
// are intentionally NOT touched — they are write-only in the API, so the
// model keeps whatever the config last applied.
func lbSetListenerState(m *LBListenerResourceModel, l *client.LBListener) {
	m.ID = types.StringValue(l.ID)
	m.LBID = types.StringValue(l.LBID)
	m.Name = types.StringValue(l.Name)
	m.Port = types.Int64Value(int64(l.Port))
	m.Protocol = types.StringValue(l.Protocol)
	m.SSLCertificateID = lbStringPtrOrNull(l.SSLCertificateID)
	m.DefaultPoolID = lbStringPtrOrNull(l.DefaultPoolID)
	m.MaxConnections = int64OrNull(l.MaxConnections)
	m.RateLimitRPS = int64OrNull(l.RateLimitRPS)
	m.RateLimitBurst = int64OrNull(l.RateLimitBurst)
	m.HasTLS = types.BoolValue(l.HasTLS)
}
