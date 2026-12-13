package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &ObjectStoreResource{}
	_ resource.ResourceWithConfigure   = &ObjectStoreResource{}
	_ resource.ResourceWithImportState = &ObjectStoreResource{}
)

func init() { registerResource(NewObjectStoreResource) }

// NewObjectStoreResource registers cloudops_object_store.
func NewObjectStoreResource() resource.Resource {
	return &ObjectStoreResource{}
}

// ObjectStoreResource manages a SeaweedFS S3-compatible object storage cluster.
type ObjectStoreResource struct {
	client *client.Client
}

type objectstoreNodeConfigModel struct {
	ServerID    types.String `tfsdk:"server_id"`
	StorageMode types.String `tfsdk:"storage_mode"`
	DataDir     types.String `tfsdk:"data_dir"`
	ZFSDisks    types.List   `tfsdk:"zfs_disks"`
	Rack        types.String `tfsdk:"rack"`
}

type ObjectStoreResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	Tier                 types.String `tfsdk:"tier"`
	Region               types.String `tfsdk:"region"`
	DataCenter           types.String `tfsdk:"data_center"`
	NodeConfigs          types.List   `tfsdk:"node_configs"`
	QuotaBytes           types.Int64  `tfsdk:"quota_bytes"`
	CapacityAlertPct     types.Int64  `tfsdk:"capacity_alert_pct"`
	WipeDataOnDestroy    types.Bool   `tfsdk:"wipe_data_on_destroy"`
	CreateTimeoutMinutes types.Int64  `tfsdk:"create_timeout_minutes"`
	TenantID             types.String `tfsdk:"tenant_id"`
	Status               types.String `tfsdk:"status"`
	StatusMessage        types.String `tfsdk:"status_message"`
	EndpointURL          types.String `tfsdk:"endpoint_url"`
	Replication          types.String `tfsdk:"replication"`
	FilerBackend         types.String `tfsdk:"filer_backend"`
	TotalCapacityBytes   types.Int64  `tfsdk:"total_capacity_bytes"`
	UsedBytes            types.Int64  `tfsdk:"used_bytes"`
	CapacityAlertFired   types.Bool   `tfsdk:"capacity_alert_fired"`
	BucketCount          types.Int64  `tfsdk:"bucket_count"`
	ObjectCount          types.Int64  `tfsdk:"object_count"`
	CreatedAt            types.String `tfsdk:"created_at"`
	UpdatedAt            types.String `tfsdk:"updated_at"`
	AdminAccessKey       types.String `tfsdk:"admin_access_key"`
	AdminSecretKey       types.String `tfsdk:"admin_secret_key"`
}

func (r *ObjectStoreResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_store"
}

