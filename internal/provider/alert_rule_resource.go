package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &AlertRuleResource{}
	_ resource.ResourceWithConfigure   = &AlertRuleResource{}
	_ resource.ResourceWithImportState = &AlertRuleResource{}
)

func init() { registerResource(NewAlertRuleResource) }

// NewAlertRuleResource registers cloudops_alert_rule.
func NewAlertRuleResource() resource.Resource {
	return &AlertRuleResource{}
}

// AlertRuleResource manages a monitoring alert rule.
type AlertRuleResource struct {
	client *client.Client
}

type AlertRuleResourceModel struct {
	ID            types.String  `tfsdk:"id"`
	Name          types.String  `tfsdk:"name"`
	AlertType     types.String  `tfsdk:"alert_type"`
	Threshold     types.Float64 `tfsdk:"threshold"`
	WebhookURL    types.String  `tfsdk:"webhook_url"`
	WebhookSecret types.String  `tfsdk:"webhook_secret"`
	Email         types.String  `tfsdk:"email"`
	Description   types.String  `tfsdk:"description"`
	ServerID      types.String  `tfsdk:"server_id"`
	Enabled       types.Bool    `tfsdk:"enabled"`
	ServerName    types.String  `tfsdk:"server_name"`
	CreatedAt     types.String  `tfsdk:"created_at"`
	UpdatedAt     types.String  `tfsdk:"updated_at"`
}

// monitoringReplaceIfCleared forces replacement when an optional field is
// removed from config after having a value. The alerts API applies only
// non-null fields on update (exclude_unset + skip-None), so a value can never
// be cleared back to null in place — only delete+recreate can un-set it.
func monitoringReplaceIfCleared() planmodifier.String {
	const why = "The alerts API cannot clear this field via update (null values are " +
		"skipped), so removing it after it was set requires replacing the rule."
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.ConfigValue.IsNull() && !req.StateValue.IsNull() {
				resp.RequiresReplace = true
			}
		},
		why, why,
	)
}

func (r *AlertRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_rule"
}

