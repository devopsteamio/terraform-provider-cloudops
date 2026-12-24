package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &KubernetesClusterResource{}
	_ resource.ResourceWithConfigure   = &KubernetesClusterResource{}
	_ resource.ResourceWithImportState = &KubernetesClusterResource{}
)

func init() { registerResource(NewKubernetesClusterResource) }

// NewKubernetesClusterResource registers cloudops_kubernetes_cluster.
func NewKubernetesClusterResource() resource.Resource {
	return &KubernetesClusterResource{}
}

// KubernetesClusterResource manages a kubespray-deployed Kubernetes cluster.
type KubernetesClusterResource struct {
	client *client.Client
}

type k8sAddonsModel struct {
	Dashboard            types.Bool   `tfsdk:"dashboard"`
	HelmEnabled          types.Bool   `tfsdk:"helm_enabled"`
	IngressNginxEnabled  types.Bool   `tfsdk:"ingress_nginx_enabled"`
	MetallbEnabled       types.Bool   `tfsdk:"metallb_enabled"`
	MetallbIPRange       types.String `tfsdk:"metallb_ip_range"`
	MetricsServerEnabled types.Bool   `tfsdk:"metrics_server_enabled"`
}

var k8sAddonsAttrTypes = map[string]attr.Type{
	"dashboard":              types.BoolType,
	"helm_enabled":           types.BoolType,
	"ingress_nginx_enabled":  types.BoolType,
	"metallb_enabled":        types.BoolType,
	"metallb_ip_range":       types.StringType,
	"metrics_server_enabled": types.BoolType,
}

type k8sNodeModel struct {
	ServerID types.String `tfsdk:"server_id"`
	Role     types.String `tfsdk:"role"`
}

var k8sNodeAttrTypes = map[string]attr.Type{
	"server_id": types.StringType,
	"role":      types.StringType,
}

type KubernetesClusterResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	Name                  types.String `tfsdk:"name"`
	Description           types.String `tfsdk:"description"`
	KubernetesVersion     types.String `tfsdk:"kubernetes_version"`
	CniPlugin             types.String `tfsdk:"cni_plugin"`
	ContainerRuntime      types.String `tfsdk:"container_runtime"`
	KubeProxyMode         types.String `tfsdk:"kube_proxy_mode"`
	PodCidr               types.String `tfsdk:"pod_cidr"`
	ServiceCidr           types.String `tfsdk:"service_cidr"`
	DnsDomain             types.String `tfsdk:"dns_domain"`
	Addons                types.Object `tfsdk:"addons"`
	AutoRenewCertificates types.Bool   `tfsdk:"auto_renew_certificates"`
	EnableMonitoring      types.Bool   `tfsdk:"enable_monitoring"`
	ForceDeploy           types.Bool   `tfsdk:"force_deploy"`
	Nodes                 types.Set    `tfsdk:"nodes"`
	Status                types.String `tfsdk:"status"`
	StatusMessage         types.String `tfsdk:"status_message"`
	TenantID              types.String `tfsdk:"tenant_id"`
	IsImported            types.Bool   `tfsdk:"is_imported"`
	DeployStartedAt       types.String `tfsdk:"deploy_started_at"`
	DeployFinishedAt      types.String `tfsdk:"deploy_finished_at"`
	CreatedAt             types.String `tfsdk:"created_at"`
	UpdatedAt             types.String `tfsdk:"updated_at"`
	DeployTimeoutMinutes  types.Int64  `tfsdk:"deploy_timeout_minutes"`
	UpdateTimeoutMinutes  types.Int64  `tfsdk:"update_timeout_minutes"`
	DestroyTimeoutMinutes types.Int64  `tfsdk:"destroy_timeout_minutes"`
}

func (r *KubernetesClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster"
}

