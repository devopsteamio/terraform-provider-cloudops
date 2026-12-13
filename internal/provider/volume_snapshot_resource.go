package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &VolumeSnapshotResource{}
	_ resource.ResourceWithConfigure   = &VolumeSnapshotResource{}
	_ resource.ResourceWithImportState = &VolumeSnapshotResource{}
)

func init() { registerResource(NewVolumeSnapshotResource) }

// NewVolumeSnapshotResource registers cloudops_volume_snapshot.
func NewVolumeSnapshotResource() resource.Resource {
	return &VolumeSnapshotResource{}
}

// VolumeSnapshotResource manages a ZFS snapshot of a block volume. The API
// has no single-snapshot GET — reads go through the parent volume's snapshot
// list, which is why import ids are composite.
type VolumeSnapshotResource struct {
	client *client.Client
}

type VolumeSnapshotResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	VolumeID             types.String `tfsdk:"volume_id"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	CreateTimeoutMinutes types.Int64  `tfsdk:"create_timeout_minutes"`
	ParentSnapshotID     types.String `tfsdk:"parent_snapshot_id"`
	Status               types.String `tfsdk:"status"`
	StatusMessage        types.String `tfsdk:"status_message"`
	SizeBytes            types.Int64  `tfsdk:"size_bytes"`
	UsedBytes            types.Int64  `tfsdk:"used_bytes"`
	BackingRef           types.String `tfsdk:"backing_ref"`
	IsImage              types.Bool   `tfsdk:"is_image"`
}

func (r *VolumeSnapshotResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume_snapshot"
}

func (r *VolumeSnapshotResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A point-in-time ZFS snapshot of a `cloudops_block_volume`. Creation is " +
			"asynchronous — the resource waits until the snapshot reaches `local`. Snapshots have " +
			"**no update endpoint**, so every attribute (including `description`) forces a new " +
			"snapshot. Reads go through the parent volume's snapshot list (the API has no " +
			"single-snapshot GET), hence the composite `<volume_id>:<snapshot_id>` import id. " +
			"Note: deleting a snapshot that is the parent of incremental backups silently breaks " +
			"the children's restore chain.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Snapshot identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"volume_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent volume (must be `available` or `attached`). " +
					"Changing it forces a new snapshot.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Snapshot name (1-255 chars, `^[a-zA-Z0-9_.-]+$`, unique within " +
					"the volume). Changing it forces a new snapshot.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. The API has no snapshot update endpoint, " +
					"so changing it forces a new snapshot.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"create_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the snapshot to reach `local` after create " +
					"(default 30 minutes).",
				Optional: true,
			},
			"parent_snapshot_id": schema.StringAttribute{
				MarkdownDescription: "Previous snapshot in the incremental chain (null for the first).",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Lifecycle status: `creating` -> `local` -> (`backing_up` -> " +
					"`backed_up`), or `error`.",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status.",
				Computed:            true,
			},
			"size_bytes": schema.Int64Attribute{
				MarkdownDescription: "Referenced size reported by ZFS after creation.",
				Computed:            true,
			},
			"used_bytes": schema.Int64Attribute{
				MarkdownDescription: "Space uniquely held by this snapshot.",
				Computed:            true,
			},
			"backing_ref": schema.StringAttribute{
				MarkdownDescription: "ZFS snapshot reference (`<volume_ref>@<name>`).",
				Computed:            true,
			},
			"is_image": schema.BoolAttribute{
				MarkdownDescription: "Whether the snapshot has been promoted to a reusable image.",
				Computed:            true,
			},
		},
	}
}

func (r *VolumeSnapshotResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VolumeSnapshotResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan VolumeSnapshotResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.VolumeSnapshotCreate{Name: plan.Name.ValueString()}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}

	created, err := r.client.CreateVolumeSnapshot(ctx, plan.VolumeID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create volume snapshot", err.Error())
		return
	}

	// Persist state before waiting so a timeout leaves a tainted resource.
	setVolumeSnapshotState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	final, err := r.client.WaitForVolumeSnapshotReady(ctx, plan.VolumeID.ValueString(), created.ID,
		blockstoreTimeout(plan.CreateTimeoutMinutes, 30*time.Minute))
	if err != nil {
		resp.Diagnostics.AddError("Volume snapshot did not become ready", err.Error())
		return
	}
	setVolumeSnapshotState(&plan, final)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VolumeSnapshotResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state VolumeSnapshotResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	snap, err := r.client.GetVolumeSnapshot(ctx, state.VolumeID.ValueString(), state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// Snapshot (or its parent volume) is gone.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read volume snapshot", err.Error())
		return
	}
	setVolumeSnapshotState(&state, snap)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update never runs: every configurable attribute is RequiresReplace (the API
// has no snapshot PATCH). The method satisfies the resource.Resource interface.
func (r *VolumeSnapshotResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update",
		"cloudops_volume_snapshot has no updatable attributes (provider bug).")
}

func (r *VolumeSnapshotResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state VolumeSnapshotResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteVolumeSnapshot(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete volume snapshot", err.Error())
	}
}

func (r *VolumeSnapshotResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	volumeID, snapshotID, err := blockstoreSplitImportID(req.ID, "<volume_id>:<snapshot_id>")
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), snapshotID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("volume_id"), volumeID)...)
}

// setVolumeSnapshotState maps an API snapshot onto the model.
// create_timeout_minutes is Terraform-only and left as-is.
func setVolumeSnapshotState(m *VolumeSnapshotResourceModel, s *client.VolumeSnapshot) {
	m.ID = types.StringValue(s.ID)
	m.VolumeID = types.StringValue(s.VolumeID)
	m.Name = types.StringValue(s.Name)
	m.Description = blockstoreOptString(s.Description)
	m.ParentSnapshotID = blockstoreOptString(s.ParentSnapshotID)
	m.Status = types.StringValue(s.Status)
	m.StatusMessage = blockstoreOptString(s.StatusMessage)
	m.SizeBytes = blockstoreOptInt64(s.SizeBytes)
	m.UsedBytes = blockstoreOptInt64(s.UsedBytes)
	m.BackingRef = blockstoreOptString(s.BackingRef)
	m.IsImage = types.BoolValue(s.IsImage)
}
