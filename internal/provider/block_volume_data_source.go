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
	_ datasource.DataSource              = &BlockVolumeDataSource{}
	_ datasource.DataSourceWithConfigure = &BlockVolumeDataSource{}
)

func init() { registerDataSource(NewBlockVolumeDataSource) }

// NewBlockVolumeDataSource registers data.cloudops_block_volume.
func NewBlockVolumeDataSource() datasource.DataSource {
	return &BlockVolumeDataSource{}
}

// BlockVolumeDataSource looks up a block volume by id or name.
type BlockVolumeDataSource struct {
	client *client.Client
}

type BlockVolumeDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	PoolID             types.String `tfsdk:"pool_id"`
	HostServerID       types.String `tfsdk:"host_server_id"`
	SizeGB             types.Int64  `tfsdk:"size_gb"`
	SizeBytes          types.Int64  `tfsdk:"size_bytes"`
	Description        types.String `tfsdk:"description"`
	EncryptionEnabled  types.Bool   `tfsdk:"encryption_enabled"`
	Status             types.String `tfsdk:"status"`
	BackingRef         types.String `tfsdk:"backing_ref"`
	AttachedToServerID types.String `tfsdk:"attached_to_server_id"`
	AttachmentDevice   types.String `tfsdk:"attachment_device"`
	Transport          types.String `tfsdk:"transport"`
	Tags               types.Map    `tfsdk:"tags"`
}

func (d *BlockVolumeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_block_volume"
}

func (d *BlockVolumeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing block volume by `id` or `name` (volume names are " +
			"unique per tenant).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Volume UUID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Volume name. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"pool_id": schema.StringAttribute{
				MarkdownDescription: "Parent storage pool.",
				Computed:            true,
			},
			"host_server_id": schema.StringAttribute{
				MarkdownDescription: "Bare-metal host the volume lives on.",
				Computed:            true,
			},
			"size_gb": schema.Int64Attribute{
				MarkdownDescription: "Size in GiB.",
				Computed:            true,
			},
			"size_bytes": schema.Int64Attribute{
				MarkdownDescription: "Size in bytes.",
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description.",
				Computed:            true,
			},
			"encryption_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the zvol is encrypted at rest.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status (`creating`, `available`, `attached`, `error`, ...).",
				Computed:            true,
			},
			"backing_ref": schema.StringAttribute{
				MarkdownDescription: "ZFS dataset reference (`<pool>/vms/<name>`).",
				Computed:            true,
			},
			"attached_to_server_id": schema.StringAttribute{
				MarkdownDescription: "Server the volume is attached to (null when detached).",
				Computed:            true,
			},
			"attachment_device": schema.StringAttribute{
				MarkdownDescription: "Guest device name assigned on attach.",
				Computed:            true,
			},
			"transport": schema.StringAttribute{
				MarkdownDescription: "Attachment transport (`local` or `iscsi`).",
				Computed:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key/value tags.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *BlockVolumeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *BlockVolumeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data BlockVolumeDataSourceModel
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

	var vol *client.BlockVolume
	if hasID {
		v, err := d.client.GetBlockVolume(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read block volume", err.Error())
			return
		}
		vol = v
	} else {
		vols, err := d.client.ListBlockVolumes(ctx, "")
		if err != nil {
			resp.Diagnostics.AddError("Failed to list block volumes", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range vols {
			if vols[i].Name == want {
				vol = &vols[i]
				break
			}
		}
		if vol == nil {
			resp.Diagnostics.AddError("Block volume not found",
				fmt.Sprintf("no block volume named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(vol.ID)
	data.Name = types.StringValue(vol.Name)
	data.PoolID = types.StringValue(vol.PoolID)
	data.HostServerID = types.StringValue(vol.HostServerID)
	data.SizeGB = types.Int64Value(vol.SizeBytes / blockstoreGiB)
	data.SizeBytes = types.Int64Value(vol.SizeBytes)
	data.Description = blockstoreOptString(vol.Description)
	data.EncryptionEnabled = types.BoolValue(vol.EncryptionEnabled)
	data.Status = types.StringValue(vol.Status)
	data.BackingRef = blockstoreOptString(vol.BackingRef)
	data.AttachedToServerID = blockstoreOptString(vol.AttachedToServerID)
	data.AttachmentDevice = blockstoreOptString(vol.AttachmentDevice)
	data.Transport = types.StringValue(vol.Transport)
	data.Tags = blockstoreTagsToTF(vol.Tags)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