func (r *KubernetesClusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Kubernetes cluster deployed with kubespray on tenant servers. " +
			"Create is a two-step orchestration: the provider creates the cluster record, starts the " +
			"async kubespray deploy, and polls until the cluster reaches `running` (deploys can take " +
			"tens of minutes — tune `deploy_timeout_minutes`). All node servers must be at management " +
			"level `managed`. Destroy runs the kubespray teardown (`reset.yml`) and waits for the " +
			"record to disappear.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Cluster identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Cluster name. Changeable in place.",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Changeable in place. Must not be an " +
					"empty string — omit the attribute instead (the API coerces `\"\"` to null, " +
					"which would fail the apply).",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"kubernetes_version": schema.StringAttribute{
				MarkdownDescription: "Kubernetes version, e.g. `v1.34.3` (server default). The leading " +
					"`v` is required — the backend stores the `v`-prefixed form, and an unprefixed " +
					"value would diff (and re-trigger upgrades) forever. Version bumps are applied " +
					"as rolling kubespray upgrades — at most **one minor version per apply** and " +
					"only while the cluster is `running`. Downgrades are rejected.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^v\d+\.\d+\.\d+$`),
						"must be a v-prefixed semantic version like v1.34.3",
					),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"cni_plugin": schema.StringAttribute{
				MarkdownDescription: "CNI plugin: `calico` (default), `flannel`, or `cilium`. " +
					"Changing forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"container_runtime": schema.StringAttribute{
				MarkdownDescription: "Container runtime (default `containerd`). Changing forces replacement.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"kube_proxy_mode": schema.StringAttribute{
				MarkdownDescription: "kube-proxy mode: `iptables` or `ipvs` (default). Changeable in " +
					"place — triggers an async `cluster.yml` re-run (the provider waits for it).",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"pod_cidr": schema.StringAttribute{
				MarkdownDescription: "Pod network CIDR (default `10.233.64.0/18`). Changing forces replacement.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"service_cidr": schema.StringAttribute{
				MarkdownDescription: "Service network CIDR (default `10.233.0.0/18`). Changing forces replacement.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"dns_domain": schema.StringAttribute{
				MarkdownDescription: "Cluster DNS domain (default `cluster.local`). Changing forces replacement.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"addons": schema.SingleNestedAttribute{
				MarkdownDescription: "Cluster addons. Changeable in place — changes trigger an async " +
					"`cluster.yml` re-run (the provider waits for it). Omit the block entirely to " +
					"accept the server defaults.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"dashboard": schema.BoolAttribute{
						MarkdownDescription: "Kubernetes dashboard. Defaults to `false`.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(false),
					},
					"helm_enabled": schema.BoolAttribute{
						MarkdownDescription: "Helm. Defaults to `true`.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(true),
					},
					"ingress_nginx_enabled": schema.BoolAttribute{
						MarkdownDescription: "ingress-nginx controller. Defaults to `true`.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(true),
					},
					"metallb_enabled": schema.BoolAttribute{
						MarkdownDescription: "MetalLB load balancer. Defaults to `false`.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(false),
					},
					"metallb_ip_range": schema.StringAttribute{
						MarkdownDescription: "MetalLB address range (required when `metallb_enabled` is `true`).",
						Optional:            true,
						Computed:            true,
						Default:             stringdefault.StaticString(""),
					},
					"metrics_server_enabled": schema.BoolAttribute{
						MarkdownDescription: "metrics-server. Defaults to `true`.",
						Optional:            true,
						Computed:            true,
						Default:             booldefault.StaticBool(true),
					},
				},
			},
			"auto_renew_certificates": schema.BoolAttribute{
				MarkdownDescription: "Automatic control-plane certificate renewal (server default " +
					"`true`). The create API doesn't accept this flag, so when configured the " +
					"provider applies it with a reconfigure **after** the deploy finishes " +
					"(an extra `cluster.yml` re-run if it differs from the server default).",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"enable_monitoring": schema.BoolAttribute{
				MarkdownDescription: "Enroll node-exporter monitoring on all nodes after deploy. " +
					"**Write-only**: the API never echoes it back, so the value is kept from your " +
					"configuration, is `null` after `terraform import`, and cannot be changed " +
					"in place (changing forces replacement).",
				Optional:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"force_deploy": schema.BoolAttribute{
				MarkdownDescription: "Proceed with deployment despite preflight *warnings* " +
					"(`?force=true`). Preflight *errors* always abort. Provider-side flag, never " +
					"stored by the API.",
				Optional: true,
			},
			"nodes": schema.SetNestedAttribute{
				MarkdownDescription: "Node assignments. At least one `control_plane` **and** one " +
					"`worker` node are required. Every server must be at management level `managed`. " +
					"Changing the node set forces replacement (worker scaling via `POST /scale` is " +
					"not yet mapped by the provider).",
				Required:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"server_id": schema.StringAttribute{
							MarkdownDescription: "Server UUID.",
							Required:            true,
						},
						"role": schema.StringAttribute{
							MarkdownDescription: "Node role: `control_plane` or `worker`.",
							Required:            true,
						},
					},
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Cluster status: `pending`, `provisioning`, `running`, `failed`, " +
					"`reconfiguring`, `upgrading`, `scaling`, `destroying`, `destroyed`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{k8sVolatileString{}},
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable detail for the current status.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"is_imported": schema.BoolAttribute{
				MarkdownDescription: "Whether the cluster was imported rather than deployed by the platform.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"deploy_started_at": schema.StringAttribute{
				MarkdownDescription: "When the last deploy started (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"deploy_finished_at": schema.StringAttribute{
				MarkdownDescription: "When the last deploy finished (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"deploy_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the kubespray deploy to reach `running`. " +
					"Defaults to `60`.",
				Optional: true,
			},
			"update_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for async reconfigure/upgrade runs to return " +
					"to `running`. Defaults to `60`.",
				Optional: true,
			},
			"destroy_timeout_minutes": schema.Int64Attribute{
				MarkdownDescription: "How long to wait for the kubespray teardown to finish. " +
					"Defaults to `45`.",
				Optional: true,
			},
		},
	}
}

