package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &ObjectStoreCredentialResource{}
	_ resource.ResourceWithConfigure   = &ObjectStoreCredentialResource{}
	_ resource.ResourceWithImportState = &ObjectStoreCredentialResource{}
)

func init() { registerResource(NewObjectStoreCredentialResource) }

// NewObjectStoreCredentialResource registers cloudops_object_store_credential.
func NewObjectStoreCredentialResource() resource.Resource {
	return &ObjectStoreCredentialResource{}
}

// ObjectStoreCredentialResource manages an S3 access key pair for an object store.
type ObjectStoreCredentialResource struct {
	client *client.Client
}

type objectstoreCredScopeModel struct {
	Bucket      types.String `tfsdk:"bucket"`
	Permissions types.List   `tfsdk:"permissions"`
}

var objectstoreCredScopeAttrTypes = map[string]attr.Type{
	"bucket":      types.StringType,
	"permissions": types.ListType{ElemType: types.StringType},
}

type ObjectStoreCredentialResourceModel struct {
	ID             types.String `tfsdk:"id"`
	ObjectStoreID  types.String `tfsdk:"object_store_id"`
	Name           types.String `tfsdk:"name"`
	ServiceAccount types.Bool   `tfsdk:"service_account"`
	Scope          types.List   `tfsdk:"scope"`
	ExpiresAt      types.String `tfsdk:"expires_at"`
	AccessKey      types.String `tfsdk:"access_key"`
	SecretKey      types.String `tfsdk:"secret_key"`
	Owner          types.String `tfsdk:"owner"`
	Status         types.String `tfsdk:"status"`
	LastUsedAt     types.String `tfsdk:"last_used_at"`
	CreatedAt      types.String `tfsdk:"created_at"`
	UpdatedAt      types.String `tfsdk:"updated_at"`
}

func (r *ObjectStoreCredentialResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_object_store_credential"
}

