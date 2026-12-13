package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &FirewallPolicyRuleResource{}
	_ resource.ResourceWithConfigure   = &FirewallPolicyRuleResource{}
	_ resource.ResourceWithImportState = &FirewallPolicyRuleResource{}
)

func init() { registerResource(NewFirewallPolicyRuleResource) }

// NewFirewallPolicyRuleResource registers cloudops_firewall_policy_rule.
func NewFirewallPolicyRuleResource() resource.Resource {
	return &FirewallPolicyRuleResource{}
}

// FirewallPolicyRuleResource manages one rule inside a host firewall policy.
type FirewallPolicyRuleResource struct {
	client *client.Client
}

type FirewallPolicyRuleResourceModel struct {
	ID          types.String `tfsdk:"id"`
	RuleID      types.String `tfsdk:"rule_id"`
	PolicyID    types.String `tfsdk:"policy_id"`
	Direction   types.String `tfsdk:"direction"`
	Protocol    types.String `tfsdk:"protocol"`
	PortRange   types.String `tfsdk:"port_range"`
	Source      types.String `tfsdk:"source"`
	Destination types.String `tfsdk:"destination"`
	Action      types.String `tfsdk:"action"`
	Position    types.Int64  `tfsdk:"position"`
	Description types.String `tfsdk:"description"`
}

func (r *FirewallPolicyRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_firewall_policy_rule"
}

func (r *FirewallPolicyRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A host firewall rule inside a firewall policy. After every change " +
			"the platform pushes the whole policy to all assigned servers best-effort (skipped " +
			"silently when the automation backend is unavailable) — the API reports success for " +
			"the database write, not for host convergence. Rules are applied top-down by `position`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite identifier `policy_id:rule_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"rule_id": schema.StringAttribute{
				MarkdownDescription: "Rule UUID assigned by the platform.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"policy_id": schema.StringAttribute{
				MarkdownDescription: "Parent firewall policy id. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"direction": schema.StringAttribute{
				MarkdownDescription: "Traffic direction: `inbound` or `outbound`.",
				Required:            true,
			},
			"protocol": schema.StringAttribute{
				MarkdownDescription: "Protocol: `tcp`, `udp`, `icmp`, or `any`.",
				Required:            true,
			},
			"port_range": schema.StringAttribute{
				MarkdownDescription: "Port or range, e.g. `80` or `8000-9000`. Omit for all ports " +
					"(do not set an empty string).",
				Optional: true,
			},
			"source": schema.StringAttribute{
				MarkdownDescription: "Source CIDR, IP, or `any`. Defaults to `0.0.0.0/0`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("0.0.0.0/0"),
			},
			"destination": schema.StringAttribute{
				MarkdownDescription: "Destination CIDR, IP, or `any`. Defaults to `0.0.0.0/0`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("0.0.0.0/0"),
			},
			"action": schema.StringAttribute{
				MarkdownDescription: "Rule action: `allow` (default) or `deny`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("allow"),
			},
			"position": schema.Int64Attribute{
				MarkdownDescription: "Evaluation position (default 0); rules are applied top-down.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(0),
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Rule description (no quotes, backslashes, or newlines; max 256 chars).",
				Optional:            true,
			},
		},
	}
}

func (r *FirewallPolicyRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *FirewallPolicyRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan FirewallPolicyRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	policyID := plan.PolicyID.ValueString()
	created, err := r.client.CreateFirewallPolicyRule(ctx, policyID, client.FirewallPolicyRuleCreate{
		Direction:   plan.Direction.ValueString(),
		Protocol:    plan.Protocol.ValueString(),
		PortRange:   secfwOptionalString(plan.PortRange),
		Source:      plan.Source.ValueString(),
		Destination: plan.Destination.ValueString(),
		Action:      plan.Action.ValueString(),
		Position:    int(plan.Position.ValueInt64()),
		Description: secfwOptionalString(plan.Description),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create firewall policy rule", err.Error())
		return
	}
	setFirewallPolicyRuleState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallPolicyRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state FirewallPolicyRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(state.ID.ValueString(), 2, "policy_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid firewall policy rule id", err.Error())
		return
	}
	policyID, ruleID := parts[0], parts[1]

	// There is no single-rule GET endpoint; read via the parent's rule list.
	rules, err := r.client.ListFirewallPolicyRules(ctx, policyID)
	if err != nil {
		if client.IsNotFound(err) { // parent policy is gone
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read firewall policy rules", err.Error())
		return
	}
	for i := range rules {
		if rules[i].ID == ruleID {
			setFirewallPolicyRuleState(&state, &rules[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // rule vanished
}

func (r *FirewallPolicyRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan FirewallPolicyRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(plan.ID.ValueString(), 2, "policy_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid firewall policy rule id", err.Error())
		return
	}
	updated, err := r.client.UpdateFirewallPolicyRule(ctx, parts[0], parts[1], client.FirewallPolicyRuleUpdate{
		Direction:   plan.Direction.ValueString(),
		Protocol:    plan.Protocol.ValueString(),
		PortRange:   secfwClearableString(plan.PortRange),
		Source:      plan.Source.ValueString(),
		Destination: plan.Destination.ValueString(),
		Action:      plan.Action.ValueString(),
		Position:    int(plan.Position.ValueInt64()),
		Description: secfwClearableString(plan.Description),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update firewall policy rule", err.Error())
		return
	}
	setFirewallPolicyRuleState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *FirewallPolicyRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state FirewallPolicyRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	parts, err := secfwSplitID(state.ID.ValueString(), 2, "policy_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid firewall policy rule id", err.Error())
		return
	}
	if err := r.client.DeleteFirewallPolicyRule(ctx, parts[0], parts[1]); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete firewall policy rule", err.Error())
	}
}

// ImportState accepts "policy_id:rule_id".
func (r *FirewallPolicyRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := secfwSplitID(req.ID, 2, "policy_id:rule_id"); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setFirewallPolicyRuleState(m *FirewallPolicyRuleResourceModel, rule *client.FirewallPolicyRule) {
	m.ID = types.StringValue(rule.PolicyID + ":" + rule.ID)
	m.RuleID = types.StringValue(rule.ID)
	m.PolicyID = types.StringValue(rule.PolicyID)
	m.Direction = types.StringValue(rule.Direction)
	m.Protocol = types.StringValue(rule.Protocol)
	m.PortRange = secfwStringPtrOrNull(rule.PortRange)
	m.Source = types.StringValue(rule.Source)
	m.Destination = types.StringValue(rule.Destination)
	m.Action = types.StringValue(rule.Action)
	m.Position = types.Int64Value(int64(rule.Position))
	m.Description = secfwStringPtrOrNull(rule.Description)
}
