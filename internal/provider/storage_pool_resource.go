package provider

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
	_ resource.Resource                = &StoragePoolResource{}
	_ resource.ResourceWithConfigure   = &StoragePoolResource{}
	_ resource.ResourceWithImportState = &StoragePoolResource{}
)

func init() { registerResource(NewStoragePoolResource) }

// NewStoragePoolResource registers cloudops_storage_pool.
func NewStoragePoolResource() resource.Resource {
	return &StoragePoolResource{}
}

// StoragePoolResource manages a ZFS storage pool on a managed bare-metal host.
type StoragePoolResource struct {
	client *client.Client
}

type StoragePoolResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	ServerID             types.String `tfsdk:"server_id"`
	Tier                 types.String `tfsdk:"tier"`
	Disks                types.List   `tfsdk:"disks"`
	QuotaBytes           types.Int64  `tfsdk:"quota_bytes"`
	AllowDestructive     types.Bool   `tfsdk:"allow_destructive"`
	ScrubSchedule        types.String `tfsdk:"scrub_schedule"`
	CapacityAlertPct     types.Int64  `tfsdk:"capacity_alert_pct"`
	ForceDestroy         types.Bool   `tfsdk:"force_destroy"`
	CreateTimeoutMinutes types.Int64  `tfsdk:"create_timeout_minutes"`
	TenantID             types.String `tfsdk:"tenant_id"`
	PoolType             types.String `tfsdk:"pool_type"`
	Status               types.String `tfsdk:"status"`
	StatusMessage        types.String `tfsdk:"status_message"`
	RawCapacityBytes     types.Int64  `tfsdk:"raw_capacity_bytes"`
	UsableCapacityBytes  types.Int64  `tfsdk:"usable_capacity_bytes"`
}

type storagePoolDiskModel struct {
	DevicePath types.String `tfsdk:"device_path"`
	Role       types.String `tfsdk:"role"`
}

func blockstorePoolDiskAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"device_path": types.StringType,
		"role":        types.StringType,
	}
}

func (r *StoragePoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_storage_pool"
}

func (r *StoragePoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A ZFS storage pool built from whole disks on a managed bare-metal server. " +
			"Provisioning is asynchronous: the resource waits until the pool reaches `active` " +
			"(or fails). Deletion is **synchronous row removal** — the API deletes the pool record " +
			"immediately while the host-side `zpool destroy` + disk wipe playbook runs best-effort in " +
			"the background, so `terraform destroy` can return before the disks are actually cleaned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Pool identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Pool name (1-255 chars, `^[a-zA-Z0-9_-]+$`, unique per server). " +
					"Changing it forces a new pool.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the bare-metal server that hosts the pool. Must be " +
					"`management_level = managed`. Changing it forces a new pool.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tier": schema.StringAttribute{
				MarkdownDescription: "Pool tier: `B_S`, `B_M` (default), `B_L`, or `B_XL`. Disk-count " +
					"rules: B_S >= 1, B_M >= 2 (even), B_L >= 4, B_XL >= 4 (even). Changing it forces " +
					"a new pool.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("B_M"),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"disks": schema.ListNestedAttribute{
				MarkdownDescription: "Disks the pool is built from (at least one). Disks already marked " +
					"in-use by discovery are rejected. There is no API to add or remove disks later — " +
					"any change forces a new pool.",
				Required:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"device_path": schema.StringAttribute{
							MarkdownDescription: "Host device path, e.g. `/dev/sdb`.",
							Required:            true,
						},
						"role": schema.StringAttribute{
							MarkdownDescription: "Disk role. Defaults to `data`.",
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString("data"),
						},
					},
				},
			},
			"quota_bytes": schema.Int64Attribute{
				MarkdownDescription: "Optional pool quota in bytes. Can be raised or lowered in place, " +
					"but the API cannot clear it back to unset — removing it from config is an error.",
				Optional: true,
			},
			"allow_destructive": schema.BoolAttribute{
				MarkdownDescription: "Opt in to wiping disks that already carry a filesystem or partition " +
					"table (`zpool -f` guard). Create-only and **not echoed back by the API** — the value " +
					"lives only in Terraform state (imports leave it null).",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{},
			},
			"scrub_schedule": schema.StringAttribute{
				MarkdownDescription: "Automatic `zpool scrub` schedule: `weekly`, `monthly`, or " +
					"`quarterly`. Unset to disable scheduled scrubs (do not use `\"\"`).",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.OneOf("weekly", "monthly", "quarterly"),
				},
			},
			"capacity_alert_pct": schema.Int64Attribute{
				MarkdownDescription: "Used-capacity percentage (1-100) that fires the capacity alert. " +
					"Server default is 90.",
				Optional: true,
				Computed: true,
			},
			"force_destroy": schema.BoolAttribute{
				MarkdownDescription: "When true, `terraform destroy` passes `force=true`, deleting the " +
					"pool even if it still holds volumes (their records are removed too). Terraform-only " +
					"flag, never sent on create.",
				Optional: true,
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the pool to become `active` after create " +
					"(default 30 minutes).",
				Optional: true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pool_type": schema.StringAttribute{
				MarkdownDescription: "Pool technology (currently always `zfs`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `provisioning` -> `active` | `failed`. Failed " +
					"pools cannot be retried — delete and recreate.",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status (e.g. provisioning " +
					"failure reason).",
				Computed: true,
			},
			"raw_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Raw capacity reported by the host after provisioning.",
				Computed:            true,
			},
			"usable_capacity_bytes": schema.Int64Attribute{
				MarkdownDescription: "Usable capacity after RAID overhead.",
				Computed:            true,
			},
		},
	}
}

