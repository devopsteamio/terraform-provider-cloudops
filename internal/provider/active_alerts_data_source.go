package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &ActiveAlertsDataSource{}
	_ datasource.DataSourceWithConfigure = &ActiveAlertsDataSource{}
)

func init() { registerDataSource(NewActiveAlertsDataSource) }

// NewActiveAlertsDataSource registers data.cloudops_active_alerts.
func NewActiveAlertsDataSource() datasource.DataSource {
	return &ActiveAlertsDataSource{}
}

// ActiveAlertsDataSource lists currently firing alerts from Alertmanager.
type ActiveAlertsDataSource struct {
	client *client.Client
}

type ActiveAlertsDataSourceModel struct {
	TenantOnly types.Bool         `tfsdk:"tenant_only"`
	Available  types.Bool         `tfsdk:"available"`
	Alerts     []ActiveAlertModel `tfsdk:"alerts"`
}

type ActiveAlertModel struct {
	Fingerprint types.String `tfsdk:"fingerprint"`
	Labels      types.Map    `tfsdk:"labels"`
	Annotations types.Map    `tfsdk:"annotations"`
	State       types.String `tfsdk:"state"`
	StartsAt    types.String `tfsdk:"starts_at"`
	EndsAt      types.String `tfsdk:"ends_at"`
}

func (d *ActiveAlertsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_active_alerts"
}

func (d *ActiveAlertsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Currently firing (unsilenced, uninhibited) alerts, proxied from the " +
			"tenant's Alertmanager. When Alertmanager is not configured the API degrades " +
			"gracefully: `available` is `false` and `alerts` is empty — no error is raised.\n\n" +
			"~> The raw feed is unfiltered and includes Alertmanager's own `Watchdog` and other " +
			"non-tenant alerts. Set `tenant_only = true` to keep only alerts raised by Cloud-Ops " +
			"alert rules.",
		Attributes: map[string]schema.Attribute{
			"tenant_only": schema.BoolAttribute{
				MarkdownDescription: "When `true`, keep only alerts raised by Cloud-Ops rules " +
					"(a `rule_id` label or a `cloudops_`-prefixed alert name; metric rules always " +
					"carry `rule_id` — their alertname is `Custom_<rule name>`, not `cloudops_`-prefixed). " +
					"Defaults to `false`.",
				Optional: true,
			},
			"available": schema.BoolAttribute{
				MarkdownDescription: "`false` when Alertmanager is not configured for this tenant (then `alerts` is always empty).",
				Computed:            true,
			},
			"alerts": schema.ListNestedAttribute{
				MarkdownDescription: "Firing alerts (Alertmanager v2 shape, reduced).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"fingerprint": schema.StringAttribute{
							MarkdownDescription: "Alertmanager fingerprint (stable identity of the label set).",
							Computed:            true,
						},
						"labels": schema.MapAttribute{
							MarkdownDescription: "Alert labels. Cloud-Ops rule alerts carry `alertname` " +
								"(prefixed `cloudops_`), `alert_type`, `severity`, `rule_id`, and `instance`.",
							ElementType: types.StringType,
							Computed:    true,
						},
						"annotations": schema.MapAttribute{
							MarkdownDescription: "Alert annotations (`summary`, `server_id`, `value`, ...).",
							ElementType:         types.StringType,
							Computed:            true,
						},
						"state": schema.StringAttribute{
							MarkdownDescription: "Alertmanager status state (`active`, `suppressed`, `unprocessed`).",
							Computed:            true,
						},
						"starts_at": schema.StringAttribute{
							MarkdownDescription: "When the alert started firing (RFC 3339).",
							Computed:            true,
						},
						"ends_at": schema.StringAttribute{
							MarkdownDescription: "Scheduled end time (RFC 3339).",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func (d *ActiveAlertsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("expected *client.Client, got %T (provider bug)", req.ProviderData))
		return
	}
	d.client = c
}

func (d *ActiveAlertsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ActiveAlertsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	out, err := d.client.GetActiveAlerts(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read active alerts", err.Error())
		return
	}

	tenantOnly := data.TenantOnly.ValueBool()
	data.Available = types.BoolValue(out.Available)
	data.Alerts = []ActiveAlertModel{}
	for _, a := range out.Alerts {
		if tenantOnly && !monitoringIsTenantAlert(a) {
			continue
		}
		m := ActiveAlertModel{
			Fingerprint: stringOrNull(a.Fingerprint),
			State:       stringOrNull(a.Status.State),
			StartsAt:    stringOrNull(a.StartsAt),
			EndsAt:      stringOrNull(a.EndsAt),
		}
		var diags diag.Diagnostics
		m.Labels, diags = monitoringStringMap(ctx, a.Labels)
		resp.Diagnostics.Append(diags...)
		m.Annotations, diags = monitoringStringMap(ctx, a.Annotations)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Alerts = append(data.Alerts, m)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// monitoringIsTenantAlert reports whether an Alertmanager alert was raised by
// a Cloud-Ops alert rule (vs Watchdog/infra noise). Mirrors the dashboard's
// client-side filter: a rule_id label or a cloudops_-prefixed alertname.
func monitoringIsTenantAlert(a client.ActiveAlert) bool {
	if a.Labels["rule_id"] != "" {
		return true
	}
	return strings.HasPrefix(a.Labels["alertname"], "cloudops_")
}

// monitoringStringMap converts a Go string map (possibly nil) to a types.Map.
func monitoringStringMap(ctx context.Context, in map[string]string) (types.Map, diag.Diagnostics) {
	if in == nil {
		in = map[string]string{}
	}
	return types.MapValueFrom(ctx, types.StringType, in)
}
