package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &ObjectBucketResource{}
	_ resource.ResourceWithConfigure   = &ObjectBucketResource{}
	_ resource.ResourceWithImportState = &ObjectBucketResource{}
)

func init() { registerResource(NewObjectBucketResource) }

// NewObjectBucketResource registers cloudops_object_bucket.
func NewObjectBucketResource() resource.Resource {
	return &ObjectBucketResource{}
}

// ObjectBucketResource manages an S3 bucket inside an object store.
type ObjectBucketResource struct {
	client *client.Client
}

type ObjectBucketResourceModel struct {
	ID                types.String `tfsdk:"id"`
	ObjectStoreID     types.String `tfsdk:"object_store_id"`
	Name              types.String `tfsdk:"name"`
	VersioningEnabled types.Bool   `tfsdk:"versioning_enabled"`
	EncryptionEnabled types.Bool   `tfsdk:"encryption_enabled"`
	PublicRead        types.Bool   `tfsdk:"public_read"`
	StorageClass      types.String `tfsdk:"storage_class"`
	QuotaBytes        types.Int64  `tfsdk:"quota_bytes"`
	Tags              types.Map    `tfsdk:"tags"`
	LifecycleRules    types.String `tfsdk:"lifecycle_rules"`
	Owner             types.String `tfsdk:"owner"`
	SizeBytes         types.Int64  `tfsdk:"size_bytes"`
	ObjectCount       types.Int64  `tfsdk:"object_count"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
}

func (r *ObjectBucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_bucket"
}

func (r *ObjectBucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An S3 bucket inside a `cloudops_object_store`. The parent store must " +
			"be `active`.\n\n" +
			"~> `versioning_enabled` and `public_read` are **declarative intent** recorded in " +
			"the platform's metadata: they are not yet enforced on the SeaweedFS data plane " +
			"(Phase 1). The live S3 bucket create/delete calls are best-effort — a data-plane " +
			"outage does not fail the API call. `lifecycle_rules` ARE applied on the store.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Bucket identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"object_store_id": schema.StringAttribute{
				MarkdownDescription: "Parent object store UUID. Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Bucket name (3-63 chars, `^[a-z0-9][a-z0-9.-]*[a-z0-9]$`, " +
					"unique per store). Immutable.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"versioning_enabled": schema.BoolAttribute{
				MarkdownDescription: "Object versioning intent. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"encryption_enabled": schema.BoolAttribute{
				MarkdownDescription: "Encryption at rest. Immutable — changing it forces " +
					"replacement. Defaults to `true`.",
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(true),
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"public_read": schema.BoolAttribute{
				MarkdownDescription: "Anonymous read intent. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"storage_class": schema.StringAttribute{
				MarkdownDescription: "`standard` or `cold`. Defaults to `standard`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("standard"),
			},
			"quota_bytes": schema.Int64Attribute{
				MarkdownDescription: "Bucket quota in bytes. The API cannot clear this back to " +
					"null once set — removing it from config is rejected by the provider.",
				Optional: true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Free-form string tags. Omit the attribute instead of " +
					"passing an empty map.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"lifecycle_rules": schema.StringAttribute{
				MarkdownDescription: "Lifecycle rules as a JSON array of objects (use " +
					"`jsonencode([...])`), each `{id?, prefix?, expiration_days}` with " +
					"`expiration_days` 1-255; anything else is refused with a 422. Applied on " +
					"the object store before they are saved, and expire objects written after " +
					"the rule is set. Applied via a follow-up update call, since the create API " +
					"does not accept them.",
				Optional:   true,
				Validators: []validator.String{objectstoreJSONArrayValidator{}},
			},
			"owner": schema.StringAttribute{
				MarkdownDescription: "Creator's email.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"size_bytes": schema.Int64Attribute{
				MarkdownDescription: "Bytes stored (synced by the metrics collector).",
				Computed:            true,
			},
			"object_count": schema.Int64Attribute{
				MarkdownDescription: "Object count (synced by the metrics collector). Deletion is " +
					"refused while this is non-zero.",
				Computed: true,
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

func (r *ObjectBucketResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ObjectBucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ObjectBucketResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	storeID := plan.ObjectStoreID.ValueString()

	in := client.BucketCreate{
		Name:              plan.Name.ValueString(),
		VersioningEnabled: plan.VersioningEnabled.ValueBool(),
		EncryptionEnabled: plan.EncryptionEnabled.ValueBool(),
		PublicRead:        plan.PublicRead.ValueBool(),
		StorageClass:      plan.StorageClass.ValueString(),
	}
	if !plan.QuotaBytes.IsNull() {
		in.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
	}
	if !plan.Tags.IsNull() {
		tags := map[string]string{}
		resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		in.Tags = tags
	}

	bucket, err := r.client.CreateBucket(ctx, storeID, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create bucket", err.Error())
		return
	}

	objectstoreSetBucketState(&plan, bucket)
	// Tags and lifecycle rules stay as planned (the API echoes semantically
	// identical values; keeping the plan representation avoids formatting diffs).
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// lifecycle_rules are not accepted on create — follow-up PATCH.
	if !plan.LifecycleRules.IsNull() {
		var rules []map[string]any
		if err := json.Unmarshal([]byte(plan.LifecycleRules.ValueString()), &rules); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("lifecycle_rules"),
				"Invalid lifecycle_rules JSON", err.Error())
			return
		}
		updated, err := r.client.UpdateBucket(ctx, storeID, bucket.ID, client.BucketUpdate{
			LifecycleRules: &rules,
		})
		if err != nil {
			resp.Diagnostics.AddError("Failed to apply bucket lifecycle rules", err.Error())
			return
		}
		objectstoreSetBucketState(&plan, updated)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *ObjectBucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ObjectBucketResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bucket, err := objectstoreFindBucket(ctx, r.client, state.ObjectStoreID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to read bucket", err.Error())
		return
	}
	if bucket == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	objectstoreSetBucketState(&state, bucket)

	// Tags: null and empty are equivalent on the API side.
	if len(bucket.Tags) == 0 {
		if !state.Tags.IsNull() && len(state.Tags.Elements()) > 0 {
			state.Tags = types.MapNull(types.StringType)
		}
	} else {
		tagsVal, diags := types.MapValueFrom(ctx, types.StringType, bucket.Tags)
		resp.Diagnostics.Append(diags...)
		state.Tags = tagsVal
	}

	// Lifecycle rules: keep the state's JSON formatting when semantically equal.
	if len(bucket.LifecycleRules) == 0 {
		state.LifecycleRules = types.StringNull()
	} else if state.LifecycleRules.IsNull() ||
		!objectstoreJSONArrayEqual(state.LifecycleRules.ValueString(), bucket.LifecycleRules) {
		raw, err := json.Marshal(bucket.LifecycleRules)
		if err != nil {
			resp.Diagnostics.AddError("Failed to encode lifecycle rules", err.Error())
			return
		}
		state.LifecycleRules = types.StringValue(string(raw))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ObjectBucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ObjectBucketResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if plan.QuotaBytes.IsNull() && !state.QuotaBytes.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("quota_bytes"), "quota_bytes cannot be unset",
			"The API treats null as \"leave unchanged\", so a quota cannot be cleared once set. "+
				"Keep a value (or recreate the bucket).")
		return
	}

	upd := client.BucketUpdate{
		VersioningEnabled: ptr(plan.VersioningEnabled.ValueBool()),
		PublicRead:        ptr(plan.PublicRead.ValueBool()),
		StorageClass:      ptr(plan.StorageClass.ValueString()),
	}
	if !plan.QuotaBytes.IsNull() {
		upd.QuotaBytes = ptr(plan.QuotaBytes.ValueInt64())
	}
	if !plan.Tags.IsNull() {
		tags := map[string]string{}
		resp.Diagnostics.Append(plan.Tags.ElementsAs(ctx, &tags, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		upd.Tags = &tags
	} else if !state.Tags.IsNull() {
		upd.Tags = &map[string]string{} // full-map replace clears them
	}
	if !plan.LifecycleRules.IsNull() {
		var rules []map[string]any
		if err := json.Unmarshal([]byte(plan.LifecycleRules.ValueString()), &rules); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("lifecycle_rules"),
				"Invalid lifecycle_rules JSON", err.Error())
			return
		}
		upd.LifecycleRules = &rules
	} else if !state.LifecycleRules.IsNull() {
		upd.LifecycleRules = &[]map[string]any{} // full-list replace clears them
	}

	updated, err := r.client.UpdateBucket(ctx, plan.ObjectStoreID.ValueString(), plan.ID.ValueString(), upd)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update bucket", err.Error())
		return
	}
	objectstoreSetBucketState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ObjectBucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ObjectBucketResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteBucket(ctx, state.ObjectStoreID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete bucket",
			err.Error()+" (buckets must be emptied before deletion)")
	}
}

func (r *ObjectBucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	storeID, bucketID, ok := objectstoreImportSplit(req.ID, "<object_store_id>:<bucket_id>", resp, "object_store_id")
	if !ok {
		return
	}
	objectstoreSetImportIDs(ctx, resp, "object_store_id", storeID, bucketID)
}

// objectstoreFindBucket lists a store's buckets and returns the one with the
// given id, nil if the bucket (or the whole store) is gone.
func objectstoreFindBucket(ctx context.Context, c *client.Client, storeID, bucketID string) (*client.Bucket, error) {
	buckets, err := c.ListBuckets(ctx, storeID)
	if err != nil {
		if client.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	for i := range buckets {
		if buckets[i].ID == bucketID {
			return &buckets[i], nil
		}
	}
	return nil, nil
}

// objectstoreSetBucketState maps API fields onto the model. Tags and
// lifecycle_rules are handled by the callers (formatting-preserving logic).
func objectstoreSetBucketState(m *ObjectBucketResourceModel, b *client.Bucket) {
	m.ID = types.StringValue(b.ID)
	m.Name = types.StringValue(b.Name)
	m.VersioningEnabled = types.BoolValue(b.VersioningEnabled)
	m.EncryptionEnabled = types.BoolValue(b.EncryptionEnabled)
	m.PublicRead = types.BoolValue(b.PublicRead)
	m.StorageClass = types.StringValue(b.StorageClass)
	m.QuotaBytes = objectstoreInt64PtrOrNull(b.QuotaBytes)
	m.Owner = objectstoreStrPtrOrNull(b.Owner)
	m.SizeBytes = types.Int64Value(b.SizeBytes)
	m.ObjectCount = types.Int64Value(b.ObjectCount)
	m.CreatedAt = types.StringValue(b.CreatedAt)
	m.UpdatedAt = types.StringValue(b.UpdatedAt)
}
