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
	_ datasource.DataSource              = &OSImagesDataSource{}
	_ datasource.DataSourceWithConfigure = &OSImagesDataSource{}
)

func init() { registerDataSource(NewOSImagesDataSource) }

// NewOSImagesDataSource registers data.cloudops_os_images.
func NewOSImagesDataSource() datasource.DataSource {
	return &OSImagesDataSource{}
}

// OSImagesDataSource lists the tenant's OS image catalog.
type OSImagesDataSource struct {
	client *client.Client
}

type osImagesDataSourceImageModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	OSType      types.String `tfsdk:"os_type"`
	OSVariant   types.String `tfsdk:"os_variant"`
	Version     types.String `tfsdk:"version"`
	Format      types.String `tfsdk:"format"`
	MinDiskGB   types.Int64  `tfsdk:"min_disk_gb"`
	MinRAMMB    types.Int64  `tfsdk:"min_ram_mb"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

type OSImagesDataSourceModel struct {
	Images []osImagesDataSourceImageModel `tfsdk:"images"`
}

func (d *OSImagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_os_images"
}

func (d *OSImagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all OS image catalog entries in the tenant, ordered by display " +
			"name. The API offers no server-side filtering — narrow the result with Terraform " +
			"expressions. Note that image `name` is not unique server-side.",
		Attributes: map[string]schema.Attribute{
			"images": schema.ListNestedAttribute{
				MarkdownDescription: "All OS images in the tenant catalog.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Image identifier (UUID).",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Machine name of the image.",
							Computed:            true,
						},
						"display_name": schema.StringAttribute{
							MarkdownDescription: "Human-readable name.",
							Computed:            true,
						},
						"os_type": schema.StringAttribute{
							MarkdownDescription: "Operating system type (e.g. `linux`).",
							Computed:            true,
						},
						"os_variant": schema.StringAttribute{
							MarkdownDescription: "OS variant/distribution (e.g. `ubuntu`).",
							Computed:            true,
						},
						"version": schema.StringAttribute{
							MarkdownDescription: "OS version string.",
							Computed:            true,
						},
						"format": schema.StringAttribute{
							MarkdownDescription: "Image format (e.g. `qcow2`).",
							Computed:            true,
						},
						"min_disk_gb": schema.Int64Attribute{
							MarkdownDescription: "Minimum disk size in GB, if declared.",
							Computed:            true,
						},
						"min_ram_mb": schema.Int64Attribute{
							MarkdownDescription: "Minimum RAM in MB, if declared.",
							Computed:            true,
						},
						"created_at": schema.StringAttribute{
							MarkdownDescription: "Creation timestamp (ISO 8601).",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *OSImagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *OSImagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data OSImagesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	images, err := d.client.ListOSImages(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list OS images", err.Error())
		return
	}

	data.Images = make([]osImagesDataSourceImageModel, 0, len(images))
	for _, img := range images {
		data.Images = append(data.Images, osImagesDataSourceImageModel{
			ID:          types.StringValue(img.ID),
			Name:        types.StringValue(img.Name),
			DisplayName: types.StringValue(img.DisplayName),
			OSType:      types.StringValue(img.OSType),
			OSVariant:   types.StringValue(img.OSVariant),
			Version:     types.StringValue(img.Version),
			Format:      types.StringValue(img.Format),
			MinDiskGB:   int64OrNull(img.MinDiskGB),
			MinRAMMB:    int64OrNull(img.MinRAMMB),
			CreatedAt:   stringOrNull(img.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
