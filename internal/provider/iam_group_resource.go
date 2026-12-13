package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &IAMGroupResource{}
	_ resource.ResourceWithConfigure   = &IAMGroupResource{}
	_ resource.ResourceWithImportState = &IAMGroupResource{}
)

func init() { registerResource(NewIAMGroupResource) }

// NewIAMGroupResource registers cloudops_iam_group.
func NewIAMGroupResource() resource.Resource {
	return &IAMGroupResource{}
}

// IAMGroupResource manages a tenant IAM group and its role assignments.
//
// The API's read model exposes role NAMES (role_names) while the write side
// takes role IDs (PUT /groups/{id}/roles) — on every read the provider maps
// names back to ids via the roles list to detect drift.
type IAMGroupResource struct {
	client *client.Client
}

type IAMGroupResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	RoleIDs     types.Set    `tfsdk:"role_ids"`
	RoleNames   types.Set    `tfsdk:"role_names"`
	IsSystem    types.Bool   `tfsdk:"is_system"`
	MemberCount types.Int64  `tfsdk:"member_count"`
	TenantID    types.String `tfsdk:"tenant_id"`
}

func (r *IAMGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_group"
}

func (r *IAMGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: iamWriteDeprecation,
		MarkdownDescription: "A tenant IAM group. Roles are bound to the group via `role_ids` " +
			"(authoritative set — the provider replaces the group's full role list on change); " +
			"members are managed separately with `cloudops_iam_group_membership`. " +
			"System groups cannot be modified or deleted.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Group identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Group name (1-255 chars, unique per tenant).",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Defaults to an empty string.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"role_ids": schema.SetAttribute{
				MarkdownDescription: "Authoritative set of role UUIDs bound to the group. When set " +
					"(including to `[]`), the provider replaces the group's complete role list; " +
					"when omitted, the current server-side assignments are kept and tracked. " +
					"Because this attribute is authoritative, do not also manage the same group's " +
					"roles outside Terraform.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
			},
			"role_names": schema.SetAttribute{
				MarkdownDescription: "Resolved names of the bound roles (read-only view of `role_ids`). " +
					"A set — the API returns them in nondeterministic order.",
				ElementType: types.StringType,
				Computed:    true,
			},
			"is_system": schema.BoolAttribute{
				MarkdownDescription: "Whether this is a seeded system group (always `false` for groups created here).",
				Computed:            true,
			},
			"member_count": schema.Int64Attribute{
				MarkdownDescription: "Number of member users.",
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

func (r *IAMGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *IAMGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan IAMGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.CreateIAMGroup(ctx, client.IAMGroupCreate{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create IAM group", err.Error())
		return
	}

	if !plan.RoleIDs.IsUnknown() && !plan.RoleIDs.IsNull() {
		withRoles, rerr := r.client.SetIAMGroupRoles(ctx, group.ID, iamElementsToStrings(plan.RoleIDs.Elements()))
		if rerr != nil {
			resp.Diagnostics.AddError("Failed to set IAM group roles",
				fmt.Sprintf("group %s was created but binding roles failed: %s", group.ID, rerr.Error()))
			// Persist the half-created group so Terraform tracks (and can
			// destroy or retry) it instead of leaking it.
			resp.Diagnostics.Append(r.setIAMGroupState(ctx, &plan, group)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			return
		}
		group = withRoles
	}

	resp.Diagnostics.Append(r.setIAMGroupState(ctx, &plan, group)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IAMGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetIAMGroup(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read IAM group", err.Error())
		return
	}
	resp.Diagnostics.Append(r.setIAMGroupState(ctx, &state, group)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *IAMGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state IAMGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.UpdateIAMGroup(ctx, plan.ID.ValueString(), client.IAMGroupUpdate{
		Name:        ptr(plan.Name.ValueString()),
		Description: ptr(plan.Description.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update IAM group", err.Error())
		return
	}

	// Only touch role bindings when they actually changed: the backend PUT
	// delete-and-reinserts every binding row and writes an IAM audit entry,
	// so an unconditional call on e.g. a description-only change pollutes the
	// audit log and clobbers concurrent out-of-band binding edits.
	if !plan.RoleIDs.IsUnknown() && !plan.RoleIDs.IsNull() && !plan.RoleIDs.Equal(state.RoleIDs) {
		group, err = r.client.SetIAMGroupRoles(ctx, plan.ID.ValueString(), iamElementsToStrings(plan.RoleIDs.Elements()))
		if err != nil {
			resp.Diagnostics.AddError("Failed to set IAM group roles", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(r.setIAMGroupState(ctx, &plan, group)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state IAMGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Deleting the group cascades member rows and role bindings server-side.
	if err := r.client.DeleteIAMGroup(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete IAM group", err.Error())
	}
}

func (r *IAMGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// setIAMGroupState maps an API group onto the model, resolving role names back
// to ids via the roles list (the API returns names only).
func (r *IAMGroupResource) setIAMGroupState(ctx context.Context, m *IAMGroupResourceModel, g *client.IAMGroup) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(g.ID)
	m.Name = types.StringValue(g.Name)
	m.Description = types.StringValue(g.Description)
	m.RoleNames = iamStringsToSet(g.RoleNames)
	m.IsSystem = types.BoolValue(g.IsSystem)
	m.MemberCount = types.Int64Value(int64(g.MemberCount))
	m.TenantID = types.StringValue(g.TenantID)

	ids, err := iamResolveRoleNamesToIDs(ctx, r.client, g.RoleNames)
	if err != nil {
		diags.AddError("Failed to resolve IAM group role ids",
			fmt.Sprintf("listing roles to map the group's role names back to ids: %s", err.Error()))
		return diags
	}
	m.RoleIDs = iamStringsToSet(ids)
	return diags
}

// iamResolveRoleNamesToIDs maps role names to their UUIDs using the roles
// list. Names are unique per tenant; a name that no longer resolves (deleted
// between reads) is skipped so the drift shows up as a missing id.
func iamResolveRoleNamesToIDs(ctx context.Context, c *client.Client, names []string) ([]string, error) {
	if len(names) == 0 {
		return []string{}, nil
	}
	roles, err := c.ListIAMRoles(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]string, len(roles))
	for _, role := range roles {
		byName[role.Name] = role.ID
	}
	ids := make([]string, 0, len(names))
	for _, n := range names {
		if id, ok := byName[n]; ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}
