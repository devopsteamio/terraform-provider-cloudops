package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &BucketReplicationResource{}
	_ resource.ResourceWithConfigure   = &BucketReplicationResource{}
	_ resource.ResourceWithImportState = &BucketReplicationResource{}
)

func init() { registerResource(NewBucketReplicationResource) }

// NewBucketReplicationResource registers cloudops_bucket_replication.
func NewBucketReplicationResource() resource.Resource {
	return &BucketReplicationResource{}
}

// BucketReplicationResource manages a scheduled offsite replication target
// for a bucket.
type BucketReplicationResource struct {
	client *client.Client
}

type BucketReplicationResourceModel struct {
	ID              types.String `tfsdk:"id"`
	BucketID        types.String `tfsdk:"bucket_id"`
	Name            types.String `tfsdk:"name"`
	RemoteEndpoint  types.String `tfsdk:"remote_endpoint"`
	RemoteBucket    types.String `tfsdk:"remote_bucket"`
	RemoteRegion    types.String `tfsdk:"remote_region"`
	RemoteAccessKey types.String `tfsdk:"remote_access_key"`
	RemoteSecretKey types.String `tfsdk:"remote_secret_key"`
	Schedule        types.String `tfsdk:"schedule"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	TenantID        types.String `tfsdk:"tenant_id"`
	LastRunAt       types.String `tfsdk:"last_run_at"`
	LastRunStatus   types.String `tfsdk:"last_run_status"`
	LastRunMessage  types.String `tfsdk:"last_run_message"`
	CreatedAt       types.String `tfsdk:"created_at"`
	UpdatedAt       types.String `tfsdk:"updated_at"`
}

func (r *BucketReplicationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket_replication"
}

func (r *BucketReplicationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A scheduled offsite replication target for a `cloudops_object_bucket` " +
			"(mirror to any S3-compatible endpoint). The first run fires on the next server-side " +
			"reconcile tick after creation (when enabled).\n\n" +
			"~> `remote_secret_key` is **write-only**: it is sealed at rest and never returned by " +
			"the API. Terraform keeps the configured value in state (sensitive) and can rotate it " +
			"in place. `remote_access_key`, by contrast, is echoed back in plaintext by the API. " +
			"`last_run_status = \"ok\"` means the last job *launched*, not that it completed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Replication target identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"bucket_id": schema.StringAttribute{
				MarkdownDescription: "Source bucket UUID. Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Target name (unique per bucket). Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"remote_endpoint": schema.StringAttribute{
				MarkdownDescription: "Remote S3 endpoint URL. Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"remote_bucket": schema.StringAttribute{
				MarkdownDescription: "Remote bucket name. Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"remote_region": schema.StringAttribute{
				MarkdownDescription: "Remote S3 signing region. Immutable. Defaults to `us-east-1`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("us-east-1"),
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"remote_access_key": schema.StringAttribute{
				MarkdownDescription: "Remote S3 access key id. Immutable (echoed back by the API).",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"remote_secret_key": schema.StringAttribute{
				MarkdownDescription: "Remote S3 secret key. Write-only (never returned by the " +
					"API); changing it rotates the sealed secret in place.",
				Required:  true,
				Sensitive: true,
			},
			"schedule": schema.StringAttribute{
				MarkdownDescription: "`hourly`, `daily`, or `weekly`. Defaults to `daily`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("daily"),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether scheduled runs fire. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"last_run_at": schema.StringAttribute{
				MarkdownDescription: "When the last replication job launched.",
				Computed:            true,
			},
			"last_run_status": schema.StringAttribute{
				MarkdownDescription: "Status of the last launch (`ok` = launched, not completed).",
				Computed:            true,
			},
			"last_run_message": schema.StringAttribute{
				MarkdownDescription: "Detail for the last launch.",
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

func (r *BucketReplicationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *BucketReplicationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan BucketReplicationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateBucketReplication(ctx, plan.BucketID.ValueString(), client.BucketReplicationCreate{
		Name:            plan.Name.ValueString(),
		RemoteEndpoint:  plan.RemoteEndpoint.ValueString(),
		RemoteBucket:    plan.RemoteBucket.ValueString(),
		RemoteRegion:    plan.RemoteRegion.ValueString(),
		RemoteAccessKey: plan.RemoteAccessKey.ValueString(),
		RemoteSecretKey: plan.RemoteSecretKey.ValueString(),
		Schedule:        plan.Schedule.ValueString(),
		Enabled:         plan.Enabled.ValueBool(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create bucket replication target", err.Error())
		return
	}
	objectstoreSetReplicationState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BucketReplicationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state BucketReplicationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	targets, err := r.client.ListBucketReplications(ctx, state.BucketID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to list bucket replication targets", err.Error())
		return
	}
	var target *client.BucketReplication
	for i := range targets {
		if targets[i].ID == state.ID.ValueString() {
			target = &targets[i]
			break
		}
	}
	if target == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	// remote_secret_key is write-only: the state value is preserved because
	// objectstoreSetReplicationState does not touch it.
	objectstoreSetReplicationState(&state, target)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BucketReplicationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan BucketReplicationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateBucketReplication(ctx, plan.ID.ValueString(), client.BucketReplicationUpdate{
		Schedule:        ptr(plan.Schedule.ValueString()),
		Enabled:         ptr(plan.Enabled.ValueBool()),
		RemoteSecretKey: ptr(plan.RemoteSecretKey.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update bucket replication target", err.Error())
		return
	}
	objectstoreSetReplicationState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *BucketReplicationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state BucketReplicationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteBucketReplication(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete bucket replication target", err.Error())
	}
}

func (r *BucketReplicationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	bucketID, targetID, ok := objectstoreImportSplit(req.ID, "<bucket_id>:<target_id>", resp, "bucket_id")
	if !ok {
		return
	}
	objectstoreSetImportIDs(ctx, resp, "bucket_id", bucketID, targetID)
	// remote_secret_key cannot be read back; after import the first apply
	// re-sends the configured secret via an in-place update.
}

// objectstoreSetReplicationState maps API fields onto the model. It does not
// touch RemoteSecretKey (write-only, never echoed).
func objectstoreSetReplicationState(m *BucketReplicationResourceModel, t *client.BucketReplication) {
	m.ID = types.StringValue(t.ID)
	m.TenantID = types.StringValue(t.TenantID)
	m.BucketID = types.StringValue(t.BucketID)
	m.Name = types.StringValue(t.Name)
	m.RemoteEndpoint = types.StringValue(t.RemoteEndpoint)
	m.RemoteBucket = types.StringValue(t.RemoteBucket)
	m.RemoteRegion = types.StringValue(t.RemoteRegion)
	m.RemoteAccessKey = types.StringValue(t.RemoteAccessKey)
	m.Schedule = types.StringValue(t.Schedule)
	m.Enabled = types.BoolValue(t.Enabled)
	m.LastRunAt = objectstoreStrPtrOrNull(t.LastRunAt)
	m.LastRunStatus = objectstoreStrPtrOrNull(t.LastRunStatus)
	m.LastRunMessage = objectstoreStrPtrOrNull(t.LastRunMessage)
	m.CreatedAt = types.StringValue(t.CreatedAt)
	m.UpdatedAt = types.StringValue(t.UpdatedAt)
}
