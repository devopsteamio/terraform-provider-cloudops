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
	_ datasource.DataSource              = &SecurityGroupsDataSource{}
	_ datasource.DataSourceWithConfigure = &SecurityGroupsDataSource{}
)

func init() { registerDataSource(NewSecurityGroupsDataSource) }

// NewSecurityGroupsDataSource registers data.cloudops_security_groups.
func NewSecurityGroupsDataSource() datasource.DataSource {
	return &SecurityGroupsDataSource{}
}

// SecurityGroupsDataSource lists all security groups in the tenant.
type SecurityGroupsDataSource struct {
	client *client.Client
}

type SecurityGroupsDataSourceModel struct {
	SecurityGroups []SecurityGroupsDataSourceItem `tfsdk:"security_groups"`
}

type SecurityGroupsDataSourceItem struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Notes     types.String `tfsdk:"notes"`
	GroupType types.String `tfsdk:"group_type"`
	VlanID    types.Int64  `tfsdk:"vlan_id"`
	IsDefault types.Bool   `tfsdk:"is_default"`
	TenantID  types.String `tfsdk:"tenant_id"`
}

func (d *SecurityGroupsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_groups"
}

func (d *SecurityGroupsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all security groups in the tenant, sorted by name. The list " +
			"endpoint does not include rules — manage or inspect rules via " +
			"`cloudops_security_group_rule`.",
		Attributes: map[string]schema.Attribute{
			"security_groups": schema.ListNestedAttribute{
				MarkdownDescription: "All security groups, sorted by name.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Security group identifier (UUID).",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Security group name.",
							Computed:            true,
						},
						"notes": schema.StringAttribute{
							MarkdownDescription: "Free-form notes.",
							Computed:            true,
						},
						"group_type": schema.StringAttribute{
							MarkdownDescription: "Group type: `baremetal` or `virtual`.",
							Computed:            true,
						},
						"vlan_id": schema.Int64Attribute{
							MarkdownDescription: "Server-allocated VLAN id.",
							Computed:            true,
						},
						"is_default": schema.BoolAttribute{
							MarkdownDescription: "True for the tenant's auto-created default group.",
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

func (d *SecurityGroupsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SecurityGroupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SecurityGroupsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	groups, err := d.client.ListSecurityGroups(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list security groups", err.Error())
		return
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })

	data.SecurityGroups = make([]SecurityGroupsDataSourceItem, 0, len(groups))
	for _, g := range groups {
		data.SecurityGroups = append(data.SecurityGroups, SecurityGroupsDataSourceItem{
			ID:        types.StringValue(g.ID),
			Name:      types.StringValue(g.Name),
			Notes:     secfwStringPtrOrNull(g.Notes),
			GroupType: types.StringValue(g.GroupType),
			VlanID:    int64OrNull(g.VlanID),
			IsDefault: types.BoolValue(g.IsDefault),
			TenantID:  types.StringValue(g.TenantID),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
