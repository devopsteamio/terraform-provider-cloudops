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
	_ resource.Resource                = &SecurityGroupAttachmentResource{}
	_ resource.ResourceWithConfigure   = &SecurityGroupAttachmentResource{}
	_ resource.ResourceWithImportState = &SecurityGroupAttachmentResource{}
)

func init() { registerResource(NewSecurityGroupAttachmentResource) }

// NewSecurityGroupAttachmentResource registers cloudops_security_group_attachment.
func NewSecurityGroupAttachmentResource() resource.Resource {
	return &SecurityGroupAttachmentResource{}
}

// SecurityGroupAttachmentResource manages a server's membership in a security group.
type SecurityGroupAttachmentResource struct {
	client *client.Client
}

type SecurityGroupAttachmentResourceModel struct {
	ID              types.String `tfsdk:"id"`
	SecurityGroupID types.String `tfsdk:"security_group_id"`
	ServerID        types.String `tfsdk:"server_id"`
}

func (r *SecurityGroupAttachmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_group_attachment"
}

func (r *SecurityGroupAttachmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Attaches a server to a security group. The server must be at " +
			"management level `managed`. The API refuses to remove a server's LAST security " +
			"group (a server in zero groups would be deny-all), so when swapping a server's " +
			"only group use `create_before_destroy` or keep it in the tenant default group. " +
			"Rule enforcement on the host is pushed best-effort after attach/detach.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite identifier `security_group_id:server_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"security_group_id": schema.StringAttribute{
				MarkdownDescription: "Security group id. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Server id (must be management level `managed`). Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *SecurityGroupAttachmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SecurityGroupAttachmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SecurityGroupAttachmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sgID := plan.SecurityGroupID.ValueString()
	serverID := plan.ServerID.ValueString()
	warning, err := r.client.AssignServerToSecurityGroup(ctx, sgID, serverID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to attach server to security group", err.Error())
		return
	}
	if warning != "" {
		// Membership recorded but not enforced (host has no firewall backend).
		resp.Diagnostics.AddWarning("Security group attachment not enforced", warning)
	}
	plan.ID = types.StringValue(sgID + ":" + serverID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupAttachmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SecurityGroupAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(state.ID.ValueString(), 2, "security_group_id:server_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid security group attachment id", err.Error())
		return
	}
	sgID, serverID := parts[0], parts[1]

	// No surrogate junction id is exposed; read via the group's member list.
	servers, err := r.client.ListSecurityGroupServers(ctx, sgID)
	if err != nil {
		if client.IsNotFound(err) { // group is gone
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read security group members", err.Error())
		return
	}
	for _, s := range servers {
		if s.ID == serverID {
			state.SecurityGroupID = types.StringValue(sgID)
			state.ServerID = types.StringValue(serverID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // membership vanished
}

// Update is never called: both attributes force replacement.
func (r *SecurityGroupAttachmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SecurityGroupAttachmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupAttachmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SecurityGroupAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	parts, err := secfwSplitID(state.ID.ValueString(), 2, "security_group_id:server_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid security group attachment id", err.Error())
		return
	}
	if err := r.client.RemoveServerFromSecurityGroup(ctx, parts[0], parts[1]); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to detach server from security group",
			err.Error()+" (the platform refuses to remove a server's last security group — "+
				"attach the replacement group before detaching this one, e.g. with create_before_destroy)")
	}
}

// ImportState accepts "security_group_id:server_id".
func (r *SecurityGroupAttachmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := secfwSplitID(req.ID, 2, "security_group_id:server_id"); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
