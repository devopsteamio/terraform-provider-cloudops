package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &SnapshotPolicyResource{}
	_ resource.ResourceWithConfigure   = &SnapshotPolicyResource{}
	_ resource.ResourceWithImportState = &SnapshotPolicyResource{}
)

func init() { registerResource(NewSnapshotPolicyResource) }

// NewSnapshotPolicyResource registers cloudops_snapshot_policy.
func NewSnapshotPolicyResource() resource.Resource {
	return &SnapshotPolicyResource{}
}

// SnapshotPolicyResource manages a scheduled volume snapshot/backup policy.
type SnapshotPolicyResource struct {
	client *client.Client
}

type SnapshotPolicyResourceModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	Schedule            types.String `tfsdk:"schedule"`
	RetentionLocal      types.Int64  `tfsdk:"retention_local"`
	RetentionRemote     types.Int64  `tfsdk:"retention_remote"`
	RemoteObjectStoreID types.String `tfsdk:"remote_object_store_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	VolumeIDs           types.Set    `tfsdk:"volume_ids"`
	TenantID            types.String `tfsdk:"tenant_id"`
	LastRunAt           types.String `tfsdk:"last_run_at"`
	LastRunStatus       types.String `tfsdk:"last_run_status"`
	LastRunMessage      types.String `tfsdk:"last_run_message"`
	CreatedAt           types.String `tfsdk:"created_at"`
	UpdatedAt           types.String `tfsdk:"updated_at"`
}

func (r *SnapshotPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_snapshot_policy"
}

func (r *SnapshotPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A scheduled snapshot (and optional offsite backup) policy for block " +
			"volumes. Policies are ticked by a server-side loop (~1 minute); a newly created " +
			"enabled policy is due immediately. Deleting a policy leaves the snapshots it " +
			"already created in place.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Policy identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Policy name (1-255 chars, unique per tenant).",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Must not be `\"\"` — omit the attribute instead.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"schedule": schema.StringAttribute{
				MarkdownDescription: "`hourly`, `daily`, or `weekly`. Defaults to `daily`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("daily"),
			},
			"retention_local": schema.Int64Attribute{
				MarkdownDescription: "How many local snapshots to keep per volume (1-365); older " +
					"non-image snapshots are pruned. Defaults to `7`.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(7),
			},
			"retention_remote": schema.Int64Attribute{
				MarkdownDescription: "How many offsite copies to keep (0-365); `0` disables " +
					"offsite backup. Defaults to `0`.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(0),
			},
			"remote_object_store_id": schema.StringAttribute{
				MarkdownDescription: "Object store for offsite backups. When unset, the first " +
					"active store is picked at run time. The API cannot clear this back to null " +
					"once set — removing it from config is rejected by the provider (point it at " +
					"another store instead).",
				Optional: true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether scheduled runs fire. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"volume_ids": schema.SetAttribute{
				MarkdownDescription: "Volumes the policy applies to (all must exist in the " +
					"tenant). Updates replace the full set.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_run_at": schema.StringAttribute{
				MarkdownDescription: "When the policy last ran.",
				Computed:            true,
			},
			"last_run_status": schema.StringAttribute{
				MarkdownDescription: "Result of the last run: `ok`, `partial`, or `failed`.",
				Computed:            true,
			},
			"last_run_message": schema.StringAttribute{
				MarkdownDescription: "Detail for the last run.",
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
		},
	}
}

