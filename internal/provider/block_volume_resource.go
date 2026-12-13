package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &BlockVolumeResource{}
	_ resource.ResourceWithConfigure      = &BlockVolumeResource{}
	_ resource.ResourceWithImportState    = &BlockVolumeResource{}
	_ resource.ResourceWithModifyPlan     = &BlockVolumeResource{}
	_ resource.ResourceWithValidateConfig = &BlockVolumeResource{}
)

func init() { registerResource(NewBlockVolumeResource) }

// NewBlockVolumeResource registers cloudops_block_volume.
func NewBlockVolumeResource() resource.Resource {
	return &BlockVolumeResource{}
}

// BlockVolumeResource manages a ZFS zvol block volume in a storage pool.
type BlockVolumeResource struct {
	client *client.Client
}

type BlockVolumeResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	PoolID               types.String `tfsdk:"pool_id"`
	SizeGB               types.Int64  `tfsdk:"size_gb"`
	Description          types.String `tfsdk:"description"`
	EncryptionEnabled    types.Bool   `tfsdk:"encryption_enabled"`
	Tags                 types.Map    `tfsdk:"tags"`
	IopsLimit            types.Int64  `tfsdk:"iops_limit"`
	ThroughputLimit      types.Int64  `tfsdk:"throughput_limit"`
	CreateTimeoutMinutes types.Int64  `tfsdk:"create_timeout_minutes"`
	TenantID             types.String `tfsdk:"tenant_id"`
	HostServerID         types.String `tfsdk:"host_server_id"`
	SizeBytes            types.Int64  `tfsdk:"size_bytes"`
	BackingType          types.String `tfsdk:"backing_type"`
	BackingRef           types.String `tfsdk:"backing_ref"`
	Status               types.String `tfsdk:"status"`
	StatusMessage        types.String `tfsdk:"status_message"`
	AttachedToServerID   types.String `tfsdk:"attached_to_server_id"`
	AttachmentDevice     types.String `tfsdk:"attachment_device"`
	Transport            types.String `tfsdk:"transport"`
	ExportIQN            types.String `tfsdk:"export_iqn"`
	ExportPortal         types.String `tfsdk:"export_portal"`
}

func (r *BlockVolumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_block_volume"
}

func (r *BlockVolumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A block volume (ZFS zvol) carved out of a `cloudops_storage_pool`. " +
			"Creation is asynchronous — the resource waits until the volume reaches `available`. " +
			"`size_gb` is **grow-only**: increases go through the resize action, decreases are " +
			"rejected at plan time (replace the volume to shrink). Attach it to a server with " +
			"`cloudops_volume_attachment`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Volume identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Volume name (1-255 chars, `^[a-zA-Z0-9_-]+$`, unique per tenant). " +
					"Changing it forces a new volume.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"pool_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent storage pool (must be `active`). Changing it " +
					"forces a new volume (the API's migrate action creates a *new* volume id, so it " +
					"cannot be modeled as an in-place update).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"size_gb": schema.Int64Attribute{
				MarkdownDescription: "Volume size in GiB (1-65536). Grow-only: increasing it resizes " +
					"in place (applied optimistically by the API); decreasing it is a plan-time error.",
				Required: true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Must not be `\"\"` — omit the attribute instead.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"encryption_enabled": schema.BoolAttribute{
				MarkdownDescription: "Encrypt the zvol at rest. Create-only — changing it forces a new " +
					"volume. Defaults to `false`.",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Key/value tags. Must not be `{}` — omit the attribute instead " +
					"(the API stores an empty map as null).",
				ElementType: types.StringType,
				Optional:    true,
				Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
			},
			"iops_limit": schema.Int64Attribute{
				MarkdownDescription: "IOPS cap (>= 1). Unset means unlimited (the API stores 0 as " +
					"null, so use unset instead of 0).",
				Optional: true,
			},
			"throughput_limit": schema.Int64Attribute{
				MarkdownDescription: "Throughput cap (>= 1). Unset means unlimited.",
				Optional:            true,
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the volume to become `available` after " +
					"create (default 30 minutes).",
				Optional: true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"host_server_id": schema.StringAttribute{
				MarkdownDescription: "Bare-metal host the volume lives on (inherited from the pool).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"size_bytes": schema.Int64Attribute{
				MarkdownDescription: "Size in bytes as reported by the API (`size_gb * 2^30`).",
				Computed:            true,
			},
			"backing_type": schema.StringAttribute{
				MarkdownDescription: "Backing technology (currently always `zfs_zvol`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"backing_ref": schema.StringAttribute{
				MarkdownDescription: "ZFS dataset reference (`<pool>/vms/<name>`).",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `creating` -> `available` | `error`; " +
					"`attached` while attached to a server.",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status.",
				Computed:            true,
			},
			"attached_to_server_id": schema.StringAttribute{
				MarkdownDescription: "Server the volume is currently attached to (null when detached). " +
					"Manage attachments with `cloudops_volume_attachment`.",
				Computed: true,
			},
			"attachment_device": schema.StringAttribute{
				MarkdownDescription: "Guest device name assigned on attach (e.g. `vdb`).",
				Computed:            true,
			},
			"transport": schema.StringAttribute{
				MarkdownDescription: "Attachment transport: `local` (same host) or `iscsi` (cross-host).",
				Computed:            true,
			},
			"export_iqn": schema.StringAttribute{
				MarkdownDescription: "iSCSI target IQN (set only for `iscsi` transport).",
				Computed:            true,
			},
			"export_portal": schema.StringAttribute{
				MarkdownDescription: "iSCSI portal `<pool_host_ip>:3260` (set only for `iscsi` transport).",
				Computed:            true,
			},
		},
	}
}

