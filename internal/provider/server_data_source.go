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
	_ datasource.DataSource              = &ServerDataSource{}
	_ datasource.DataSourceWithConfigure = &ServerDataSource{}
)

func init() { registerDataSource(NewServerDataSource) }

// NewServerDataSource registers data.cloudops_server.
func NewServerDataSource() datasource.DataSource {
	return &ServerDataSource{}
}

// ServerDataSource looks up a server (bare metal or VM) by id or name.
type ServerDataSource struct {
	client *client.Client
}

type ServerDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	User            types.String `tfsdk:"user"`
	Ipv4            types.String `tfsdk:"ipv4"`
	Fqdn            types.String `tfsdk:"fqdn"`
	Ipv6            types.String `tfsdk:"ipv6"`
	ServerType      types.String `tfsdk:"server_type"`
	Status          types.String `tfsdk:"status"`
	ManagementLevel types.String `tfsdk:"management_level"`
	SSHKeyID        types.String `tfsdk:"ssh_key_id"`
	HostServerID    types.String `tfsdk:"host_server_id"`
	Vcpus           types.Int64  `tfsdk:"vcpus"`
	RamMB           types.Int64  `tfsdk:"ram_mb"`
	DiskGB          types.Int64  `tfsdk:"disk_gb"`
	OsImage         types.String `tfsdk:"os_image"`
	NebulaIP        types.String `tfsdk:"nebula_ip"`
	NebulaEnrolled  types.Bool   `tfsdk:"nebula_enrolled"`
	MacAddress      types.String `tfsdk:"mac_address"`
	TotalCPUCores   types.Int64  `tfsdk:"total_cpu_cores"`
	TotalRamMB      types.Int64  `tfsdk:"total_ram_mb"`
	TotalDiskGB     types.Int64  `tfsdk:"total_disk_gb"`
	TenantID        types.String `tfsdk:"tenant_id"`
	CreatedAt       types.String `tfsdk:"created_at"`
	UpdatedAt       types.String `tfsdk:"updated_at"`
}

func (d *ServerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (d *ServerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a single server (bare metal or virtual machine) by `id` or `name`. " +
			"The API has no server-side name filter, so name lookups list all servers and filter " +
			"client-side (names are unique per tenant).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Server UUID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Server name. Exactly one of `id` or `name` must be set.",
				Optional:            true,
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
			"ipv6": schema.StringAttribute{
				MarkdownDescription: "IPv6 address.",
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
				MarkdownDescription: "Management ladder rung (`discovered`/`monitored`/`inventoried`/`managed`).",
				Computed:            true,
			},
			"ssh_key_id": schema.StringAttribute{
				MarkdownDescription: "Associated SSH key ID.",
				Computed:            true,
			},
			"host_server_id": schema.StringAttribute{
				MarkdownDescription: "Host bare-metal ID (VMs only).",
				Computed:            true,
			},
			"vcpus": schema.Int64Attribute{
				MarkdownDescription: "Virtual CPUs (VMs only).",
				Computed:            true,
			},
			"ram_mb": schema.Int64Attribute{
				MarkdownDescription: "RAM in MB (VMs only).",
				Computed:            true,
			},
			"disk_gb": schema.Int64Attribute{
				MarkdownDescription: "Disk in GB (VMs only).",
				Computed:            true,
			},
			"os_image": schema.StringAttribute{
				MarkdownDescription: "OS image (VMs only).",
				Computed:            true,
			},
			"nebula_ip": schema.StringAttribute{
				MarkdownDescription: "Overlay (Nebula mesh) IP.",
				Computed:            true,
			},
			"nebula_enrolled": schema.BoolAttribute{
				MarkdownDescription: "Whether the server is enrolled in the Nebula mesh.",
				Computed:            true,
			},
			"mac_address": schema.StringAttribute{
				MarkdownDescription: "MAC address, when recorded.",
				Computed:            true,
			},
			"total_cpu_cores": schema.Int64Attribute{
				MarkdownDescription: "Discovered CPU cores.",
				Computed:            true,
			},
			"total_ram_mb": schema.Int64Attribute{
				MarkdownDescription: "Discovered RAM (MB).",
				Computed:            true,
			},
			"total_disk_gb": schema.Int64Attribute{
				MarkdownDescription: "Discovered disk (GB).",
				Computed:            true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp.",
				Computed:            true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp.",
				Computed:            true,
			},
		},
	}
}

func (d *ServerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ServerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ServerDataSourceModel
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

	var server *client.Server
	if hasID {
		s, err := d.client.GetServer(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read server", err.Error())
			return
		}
		server = s
	} else {
		servers, err := d.client.ListServers(ctx, "")
		if err != nil {
			resp.Diagnostics.AddError("Failed to list servers", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range servers {
			if servers[i].Name == want {
				server = &servers[i]
				break
			}
		}
		if server == nil {
			resp.Diagnostics.AddError("Server not found",
				fmt.Sprintf("no server named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(server.ID)
	data.Name = types.StringValue(server.Name)
	data.User = types.StringValue(server.User)
	data.Ipv4 = stringOrNull(server.Ipv4)
	data.Fqdn = stringOrNull(server.Fqdn)
	data.Ipv6 = stringOrNull(server.Ipv6)
	data.ServerType = stringOrNull(server.ServerType)
	data.Status = stringOrNull(server.Status)
	data.ManagementLevel = stringOrNull(server.ManagementLevel)
	data.SSHKeyID = stringOrNull(server.SSHKeyID)
	data.HostServerID = stringOrNull(server.HostServerID)
	data.Vcpus = computeInt64OrNull(server.Vcpus)
	data.RamMB = computeInt64OrNull(server.RamMB)
	data.DiskGB = computeInt64OrNull(server.DiskGB)
	data.OsImage = stringOrNull(server.OsImage)
	data.NebulaIP = stringOrNull(server.NebulaIP)
	data.NebulaEnrolled = types.BoolValue(server.NebulaEnrolled)
	data.MacAddress = stringOrNull(server.MacAddress)
	data.TotalCPUCores = computeInt64OrNull(server.TotalCPUCores)
	data.TotalRamMB = computeInt64OrNull(server.TotalRamMB)
	data.TotalDiskGB = computeInt64OrNull(server.TotalDiskGB)
	data.TenantID = types.StringValue(server.TenantID)
	data.CreatedAt = stringOrNull(server.CreatedAt)
	data.UpdatedAt = stringOrNull(server.UpdatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
