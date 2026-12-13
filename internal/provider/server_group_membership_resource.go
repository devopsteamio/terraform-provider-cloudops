package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	_ resource.Resource                = &ServerGroupMembershipResource{}
	_ resource.ResourceWithConfigure   = &ServerGroupMembershipResource{}
	_ resource.ResourceWithImportState = &ServerGroupMembershipResource{}
)

func init() { registerResource(NewServerGroupMembershipResource) }

// NewServerGroupMembershipResource registers cloudops_server_group_membership.
func NewServerGroupMembershipResource() resource.Resource {
	return &ServerGroupMembershipResource{}
}

// ServerGroupMembershipResource manages one server's membership in one group.
type ServerGroupMembershipResource struct {
	client *client.Client
}

type ServerGroupMembershipResourceModel struct {
	ID       types.String `tfsdk:"id"`
	GroupID  types.String `tfsdk:"group_id"`
	ServerID types.String `tfsdk:"server_id"`
}

func (r *ServerGroupMembershipResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_group_membership"
}

func (r *ServerGroupMembershipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Attaches one server to one server group (a pure junction — one resource " +
			"per pair). The API has no idempotent upsert: adding a server that is already a member " +
			"fails, so don't mix this resource with the create-time `group_ids` list on " +
			"`cloudops_server` for the same group.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Synthetic identifier `<group_id>:<server_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"group_id": schema.StringAttribute{
				MarkdownDescription: "Server group ID. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Server ID. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *ServerGroupMembershipResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ServerGroupMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ServerGroupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	gid, sid := plan.GroupID.ValueString(), plan.ServerID.ValueString()
	if err := r.client.AddServerToGroup(ctx, gid, sid); err != nil {
		resp.Diagnostics.AddError("Failed to add server to group", err.Error())
		return
	}
	plan.ID = types.StringValue(gid + ":" + sid)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *ServerGroupMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ServerGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// No single-membership endpoint — read the group detail and look for the
	// server in its members list.
	group, err := r.client.GetServerGroup(ctx, state.GroupID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read server group membership", err.Error())
		return
	}
	for _, s := range group.Servers {
		if s.ID == state.ServerID.ValueString() {
			state.ID = types.StringValue(group.ID + ":" + s.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *ServerGroupMembershipResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Both attributes force replacement; a pure junction has nothing to update.
	resp.Diagnostics.AddError("Update not supported",
		"cloudops_server_group_membership has no updatable attributes (provider bug if reached).")
}

func (r *ServerGroupMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ServerGroupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.RemoveServerFromGroup(ctx, state.GroupID.ValueString(), state.ServerID.ValueString())
	if err == nil || client.IsNotFound(err) {
		return
	}
	// The membership routes map "gone" conditions to 400 ValueErrors — treat
	// those as already-deleted rather than failing the destroy.
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest {
		d := strings.ToLower(apiErr.Detail)
		if strings.Contains(d, "not in this group") || strings.Contains(d, "not found") {
			return
		}
	}
	resp.Diagnostics.AddError("Failed to remove server from group", err.Error())
}

func (r *ServerGroupMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ":")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected \"<group_id>:<server_id>\", got %q", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("server_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