func (r *KubernetesClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// k8sTimeout resolves an optional *_timeout_minutes attribute with a default.
func k8sTimeout(v types.Int64, defMinutes int64) time.Duration {
	if !v.IsNull() && !v.IsUnknown() && v.ValueInt64() > 0 {
		return time.Duration(v.ValueInt64()) * time.Minute
	}
	return time.Duration(defMinutes) * time.Minute
}

// k8sWaitForRunning polls the cluster until status == "running". A terminal
// "failed" status aborts with the backend's status_message.
func k8sWaitForRunning(ctx context.Context, c *client.Client, id, what string, timeout time.Duration) (*client.KubernetesCluster, error) {
	var last *client.KubernetesCluster
	err := client.WaitFor(ctx, timeout, 10*time.Second, what, func(ctx context.Context) (client.WaitState, error) {
		cluster, err := c.GetKubernetesCluster(ctx, id)
		if err != nil {
			return client.WaitState{}, err
		}
		last = cluster
		if cluster.Status == "failed" {
			msg := ""
			if cluster.StatusMessage != nil {
				msg = *cluster.StatusMessage
			}
			return client.WaitState{}, fmt.Errorf("cluster %s entered status \"failed\" during %s: %s", id, what, msg)
		}
		return client.WaitState{Done: cluster.Status == "running", Status: cluster.Status}, nil
	})
	if err != nil {
		return nil, err
	}
	return last, nil
}

// k8sVolatileString marks a computed string attribute as unknown whenever an
// update plan contains changes: async lifecycle runs rewrite status/
// status_message/timestamps server-side, and keeping the prior known value in
// the plan would make Terraform flag the honest post-apply value as an
// inconsistent result.
type k8sVolatileString struct{}

func (k8sVolatileString) Description(context.Context) string {
	return "Value changes server-side during updates; shown as (known after apply)."
}

func (m k8sVolatileString) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (k8sVolatileString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // create or destroy — nothing to do
	}
	if req.PlanValue.IsUnknown() {
		return
	}
	if req.Plan.Raw.Equal(req.State.Raw) {
		return // no-op plan — keep the stable value so the plan stays empty
	}
	resp.PlanValue = types.StringUnknown()
}

// k8sHTTPStatus reports whether err is an APIError with the given status code.
func k8sHTTPStatus(err error, code int) bool {
	var apiErr *client.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == code
}