func (r *AlertRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A monitoring alert rule. Metric rules (`cpu_usage`, `memory_usage`, " +
			"`disk_usage`, `load_average`) are evaluated by the tenant's Prometheus; all other " +
			"types are evaluated by a backend loop. Triggered alerts surface as in-app " +
			"notifications, and are also delivered to the rule's `webhook_url` and `email` " +
			"when set: once when the condition starts and once when it resolves. Conditions " +
			"already firing when a target is set or changed are recorded silently, not sent.\n\n" +
			"~> Rules are always created enabled. When `enabled = false` is configured, the " +
			"provider creates the rule and immediately disables it with a second call — there is " +
			"a brief window where the rule is live.\n\n" +
			"~> The API cannot clear `webhook_url`, `email`, `description`, or `server_id` once " +
			"set — removing any of them from config replaces the rule.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Alert rule identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Human-readable rule name (max 255 characters).",
				Required:            true,
			},
			"alert_type": schema.StringAttribute{
				MarkdownDescription: "What the rule watches. One of `server_down`, `disk_usage`, " +
					"`cpu_usage`, `memory_usage`, `load_average`, `validation_failed`, " +
					"`config_drift`, `hardware_change`, `service_stopped`, `security_updates`, " +
					"`firewall_unmanaged`. Changing it replaces the rule (switching between " +
					"Prometheus-evaluated and app-evaluated types in place would leave stale " +
					"Alertmanager state).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"threshold": schema.Float64Attribute{
				MarkdownDescription: "Trigger threshold. Percent for `cpu_usage`/`memory_usage`/" +
					"`disk_usage`, absolute value for `load_average`, pending-update count for " +
					"`security_updates`; ignored by the other types. Defaults to `90`. " +
					"Fractional values are allowed (e.g. a `load_average` of `0.5`).",
				Optional: true,
				Computed: true,
			},
			"webhook_url": schema.StringAttribute{
				MarkdownDescription: "HTTPS URL that receives a signed JSON POST when the alert " +
					"fires and when it resolves. The host must resolve to a public address " +
					"(loopback, private, link-local, CGNAT and similar ranges are refused with a " +
					"422) and redirects are not followed. Verify `X-CloudOps-Signature` with " +
					"`webhook_secret`. Marked sensitive because such URLs often embed tokens. " +
					"Cannot be cleared in place — removing it replaces the rule. Must not be " +
					"`\"\"` — the API coerces it to null; omit the attribute instead.",
				Optional:      true,
				Sensitive:     true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{monitoringReplaceIfCleared()},
			},
			"webhook_secret": schema.StringAttribute{
				MarkdownDescription: "Key for verifying deliveries to `webhook_url`: " +
					"`X-CloudOps-Signature` is `sha256=` + hex HMAC-SHA256 of " +
					"`<X-CloudOps-Timestamp>.<raw body>`. Null without a webhook. Reading it " +
					"needs the `member` role; with a lower-privileged token it stays unknown to " +
					"Terraform (warning, not an error).",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "Address that receives an email when the alert fires and " +
					"when it resolves. Must belong to a member of the tenant's organization; the " +
					"platform refuses any other address when sending (the console shows the " +
					"refusal). Cannot be cleared in place — removing it replaces the rule. Must " +
					"not be `\"\"` — omit the attribute instead.",
				Optional:      true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{monitoringReplaceIfCleared()},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Cannot be cleared in place — " +
					"removing it replaces the rule. Must not be `\"\"` — omit the attribute instead.",
				Optional:      true,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{monitoringReplaceIfCleared()},
			},
			"server_id": schema.StringAttribute{
				MarkdownDescription: "Scope the rule to a single server (UUID). Unset means all " +
					"servers. If the server is deleted, the platform cascade-deletes the rule " +
					"(Terraform then plans a re-create on the next refresh). Cannot be cleared " +
					"in place — removing it replaces the rule.",
				Optional:      true,
				PlanModifiers: []planmodifier.String{monitoringReplaceIfCleared()},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the rule is evaluated. Defaults to `true`. The " +
					"create API has no enabled flag, so `enabled = false` is applied with an " +
					"immediate follow-up update after create.",
				Optional: true,
				Computed: true,
			},
			"server_name": schema.StringAttribute{
				MarkdownDescription: "Name of the scoped server (convenience, resolved by the API). Null when the rule is tenant-wide.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp (RFC 3339).",
				Computed:            true,
			},
		},
	}
}