func (r *BlockVolumeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig enforces API constraints that would otherwise surface as
// confusing apply-time errors (notably the PATCH route's 404-on-validation
// quirk).
func (r *BlockVolumeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg BlockVolumeResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfg.SizeGB.IsNull() && !cfg.SizeGB.IsUnknown() {
		if v := cfg.SizeGB.ValueInt64(); v < 1 || v > 65536 {
			resp.Diagnostics.AddAttributeError(path.Root("size_gb"),
				"Invalid volume size", "size_gb must be between 1 and 65536.")
		}
	}
	for _, a := range []struct {
		name string
		v    types.Int64
	}{{"iops_limit", cfg.IopsLimit}, {"throughput_limit", cfg.ThroughputLimit}} {
		if !a.v.IsNull() && !a.v.IsUnknown() && a.v.ValueInt64() < 1 {
			resp.Diagnostics.AddAttributeError(path.Root(a.name),
				"Invalid limit", fmt.Sprintf("%s must be >= 1; unset it for unlimited "+
					"(the API normalizes 0 to null, which would drift forever).", a.name))
		}
	}
}

// ModifyPlan rejects shrinks at plan time and marks size_bytes unknown when
// the volume is growing so the apply result stays consistent.
func (r *BlockVolumeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // create or destroy
	}
	var plan, state BlockVolumeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.SizeGB.IsNull() || plan.SizeGB.IsUnknown() || state.SizeGB.IsNull() {
		return
	}
	switch {
	case plan.SizeGB.ValueInt64() < state.SizeGB.ValueInt64():
		resp.Diagnostics.AddAttributeError(path.Root("size_gb"),
			"Volume shrink not supported",
			fmt.Sprintf("size_gb can only grow (current %d GiB, planned %d GiB). "+
				"To shrink, create a new volume and migrate the data.",
				state.SizeGB.ValueInt64(), plan.SizeGB.ValueInt64()))
	case plan.SizeGB.ValueInt64() > state.SizeGB.ValueInt64():
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("size_bytes"), types.Int64Unknown())...)
	}
}