// k8sExpandAddons converts a known, non-null addons object to the API struct.
func k8sExpandAddons(ctx context.Context, obj types.Object) (*client.ClusterAddons, error) {
	var m k8sAddonsModel
	diags := obj.As(ctx, &m, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, fmt.Errorf("invalid addons object: %v", diags)
	}
	return &client.ClusterAddons{
		Dashboard:            m.Dashboard.ValueBool(),
		HelmEnabled:          m.HelmEnabled.ValueBool(),
		IngressNginxEnabled:  m.IngressNginxEnabled.ValueBool(),
		MetallbEnabled:       m.MetallbEnabled.ValueBool(),
		MetallbIPRange:       m.MetallbIPRange.ValueString(),
		MetricsServerEnabled: m.MetricsServerEnabled.ValueBool(),
	}, nil
}

// k8sFlattenAddons converts the API addons struct to a types.Object.
func k8sFlattenAddons(a *client.ClusterAddons) types.Object {
	if a == nil {
		return types.ObjectNull(k8sAddonsAttrTypes)
	}
	return types.ObjectValueMust(k8sAddonsAttrTypes, map[string]attr.Value{
		"dashboard":              types.BoolValue(a.Dashboard),
		"helm_enabled":           types.BoolValue(a.HelmEnabled),
		"ingress_nginx_enabled":  types.BoolValue(a.IngressNginxEnabled),
		"metallb_enabled":        types.BoolValue(a.MetallbEnabled),
		"metallb_ip_range":       types.StringValue(a.MetallbIPRange),
		"metrics_server_enabled": types.BoolValue(a.MetricsServerEnabled),
	})
}

// k8sFlattenNodes converts API nodes to the configured set shape (server_id + role).
func k8sFlattenNodes(nodes []client.ClusterNode) types.Set {
	elems := make([]attr.Value, 0, len(nodes))
	for _, n := range nodes {
		elems = append(elems, types.ObjectValueMust(k8sNodeAttrTypes, map[string]attr.Value{
			"server_id": types.StringValue(n.ServerID),
			"role":      types.StringValue(n.Role),
		}))
	}
	return types.SetValueMust(types.ObjectType{AttrTypes: k8sNodeAttrTypes}, elems)
}