func (r *ObjectStoreCredentialResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An S3 access key pair for a `cloudops_object_store`.\n\n" +
			"~> `secret_key` is **returned only once**, at create time. Terraform captures it into " +
			"state (marked sensitive); it is not recoverable afterwards — an imported credential " +
			"has a null `secret_key`. Note (Phase 1): the SeaweedFS identities config is only " +
			"regenerated on the next provisioning run, so a new key may not work on the live " +
			"endpoint immediately. Every attribute is immutable — any change forces replacement " +
			"(a replacement mints a new access key; use the API's rotate action to keep the " +
			"access key while replacing the secret, then re-import).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Credential identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"object_store_id": schema.StringAttribute{
				MarkdownDescription: "Parent object store UUID. Immutable.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Credential name (1-255 chars; the API does not enforce " +
					"uniqueness). Immutable.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"service_account": schema.BoolAttribute{
				MarkdownDescription: "Mark as a service account key. Immutable. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"scope": schema.ListNestedAttribute{
				MarkdownDescription: "Bucket/permission restrictions. Omit for full access. " +
					"Immutable. Permissions are free-form strings (typically `read`, `write`, " +
					"`list`, `delete`); the API does not validate them.",
				Optional:      true,
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"bucket": schema.StringAttribute{
							MarkdownDescription: "Bucket name the scope applies to (`*` for all).",
							Required:            true,
						},
						"permissions": schema.ListAttribute{
							MarkdownDescription: "Granted permissions for that bucket.",
							Required:            true,
							ElementType:         types.StringType,
						},
					},
				},
			},
			"expires_at": schema.StringAttribute{
				MarkdownDescription: "RFC 3339 expiry timestamp. Immutable.",
				Optional:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"access_key": schema.StringAttribute{
				MarkdownDescription: "Generated S3 access key id (`AKIA...`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"secret_key": schema.StringAttribute{
				MarkdownDescription: "Generated S3 secret key. **Returned only once, at create " +
					"time** — stored in Terraform state (sensitive); null on imported credentials.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"owner": schema.StringAttribute{
				MarkdownDescription: "Creator's email.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Credential status (`active`).",
				Computed:            true,
			},
			"last_used_at": schema.StringAttribute{
				MarkdownDescription: "Last time the key authenticated.",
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

func (r *ObjectStoreCredentialResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ObjectStoreCredentialResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ObjectStoreCredentialResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ObjectStoreCredentialCreate{
		Name:           plan.Name.ValueString(),
		ServiceAccount: plan.ServiceAccount.ValueBool(),
	}
	if !plan.ExpiresAt.IsNull() {
		in.ExpiresAt = ptr(plan.ExpiresAt.ValueString())
	}
	if !plan.Scope.IsNull() {
		var scopes []objectstoreCredScopeModel
		resp.Diagnostics.Append(plan.Scope.ElementsAs(ctx, &scopes, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		for _, s := range scopes {
			cs := client.ObjectStoreCredentialScope{Bucket: s.Bucket.ValueString()}
			resp.Diagnostics.Append(s.Permissions.ElementsAs(ctx, &cs.Permissions, false)...)
			in.Scope = append(in.Scope, cs)
		}
		if resp.Diagnostics.HasError() {
			return
		}
	}

	created, err := r.client.CreateObjectStoreCredential(ctx, plan.ObjectStoreID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create object store credential", err.Error())
		return
	}

	// The secret is only present in this one response — capture now.
	plan.SecretKey = objectstoreStrPtrOrNull(created.SecretKey)
	resp.Diagnostics.Append(objectstoreSetCredentialState(ctx, &plan, created)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ObjectStoreCredentialResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ObjectStoreCredentialResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	creds, err := r.client.ListObjectStoreCredentials(ctx, state.ObjectStoreID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to list object store credentials", err.Error())
		return
	}
	var cred *client.ObjectStoreCredential
	for i := range creds {
		if creds[i].ID == state.ID.ValueString() {
			cred = &creds[i]
			break
		}
	}
	if cred == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	prevExpires := state.ExpiresAt
	resp.Diagnostics.Append(objectstoreSetCredentialState(ctx, &state, cred)...)
	// Keep the configured expiry spelling when it denotes the same instant
	// (the API may echo a different UTC offset format).
	if !prevExpires.IsNull() && !state.ExpiresAt.IsNull() &&
		objectstoreSameInstant(prevExpires.ValueString(), state.ExpiresAt.ValueString()) {
		state.ExpiresAt = prevExpires
	}
	// SecretKey is never listed — the state value (from create) is preserved
	// because objectstoreSetCredentialState does not touch it.
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ObjectStoreCredentialResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Every configurable attribute carries RequiresReplace, so Update is
	// unreachable. If it ever runs, the schema is wrong.
	resp.Diagnostics.AddError("Provider bug",
		"cloudops_object_store_credential has no updatable attributes; an in-place update should never be planned.")
}

func (r *ObjectStoreCredentialResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ObjectStoreCredentialResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteObjectStoreCredential(ctx, state.ObjectStoreID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete object store credential", err.Error())
	}
}

func (r *ObjectStoreCredentialResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	storeID, credID, ok := objectstoreImportSplit(req.ID, "<object_store_id>:<credential_id>", resp, "object_store_id")
	if !ok {
		return
	}
	objectstoreSetImportIDs(ctx, resp, "object_store_id", storeID, credID)
}

// objectstoreSetCredentialState maps API fields onto the model. It does not
// touch SecretKey (only ever present at create) or ObjectStoreID.
func objectstoreSetCredentialState(ctx context.Context, m *ObjectStoreCredentialResourceModel, c *client.ObjectStoreCredential) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.ServiceAccount = types.BoolValue(c.ServiceAccount)
	m.ExpiresAt = objectstoreStrPtrOrNull(c.ExpiresAt)
	m.AccessKey = types.StringValue(c.AccessKey)
	m.Owner = objectstoreStrPtrOrNull(c.Owner)
	m.Status = types.StringValue(c.Status)
	m.LastUsedAt = objectstoreStrPtrOrNull(c.LastUsedAt)
	m.CreatedAt = types.StringValue(c.CreatedAt)
	m.UpdatedAt = types.StringValue(c.UpdatedAt)

	if len(c.Scope) == 0 {
		// Preserve an explicitly-configured empty list — collapsing it to null
		// would fail the apply as inconsistent (config [] vs state null).
		if m.Scope.IsNull() || m.Scope.IsUnknown() {
			m.Scope = types.ListNull(types.ObjectType{AttrTypes: objectstoreCredScopeAttrTypes})
		} else {
			m.Scope = types.ListValueMust(types.ObjectType{AttrTypes: objectstoreCredScopeAttrTypes}, nil)
		}
		return diags
	}
	models := make([]objectstoreCredScopeModel, 0, len(c.Scope))
	for _, s := range c.Scope {
		perms, d := types.ListValueFrom(ctx, types.StringType, s.Permissions)
		diags.Append(d...)
		models = append(models, objectstoreCredScopeModel{
			Bucket:      types.StringValue(s.Bucket),
			Permissions: perms,
		})
	}
	scopeList, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: objectstoreCredScopeAttrTypes}, models)
	diags.Append(d...)
	m.Scope = scopeList
	return diags
}
