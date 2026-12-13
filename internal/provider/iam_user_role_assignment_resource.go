package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &IAMUserRoleAssignmentResource{}
	_ resource.ResourceWithConfigure   = &IAMUserRoleAssignmentResource{}
	_ resource.ResourceWithImportState = &IAMUserRoleAssignmentResource{}
)

func init() { registerResource(NewIAMUserRoleAssignmentResource) }

// NewIAMUserRoleAssignmentResource registers cloudops_iam_user_role_assignment.
func NewIAMUserRoleAssignmentResource() resource.Resource {
	return &IAMUserRoleAssignmentResource{}
}

// IAMUserRoleAssignmentResource manages one direct user->role binding.
// The junction row's own UUID is never exposed by the API, so the resource id
// is the composite "user_id:role_id".
type IAMUserRoleAssignmentResource struct {
	client *client.Client
}

type IAMUserRoleAssignmentResourceModel struct {
	ID     types.String `tfsdk:"id"`
	UserID types.String `tfsdk:"user_id"`
	RoleID types.String `tfsdk:"role_id"`
}

func (r *IAMUserRoleAssignmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_user_role_assignment"
}

func (r *IAMUserRoleAssignmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: iamWriteDeprecation,
		MarkdownDescription: "A direct assignment of an IAM role to a tenant user. Create is " +
			"idempotent server-side. Note: the platform auto-assigns a default role " +
			"(Admin/Editor/Viewer by org role) when a user first logs in — that assignment is " +
			"unmanaged unless you import it. The assignment disappears implicitly if the user or " +
			"role is deleted (Terraform will then plan a re-create).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite identifier `user_id:role_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user_id": schema.StringAttribute{
				MarkdownDescription: "Tenant user UUID. Changing it forces a new resource.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"role_id": schema.StringAttribute{
				MarkdownDescription: "Role UUID. Changing it forces a new resource.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *IAMUserRoleAssignmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *IAMUserRoleAssignmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan IAMUserRoleAssignmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	userID, roleID := plan.UserID.ValueString(), plan.RoleID.ValueString()
	if err := r.client.AssignIAMUserRole(ctx, userID, roleID); err != nil {
		resp.Diagnostics.AddError("Failed to assign IAM role to user", err.Error())
		return
	}
	plan.ID = types.StringValue(userID + ":" + roleID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMUserRoleAssignmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IAMUserRoleAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// There is no list-assignments endpoint. The user's response carries role
	// NAMES, so resolve the role id to its current name and look for it there.
	user, err := r.client.GetIAMUser(ctx, state.UserID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read IAM user", err.Error())
		return
	}
	role, err := r.client.GetIAMRole(ctx, state.RoleID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read IAM role", err.Error())
		return
	}

	assigned := false
	for _, name := range user.Roles {
		if name == role.Name {
			assigned = true
			break
		}
	}
	if !assigned {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(user.ID + ":" + role.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *IAMUserRoleAssignmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Both attributes force replacement; Update can only be reached with an
	// identical plan — just persist it.
	var plan IAMUserRoleAssignmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue(plan.UserID.ValueString() + ":" + plan.RoleID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMUserRoleAssignmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state IAMUserRoleAssignmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// 404 "Role assignment not found" (or vanished user/role) means it is
	// already gone — that is a successful delete.
	err := r.client.RemoveIAMUserRole(ctx, state.UserID.ValueString(), state.RoleID.ValueString())
	if err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to remove IAM role from user", err.Error())
	}
}

func (r *IAMUserRoleAssignmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Invalid import id",
			fmt.Sprintf("expected \"<user_id>:<role_id>\", got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("role_id"), parts[1])...)
}
