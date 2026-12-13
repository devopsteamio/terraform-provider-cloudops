package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &NetworkResource{}
	_ resource.ResourceWithConfigure   = &NetworkResource{}
	_ resource.ResourceWithImportState = &NetworkResource{}
)

func init() { registerResource(NewNetworkResource) }

// NewNetworkResource registers cloudops_network.
func NewNetworkResource() resource.Resource {
	return &NetworkResource{}
}

// NetworkResource manages a tenant network definition.
type NetworkResource struct {
	client *client.Client
}

type NetworkResourceModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Cidr            types.String `tfsdk:"cidr"`
	Gateway         types.String `tfsdk:"gateway"`
	DNSServers      types.String `tfsdk:"dns_servers"`
	BridgeName      types.String `tfsdk:"bridge_name"`
	NetworkType     types.String `tfsdk:"network_type"`
	ParentNetworkID types.String `tfsdk:"parent_network_id"`
	Notes           types.String `tfsdk:"notes"`
	AvailableIPs    types.Int64  `tfsdk:"available_ips"`
	UsedIPs         types.Int64  `tfsdk:"used_ips"`
	TenantID        types.String `tfsdk:"tenant_id"`
}

func (r *NetworkResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network"
}

func (r *NetworkResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A tenant network definition (bridge or Nebula overlay supernet). " +
			"Creation is database-only; bridges are materialized on hosts at VM provision time. " +
			"A network cannot be deleted while servers are still assigned to it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Network identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Network name (uniqueness is not enforced by the API).",
				Required:            true,
			},
			"cidr": schema.StringAttribute{
				MarkdownDescription: "Network CIDR. Must be the canonical network address " +
					"(e.g. `10.0.0.0/24`, not `10.0.0.5/24` — the API normalizes host bits and " +
					"Terraform would report an inconsistent result). Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"gateway": schema.StringAttribute{
				MarkdownDescription: "Gateway IP; must be inside `cidr`. Removing a configured " +
					"gateway forces replacement (the API cannot unset it in place). Must not be " +
					"`\"\"` — omit the attribute instead.",
				Optional:      true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{secfwReplaceIfCleared()},
			},
			"dns_servers": schema.StringAttribute{
				MarkdownDescription: "Comma-separated DNS server IPs without spaces (e.g. " +
					"`1.1.1.1,8.8.8.8` — the API strips whitespace, so a spaced value would be " +
					"reported as inconsistent). Removing it forces replacement. Must not be " +
					"`\"\"` — omit the attribute instead (the API coerces `\"\"` to null and " +
					"the apply would fail as inconsistent).",
				Optional:      true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{secfwReplaceIfCleared()},
			},
			"bridge_name": schema.StringAttribute{
				MarkdownDescription: "Host bridge interface (default `virbr0`). Custom bridges must " +
					"already exist on hosts — validated only at VM provision time.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("virbr0"),
			},
			"network_type": schema.StringAttribute{
				MarkdownDescription: "Network type: `bridge` (default) or `nebula` (per-tenant " +
					"overlay supernet). Changing it forces replacement.",
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("bridge"),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"parent_network_id": schema.StringAttribute{
				MarkdownDescription: "Optional parent network id. Changing it forces replacement.",
				Optional:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"notes": schema.StringAttribute{
				MarkdownDescription: "Free-form notes. Omit rather than setting an empty string.",
				Optional:            true,
			},
			"available_ips": schema.Int64Attribute{
				MarkdownDescription: "Usable addresses remaining (computed per read; volatile).",
				Computed:            true,
			},
			"used_ips": schema.Int64Attribute{
				MarkdownDescription: "Addresses currently allocated (computed per read; volatile).",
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

func (r *NetworkResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *NetworkResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan NetworkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateNetwork(ctx, client.NetworkCreate{
		Name:            plan.Name.ValueString(),
		Cidr:            plan.Cidr.ValueString(),
		Gateway:         secfwOptionalString(plan.Gateway),
		DNSServers:      secfwOptionalString(plan.DNSServers),
		BridgeName:      plan.BridgeName.ValueString(),
		NetworkType:     plan.NetworkType.ValueString(),
		ParentNetworkID: secfwOptionalString(plan.ParentNetworkID),
		Notes:           secfwOptionalString(plan.Notes),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create network", err.Error())
		return
	}
	setNetworkState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NetworkResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NetworkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	net, err := r.client.GetNetwork(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read network", err.Error())
		return
	}
	setNetworkState(&state, net)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *NetworkResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan NetworkResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateNetwork(ctx, plan.ID.ValueString(), client.NetworkUpdate{
		Name:       plan.Name.ValueString(),
		Gateway:    secfwOptionalString(plan.Gateway),
		DNSServers: secfwOptionalString(plan.DNSServers),
		BridgeName: plan.BridgeName.ValueString(),
		Notes:      secfwClearableString(plan.Notes),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update network", err.Error())
		return
	}
	setNetworkState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NetworkResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NetworkResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteNetwork(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete network",
			err.Error()+" (networks cannot be deleted while servers are still assigned)")
	}
}

func (r *NetworkResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setNetworkState(m *NetworkResourceModel, n *client.Network) {
	m.ID = types.StringValue(n.ID)
	m.Name = types.StringValue(n.Name)
	m.Cidr = types.StringValue(n.Cidr)
	m.Gateway = secfwStringPtrOrNull(n.Gateway)
	m.DNSServers = secfwStringPtrOrNull(n.DNSServers)
	m.BridgeName = types.StringValue(n.BridgeName)
	m.NetworkType = types.StringValue(n.NetworkType)
	m.ParentNetworkID = secfwStringPtrOrNull(n.ParentNetworkID)
	m.Notes = secfwStringPtrOrNull(n.Notes)
	m.AvailableIPs = types.Int64Value(int64(n.AvailableIPs))
	m.UsedIPs = types.Int64Value(int64(n.UsedIPs))
	m.TenantID = types.StringValue(n.TenantID)
}
