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
	_ datasource.DataSource              = &StoragePoolDataSource{}
	_ datasource.DataSourceWithConfigure = &StoragePoolDataSource{}
)

func init() { registerDataSource(NewStoragePoolDataSource) }

// NewStoragePoolDataSource registers data.cloudops_storage_pool.
func NewStoragePoolDataSource() datasource.DataSource {
	return &StoragePoolDataSource{}
}

// StoragePoolDataSource looks up a storage pool by id or name.
type StoragePoolDataSource struct {
	client *client.Client
}

type StoragePoolDataSourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	ServerID            types.String `tfsdk:"server_id"`
	Tier                types.String `tfsdk:"tier"`
	PoolType            types.String `tfsdk:"pool_type"`
	Status              types.String `tfsdk:"status"`
	StatusMessage       types.String `tfsdk:"status_message"`
	RawCapacityBytes    types.Int64  `tfsdk:"raw_capacity_bytes"`
	UsableCapacityBytes types.Int64  `tfsdk:"usable_capacity_bytes"`
	UsedBytes           types.Int64  `tfsdk:"used_bytes"`
	QuotaBytes          types.Int64  `tfsdk:"quota_bytes"`
	CapacityAlertPct    types.Int64  `tfsdk:"capacity_alert_pct"`
	ScrubSchedule       types.String `tfsdk:"scrub_schedule"`
}

func (d *StoragePoolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_storage_pool"
}

func (d *StoragePoolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing ZFS storage pool by `id` or `name` (pool names are " +
			"unique per server; the name lookup returns the first match across servers).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Pool UUID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Pool name. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Bare-metal server hosting the pool.",
				Computed:            true,
			},
			"tier": schema.StringAttribute{
				MarkdownDescription: "Pool tier (`B_S`, `B_M`, `B_L`, `B_XL`).",
				Computed:            true,
			},
			"pool_type": schema.StringAttribute{
				MarkdownDescription: "Pool technology (currently always `zfs`).",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status (`provisioning`, `active`, `failed`).",
				Computed:            true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status.",
				Computed:            true,
			},
			"raw_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Raw capacity reported by the host.",
				Computed:            true,
			},
			"usable_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Usable capacity after RAID overhead.",
				Computed:            true,
			},
			"used_bytes": schema.Int64Attribute{
				MarkdownDescription: "Bytes currently used.",
				Computed:            true,
			},
			"quota_bytes": schema.Int64Attribute{
				MarkdownDescription: "Pool quota (null when unset).",
				Computed:            true,
			},
			"capacity_alert_pct": schema.Int64Attribute{
				MarkdownDescription: "Used-capacity percentage that fires the capacity alert.",
				Computed:            true,
			},
			"scrub_schedule": schema.StringAttribute{
				MarkdownDescription: "Automatic scrub schedule (`weekly`, `monthly`, `quarterly`, or null).",
				Computed:            true,
			},
		},
	}
}

func (d *StoragePoolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *StoragePoolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data StoragePoolDataSourceModel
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

	var pool *client.StoragePool
	if hasID {
		p, err := d.client.GetStoragePool(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read storage pool", err.Error())
			return
		}
		pool = p
	} else {
		pools, err := d.client.ListStoragePools(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list storage pools", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range pools {
			if pools[i].Name == want {
				pool = &pools[i]
				break
			}
		}
		if pool == nil {
			resp.Diagnostics.AddError("Storage pool not found",
				fmt.Sprintf("no storage pool named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(pool.ID)
	data.Name = types.StringValue(pool.Name)
	data.ServerID = types.StringValue(pool.ServerID)
	data.Tier = types.StringValue(pool.Tier)
	data.PoolType = types.StringValue(pool.PoolType)
	data.Status = types.StringValue(pool.Status)
	data.StatusMessage = blockstoreOptString(pool.StatusMessage)
	data.RawCapacityBytes = blockstoreOptInt64(pool.RawCapacityBytes)
	data.UsableCapacityBytes = blockstoreOptInt64(pool.UsableCapacityBytes)
	data.UsedBytes = blockstoreOptInt64(pool.UsedBytes)
	data.QuotaBytes = blockstoreOptInt64(pool.QuotaBytes)
	data.CapacityAlertPct = types.Int64Value(pool.CapacityAlertPct)
	data.ScrubSchedule = blockstoreOptString(pool.ScrubSchedule)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
