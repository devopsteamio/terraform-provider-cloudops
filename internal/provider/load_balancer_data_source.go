package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &LoadBalancerDataSource{}
	_ datasource.DataSourceWithConfigure = &LoadBalancerDataSource{}
)

func init() { registerDataSource(NewLoadBalancerDataSource) }

// NewLoadBalancerDataSource registers data.cloudops_load_balancer.
func NewLoadBalancerDataSource() datasource.DataSource {
	return &LoadBalancerDataSource{}
}

// LoadBalancerDataSource looks up a load balancer by id or name.
type LoadBalancerDataSource struct {
	client *client.Client
}

type LoadBalancerDataSourceModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	ServerID      types.String `tfsdk:"server_id"`
	LBType        types.String `tfsdk:"lb_type"`
	Status        types.String `tfsdk:"status"`
	BindAddress   types.String `tfsdk:"bind_address"`
	StatsPort     types.Int64  `tfsdk:"stats_port"`
	TenantID      types.String `tfsdk:"tenant_id"`
	ListenerCount types.Int64  `tfsdk:"listener_count"`
	PoolCount     types.Int64  `tfsdk:"pool_count"`
	TotalTargets  types.Int64  `tfsdk:"total_targets"`
}

func (d *LoadBalancerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (d *LoadBalancerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing load balancer by `id` or `name`. There is no " +
			"lookup-by-name API endpoint, so name lookups list all load balancers and filter " +
			"client-side (names are unique per tenant among non-deleted load balancers).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Load balancer UUID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Load balancer name. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description.",
				Computed:            true,
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the hosting bare-metal server.",
				Computed:            true,
			},
			"lb_type": schema.StringAttribute{
				MarkdownDescription: "`external` or `internal`.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status (`active`, `error`, `provisioning`, ...).",
				Computed:            true,
			},
			"bind_address": schema.StringAttribute{
				MarkdownDescription: "Address the listeners bind to.",
				Computed:            true,
			},
			"stats_port": schema.Int64Attribute{
				MarkdownDescription: "HAProxy stats/metrics port.",
				Computed:            true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
			},
			"listener_count": schema.Int64Attribute{
				MarkdownDescription: "Number of listeners.",
				Computed:            true,
			},
			"pool_count": schema.Int64Attribute{
				MarkdownDescription: "Number of backend pools.",
				Computed:            true,
			},
			"total_targets": schema.Int64Attribute{
				MarkdownDescription: "Total targets across all pools.",
				Computed:            true,
			},
		},
	}
}

func (d *LoadBalancerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *LoadBalancerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data LoadBalancerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasID := !data.ID.IsNull() && data.ID.ValueString() != ""
	hasName := !data.Name.IsNull() && data.Name.ValueString() != ""
	if hasID == hasName {
		resp.Diagnostics.AddError("Invalid lookup",
			"Exactly one of `id` or `name` must be set.")
		return
	}

	var lb *client.LoadBalancer
	if hasID {
		got, err := d.client.GetLoadBalancer(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read load balancer", err.Error())
			return
		}
		lb = got
	} else {
		lbs, err := d.client.ListLoadBalancers(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list load balancers", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range lbs {
			if lbs[i].Name == want {
				lb = &lbs[i]
				break
			}
		}
		if lb == nil {
			resp.Diagnostics.AddError("Load balancer not found",
				fmt.Sprintf("no load balancer named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(lb.ID)
	data.Name = types.StringValue(lb.Name)
	data.Description = lbStringPtrOrNull(lb.Description)
	data.ServerID = types.StringValue(lb.ServerID)
	data.LBType = types.StringValue(lb.LBType)
	data.Status = types.StringValue(lb.Status)
	data.BindAddress = lbStringPtrOrNull(lb.BindAddress)
	data.StatsPort = types.Int64Value(int64(lb.StatsPort))
	data.TenantID = types.StringValue(lb.TenantID)
	data.ListenerCount = types.Int64Value(int64(lb.ListenerCount))
	data.PoolCount = types.Int64Value(int64(lb.PoolCount))
	data.TotalTargets = types.Int64Value(int64(lb.TotalTargets))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
