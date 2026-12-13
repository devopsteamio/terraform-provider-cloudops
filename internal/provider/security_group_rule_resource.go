package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &SecurityGroupRuleResource{}
	_ resource.ResourceWithConfigure   = &SecurityGroupRuleResource{}
	_ resource.ResourceWithImportState = &SecurityGroupRuleResource{}
)

func init() { registerResource(NewSecurityGroupRuleResource) }

// NewSecurityGroupRuleResource registers cloudops_security_group_rule.
func NewSecurityGroupRuleResource() resource.Resource {
	return &SecurityGroupRuleResource{}
}

// SecurityGroupRuleResource manages one firewall rule inside a security group.
type SecurityGroupRuleResource struct {
	client *client.Client
}

type SecurityGroupRuleResourceModel struct {
	ID              types.String `tfsdk:"id"`
	RuleID          types.String `tfsdk:"rule_id"`
	SecurityGroupID types.String `tfsdk:"security_group_id"`
	Direction       types.String `tfsdk:"direction"`
	Protocol        types.String `tfsdk:"protocol"`
	PortRange       types.String `tfsdk:"port_range"`
	Source          types.String `tfsdk:"source"`
	Destination     types.String `tfsdk:"destination"`
	Action          types.String `tfsdk:"action"`
	Position        types.Int64  `tfsdk:"position"`
	Description     types.String `tfsdk:"description"`
}

func (r *SecurityGroupRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_group_rule"
}

func (r *SecurityGroupRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A firewall rule inside a security group. After every change the " +
			"platform re-pushes the compiled ruleset to all host backends best-effort — the API " +
			"reports success for the database write, not for host convergence. Inter-VM traffic " +
			"is evaluated AWS-style with two gates: the source's outbound rules AND the " +
			"destination's inbound rules must both allow it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Composite identifier `security_group_id:rule_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"rule_id": schema.StringAttribute{
				MarkdownDescription: "Rule UUID assigned by the platform.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"security_group_id": schema.StringAttribute{
				MarkdownDescription: "Parent security group id. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"direction": schema.StringAttribute{
				MarkdownDescription: "Traffic direction: `inbound` or `outbound`.",
				Required:            true,
				// Validate at plan time: the API's enum rejects anything else at
				// apply, and `ingress`/`egress` are the natural wrong guess.
				Validators: []validator.String{stringvalidator.OneOf("inbound", "outbound")},
			},
			"protocol": schema.StringAttribute{
				MarkdownDescription: "Protocol: `tcp`, `udp`, `icmp`, or `any`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf("tcp", "udp", "icmp", "any")},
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
				Validators:          []validator.String{stringvalidator.OneOf("allow", "deny")},
			},
			"position": schema.Int64Attribute{
				MarkdownDescription: "Evaluation position (default 0). Order matters — deny-before-allow " +
					"precedence is honored in the compiled nftables/OVS output.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(0),
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Rule description (no quotes, backslashes, or newlines; max 256 chars).",
				Optional:            true,
			},
		},
	}
}

func (r *SecurityGroupRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SecurityGroupRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SecurityGroupRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sgID := plan.SecurityGroupID.ValueString()
	created, err := r.client.CreateSecurityGroupRule(ctx, sgID, client.SecurityGroupRuleCreate{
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
		resp.Diagnostics.AddError("Failed to create security group rule", err.Error())
		return
	}
	setSecurityGroupRuleState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SecurityGroupRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(state.ID.ValueString(), 2, "security_group_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid security group rule id", err.Error())
		return
	}
	sgID, ruleID := parts[0], parts[1]

	// There is no single-rule GET endpoint; read via the parent's rule list.
	rules, err := r.client.ListSecurityGroupRules(ctx, sgID)
	if err != nil {
		if client.IsNotFound(err) { // parent group is gone
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read security group rules", err.Error())
		return
	}
	for i := range rules {
		if rules[i].ID == ruleID {
			setSecurityGroupRuleState(&state, &rules[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // rule vanished
}

func (r *SecurityGroupRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SecurityGroupRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	parts, err := secfwSplitID(plan.ID.ValueString(), 2, "security_group_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid security group rule id", err.Error())
		return
	}
	updated, err := r.client.UpdateSecurityGroupRule(ctx, parts[0], parts[1], client.SecurityGroupRuleUpdate{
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
		resp.Diagnostics.AddError("Failed to update security group rule", err.Error())
		return
	}
	setSecurityGroupRuleState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecurityGroupRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SecurityGroupRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	parts, err := secfwSplitID(state.ID.ValueString(), 2, "security_group_id:rule_id")
	if err != nil {
		resp.Diagnostics.AddError("Invalid security group rule id", err.Error())
		return
	}
	if err := r.client.DeleteSecurityGroupRule(ctx, parts[0], parts[1]); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete security group rule", err.Error())
	}
}

// ImportState accepts "security_group_id:rule_id".
func (r *SecurityGroupRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := secfwSplitID(req.ID, 2, "security_group_id:rule_id"); err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setSecurityGroupRuleState(m *SecurityGroupRuleResourceModel, rule *client.SecurityGroupRule) {
	m.ID = types.StringValue(rule.SecurityGroupID + ":" + rule.ID)
	m.RuleID = types.StringValue(rule.ID)
	m.SecurityGroupID = types.StringValue(rule.SecurityGroupID)
	m.Direction = types.StringValue(rule.Direction)
	m.Protocol = types.StringValue(rule.Protocol)
	m.PortRange = secfwStringPtrOrNull(rule.PortRange)
	m.Source = types.StringValue(rule.Source)
	m.Destination = types.StringValue(rule.Destination)
	m.Action = types.StringValue(rule.Action)
	m.Position = types.Int64Value(int64(rule.Position))
	m.Description = secfwStringPtrOrNull(rule.Description)
}
