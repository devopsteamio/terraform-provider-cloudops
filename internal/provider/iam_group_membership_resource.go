package provider

import (
	"context"
	"errors"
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
	_ resource.Resource                = &IAMGroupMembershipResource{}
	_ resource.ResourceWithConfigure   = &IAMGroupMembershipResource{}
	_ resource.ResourceWithImportState = &IAMGroupMembershipResource{}
)

func init() { registerResource(NewIAMGroupMembershipResource) }

// NewIAMGroupMembershipResource registers cloudops_iam_group_membership.
func NewIAMGroupMembershipResource() resource.Resource {
	return &IAMGroupMembershipResource{}
}

// IAMGroupMembershipResource manages the FULL member list of one group
// (PUT /api/iam/groups/{id}/members has replace semantics). At most one
// membership resource should exist per group.
//
// Read path: the API has no member-list endpoint (GET group returns only
// member_count), so the provider reconstructs membership by listing tenant
// users and matching the group's name in each user's `groups` — drift IS
// detected, at the cost of a users-list scan per refresh.
type IAMGroupMembershipResource struct {
	client *client.Client
}

type IAMGroupMembershipResourceModel struct {
	ID      types.String `tfsdk:"id"`
	GroupID types.String `tfsdk:"group_id"`
	UserIDs types.Set    `tfsdk:"user_ids"`
}

func (r *IAMGroupMembershipResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_group_membership"
}

func (r *IAMGroupMembershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		DeprecationMessage: iamWriteDeprecation,
		MarkdownDescription: "The authoritative member list of an IAM group. Applying replaces the " +
			"group's complete membership; destroying empties it. Declare at most one " +
			"`cloudops_iam_group_membership` per group, and do not add members outside Terraform — " +
			"they would be removed on the next apply. Membership is read back by scanning the " +
			"tenant user list (the API exposes no per-group member endpoint), so drift is detected " +
			"on refresh.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `group_id` (one membership set per group).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"group_id": schema.StringAttribute{
				MarkdownDescription: "Group UUID. Changing it forces a new resource.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"user_ids": schema.SetAttribute{
				MarkdownDescription: "Complete set of member user UUIDs. Every id must exist or the " +
					"whole request is rejected. An empty set clears the group.",
				ElementType: types.StringType,
				Required:    true,
			},
		},
	}
}

func (r *IAMGroupMembershipResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *IAMGroupMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan IAMGroupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	groupID := plan.GroupID.ValueString()
	if _, err := r.client.SetIAMGroupMembers(ctx, groupID, iamElementsToStrings(plan.UserIDs.Elements())); err != nil {
		resp.Diagnostics.AddError("Failed to set IAM group members", err.Error())
		return
	}
	plan.ID = types.StringValue(groupID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMGroupMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state IAMGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetIAMGroup(ctx, state.GroupID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read IAM group", err.Error())
		return
	}

	// No member-list endpoint exists; reconstruct membership from the user
	// list (each user carries its group NAMES; group names are unique).
	users, err := r.client.ListIAMUsers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list IAM users",
			fmt.Sprintf("reading group membership requires scanning the user list: %s", err.Error()))
		return
	}
	memberIDs := []string{}
	for _, u := range users {
		for _, g := range u.Groups {
			if g == group.Name {
				memberIDs = append(memberIDs, u.ID)
				break
			}
		}
	}

	state.ID = types.StringValue(group.ID)
	state.GroupID = types.StringValue(group.ID)
	state.UserIDs = iamStringsToSet(memberIDs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *IAMGroupMembershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan IAMGroupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.client.SetIAMGroupMembers(ctx, plan.GroupID.ValueString(), iamElementsToStrings(plan.UserIDs.Elements())); err != nil {
		resp.Diagnostics.AddError("Failed to set IAM group members", err.Error())
		return
	}
	plan.ID = types.StringValue(plan.GroupID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *IAMGroupMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state IAMGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// "Delete" = empty the member list. If the group itself is already gone
	// that's success too — note this route surfaces a missing group as
	// 400 "Group not found" (the handler maps every ValueError to 400).
	if _, err := r.client.SetIAMGroupMembers(ctx, state.GroupID.ValueString(), []string{}); err != nil && !iamGroupIsGone(err) {
		resp.Diagnostics.AddError("Failed to clear IAM group members", err.Error())
	}
}

func (r *IAMGroupMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import by group id; user_ids are filled by the follow-up Read.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_id"), req.ID)...)
}

// iamGroupIsGone reports whether err means the target group no longer exists.
// The members endpoint returns 400 "Group not found" (not 404) for a missing
// group because its handler maps all service ValueErrors to 400.
func iamGroupIsGone(err error) bool {
	if client.IsNotFound(err) {
		return true
	}
	var apiErr *client.APIError
	return errors.As(err, &apiErr) &&
		apiErr.StatusCode == 400 &&
		strings.Contains(apiErr.Detail, "Group not found")
}
