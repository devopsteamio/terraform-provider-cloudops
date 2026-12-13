package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &LBRuleResource{}
	_ resource.ResourceWithConfigure   = &LBRuleResource{}
	_ resource.ResourceWithImportState = &LBRuleResource{}
)

func init() { registerResource(NewLBRuleResource) }

// NewLBRuleResource registers cloudops_lb_rule.
func NewLBRuleResource() resource.Resource {
	return &LBRuleResource{}
}

// LBRuleResource manages an ACL routing rule on a listener.
type LBRuleResource struct {
	client *client.Client
}

type LBRuleResourceModel struct {
	ID             types.String `tfsdk:"id"`
	LBID           types.String `tfsdk:"lb_id"`
	ListenerID     types.String `tfsdk:"listener_id"`
	Name           types.String `tfsdk:"name"`
	Priority       types.Int64  `tfsdk:"priority"`
	ConditionType  types.String `tfsdk:"condition_type"`
	ConditionValue types.String `tfsdk:"condition_value"`
	TargetPoolID   types.String `tfsdk:"target_pool_id"`
}

func (r *LBRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_lb_rule"
}

func (r *LBRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An ACL routing rule on a `cloudops_lb_listener`: requests matching " +
			"the condition are sent to `target_pool_id` instead of the listener's default pool. " +
			"Rules are evaluated by ascending `priority`, which must be unique per listener. " +
			"Changes are staged in the platform database until the next config apply. Deleting " +
			"the target pool or the listener cascades onto the rule.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Rule identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"lb_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the load balancer that owns the listener. Changing " +
					"it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"listener_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the parent listener. Changing it forces replacement.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Rule name (rendered into the HAProxy ACL name).",
				Required:            true,
			},
			"priority": schema.Int64Attribute{
				MarkdownDescription: "Evaluation priority (1-10000, ascending, unique per listener).",
				Required:            true,
			},
			"condition_type": schema.StringAttribute{
				MarkdownDescription: "`path_prefix`, `path_exact`, `header`, or `host`.",
				Required:            true,
			},
			"condition_value": schema.StringAttribute{
				MarkdownDescription: "Match value (1-500 chars, no control characters). For " +
					"`header`, use the form `Header-Name: value`.",
				Required: true,
			},
			"target_pool_id": schema.StringAttribute{
				MarkdownDescription: "UUID of the backend pool that receives matching traffic.",
				Required:            true,
			},
		},
	}
}

func (r *LBRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = lbClientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *LBRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LBRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.AddLBRule(ctx, plan.LBID.ValueString(), plan.ListenerID.ValueString(),
		client.LBRuleCreate{
			Name:           plan.Name.ValueString(),
			Priority:       int(plan.Priority.ValueInt64()),
			ConditionType:  plan.ConditionType.ValueString(),
			ConditionValue: plan.ConditionValue.ValueString(),
			TargetPoolID:   plan.TargetPoolID.ValueString(),
		})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create load balancer rule",
			lbRuleErrorDetail(err, plan.Priority.ValueInt64()))
		return
	}
	lbSetRuleState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LBRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lb, err := r.client.GetLoadBalancer(ctx, state.LBID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read parent load balancer", err.Error())
		return
	}
	listener := lbFindListener(lb, state.ListenerID.ValueString())
	if listener == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	var rule *client.LBRule
	for i := range listener.Rules {
		if listener.Rules[i].ID == state.ID.ValueString() {
			rule = &listener.Rules[i]
			break
		}
	}
	if rule == nil {
		// Also covers cascade deletion via the target pool or listener.
		resp.State.RemoveResource(ctx)
		return
	}
	lbSetRuleState(&state, rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *LBRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LBRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.UpdateLBRule(ctx, plan.LBID.ValueString(), plan.ListenerID.ValueString(),
		plan.ID.ValueString(), client.LBRuleUpdate{
			Name:           lbStrPtr(plan.Name),
			Priority:       lbIntPtr(plan.Priority),
			ConditionType:  lbStrPtr(plan.ConditionType),
			ConditionValue: lbStrPtr(plan.ConditionValue),
			TargetPoolID:   lbStrPtr(plan.TargetPoolID),
		})
	if err != nil {
		resp.Diagnostics.AddError("Failed to update load balancer rule",
			lbRuleErrorDetail(err, plan.Priority.ValueInt64()))
		return
	}
	lbSetRuleState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *LBRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LBRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteLBRule(ctx, state.LBID.ValueString(), state.ListenerID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsLBChildGone(err) {
		resp.Diagnostics.AddError("Failed to delete load balancer rule", err.Error())
	}
}

func (r *LBRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, err := lbSplitImportID(req.ID, "<lb_id>:<listener_id>:<rule_id>", 3)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("lb_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("listener_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[2])...)
}

// lbRuleErrorDetail translates the backend's unhandled 500 on a
// (listener_id, priority) unique-constraint collision into an actionable
// message — the API has no clean 400/409 for this case.
func lbRuleErrorDetail(err error, priority int64) string {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusInternalServerError {
		return fmt.Sprintf("%s\n\nA 500 from the rules endpoint almost always means priority %d "+
			"is already used by another rule on this listener — priorities must be unique per "+
			"listener (uq_lb_rules_listener_priority). Pick a different priority between 1 and 10000.",
			err.Error(), priority)
	}
	return err.Error()
}

func lbSetRuleState(m *LBRuleResourceModel, rule *client.LBRule) {
	m.ID = types.StringValue(rule.ID)
	m.ListenerID = types.StringValue(rule.ListenerID)
	m.Name = types.StringValue(rule.Name)
	m.Priority = types.Int64Value(int64(rule.Priority))
	m.ConditionType = types.StringValue(rule.ConditionType)
	m.ConditionValue = types.StringValue(rule.ConditionValue)
	m.TargetPoolID = types.StringValue(rule.TargetPoolID)
}
