package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &IAMUsersDataSource{}
	_ datasource.DataSourceWithConfigure = &IAMUsersDataSource{}
)

func init() { registerDataSource(NewIAMUsersDataSource) }

// NewIAMUsersDataSource registers data.cloudops_iam_users.
func NewIAMUsersDataSource() datasource.DataSource {
	return &IAMUsersDataSource{}
}

// IAMUsersDataSource lists every tenant user.
type IAMUsersDataSource struct {
	client *client.Client
}

type IAMUsersDataSourceModel struct {
	Users []iamUserModel `tfsdk:"users"`
}

func (d *IAMUsersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_users"
}

func (d *IAMUsersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All IAM users of the tenant, sorted by email. Users materialize when " +
			"they first log in — someone invited to the organization who has never opened the " +
			"tenant will not appear here.",
		Attributes: map[string]schema.Attribute{
			"users": schema.ListNestedAttribute{
				MarkdownDescription: "Tenant users, sorted by email.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: iamUserComputedAttributes(),
				},
			},
		},
	}
}

func (d *IAMUsersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *IAMUsersDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	users, err := d.client.ListIAMUsers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list IAM users", err.Error())
		return
	}
	// The backend orders by email already; re-sort for a deterministic state
	// regardless of paging boundaries.
	sort.Slice(users, func(i, j int) bool { return users[i].Email < users[j].Email })

	data := IAMUsersDataSourceModel{Users: make([]iamUserModel, 0, len(users))}
	for i := range users {
		data.Users = append(data.Users, iamUserToModel(&users[i]))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