func (r *SnapshotPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SnapshotPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SnapshotPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.SnapshotPolicyCreate{
		Name:            plan.Name.ValueString(),
		Schedule:        plan.Schedule.ValueString(),
		RetentionLocal:  plan.RetentionLocal.ValueInt64(),
		RetentionRemote: plan.RetentionRemote.ValueInt64(),
		Enabled:         plan.Enabled.ValueBool(),
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.RemoteObjectStoreID.IsNull() {
		in.RemoteObjectStoreID = ptr(plan.RemoteObjectStoreID.ValueString())
	}
	if !plan.VolumeIDs.IsNull() {
		resp.Diagnostics.Append(plan.VolumeIDs.ElementsAs(ctx, &in.VolumeIDs, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	created, err := r.client.CreateSnapshotPolicy(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create snapshot policy", err.Error())
		return
	}
	resp.Diagnostics.Append(objectstoreSetPolicyState(ctx, &plan, created)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SnapshotPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SnapshotPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policy, err := r.client.GetSnapshotPolicy(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read snapshot policy", err.Error())
		return
	}
	resp.Diagnostics.Append(objectstoreSetPolicyState(ctx, &state, policy)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SnapshotPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state SnapshotPolicyResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.RemoteObjectStoreID.IsNull() && !state.RemoteObjectStoreID.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("remote_object_store_id"),
			"remote_object_store_id cannot be unset",
			"The API treats null as \"leave unchanged\", so the remote store cannot be cleared "+
				"once set. Point it at another store, or recreate the policy.")
		return
	}

	upd := client.SnapshotPolicyUpdate{
		Name:            ptr(plan.Name.ValueString()),
		Schedule:        ptr(plan.Schedule.ValueString()),
		RetentionLocal:  ptr(plan.RetentionLocal.ValueInt64()),
		RetentionRemote: ptr(plan.RetentionRemote.ValueInt64()),
		Enabled:         ptr(plan.Enabled.ValueBool()),
	}
	if !plan.Description.IsNull() {
		upd.Description = ptr(plan.Description.ValueString())
	} else if !state.Description.IsNull() {
		upd.Description = ptr("") // clear-with-empty-string convention
	}
	if !plan.RemoteObjectStoreID.IsNull() {
		upd.RemoteObjectStoreID = ptr(plan.RemoteObjectStoreID.ValueString())
	}
	if !plan.VolumeIDs.IsNull() {
		var ids []string
		resp.Diagnostics.Append(plan.VolumeIDs.ElementsAs(ctx, &ids, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		upd.VolumeIDs = &ids
	} else if !state.VolumeIDs.IsNull() {
		upd.VolumeIDs = &[]string{} // full-list replace clears the set
	}

	updated, err := r.client.UpdateSnapshotPolicy(ctx, plan.ID.ValueString(), upd)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update snapshot policy", err.Error())
		return
	}
	resp.Diagnostics.Append(objectstoreSetPolicyState(ctx, &plan, updated)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SnapshotPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SnapshotPolicyResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSnapshotPolicy(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete snapshot policy", err.Error())
	}
}

func (r *SnapshotPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// objectstoreSetPolicyState maps API fields onto the model. volume_ids are
// derived from the response's volumes refs; null and empty are treated as
// equivalent (the prior value's nullness is preserved when the API set is
// empty, so omitting the attribute doesn't drift).
func objectstoreSetPolicyState(ctx context.Context, m *SnapshotPolicyResourceModel, p *client.SnapshotPolicy) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(p.ID)
	m.TenantID = types.StringValue(p.TenantID)
	m.Name = types.StringValue(p.Name)
	m.Description = objectstoreStrPtrOrNull(p.Description)
	m.Schedule = types.StringValue(p.Schedule)
	m.RetentionLocal = types.Int64Value(p.RetentionLocal)
	m.RetentionRemote = types.Int64Value(p.RetentionRemote)
	m.RemoteObjectStoreID = objectstoreStrPtrOrNull(p.RemoteObjectStoreID)
	m.Enabled = types.BoolValue(p.Enabled)
	m.LastRunAt = objectstoreStrPtrOrNull(p.LastRunAt)
	m.LastRunStatus = objectstoreStrPtrOrNull(p.LastRunStatus)
	m.LastRunMessage = objectstoreStrPtrOrNull(p.LastRunMessage)
	m.CreatedAt = types.StringValue(p.CreatedAt)
	m.UpdatedAt = types.StringValue(p.UpdatedAt)

	if len(p.Volumes) == 0 {
		if !m.VolumeIDs.IsNull() && !m.VolumeIDs.IsUnknown() && len(m.VolumeIDs.Elements()) == 0 {
			// keep the explicit empty set
			return diags
		}
		m.VolumeIDs = types.SetNull(types.StringType)
		return diags
	}
	ids := make([]string, 0, len(p.Volumes))
	for _, v := range p.Volumes {
		ids = append(ids, v.ID)
	}
	set, d := types.SetValueFrom(ctx, types.StringType, ids)
	diags.Append(d...)
	m.VolumeIDs = set
	return diags
}
