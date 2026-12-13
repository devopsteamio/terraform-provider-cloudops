package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &IAMRoleResource{}
	_ resource.ResourceWithConfigure   = &IAMRoleResource{}
	_ resource.ResourceWithImportState = &IAMRoleResource{}
)

func init() { registerResource(NewIAMRoleResource) }

// NewIAMRoleResource registers cloudops_iam_role.
func NewIAMRoleResource() resource.Resource {
	return &IAMRoleResource{}
}

// IAMRoleResource manages a custom tenant IAM role.
type IAMRoleResource struct {
	client *client.Client
}

type IAMRoleResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Permissions types.List   `tfsdk:"permissions"`
	IsSystem    types.Bool   `tfsdk:"is_system"`
	UserCount   types.Int64  `tfsdk:"user_count"`
	GroupCount  types.Int64  `tfsdk:"group_count"`
	TenantID    types.String `tfsdk:"tenant_id"`
}

func (r *IAMRoleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_role"
}

func (r *IAMRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: iamWriteDeprecation,
		MarkdownDescription: "A custom tenant IAM role: a named bundle of `resource:action` permission " +
			"strings that can be assigned to users (`cloudops_iam_user_role_assignment`) or groups " +
			"(`cloudops_iam_group.role_ids`). The built-in system roles (Admin/Editor/Viewer) are " +
			"immutable and cannot be managed by this resource. Note: the permission layer is currently " +
			"declarative only — API access is gated by organization role, not by these permissions.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Role identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Role name (1-100 chars, unique per tenant).",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Defaults to an empty string.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"permissions": schema.ListAttribute{
				MarkdownDescription: "Permission strings in `resource:action` form. Valid resources: " +
					"`compute`, `storage`, `networking`, `security`, `monitoring`, `settings`, " +
					"`databases`, `*`; valid actions: `read`, `write`, `admin`, `*` " +
					"(see the `cloudops_iam_permissions` data source). Defaults to an empty list.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     listdefault.StaticValue(types.ListValueMust(types.StringType, []attr.Value{})),
			},
			"is_system": schema.BoolAttribute{
				MarkdownDescription: "Whether this is a seeded system role (always `false` for roles created here).",
				Computed:            true,
			},
			"user_count": schema.Int64Attribute{
				MarkdownDescription: "Number of users directly assigned this role.",
				Computed:            true,
			},
			"group_count": schema.Int64Attribute{
				MarkdownDescription: "Number of groups assigned this role.",
				Computed:            true,
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *IAMRoleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *IAMRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan IAMRoleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateIAMRole(ctx, client.IAMRoleCreate{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueString(),
		Permissions: iamElementsToStrings(plan.Permissions.Elements()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create IAM role", err.Error())
		return
	}
	setIAMRoleState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IAMRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	role, err := r.client.GetIAMRole(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read IAM role", err.Error())
		return
	}
	setIAMRoleState(&state, role)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *IAMRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan IAMRoleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	perms := iamElementsToStrings(plan.Permissions.Elements())
	updated, err := r.client.UpdateIAMRole(ctx, plan.ID.ValueString(), client.IAMRoleUpdate{
		Name:        ptr(plan.Name.ValueString()),
		Description: ptr(plan.Description.ValueString()),
		Permissions: &perms,
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update IAM role", err.Error())
		return
	}
	setIAMRoleState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state IAMRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Deleting a role DB-cascades every user and group assignment referencing
	// it — the API offers no protection flag, so we surface that in docs.
	if err := r.client.DeleteIAMRole(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete IAM role", err.Error())
	}
}

func (r *IAMRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setIAMRoleState(m *IAMRoleResourceModel, role *client.IAMRole) {
	m.ID = types.StringValue(role.ID)
	m.Name = types.StringValue(role.Name)
	m.Description = types.StringValue(role.Description)
	m.Permissions = iamStringsToList(role.Permissions)
	m.IsSystem = types.BoolValue(role.IsSystem)
	m.UserCount = types.Int64Value(int64(role.UserCount))
	m.GroupCount = types.Int64Value(int64(role.GroupCount))
	m.TenantID = types.StringValue(role.TenantID)
}