func (r *ObjectStoreResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An S3-compatible object storage cluster (SeaweedFS) provisioned onto " +
			"managed baremetal servers. Provisioning is asynchronous: create blocks until the " +
			"cluster reaches `active` (or fails).\n\n" +
			"~> The admin credentials (`admin_access_key`/`admin_secret_key`) are returned **only " +
			"once**, in the create response. Terraform captures them into state (marked sensitive). " +
			"They are unrecoverable afterwards — an imported store has null admin keys; recover " +
			"access by rotating the `admin` credential via the credentials API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Object store identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Cluster name (1-255 chars, unique per tenant). Renaming is " +
					"in-place and does not touch the live cluster.",
				Required: true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Must not be `\"\"` — omit the attribute instead.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"tier": schema.StringAttribute{
				MarkdownDescription: "Size tier: `S`, `S_PLUS`, `M`, or `L`. Node-count rules: " +
					"S/S_PLUS exactly 1 node, M exactly 3, L at least 5. Immutable — changing it " +
					"forces replacement. Defaults to `S`.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("S"),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "S3 signing region label. Immutable. Defaults to `us-east-1`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("us-east-1"),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"data_center": schema.StringAttribute{
				MarkdownDescription: "Optional data-center label. Immutable. Not echoed back by the " +
					"API — kept in Terraform state only.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"node_configs": schema.ListNestedAttribute{
				MarkdownDescription: "Per-node storage layout. The first node becomes the S3 gateway. " +
					"Immutable — the cluster can only grow via the API's add-node action (no " +
					"Terraform support yet); changing this list forces replacement. Not echoed " +
					"back by the API — kept in Terraform state only. Note (backend quirk): only " +
					"the first `zfs`-mode node's `zfs_disks` are honored.",
				Optional:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"server_id": schema.StringAttribute{
							MarkdownDescription: "Baremetal server UUID (must be `managed`).",
							Required:            true,
						},
						"storage_mode": schema.StringAttribute{
							MarkdownDescription: "`filesystem` (default), `zfs`, or `existing_pool`.",
							Optional:            true,
						},
						"data_dir": schema.StringAttribute{
							MarkdownDescription: "Data directory. API default `/data/seaweed`.",
							Optional:            true,
						},
						"zfs_disks": schema.ListAttribute{
							MarkdownDescription: "Device paths for a new ZFS pool (only with `storage_mode = \"zfs\"`).",
							Optional:            true,
							ElementType:         types.StringType,
						},
						"rack": schema.StringAttribute{
							MarkdownDescription: "Rack label (tier `L` multi-rack replication).",
							Optional:            true,
						},
					},
				},
			},
			"quota_bytes": schema.Int64Attribute{
				MarkdownDescription: "Storage quota in bytes. The API cannot clear this back to " +
					"null once set — removing it from config is rejected by the provider.",
				Optional: true,
			},
			"capacity_alert_pct": schema.Int64Attribute{
				MarkdownDescription: "Capacity alert threshold percent (1-100). API default `90`.",
				Optional:            true,
				Computed:            true,
			},
			"wipe_data_on_destroy": schema.BoolAttribute{
				MarkdownDescription: "Whether destroy wipes on-disk data on every managed node " +
					"(the API default is destructive). Defaults to `true`.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for provisioning to finish. Defaults to `30`.",
				Optional:            true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `provisioning` → `active` | `failed`.",
				Computed:            true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status.",
				Computed:            true,
			},
			"endpoint_url": schema.StringAttribute{
				MarkdownDescription: "S3 endpoint URL (`http://<gateway>:8333`), confirmed once active.",
				Computed:            true,
			},
			"replication": schema.StringAttribute{
				MarkdownDescription: "SeaweedFS replication policy derived from the tier (e.g. `000`, `001`).",
				Computed:            true,
			},
			"filer_backend": schema.StringAttribute{
				MarkdownDescription: "Filer metadata backend (currently `leveldb`).",
				Computed:            true,
			},
			"total_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Raw cluster capacity, filled during provisioning.",
				Computed:            true,
			},
			"used_bytes": schema.Int64Attribute{
				MarkdownDescription: "Bytes currently used.",
				Computed:            true,
			},
			"capacity_alert_fired": schema.BoolAttribute{
				MarkdownDescription: "Whether the capacity alert has fired.",
				Computed:            true,
			},
			"bucket_count": schema.Int64Attribute{
				MarkdownDescription: "Number of buckets.",
				Computed:            true,
			},
			"object_count": schema.Int64Attribute{
				MarkdownDescription: "Number of objects across all buckets.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp.",
				Computed:            true,
			},
			"admin_access_key": schema.StringAttribute{
				MarkdownDescription: "Cluster admin S3 access key. Only returned at create time; " +
					"null on imported stores.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"admin_secret_key": schema.StringAttribute{
				MarkdownDescription: "Cluster admin S3 secret key. **Returned only once, at create " +
					"time** — stored in Terraform state (sensitive) and unrecoverable afterwards.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *ObjectStoreResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", req.ProviderData))
		return
	}
	r.client = c
}