func (r *AlertRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *AlertRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AlertRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.AlertRuleCreate{
		Name:      plan.Name.ValueString(),
		AlertType: plan.AlertType.ValueString(),
	}
	if !plan.Threshold.IsNull() && !plan.Threshold.IsUnknown() {
		in.Threshold = ptr(plan.Threshold.ValueFloat64())
	}
	if !plan.WebhookURL.IsNull() {
		in.WebhookURL = ptr(plan.WebhookURL.ValueString())
	}
	if !plan.Email.IsNull() {
		in.Email = ptr(plan.Email.ValueString())
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.ServerID.IsNull() {
		in.ServerID = ptr(plan.ServerID.ValueString())
	}

	rule, err := r.client.CreateAlertRule(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create alert rule", err.Error())
		return
	}

	// The create schema has no "enabled" field (rules always start enabled).
	// Honor enabled=false with an immediate follow-up update.
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() && !plan.Enabled.ValueBool() {
		updated, uerr := r.client.UpdateAlertRule(ctx, rule.ID, client.AlertRuleUpdate{
			Enabled: ptr(false),
		})
		if uerr != nil {
			// The rule exists — record it so Terraform can manage/retry it.
			monitoringSetAlertRuleState(&plan, rule)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Failed to disable alert rule after create",
				fmt.Sprintf("the rule was created (id %s) but is still enabled: %s", rule.ID, uerr))
			return
		}
		rule = updated
	}

	monitoringSetAlertRuleState(&plan, rule)
	resp.Diagnostics.Append(r.readWebhookSecret(ctx, &plan, rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AlertRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AlertRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rule, err := r.client.GetAlertRule(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// Also hit when a server-scoped rule was cascade-deleted with its server.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read alert rule", err.Error())
		return
	}
	monitoringSetAlertRuleState(&state, rule)
	resp.Diagnostics.Append(r.readWebhookSecret(ctx, &state, rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AlertRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AlertRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// alert_type is RequiresReplace and thus never changes here; nullable
	// fields are only sent when set (clearing them forces replacement, so an
	// unset plan value never means "clear").
	in := client.AlertRuleUpdate{
		Name: ptr(plan.Name.ValueString()),
	}
	if !plan.Threshold.IsNull() && !plan.Threshold.IsUnknown() {
		in.Threshold = ptr(plan.Threshold.ValueFloat64())
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		in.Enabled = ptr(plan.Enabled.ValueBool())
	}
	if !plan.WebhookURL.IsNull() {
		in.WebhookURL = ptr(plan.WebhookURL.ValueString())
	}
	if !plan.Email.IsNull() {
		in.Email = ptr(plan.Email.ValueString())
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.ServerID.IsNull() {
		in.ServerID = ptr(plan.ServerID.ValueString())
	}

	rule, err := r.client.UpdateAlertRule(ctx, plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update alert rule", err.Error())
		return
	}
	monitoringSetAlertRuleState(&plan, rule)
	resp.Diagnostics.Append(r.readWebhookSecret(ctx, &plan, rule)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *AlertRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AlertRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteAlertRule(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete alert rule", err.Error())
	}
}

func (r *AlertRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// readWebhookSecret fills webhook_secret from the API: null when the rule has
// no webhook, the signing key otherwise. A token below `member` gets 403 from
// that endpoint; the rule itself is still managed, so that is a warning and the
// prior value (or null) is kept rather than failing the plan.
func (r *AlertRuleResource) readWebhookSecret(ctx context.Context, m *AlertRuleResourceModel, rule *client.AlertRule) diag.Diagnostics {
	var diags diag.Diagnostics
	if rule.WebhookURL == "" {
		m.WebhookSecret = types.StringNull()
		return diags
	}
	secret, err := r.client.GetAlertRuleWebhookSecret(ctx, rule.ID)
	if err != nil {
		var apiErr *client.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
			if m.WebhookSecret.IsUnknown() {
				m.WebhookSecret = types.StringNull()
			}
			diags.AddWarning("webhook_secret not readable",
				"The API token's role cannot read the webhook signing secret (needs member); "+
					"webhook_secret is left unset. Deliveries are still signed.")
			return diags
		}
		diags.AddError("Failed to read alert rule webhook secret", err.Error())
		return diags
	}
	m.WebhookSecret = types.StringValue(secret)
	return diags
}

func monitoringSetAlertRuleState(m *AlertRuleResourceModel, rule *client.AlertRule) {
	m.ID = types.StringValue(rule.ID)
	m.Name = types.StringValue(rule.Name)
	m.AlertType = types.StringValue(rule.AlertType)
	m.Threshold = types.Float64Value(rule.Threshold)
	m.WebhookURL = stringOrNull(rule.WebhookURL)
	m.Email = stringOrNull(rule.Email)
	m.Description = stringOrNull(rule.Description)
	m.ServerID = stringOrNull(rule.ServerID)
	m.Enabled = types.BoolValue(rule.Enabled)
	m.ServerName = stringOrNull(rule.ServerName)
	m.CreatedAt = types.StringValue(rule.CreatedAt)
	m.UpdatedAt = types.StringValue(rule.UpdatedAt)
}
