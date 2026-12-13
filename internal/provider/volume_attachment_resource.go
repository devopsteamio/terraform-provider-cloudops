package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &VolumeAttachmentResource{}
	_ resource.ResourceWithConfigure   = &VolumeAttachmentResource{}
	_ resource.ResourceWithImportState = &VolumeAttachmentResource{}
)

func init() { registerResource(NewVolumeAttachmentResource) }

// NewVolumeAttachmentResource registers cloudops_volume_attachment.
func NewVolumeAttachmentResource() resource.Resource {
	return &VolumeAttachmentResource{}
}

// VolumeAttachmentResource attaches a block volume to a VM or bare-metal
// server via the volume attach/detach action endpoints. There is no
// server-side attachment object — the state lives on the volume row, so the
// resource id is the synthetic composite `<volume_id>:<server_id>`.
type VolumeAttachmentResource struct {
	client *client.Client
}

type VolumeAttachmentResourceModel struct {
	ID               types.String `tfsdk:"id"`
	VolumeID         types.String `tfsdk:"volume_id"`
	ServerID         types.String `tfsdk:"server_id"`
	AttachmentDevice types.String `tfsdk:"attachment_device"`
	Transport        types.String `tfsdk:"transport"`
	ExportIQN        types.String `tfsdk:"export_iqn"`
	ExportPortal     types.String `tfsdk:"export_portal"`
}

func (r *VolumeAttachmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume_attachment"
}

func (r *VolumeAttachmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Attaches a `cloudops_block_volume` to a VM or bare-metal server. " +
			"The API flips the volume to `attached` optimistically (it does not wait for the host " +
			"job to finish), transport is auto-selected (`local` same-host, `iscsi` cross-host), " +
			"and for iSCSI the per-attach CHAP credentials are generated server-side and **never " +
			"returned** — they are ephemeral and not part of Terraform state. Any change forces a " +
			"detach + attach (replacement).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Synthetic id `<volume_id>:<server_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"volume_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the volume to attach. It must be `available` and not " +
					"already attached. Changing it forces a new attachment.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the target VM or bare-metal server (the API's " +
					"`target_vm_id`). The server must be online/running and its host managed. " +
					"Changing it forces a new attachment.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"attachment_device": schema.StringAttribute{
				MarkdownDescription: "Guest device auto-assigned on attach (next free `vdb`..`vdz`).",
				Computed:            true,
			},
			"transport": schema.StringAttribute{
				MarkdownDescription: "`local` (volume and server share a host) or `iscsi` (cross-host).",
				Computed:            true,
			},
			"export_iqn": schema.StringAttribute{
				MarkdownDescription: "iSCSI target IQN (null for `local` transport).",
				Computed:            true,
			},
			"export_portal": schema.StringAttribute{
				MarkdownDescription: "iSCSI portal `<pool_host_ip>:3260` (null for `local` transport).",
				Computed:            true,
			},
		},
	}
}

func (r *VolumeAttachmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *VolumeAttachmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan VolumeAttachmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vol, err := r.client.AttachBlockVolume(ctx, plan.VolumeID.ValueString(), plan.ServerID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to attach volume", err.Error())
		return
	}
	setVolumeAttachmentState(&plan, vol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *VolumeAttachmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state VolumeAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vol, err := r.client.GetBlockVolume(ctx, state.VolumeID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read volume attachment", err.Error())
		return
	}
	if vol.AttachedToServerID == nil || *vol.AttachedToServerID != state.ServerID.ValueString() {
		// Detached (or re-attached elsewhere) out of band.
		resp.State.RemoveResource(ctx)
		return
	}
	setVolumeAttachmentState(&state, vol)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update never runs: every configurable attribute is RequiresReplace. The
// method exists to satisfy the resource.Resource interface.
func (r *VolumeAttachmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update",
		"cloudops_volume_attachment has no updatable attributes (provider bug).")
}

func (r *VolumeAttachmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state VolumeAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The detach action 400s unless the volume is attached — check first so a
	// volume detached (or deleted) out of band destroys cleanly.
	vol, err := r.client.GetBlockVolume(ctx, state.VolumeID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to read volume before detach", err.Error())
		return
	}
	if vol.AttachedToServerID == nil || *vol.AttachedToServerID != state.ServerID.ValueString() {
		return // already detached
	}
	if _, err := r.client.DetachBlockVolume(ctx, state.VolumeID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to detach volume", err.Error())
	}
}

func (r *VolumeAttachmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	volumeID, serverID, err := blockstoreSplitImportID(req.ID, "<volume_id>:<server_id>")
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("volume_id"), volumeID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_id"), serverID)...)
}

func setVolumeAttachmentState(m *VolumeAttachmentResourceModel, v *client.BlockVolume) {
	serverID := m.ServerID.ValueString()
	if v.AttachedToServerID != nil {
		serverID = *v.AttachedToServerID
	}
	m.ID = types.StringValue(v.ID + ":" + serverID)
	m.VolumeID = types.StringValue(v.ID)
	m.ServerID = types.StringValue(serverID)
	m.AttachmentDevice = blockstoreOptString(v.AttachmentDevice)
	m.Transport = types.StringValue(v.Transport)
	m.ExportIQN = blockstoreOptString(v.ExportIQN)
	m.ExportPortal = blockstoreOptString(v.ExportPortal)
}