func (r *StoragePoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *StoragePoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan StoragePoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var diskModels []storagePoolDiskModel
	resp.Diagnostics.Append(plan.Disks.ElementsAs(ctx, &diskModels, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	disks := make([]client.StoragePoolDiskInput, 0, len(diskModels))
	for _, d := range diskModels {
		disks = append(disks, client.StoragePoolDiskInput{
			DevicePath: d.DevicePath.ValueString(),
			Role:       d.Role.ValueString(),
		})
	}

	in := client.StoragePoolCreate{
		Name:             plan.Name.ValueString(),
		ServerID:         plan.ServerID.ValueString(),
		Tier:             plan.Tier.ValueString(),
		Disks:            disks,
		AllowDestructive: plan.AllowDestructive.ValueBool(),
	}
	if !plan.QuotaBytes.IsNull() {
		in.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
	}

	created, err := r.client.CreateStoragePool(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create storage pool", err.Error())
		return
	}

	// scrub_schedule / capacity_alert_pct are PATCH-only fields — apply them
	// right after create when configured.
	upd := client.StoragePoolUpdate{}
	patch := false
	if !plan.ScrubSchedule.IsNull() && !plan.ScrubSchedule.IsUnknown() {
		upd.ScrubSchedule = ptr(plan.ScrubSchedule.ValueString())
		patch = true
	}
	if !plan.CapacityAlertPct.IsNull() && !plan.CapacityAlertPct.IsUnknown() {
		upd.CapacityAlertPct = ptr(plan.CapacityAlertPct.ValueInt64())
		patch = true
	}
	if patch {
		created, err = r.client.UpdateStoragePool(ctx, created.ID, upd)
		if err != nil {
			resp.Diagnostics.AddError("Failed to apply pool settings after create", err.Error())
			return
		}
	}

	// Persist state before waiting so a timeout leaves a tainted (but
	// destroyable) resource instead of an orphan.
	setStoragePoolState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	final, err := r.client.WaitForStoragePoolActive(ctx, created.ID,
		blockstoreTimeout(plan.CreateTimeoutMinutes, 30*time.Minute))
	if err != nil {
		resp.Diagnostics.AddError("Storage pool did not become active", err.Error())
		return
	}
	setStoragePoolState(&plan, final)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *StoragePoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state StoragePoolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	pool, err := r.client.GetStoragePool(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read storage pool", err.Error())
		return
	}
	setStoragePoolState(&state, pool)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *StoragePoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state StoragePoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	upd := client.StoragePoolUpdate{}
	patch := false
	if !plan.QuotaBytes.Equal(state.QuotaBytes) {
		if plan.QuotaBytes.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("quota_bytes"),
				"Cannot unset pool quota",
				"The API cannot clear quota_bytes once set (null means \"leave unchanged\"). "+
					"Keep an explicit quota, or recreate the pool.")
			return
		}
		upd.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
		patch = true
	}
	if !plan.ScrubSchedule.Equal(state.ScrubSchedule) {
		if plan.ScrubSchedule.IsNull() {
			upd.ScrubSchedule = ptr("") // empty string clears the schedule
		} else {
			upd.ScrubSchedule = ptr(plan.ScrubSchedule.ValueString())
		}
		patch = true
	}
	if !plan.CapacityAlertPct.IsNull() && !plan.CapacityAlertPct.IsUnknown() &&
		!plan.CapacityAlertPct.Equal(state.CapacityAlertPct) {
		upd.CapacityAlertPct = ptr(plan.CapacityAlertPct.ValueInt64())
		patch = true
	}

	var pool *client.StoragePool
	var err error
	if patch {
		pool, err = r.client.UpdateStoragePool(ctx, plan.ID.ValueString(), upd)
	} else {
		pool, err = r.client.GetStoragePool(ctx, plan.ID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to update storage pool", err.Error())
		return
	}
	setStoragePoolState(&plan, pool)
	// scrub_schedule is user-authored: keep the plan's null when clearing.
	if plan.ScrubSchedule.IsNull() && upd.ScrubSchedule != nil {
		plan.ScrubSchedule = types.StringNull()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *StoragePoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state StoragePoolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteStoragePool(ctx, state.ID.ValueString(), state.ForceDestroy.ValueBool())
	if err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete storage pool", err.Error())
	}
}

func (r *StoragePoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// setStoragePoolState maps an API pool onto the model. allow_destructive,
// force_destroy and create_timeout_minutes are Terraform-only and left as-is.
//
// disks is user-authored, Required, and RequiresReplace — and the backend
// returns disk rows in nondeterministic order (no order_by on the
// relationship; reconcile touches every row). Overwriting the configured list
// from a response can reorder it and plan a destroy/recreate of a
// data-bearing pool, so the configured value is preserved once known and the
// API's list (sorted for determinism) is only used to seed unknown state
// (import).
func setStoragePoolState(m *StoragePoolResourceModel, p *client.StoragePool) {
	m.ID = types.StringValue(p.ID)
	m.Name = types.StringValue(p.Name)
	m.ServerID = types.StringValue(p.ServerID)
	m.Tier = types.StringValue(p.Tier)
	m.QuotaBytes = blockstoreOptInt64(p.QuotaBytes)
	m.ScrubSchedule = blockstoreOptString(p.ScrubSchedule)
	m.CapacityAlertPct = types.Int64Value(p.CapacityAlertPct)
	m.TenantID = types.StringValue(p.TenantID)
	m.PoolType = types.StringValue(p.PoolType)
	m.Status = types.StringValue(p.Status)
	m.StatusMessage = blockstoreOptString(p.StatusMessage)
	m.RawCapacityBytes = blockstoreOptInt64(p.RawCapacityBytes)
	m.UsableCapacityBytes = blockstoreOptInt64(p.UsableCapacityBytes)

	if m.Disks.IsNull() || m.Disks.IsUnknown() {
		diskType := types.ObjectType{AttrTypes: blockstorePoolDiskAttrTypes()}
		disks := append([]client.StoragePoolDisk(nil), p.Disks...)
		sort.Slice(disks, func(i, j int) bool { return disks[i].DevicePath < disks[j].DevicePath })
		vals := make([]attr.Value, 0, len(disks))
		for _, d := range disks {
			role := d.Role
			if role == "" {
				role = "data"
			}
			vals = append(vals, types.ObjectValueMust(diskType.AttrTypes, map[string]attr.Value{
				"device_path": types.StringValue(d.DevicePath),
				"role":        types.StringValue(role),
			}))
		}
		m.Disks = types.ListValueMust(diskType, vals)
	}
}
