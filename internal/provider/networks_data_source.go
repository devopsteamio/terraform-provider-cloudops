package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &NetworksDataSource{}
	_ datasource.DataSourceWithConfigure = &NetworksDataSource{}
)

func init() { registerDataSource(NewNetworksDataSource) }

// NewNetworksDataSource registers data.cloudops_networks.
func NewNetworksDataSource() datasource.DataSource {
	return &NetworksDataSource{}
}

// NetworksDataSource lists all networks in the tenant.
type NetworksDataSource struct {
	client *client.Client
}

type NetworksDataSourceModel struct {
	Networks []NetworksDataSourceItem `tfsdk:"networks"`
}

type NetworksDataSourceItem struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Cidr            types.String `tfsdk:"cidr"`
	Gateway         types.String `tfsdk:"gateway"`
	DNSServers      types.String `tfsdk:"dns_servers"`
	BridgeName      types.String `tfsdk:"bridge_name"`
	NetworkType     types.String `tfsdk:"network_type"`
	ParentNetworkID types.String `tfsdk:"parent_network_id"`
	Notes           types.String `tfsdk:"notes"`
	AvailableIPs    types.Int64  `tfsdk:"available_ips"`
	UsedIPs         types.Int64  `tfsdk:"used_ips"`
	TenantID        types.String `tfsdk:"tenant_id"`
}

func (d *NetworksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_networks"
}

func (d *NetworksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all networks in the tenant, sorted by name. Useful for looking up " +
			"an existing network's id to attach a `cloudops_virtual_machine` to.",
		Attributes: map[string]schema.Attribute{
			"networks": schema.ListNestedAttribute{
				MarkdownDescription: "All networks, sorted by name.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Network identifier (UUID).",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Network name.",
							Computed:            true,
						},
						"cidr": schema.StringAttribute{
							MarkdownDescription: "Network range in CIDR notation (normalized server-side).",
							Computed:            true,
						},
						"gateway": schema.StringAttribute{
							MarkdownDescription: "Gateway IP, or null when unset.",
							Computed:            true,
						},
						"dns_servers": schema.StringAttribute{
							MarkdownDescription: "Comma-separated DNS server IPs, or null when unset.",
							Computed:            true,
						},
						"bridge_name": schema.StringAttribute{
							MarkdownDescription: "Host bridge interface backing the network.",
							Computed:            true,
						},
						"network_type": schema.StringAttribute{
							MarkdownDescription: "Network type (e.g. `bridge`).",
							Computed:            true,
						},
						"parent_network_id": schema.StringAttribute{
							MarkdownDescription: "Parent network UUID for derived networks, else null.",
							Computed:            true,
						},
						"notes": schema.StringAttribute{
							MarkdownDescription: "Free-form notes.",
							Computed:            true,
						},
						"available_ips": schema.Int64Attribute{
							MarkdownDescription: "Addresses still allocatable from the range.",
							Computed:            true,
						},
						"used_ips": schema.Int64Attribute{
							MarkdownDescription: "Addresses currently allocated.",
							Computed:            true,
						},
						"tenant_id": schema.StringAttribute{
							MarkdownDescription: "Owning tenant.",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *NetworksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", req.ProviderData))
		return
	}
	d.client = c
}

func (d *NetworksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data NetworksDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	networks, err := d.client.ListNetworks(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list networks", err.Error())
		return
	}
	// The API has no defined list order; sort so the data source is stable.
	sort.Slice(networks, func(i, j int) bool { return networks[i].Name < networks[j].Name })

	data.Networks = make([]NetworksDataSourceItem, 0, len(networks))
	for _, n := range networks {
		data.Networks = append(data.Networks, NetworksDataSourceItem{
			ID:              types.StringValue(n.ID),
			Name:            types.StringValue(n.Name),
			Cidr:            types.StringValue(n.Cidr),
			Gateway:         secfwStringPtrOrNull(n.Gateway),
			DNSServers:      secfwStringPtrOrNull(n.DNSServers),
			BridgeName:      types.StringValue(n.BridgeName),
			NetworkType:     types.StringValue(n.NetworkType),
			ParentNetworkID: secfwStringPtrOrNull(n.ParentNetworkID),
			Notes:           secfwStringPtrOrNull(n.Notes),
			AvailableIPs:    types.Int64Value(int64(n.AvailableIPs)),
			UsedIPs:         types.Int64Value(int64(n.UsedIPs)),
			TenantID:        types.StringValue(n.TenantID),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