// k8sStringPtrOrNull maps an optional API string pointer to types.String,
// treating nil AND "" as null (the API has no "clear" semantics — an empty
// string round-trips as absent).
func k8sStringPtrOrNull(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// setKubernetesClusterState maps an API cluster onto the model. Practitioner-
// only fields (enable_monitoring, force_deploy, *_timeout_minutes) are left
// untouched — the caller carries them over from plan/state.
func setKubernetesClusterState(m *KubernetesClusterResourceModel, c *client.KubernetesCluster) {
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Description = k8sStringPtrOrNull(c.Description)
	m.KubernetesVersion = types.StringValue(c.KubernetesVersion)
	m.CniPlugin = types.StringValue(c.CniPlugin)
	m.ContainerRuntime = types.StringValue(c.ContainerRuntime)
	m.KubeProxyMode = types.StringValue(c.KubeProxyMode)
	m.PodCidr = types.StringValue(c.PodCidr)
	m.ServiceCidr = types.StringValue(c.ServiceCidr)
	m.DnsDomain = types.StringValue(c.DnsDomain)
	m.Addons = k8sFlattenAddons(c.Addons)
	m.AutoRenewCertificates = types.BoolValue(c.AutoRenewCertificates)
	m.Nodes = k8sFlattenNodes(c.Nodes)
	m.Status = types.StringValue(c.Status)
	m.StatusMessage = k8sStringPtrOrNull(c.StatusMessage)
	m.TenantID = types.StringValue(c.TenantID)
	m.IsImported = types.BoolValue(c.IsImported)
	m.DeployStartedAt = k8sStringPtrOrNull(c.DeployStartedAt)
	m.DeployFinishedAt = k8sStringPtrOrNull(c.DeployFinishedAt)
	m.CreatedAt = types.StringValue(c.CreatedAt)
	m.UpdatedAt = types.StringValue(c.UpdatedAt)
}

func (r *KubernetesClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.KubernetesClusterCreate{Name: plan.Name.ValueString()}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		in.Description = ptr(plan.Description.ValueString())
	}
	if !plan.KubernetesVersion.IsNull() && !plan.KubernetesVersion.IsUnknown() {
		in.KubernetesVersion = plan.KubernetesVersion.ValueString()
	}
	if !plan.CniPlugin.IsNull() && !plan.CniPlugin.IsUnknown() {
		in.CniPlugin = plan.CniPlugin.ValueString()
	}
	if !plan.ContainerRuntime.IsNull() && !plan.ContainerRuntime.IsUnknown() {
		in.ContainerRuntime = plan.ContainerRuntime.ValueString()
	}
	if !plan.KubeProxyMode.IsNull() && !plan.KubeProxyMode.IsUnknown() {
		in.KubeProxyMode = plan.KubeProxyMode.ValueString()
	}
	if !plan.PodCidr.IsNull() && !plan.PodCidr.IsUnknown() {
		in.PodCidr = plan.PodCidr.ValueString()
	}
	if !plan.ServiceCidr.IsNull() && !plan.ServiceCidr.IsUnknown() {
		in.ServiceCidr = plan.ServiceCidr.ValueString()
	}
	if !plan.DnsDomain.IsNull() && !plan.DnsDomain.IsUnknown() {
		in.DnsDomain = plan.DnsDomain.ValueString()
	}
	if !plan.Addons.IsNull() && !plan.Addons.IsUnknown() {
		addons, err := k8sExpandAddons(ctx, plan.Addons)
		if err != nil {
			resp.Diagnostics.AddError("Invalid addons", err.Error())
			return
		}
		in.Addons = addons
	}
	if !plan.EnableMonitoring.IsNull() && !plan.EnableMonitoring.IsUnknown() {
		in.EnableMonitoring = plan.EnableMonitoring.ValueBool()
	}
	var nodeModels []k8sNodeModel
	resp.Diagnostics.Append(plan.Nodes.ElementsAs(ctx, &nodeModels, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	for _, n := range nodeModels {
		in.Nodes = append(in.Nodes, client.ClusterNodeCreate{
			ServerID: n.ServerID.ValueString(),
			Role:     n.Role.ValueString(),
		})
	}

	// Remember the configured value before state mapping overwrites the model
	// with server values — needed for the post-deploy reconcile below.
	wantAutoRenew := plan.AutoRenewCertificates

	// Step 1: create the record (status "pending" — no infrastructure touched).
	created, err := r.client.CreateKubernetesCluster(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Kubernetes cluster", err.Error())
		return
	}

	// Persist state now so a failed deploy doesn't orphan the record.
	setKubernetesClusterState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Step 2: start the async kubespray deploy.
	force := !plan.ForceDeploy.IsNull() && plan.ForceDeploy.ValueBool()
	if _, err := r.client.DeployKubernetesCluster(ctx, created.ID, force); err != nil {
		hint := ""
		if k8sHTTPStatus(err, http.StatusConflict) {
			hint = " (preflight warnings — set force_deploy = true to proceed anyway)"
		}
		resp.Diagnostics.AddError("Failed to start cluster deployment",
			err.Error()+hint+". The cluster record was created; fix the problem and re-apply, or destroy the resource.")
		return
	}

	// Step 3: poll until running (kubespray — can take tens of minutes).
	cluster, err := k8sWaitForRunning(ctx, r.client, created.ID, "cluster deploy",
		k8sTimeout(plan.DeployTimeoutMinutes, 60))
	if err != nil {
		resp.Diagnostics.AddError("Cluster deployment did not complete", err.Error())
		return
	}

	// Step 4: auto_renew_certificates is not accepted at create — reconcile it
	// with a post-deploy reconfigure when explicitly configured.
	if !wantAutoRenew.IsNull() && !wantAutoRenew.IsUnknown() &&
		cluster.AutoRenewCertificates != wantAutoRenew.ValueBool() {
		want := wantAutoRenew.ValueBool()
		if _, err := r.client.ReconfigureKubernetesCluster(ctx, created.ID,
			client.KubernetesClusterReconfigure{AutoRenewCertificates: &want}); err != nil {
			resp.Diagnostics.AddError("Failed to set auto_renew_certificates after deploy", err.Error())
			return
		}
		cluster, err = k8sWaitForRunning(ctx, r.client, created.ID, "post-deploy reconfigure",
			k8sTimeout(plan.UpdateTimeoutMinutes, 60))
		if err != nil {
			resp.Diagnostics.AddError("Post-deploy reconfigure did not complete", err.Error())
			return
		}
	}

	setKubernetesClusterState(&plan, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cluster, err := r.client.GetKubernetesCluster(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read Kubernetes cluster", err.Error())
		return
	}
	setKubernetesClusterState(&state, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *KubernetesClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	updateTimeout := k8sTimeout(plan.UpdateTimeoutMinutes, 60)

	nameChanged := !plan.Name.Equal(state.Name)
	descChanged := !plan.Description.Equal(state.Description)

	// Tier-2 reconfigure (async cluster.yml re-run) for kube_proxy_mode /
	// auto_renew_certificates / addons.
	patch := client.KubernetesClusterReconfigure{}
	needsPatch := false
	if !plan.KubeProxyMode.IsUnknown() && !plan.KubeProxyMode.IsNull() && !plan.KubeProxyMode.Equal(state.KubeProxyMode) {
		patch.KubeProxyMode = ptr(plan.KubeProxyMode.ValueString())
		needsPatch = true
	}
	if !plan.AutoRenewCertificates.IsUnknown() && !plan.AutoRenewCertificates.IsNull() && !plan.AutoRenewCertificates.Equal(state.AutoRenewCertificates) {
		patch.AutoRenewCertificates = ptr(plan.AutoRenewCertificates.ValueBool())
		needsPatch = true
	}
	if !plan.Addons.IsUnknown() && !plan.Addons.IsNull() && !plan.Addons.Equal(state.Addons) {
		addons, err := k8sExpandAddons(ctx, plan.Addons)
		if err != nil {
			resp.Diagnostics.AddError("Invalid addons", err.Error())
			return
		}
		patch.Addons = addons
		needsPatch = true
	}

	if needsPatch {
		// Fold metadata changes into the same PATCH.
		if nameChanged {
			patch.Name = ptr(plan.Name.ValueString())
		}
		if descChanged {
			patch.Description = ptr(plan.Description.ValueString()) // null clears via ""
		}
		if _, err := r.client.ReconfigureKubernetesCluster(ctx, id, patch); err != nil {
			resp.Diagnostics.AddError("Failed to reconfigure Kubernetes cluster", err.Error())
			return
		}
		if _, err := k8sWaitForRunning(ctx, r.client, id, "cluster reconfigure", updateTimeout); err != nil {
			resp.Diagnostics.AddError("Cluster reconfigure did not complete", err.Error())
			return
		}
	} else if nameChanged || descChanged {
		upd := client.KubernetesClusterUpdate{}
		if nameChanged {
			upd.Name = ptr(plan.Name.ValueString())
		}
		if descChanged {
			upd.Description = ptr(plan.Description.ValueString()) // null clears via ""
		}
		if _, err := r.client.UpdateKubernetesCluster(ctx, id, upd); err != nil {
			resp.Diagnostics.AddError("Failed to update Kubernetes cluster", err.Error())
			return
		}
	}

	// Rolling version upgrade — one minor jump per apply, backend-validated.
	if !plan.KubernetesVersion.IsUnknown() && !plan.KubernetesVersion.IsNull() &&
		!plan.KubernetesVersion.Equal(state.KubernetesVersion) {
		if _, err := r.client.UpgradeKubernetesCluster(ctx, id, plan.KubernetesVersion.ValueString()); err != nil {
			resp.Diagnostics.AddError("Failed to upgrade Kubernetes cluster",
				err.Error()+" (kubespray supports at most one minor version jump per apply; the cluster must be \"running\")")
			return
		}
		if _, err := k8sWaitForRunning(ctx, r.client, id, "cluster upgrade", updateTimeout); err != nil {
			resp.Diagnostics.AddError("Cluster upgrade did not complete", err.Error())
			return
		}
	}

	cluster, err := r.client.GetKubernetesCluster(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Kubernetes cluster after update", err.Error())
		return
	}
	setKubernetesClusterState(&plan, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	cluster, err := r.client.GetKubernetesCluster(ctx, id)
	if err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to read Kubernetes cluster before destroy", err.Error())
		return
	}

	// A never-deployed (pending) cluster has no infrastructure — just remove
	// the record. Otherwise run the real kubespray teardown.
	if cluster.Status != "pending" {
		// The destroy endpoint 400s while a deploy/reconfigure/upgrade is in
		// flight. Deleting the record at that point would orphan live,
		// mid-mutation infrastructure (and yank the automation inventory out
		// from under the running kubespray job) — wait for a stable status
		// first instead of racing it.
		err := client.WaitFor(ctx, k8sTimeout(state.DestroyTimeoutMinutes, 45), 10*time.Second,
			"cluster to leave transitional status before destroy",
			func(ctx context.Context) (client.WaitState, error) {
				c, gerr := r.client.GetKubernetesCluster(ctx, id)
				if gerr != nil {
					if client.IsNotFound(gerr) {
						return client.WaitState{Done: true}, nil
					}
					return client.WaitState{}, gerr
				}
				switch c.Status {
				case "provisioning", "reconfiguring", "upgrading", "destroying":
					return client.WaitState{Done: false, Status: c.Status}, nil
				}
				return client.WaitState{Done: true, Status: c.Status}, nil
			})
		if err != nil {
			resp.Diagnostics.AddError("Kubernetes cluster is busy",
				"refusing to destroy while a deploy/reconfigure/upgrade is still running: "+err.Error())
			return
		}
		if err := r.client.DestroyKubernetesCluster(ctx, id); err != nil {
			if !client.IsGone(err) {
				resp.Diagnostics.AddError("Failed to destroy Kubernetes cluster", err.Error())
				return
			}
			// Already gone server-side — fall through to record delete.
		} else {
			// The backend deletes the record when the teardown finishes; poll
			// until it 404s (or reports "destroyed", then clean up the record).
			err := client.WaitFor(ctx, k8sTimeout(state.DestroyTimeoutMinutes, 45), 10*time.Second,
				"cluster teardown", func(ctx context.Context) (client.WaitState, error) {
					c, err := r.client.GetKubernetesCluster(ctx, id)
					if err != nil {
						if client.IsNotFound(err) {
							return client.WaitState{Done: true}, nil
						}
						return client.WaitState{}, err
					}
					return k8sTeardownState(c)
				})
			if err != nil {
				resp.Diagnostics.AddError("Cluster teardown did not complete", err.Error())
				return
			}
		}
	}

	// Record-only cleanup (no-op when the teardown already removed it).
	if err := r.client.DeleteKubernetesCluster(ctx, id); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete Kubernetes cluster record", err.Error())
	}
}

// k8sTeardownState reads one poll of a cluster teardown. Only a successful
// reset removes the record (a 404, handled by the caller, or "destroyed"). A
// reset that did not finish keeps the record as "failed" with the reason and
// the hosts it may still run on (the backend used to delete it anyway, leaving
// the cluster running with no record), so "failed" ends the wait with that
// reason instead of polling until the timeout.
func k8sTeardownState(c *client.KubernetesCluster) (client.WaitState, error) {
	switch c.Status {
	case "destroyed":
		return client.WaitState{Done: true, Status: c.Status}, nil
	case "failed":
		reason := "no reason given"
		if c.StatusMessage != nil && *c.StatusMessage != "" {
			reason = *c.StatusMessage
		}
		return client.WaitState{Status: c.Status}, fmt.Errorf(
			"the teardown did not finish and the cluster record was kept: %s", reason)
	}
	return client.WaitState{Status: c.Status}, nil
}

func (r *KubernetesClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