func (r *BlockVolumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan BlockVolumeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tags, diags := blockstoreTFToTags(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.BlockVolumeCreate{
		Name:              plan.Name.ValueString(),
		PoolID:            plan.PoolID.ValueString(),
		SizeGB:            plan.SizeGB.ValueInt64(),
		EncryptionEnabled: plan.EncryptionEnabled.ValueBool(),
		Tags:              tags,
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}

	created, err := r.client.CreateBlockVolume(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create block volume", err.Error())
		return
	}

	// QoS limits are PATCH-only — apply them right after create.
	if !plan.IopsLimit.IsNull() || !plan.ThroughputLimit.IsNull() {
		upd := client.BlockVolumeUpdate{}
		if !plan.IopsLimit.IsNull() {
			upd.IopsLimit = ptr(plan.IopsLimit.ValueInt64())
		}
		if !plan.ThroughputLimit.IsNull() {
			upd.ThroughputLimit = ptr(plan.ThroughputLimit.ValueInt64())
		}
		created, err = r.client.UpdateBlockVolume(ctx, created.ID, upd)
		if err != nil {
			resp.Diagnostics.AddError("Failed to apply volume QoS limits after create", err.Error())
			return
		}
	}

	// Persist state before waiting so a timeout leaves a tainted resource.
	setBlockVolumeState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	final, err := r.client.WaitForBlockVolumeAvailable(ctx, created.ID,
		blockstoreTimeout(plan.CreateTimeoutMinutes, 30*time.Minute))
	if err != nil {
		resp.Diagnostics.AddError("Block volume did not become available", err.Error())
		return
	}
	setBlockVolumeState(&plan, final)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BlockVolumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state BlockVolumeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vol, err := r.client.GetBlockVolume(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read block volume", err.Error())
		return
	}
	setBlockVolumeState(&state, vol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BlockVolumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state BlockVolumeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.ID.ValueString()

	// Grow via the resize action (shrink was rejected in ModifyPlan).
	if !state.SizeGB.IsNull() && plan.SizeGB.ValueInt64() > state.SizeGB.ValueInt64() {
		if _, err := r.client.ResizeBlockVolume(ctx, id, plan.SizeGB.ValueInt64()); err != nil {
			resp.Diagnostics.AddError("Failed to resize block volume", err.Error())
			return
		}
	}

	// PATCH the mutable metadata when it changed.
	upd := client.BlockVolumeUpdate{}
	patch := false
	if !plan.Description.Equal(state.Description) {
		if plan.Description.IsNull() {
			upd.Description = ptr("") // API cannot null a description; empty string reads back as null
		} else {
			upd.Description = ptr(plan.Description.ValueString())
		}
		patch = true
	}
	if !plan.Tags.Equal(state.Tags) {
		tags, diags := blockstoreTFToTags(ctx, plan.Tags)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if tags == nil {
			tags = map[string]string{} // clear
		}
		upd.Tags = &tags
		patch = true
	}
	if !plan.IopsLimit.Equal(state.IopsLimit) {
		if plan.IopsLimit.IsNull() {
			upd.IopsLimit = ptr(int64(0)) // 0 clears to unlimited
		} else {
			upd.IopsLimit = ptr(plan.IopsLimit.ValueInt64())
		}
		patch = true
	}
	if !plan.ThroughputLimit.Equal(state.ThroughputLimit) {
		if plan.ThroughputLimit.IsNull() {
			upd.ThroughputLimit = ptr(int64(0))
		} else {
			upd.ThroughputLimit = ptr(plan.ThroughputLimit.ValueInt64())
		}
		patch = true
	}
	if patch {
		if _, err := r.client.UpdateBlockVolume(ctx, id, upd); err != nil {
			resp.Diagnostics.AddError("Failed to update block volume", err.Error())
			return
		}
	}

	vol, err := r.client.GetBlockVolume(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read block volume after update", err.Error())
		return
	}
	setBlockVolumeState(&plan, vol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BlockVolumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state BlockVolumeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteBlockVolume(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete block volume", err.Error())
	}
}

func (r *BlockVolumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// setBlockVolumeState maps an API volume onto the model.
// create_timeout_minutes is Terraform-only and left as-is.
func setBlockVolumeState(m *BlockVolumeResourceModel, v *client.BlockVolume) {
	m.ID = types.StringValue(v.ID)
	m.Name = types.StringValue(v.Name)
	m.PoolID = types.StringValue(v.PoolID)
	m.SizeGB = types.Int64Value(v.SizeBytes / blockstoreGiB)
	m.Description = blockstoreOptString(v.Description)
	m.EncryptionEnabled = types.BoolValue(v.EncryptionEnabled)
	m.Tags = blockstoreTagsToTF(v.Tags)
	m.IopsLimit = blockstoreOptInt64(v.IopsLimit)
	m.ThroughputLimit = blockstoreOptInt64(v.ThroughputLimit)
	m.TenantID = types.StringValue(v.TenantID)
	m.HostServerID = types.StringValue(v.HostServerID)
	m.SizeBytes = types.Int64Value(v.SizeBytes)
	m.BackingType = types.StringValue(v.BackingType)
	m.BackingRef = blockstoreOptString(v.BackingRef)
	m.Status = types.StringValue(v.Status)
	m.StatusMessage = blockstoreOptString(v.StatusMessage)
	m.AttachedToServerID = blockstoreOptString(v.AttachedToServerID)
	m.AttachmentDevice = blockstoreOptString(v.AttachmentDevice)
	m.Transport = types.StringValue(v.Transport)
	m.ExportIQN = blockstoreOptString(v.ExportIQN)
	m.ExportPortal = blockstoreOptString(v.ExportPortal)
}