func (r *ObjectStoreResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ObjectStoreResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ObjectStoreCreate{
		Name:   plan.Name.ValueString(),
		Tier:   plan.Tier.ValueString(),
		Region: plan.Region.ValueString(),
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.DataCenter.IsNull() {
		in.DataCenter = ptr(plan.DataCenter.ValueString())
	}
	if !plan.NodeConfigs.IsNull() {
		var nodes []objectstoreNodeConfigModel
		resp.Diagnostics.Append(plan.NodeConfigs.ElementsAs(ctx, &nodes, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, n := range nodes {
			nc := client.ObjectStoreNodeConfig{
				ServerID:    n.ServerID.ValueString(),
				StorageMode: n.StorageMode.ValueString(),
				DataDir:     n.DataDir.ValueString(),
			}
			if !n.ZFSDisks.IsNull() {
				resp.Diagnostics.Append(n.ZFSDisks.ElementsAs(ctx, &nc.ZFSDisks, false)...)
			}
			if !n.Rack.IsNull() {
				nc.Rack = ptr(n.Rack.ValueString())
			}
			in.NodeConfigs = append(in.NodeConfigs, nc)
		}
		if resp.Diagnostics.HasError() {
			return
		}
	}

	created, err := r.client.CreateObjectStore(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create object store", err.Error())
		return
	}

	// Admin credentials are only present in this one response — capture now.
	plan.AdminAccessKey = objectstoreStrPtrOrNull(created.AdminAccessKey)
	plan.AdminSecretKey = objectstoreStrPtrOrNull(created.AdminSecretKey)
	// Persist immediately so a failure below leaves a tracked (tainted)
	// resource. Apply the response to a COPY — mutating `plan` here would
	// clobber quota_bytes/capacity_alert_pct before the follow-up PATCH
	// below reads them from the plan.
	early := plan
	objectstoreSetStoreState(&early, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &early)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// quota_bytes / capacity_alert_pct are not accepted on create — follow-up PATCH.
	upd := client.ObjectStoreUpdate{}
	patch := false
	if !plan.QuotaBytes.IsNull() {
		upd.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
		patch = true
	}
	if !plan.CapacityAlertPct.IsUnknown() && !plan.CapacityAlertPct.IsNull() {
		upd.CapacityAlertPct = ptr(plan.CapacityAlertPct.ValueInt64())
		patch = true
	}
	if patch {
		updated, err := r.client.UpdateObjectStore(ctx, created.ID, upd)
		if err != nil {
			resp.Diagnostics.AddError("Failed to set object store quota/alert settings", err.Error())
			return
		}
		objectstoreSetStoreState(&plan, updated)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	timeout := 30 * time.Minute
	if !plan.CreateTimeoutMinutes.IsNull() {
		timeout = time.Duration(plan.CreateTimeoutMinutes.ValueInt64()) * time.Minute
	}
	var final *client.ObjectStore
	err = client.WaitFor(ctx, timeout, 5*time.Second, "object store "+created.ID+" provisioning",
		func(ctx context.Context) (client.WaitState, error) {
			st, err := r.client.GetObjectStore(ctx, created.ID)
			if err != nil {
				return client.WaitState{}, err
			}
			final = st
			return client.WaitState{Done: st.Status != "provisioning", Status: st.Status}, nil
		})
	if err != nil {
		resp.Diagnostics.AddError("Object store did not finish provisioning", err.Error())
		return
	}

	objectstoreSetStoreState(&plan, final)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if final.Status != "active" {
		msg := final.Status
		if final.StatusMessage != nil {
			msg = fmt.Sprintf("%s: %s", final.Status, *final.StatusMessage)
		}
		resp.Diagnostics.AddError("Object store provisioning failed",
			"The API reported terminal status "+msg+
				". Failed stores cannot be retried — destroy and recreate.")
	}
}

func (r *ObjectStoreResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ObjectStoreResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	store, err := r.client.GetObjectStore(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read object store", err.Error())
		return
	}
	objectstoreSetStoreState(&state, store)
	// Local-only attributes keep their state values; normalize the wipe flag
	// after import so plans don't show a spurious default.
	if state.WipeDataOnDestroy.IsNull() {
		state.WipeDataOnDestroy = types.BoolValue(true)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ObjectStoreResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ObjectStoreResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.QuotaBytes.IsNull() && !state.QuotaBytes.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("quota_bytes"), "quota_bytes cannot be unset",
			"The API treats null as \"leave unchanged\", so a quota cannot be cleared once set. "+
				"Keep a value (or recreate the store).")
		return
	}

	upd := client.ObjectStoreUpdate{Name: ptr(plan.Name.ValueString())}
	if !plan.Description.IsNull() {
		upd.Description = ptr(plan.Description.ValueString())
	} else if !state.Description.IsNull() {
		upd.Description = ptr("") // clear-with-empty-string convention
	}
	if !plan.QuotaBytes.IsNull() {
		upd.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
	}
	if !plan.CapacityAlertPct.IsUnknown() && !plan.CapacityAlertPct.IsNull() {
		upd.CapacityAlertPct = ptr(plan.CapacityAlertPct.ValueInt64())
	}

	updated, err := r.client.UpdateObjectStore(ctx, plan.ID.ValueString(), upd)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update object store", err.Error())
		return
	}
	objectstoreSetStoreState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ObjectStoreResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ObjectStoreResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	wipe := true
	if !state.WipeDataOnDestroy.IsNull() {
		wipe = state.WipeDataOnDestroy.ValueBool()
	}
	if err := r.client.DeleteObjectStore(ctx, state.ID.ValueString(), wipe); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete object store", err.Error())
	}
}

func (r *ObjectStoreResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// objectstoreSetStoreState maps API fields onto the model. It deliberately
// does NOT touch node_configs, data_center, wipe_data_on_destroy,
// create_timeout_minutes, or the admin keys — those are config/create-only
// and preserved from plan or state.
func objectstoreSetStoreState(m *ObjectStoreResourceModel, s *client.ObjectStore) {
	m.ID = types.StringValue(s.ID)
	m.TenantID = types.StringValue(s.TenantID)
	m.Name = types.StringValue(s.Name)
	m.Description = objectstoreStrPtrOrNull(s.Description)
	m.Tier = types.StringValue(s.Tier)
	m.Region = types.StringValue(s.Region)
	m.Status = types.StringValue(s.Status)
	m.StatusMessage = objectstoreStrPtrOrNull(s.StatusMessage)
	m.EndpointURL = objectstoreStrPtrOrNull(s.EndpointURL)
	m.Replication = types.StringValue(s.Replication)
	m.FilerBackend = types.StringValue(s.FilerBackend)
	m.TotalCapacityBytes = objectstoreInt64PtrOrNull(s.TotalCapacityBytes)
	m.UsedBytes = objectstoreInt64PtrOrNull(s.UsedBytes)
	m.QuotaBytes = objectstoreInt64PtrOrNull(s.QuotaBytes)
	m.CapacityAlertPct = types.Int64Value(s.CapacityAlertPct)
	m.CapacityAlertFired = types.BoolValue(s.CapacityAlertFired)
	m.BucketCount = types.Int64Value(s.BucketCount)
	m.ObjectCount = types.Int64Value(s.ObjectCount)
	m.CreatedAt = types.StringValue(s.CreatedAt)
	m.UpdatedAt = types.StringValue(s.UpdatedAt)
}
