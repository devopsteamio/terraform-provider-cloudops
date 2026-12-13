package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &DBInstanceDataSource{}
	_ datasource.DataSourceWithConfigure = &DBInstanceDataSource{}
)

func init() { registerDataSource(NewDBInstanceDataSource) }

// NewDBInstanceDataSource registers data.cloudops_db_instance.
func NewDBInstanceDataSource() datasource.DataSource {
	return &DBInstanceDataSource{}
}

// DBInstanceDataSource looks up a single managed database instance by id or
// name. The name lookup lists and filters client-side (the API has no name
// filter); names are unique per tenant so this is unambiguous.
type DBInstanceDataSource struct {
	client *client.Client
}

func (d *DBInstanceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_db_instance"
}

func (d *DBInstanceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := dbInstanceItemAttributes()
	// id/name become lookup arguments.
	attrs["id"] = schema.StringAttribute{
		MarkdownDescription: "Instance UUID. Exactly one of `id` or `name` must be set.",
		Optional:            true,
		Computed:            true,
	}
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Instance name. Exactly one of `id` or `name` must be set.",
		Optional:            true,
		Computed:            true,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "**Beta** — Look up an existing managed database instance by `id` or `name`.",
		Attributes:          attrs,
	}
}

func (d *DBInstanceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *DBInstanceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data dbInstanceItemModel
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

	var inst *client.DBInstance
	if hasID {
		got, err := d.client.GetDBInstance(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read database instance", err.Error())
			return
		}
		inst = got
	} else {
		instances, err := d.client.ListDBInstances(ctx, "")
		if err != nil {
			resp.Diagnostics.AddError("Failed to list database instances", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range instances {
			if instances[i].Name == want {
				inst = &instances[i]
				break
			}
		}
		if inst == nil {
			resp.Diagnostics.AddError("Database instance not found",
				fmt.Sprintf("no database instance named %q exists in this tenant", want))
			return
		}
	}

	item, diags := dbInstanceItemFrom(ctx, inst)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &item)...)
}
