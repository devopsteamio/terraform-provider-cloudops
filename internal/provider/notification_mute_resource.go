package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &NotificationMuteResource{}
	_ resource.ResourceWithConfigure   = &NotificationMuteResource{}
	_ resource.ResourceWithImportState = &NotificationMuteResource{}
)

func init() { registerResource(NewNotificationMuteResource) }

// NewNotificationMuteResource registers cloudops_notification_mute.
func NewNotificationMuteResource() resource.Resource {
	return &NotificationMuteResource{}
}

// NotificationMuteResource suppresses in-app notifications for one alert type.
type NotificationMuteResource struct {
	client *client.Client
}

type NotificationMuteResourceModel struct {
	ID        types.String `tfsdk:"id"`
	AlertType types.String `tfsdk:"alert_type"`
}

func (r *NotificationMuteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notification_mute"
}

func (r *NotificationMuteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Mutes in-app notifications for one alert type, tenant-wide. Muting " +
			"only suppresses the creation of in-app notifications during alert evaluation — " +
			"alerts still fire and are still pushed to Alertmanager.\n\n" +
			"~> The API does not validate `alert_type` against the known alert types: a typo " +
			"creates a mute that silently matches nothing. Use the same values as " +
			"`cloudops_alert_rule.alert_type`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `alert_type` (the mute's natural key — the API returns no separate identifier).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"alert_type": schema.StringAttribute{
				MarkdownDescription: "Alert type to mute, e.g. `server_down`, `cpu_usage`, " +
					"`config_drift`. Changing it replaces the mute (unmute old, mute new).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
		},
	}
}

func (r *NotificationMuteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *NotificationMuteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan NotificationMuteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	alertType := plan.AlertType.ValueString()
	if err := r.client.CreateNotificationMute(ctx, alertType); err != nil {
		resp.Diagnostics.AddError("Failed to mute notification type", err.Error())
		return
	}
	plan.ID = types.StringValue(alertType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NotificationMuteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NotificationMuteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// No read-one endpoint — existence is a membership check against the list.
	muted, err := r.client.ListNotificationMutes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list notification mutes", err.Error())
		return
	}
	alertType := state.ID.ValueString()
	if !slices.Contains(muted, alertType) {
		resp.State.RemoveResource(ctx)
		return
	}
	state.AlertType = types.StringValue(alertType)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *NotificationMuteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Unreachable in practice: the only configurable attribute (alert_type)
	// requires replacement. Pass the plan through for framework correctness.
	var plan NotificationMuteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NotificationMuteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NotificationMuteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Idempotent server-side: unmuting an absent type still returns 200.
	if err := r.client.DeleteNotificationMute(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to unmute notification type", err.Error())
	}
}

func (r *NotificationMuteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import by alert type, e.g. `terraform import cloudops_notification_mute.x server_down`.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("alert_type"), req.ID)...)
}
