package provider

import (
	"context"
	"fmt"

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
	_ resource.Resource                = &SecurityGroupResource{}
	_ resource.ResourceWithConfigure   = &SecurityGroupResource{}
	_ resource.ResourceWithImportState = &SecurityGroupResource{}
)

func init() { registerResource(NewSecurityGroupResource) }

// NewSecurityGroupResource registers cloudops_security_group.
func NewSecurityGroupResource() resource.Resource {
	return &SecurityGroupResource{}
}

// SecurityGroupResource manages a tenant security group.
type SecurityGroupResource struct {
	client *client.Client
}

type SecurityGroupResourceModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Notes          types.String `tfsdk:"notes"`
	GroupType      types.String `tfsdk:"group_type"`
	VlanID         types.Int64  `tfsdk:"vlan_id"`
	IsDefault      types.Bool   `tfsdk:"is_default"`
	AWXInventoryID types.Int64  `tfsdk:"awx_inventory_id"`
	AWXGroupID     types.Int64  `tfsdk:"awx_group_id"`
	TenantID       types.String `tfsdk:"tenant_id"`
}

func (r *SecurityGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_group"
}

func (r *SecurityGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A security group: a named set of firewall rules that can be attached " +
			"to servers. Rules are managed with `cloudops_security_group_rule`; server membership " +
			"with `cloudops_security_group_attachment`. Rule enforcement on hosts (nftables/OVS) is " +
			"pushed best-effort after each change — the platform records the rules synchronously " +
			"but host convergence is fire-and-forget.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Security group identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Security group name. Uniqueness is not enforced by the API for non-default groups.",
				Required:            true,
			},
			"notes": schema.StringAttribute{
				MarkdownDescription: "Free-form notes. Omit rather than setting an empty string.",
				Optional:            true,
			},
			"group_type": schema.StringAttribute{
				MarkdownDescription: "Group type: `baremetal` (default; also mirrored to AWX) or " +
					"`virtual` (database only). Changing it forces replacement.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("baremetal"),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"vlan_id": schema.Int64Attribute{
				MarkdownDescription: "Server-allocated VLAN id used for OVS flow isolation.",
				Computed:            true,
			},
			"is_default": schema.BoolAttribute{
				MarkdownDescription: "True only for the tenant's auto-created default group (which cannot be created or deleted via Terraform).",
				Computed:            true,
			},
			"awx_inventory_id": schema.Int64Attribute{
				MarkdownDescription: "Best-effort AWX inventory mirror id (baremetal groups only; may be null).",
				Computed:            true,
			},
			"awx_group_id": schema.Int64Attribute{
				MarkdownDescription: "Best-effort AWX group mirror id (baremetal groups only; may be null).",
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

func (r *SecurityGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SecurityGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SecurityGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateSecurityGroup(ctx, client.SecurityGroupCreate{
		Name:      plan.Name.ValueString(),
		Notes:     secfwOptionalString(plan.Notes),
		GroupType: plan.GroupType.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create security group", err.Error())
		return
	}
	setSecurityGroupState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SecurityGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sg, err := r.client.GetSecurityGroup(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read security group", err.Error())
		return
	}
	setSecurityGroupState(&state, sg)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SecurityGroupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SecurityGroupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateSecurityGroup(ctx, plan.ID.ValueString(), client.SecurityGroupUpdate{
		Name:  plan.Name.ValueString(),
		Notes: secfwClearableString(plan.Notes),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update security group", err.Error())
		return
	}
	setSecurityGroupState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SecurityGroupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSecurityGroup(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete security group", err.Error())
	}
}

func (r *SecurityGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setSecurityGroupState(m *SecurityGroupResourceModel, sg *client.SecurityGroup) {
	m.ID = types.StringValue(sg.ID)
	m.Name = types.StringValue(sg.Name)
	m.Notes = secfwStringPtrOrNull(sg.Notes)
	m.GroupType = types.StringValue(sg.GroupType)
	m.VlanID = int64OrNull(sg.VlanID)
	m.IsDefault = types.BoolValue(sg.IsDefault)
	m.AWXInventoryID = int64OrNull(sg.AWXInventoryID)
	m.AWXGroupID = int64OrNull(sg.AWXGroupID)
	m.TenantID = types.StringValue(sg.TenantID)
}
