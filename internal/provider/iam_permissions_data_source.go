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
	_ datasource.DataSource              = &IAMPermissionsDataSource{}
	_ datasource.DataSourceWithConfigure = &IAMPermissionsDataSource{}
)

func init() { registerDataSource(NewIAMPermissionsDataSource) }

// NewIAMPermissionsDataSource registers data.cloudops_iam_permissions.
func NewIAMPermissionsDataSource() datasource.DataSource {
	return &IAMPermissionsDataSource{}
}

// IAMPermissionsDataSource exposes the static permission vocabulary used by
// cloudops_iam_role.permissions.
type IAMPermissionsDataSource struct {
	client *client.Client
}

type IAMPermissionsDataSourceModel struct {
	Resources types.List   `tfsdk:"resources"`
	Actions   types.List   `tfsdk:"actions"`
	Wildcards types.List   `tfsdk:"wildcards"`
	Format    types.String `tfsdk:"format"`
}

func (d *IAMPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_permissions"
}

func (d *IAMPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The static catalog of valid IAM permission components: the resources " +
			"and actions that may be combined as `resource:action` in `cloudops_iam_role.permissions`, " +
			"plus the accepted wildcard forms.",
		Attributes: map[string]schema.Attribute{
			"resources": schema.ListAttribute{
				MarkdownDescription: "Valid permission resources (sorted; the `*` wildcard is listed separately).",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"actions": schema.ListAttribute{
				MarkdownDescription: "Valid permission actions (sorted; the `*` wildcard is listed separately).",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"wildcards": schema.ListAttribute{
				MarkdownDescription: "Accepted wildcard permission forms (e.g. `*:*`).",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"format": schema.StringAttribute{
				MarkdownDescription: "Permission string format (`resource:action`).",
				Computed:            true,
			},
		},
	}
}

func (d *IAMPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *IAMPermissionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	cat, err := d.client.GetIAMPermissions(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read IAM permissions catalog", err.Error())
		return
	}
	data := IAMPermissionsDataSourceModel{
		Resources: iamStringsToList(cat.Resources),
		Actions:   iamStringsToList(cat.Actions),
		Wildcards: iamStringsToList(cat.Wildcards),
		Format:    types.StringValue(cat.Format),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
