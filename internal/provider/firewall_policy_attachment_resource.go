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
	_ resource.Resource                = &FirewallPolicyAttachmentResource{}
	_ resource.ResourceWithConfigure   = &FirewallPolicyAttachmentResource{}
	_ resource.ResourceWithImportState = &FirewallPolicyAttachmentResource{}
)

func init() { registerResource(NewFirewallPolicyAttachmentResource) }

// NewFirewallPolicyAttachmentResource registers cloudops_firewall_policy_attachment.
func NewFirewallPolicyAttachmentResource() resource.Resource {
	return &FirewallPolicyAttachmentResource{}
}

// FirewallPolicyAttachmentResource assigns a host firewall policy to a server.
type FirewallPolicyAttachmentResource struct {
	client *client.Client
}

type FirewallPolicyAttachmentResourceModel struct {
	ID       types.String `tfsdk:"id"`
	ServerID types.String `tfsdk:"server_id"`
	PolicyID types.String `tfsdk:"policy_id"`
}

func (r *FirewallPolicyAttachmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_firewall_policy_attachment"
}

func (r *FirewallPolicyAttachmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Assigns a host firewall policy to a server. Assigning marks the " +
			"server's firewall `managed` (with consent recorded); removing its last policy flips " +
			"it back to `unmanaged`. The rule push to the host is best-effort — failures are " +
			"logged by the platform, not surfaced here. The server must be at management level " +
			"`managed`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite identifier `server_id:policy_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Server id (must be management level `managed`). Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"policy_id": schema.StringAttribute{
				MarkdownDescription: "Firewall policy id. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *FirewallPolicyAttachmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *FirewallPolicyAttachmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan FirewallPolicyAttachmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	serverID := plan.ServerID.ValueString()
	policyID := plan.PolicyID.ValueString()
	if _, err := r.client.AssignFirewallPolicy(ctx, serverID, policyID); err != nil {
		resp.Diagnostics.AddError("Failed to assign firewall policy", err.Error())
		return
	}
	plan.ID = types.StringValue(serverID + ":" + policyID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallPolicyAttachmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state FirewallPolicyAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(state.ID.ValueString(), 2, "server_id:policy_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid firewall policy attachment id", err.Error())
		return
	}
	serverID, policyID := parts[0], parts[1]

	// The API returns JSON null (not 404) when the server has no firewall record.
	sf, err := r.client.GetServerFirewall(ctx, serverID)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read server firewall state", err.Error())
		return
	}
	if sf == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	for _, p := range sf.Policies {
		if p.ID == policyID {
			state.ServerID = types.StringValue(serverID)
			state.PolicyID = types.StringValue(policyID)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // assignment vanished
}

// Update is never called: both attributes force replacement.
func (r *FirewallPolicyAttachmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan FirewallPolicyAttachmentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallPolicyAttachmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state FirewallPolicyAttachmentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	parts, err := secfwSplitID(state.ID.ValueString(), 2, "server_id:policy_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid firewall policy attachment id", err.Error())
		return
	}
	if _, err := r.client.UnassignFirewallPolicy(ctx, parts[0], parts[1]); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to unassign firewall policy", err.Error())
	}
}

// ImportState accepts "server_id:policy_id".
func (r *FirewallPolicyAttachmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := secfwSplitID(req.ID, 2, "server_id:policy_id"); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
