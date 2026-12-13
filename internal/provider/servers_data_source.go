package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &ServersDataSource{}
	_ datasource.DataSourceWithConfigure = &ServersDataSource{}
)

func init() { registerDataSource(NewServersDataSource) }

// NewServersDataSource registers data.cloudops_servers.
func NewServersDataSource() datasource.DataSource {
	return &ServersDataSource{}
}

// ServersDataSource lists all tenant servers, optionally filtered by type.
type ServersDataSource struct {
	client *client.Client
}

type ServersDataSourceModel struct {
	Type    types.String `tfsdk:"type"`
	Servers types.List   `tfsdk:"servers"`
}

// computeServersItemModel is one entry of data.cloudops_servers.servers.
type computeServersItemModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	User            types.String `tfsdk:"user"`
	Ipv4            types.String `tfsdk:"ipv4"`
	Fqdn            types.String `tfsdk:"fqdn"`
	ServerType      types.String `tfsdk:"server_type"`
	Status          types.String `tfsdk:"status"`
	ManagementLevel types.String `tfsdk:"management_level"`
	HostServerID    types.String `tfsdk:"host_server_id"`
	NebulaIP        types.String `tfsdk:"nebula_ip"`
}

func computeServersItemAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":               types.StringType,
		"name":             types.StringType,
		"user":             types.StringType,
		"ipv4":             types.StringType,
		"fqdn":             types.StringType,
		"server_type":      types.StringType,
		"status":           types.StringType,
		"management_level": types.StringType,
		"host_server_id":   types.StringType,
		"nebula_ip":        types.StringType,
	}
}

func (d *ServersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servers"
}

func (d *ServersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "List all servers in the tenant, optionally filtered by type. Pagination " +
			"is handled transparently. For full details of one server use `data.cloudops_server`.",
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				MarkdownDescription: "Optional server-side filter: `baremetal` or `virtual`.",
				Optional:            true,
			},
			"servers": schema.ListNestedAttribute{
				MarkdownDescription: "All matching servers.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Server UUID.",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Server name.",
							Computed:            true,
						},
						"user": schema.StringAttribute{
							MarkdownDescription: "SSH login user.",
							Computed:            true,
						},
						"ipv4": schema.StringAttribute{
							MarkdownDescription: "IPv4 address.",
							Computed:            true,
						},
						"fqdn": schema.StringAttribute{
							MarkdownDescription: "Fully qualified domain name.",
							Computed:            true,
						},
						"server_type": schema.StringAttribute{
							MarkdownDescription: "`baremetal` or `virtual`.",
							Computed:            true,
						},
						"status": schema.StringAttribute{
							MarkdownDescription: "Lifecycle status.",
							Computed:            true,
						},
						"management_level": schema.StringAttribute{
							MarkdownDescription: "Management ladder rung.",
							Computed:            true,
						},
						"host_server_id": schema.StringAttribute{
							MarkdownDescription: "Host bare-metal ID (VMs only).",
							Computed:            true,
						},
						"nebula_ip": schema.StringAttribute{
							MarkdownDescription: "Overlay (Nebula mesh) IP.",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *ServersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ServersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ServersDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	filter := ""
	if !data.Type.IsNull() {
		filter = data.Type.ValueString()
		if filter != "baremetal" && filter != "virtual" {
			resp.Diagnostics.AddError("Invalid type filter",
				fmt.Sprintf("`type` must be \"baremetal\" or \"virtual\", got %q.", filter))
			return
		}
	}

	servers, err := d.client.ListServers(ctx, filter)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list servers", err.Error())
		return
	}

	items := make([]computeServersItemModel, 0, len(servers))
	for _, s := range servers {
		items = append(items, computeServersItemModel{
			ID:              types.StringValue(s.ID),
			Name:            types.StringValue(s.Name),
			User:            types.StringValue(s.User),
			Ipv4:            stringOrNull(s.Ipv4),
			Fqdn:            stringOrNull(s.Fqdn),
			ServerType:      stringOrNull(s.ServerType),
			Status:          stringOrNull(s.Status),
			ManagementLevel: stringOrNull(s.ManagementLevel),
			HostServerID:    stringOrNull(s.HostServerID),
			NebulaIP:        stringOrNull(s.NebulaIP),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: computeServersItemAttrTypes()}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Servers = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
