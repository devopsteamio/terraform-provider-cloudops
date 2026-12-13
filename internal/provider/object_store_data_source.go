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
	_ datasource.DataSource              = &ObjectStoreDataSource{}
	_ datasource.DataSourceWithConfigure = &ObjectStoreDataSource{}
)

func init() { registerDataSource(NewObjectStoreDataSource) }

// NewObjectStoreDataSource registers data.cloudops_object_store.
func NewObjectStoreDataSource() datasource.DataSource {
	return &ObjectStoreDataSource{}
}

// ObjectStoreDataSource looks up an object store by id or name.
type ObjectStoreDataSource struct {
	client *client.Client
}

type ObjectStoreDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	Name               types.String `tfsdk:"name"`
	Description        types.String `tfsdk:"description"`
	Tier               types.String `tfsdk:"tier"`
	Region             types.String `tfsdk:"region"`
	Status             types.String `tfsdk:"status"`
	EndpointURL        types.String `tfsdk:"endpoint_url"`
	Replication        types.String `tfsdk:"replication"`
	FilerBackend       types.String `tfsdk:"filer_backend"`
	TotalCapacityBytes types.Int64  `tfsdk:"total_capacity_bytes"`
	UsedBytes          types.Int64  `tfsdk:"used_bytes"`
	QuotaBytes         types.Int64  `tfsdk:"quota_bytes"`
	CapacityAlertPct   types.Int64  `tfsdk:"capacity_alert_pct"`
	BucketCount        types.Int64  `tfsdk:"bucket_count"`
	ObjectCount        types.Int64  `tfsdk:"object_count"`
	CreatedAt          types.String `tfsdk:"created_at"`
	UpdatedAt          types.String `tfsdk:"updated_at"`
}

func (d *ObjectStoreDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_store"
}

func (d *ObjectStoreDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing object store by `id` or `name`. Admin credentials " +
			"are never exposed here — they are only returned once at create time.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Store UUID. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Store name. Exactly one of `id` or `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description.",
				Computed:            true,
			},
			"tier": schema.StringAttribute{
				MarkdownDescription: "Size tier (`S`, `S_PLUS`, `M`, `L`).",
				Computed:            true,
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "S3 signing region label.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status (`provisioning`, `active`, `failed`).",
				Computed:            true,
			},
			"endpoint_url": schema.StringAttribute{
				MarkdownDescription: "S3 endpoint URL.",
				Computed:            true,
			},
			"replication": schema.StringAttribute{
				MarkdownDescription: "SeaweedFS replication policy.",
				Computed:            true,
			},
			"filer_backend": schema.StringAttribute{
				MarkdownDescription: "Filer metadata backend.",
				Computed:            true,
			},
			"total_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Raw cluster capacity.",
				Computed:            true,
			},
			"used_bytes": schema.Int64Attribute{
				MarkdownDescription: "Bytes currently used.",
				Computed:            true,
			},
			"quota_bytes": schema.Int64Attribute{
				MarkdownDescription: "Storage quota in bytes (null = unlimited).",
				Computed:            true,
			},
			"capacity_alert_pct": schema.Int64Attribute{
				MarkdownDescription: "Capacity alert threshold percent.",
				Computed:            true,
			},
			"bucket_count": schema.Int64Attribute{
				MarkdownDescription: "Number of buckets.",
				Computed:            true,
			},
			"object_count": schema.Int64Attribute{
				MarkdownDescription: "Number of objects.",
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

func (d *ObjectStoreDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ObjectStoreDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ObjectStoreDataSourceModel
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

	var store *client.ObjectStore
	if hasID {
		st, err := d.client.GetObjectStore(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read object store", err.Error())
			return
		}
		store = st
	} else {
		stores, err := d.client.ListObjectStores(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list object stores", err.Error())
			return
		}
		want := data.Name.ValueString()
		for i := range stores {
			if stores[i].Name == want {
				store = &stores[i]
				break
			}
		}
		if store == nil {
			resp.Diagnostics.AddError("Object store not found",
				fmt.Sprintf("no object store named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(store.ID)
	data.Name = types.StringValue(store.Name)
	data.Description = objectstoreStrPtrOrNull(store.Description)
	data.Tier = types.StringValue(store.Tier)
	data.Region = types.StringValue(store.Region)
	data.Status = types.StringValue(store.Status)
	data.EndpointURL = objectstoreStrPtrOrNull(store.EndpointURL)
	data.Replication = types.StringValue(store.Replication)
	data.FilerBackend = types.StringValue(store.FilerBackend)
	data.TotalCapacityBytes = objectstoreInt64PtrOrNull(store.TotalCapacityBytes)
	data.UsedBytes = objectstoreInt64PtrOrNull(store.UsedBytes)
	data.QuotaBytes = objectstoreInt64PtrOrNull(store.QuotaBytes)
	data.CapacityAlertPct = types.Int64Value(store.CapacityAlertPct)
	data.BucketCount = types.Int64Value(store.BucketCount)
	data.ObjectCount = types.Int64Value(store.ObjectCount)
	data.CreatedAt = types.StringValue(store.CreatedAt)
	data.UpdatedAt = types.StringValue(store.UpdatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
