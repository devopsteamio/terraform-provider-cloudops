package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = &KubernetesObserveClusterResource{}
	_ resource.ResourceWithConfigure   = &KubernetesObserveClusterResource{}
	_ resource.ResourceWithImportState = &KubernetesObserveClusterResource{}
)

func init() { registerResource(NewKubernetesObserveClusterResource) }

// NewKubernetesObserveClusterResource registers cloudops_kubernetes_observe_cluster.
func NewKubernetesObserveClusterResource() resource.Resource {
	return &KubernetesObserveClusterResource{}
}

// KubernetesObserveClusterResource registers an EXISTING cluster read-only
// from a kubeconfig (observe mode). The platform never mutates the cluster.
type KubernetesObserveClusterResource struct {
	client *client.Client
}

type KubernetesObserveClusterResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	Kubeconfig        types.String `tfsdk:"kubeconfig"`
	APIServerURL      types.String `tfsdk:"api_server_url"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	Status            types.String `tfsdk:"status"`
	LastSyncAt        types.String `tfsdk:"last_sync_at"`
}

func (r *KubernetesObserveClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_observe_cluster"
}

func (r *KubernetesObserveClusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An existing Kubernetes cluster registered **read-only** (observe mode) " +
			"from a ServiceAccount-token kubeconfig. Registration validates the credential live: it " +
			"must authenticate, be reachable from the platform, and must NOT be write-capable — " +
			"apply the RBAC manifest from `data.cloudops_kubernetes_rbac_manifest` on the target " +
			"cluster first and use the resulting token. The platform never mutates the cluster; " +
			"lifecycle operations (deploy/scale/upgrade) are rejected for observe clusters. " +
			"Registering stores a credential, so the API token must belong to an org **admin**.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Cluster identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name (1-255 chars). Changeable in place.",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Changeable in place. Must not be an " +
					"empty string — omit the attribute instead.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"kubeconfig": schema.StringAttribute{
				MarkdownDescription: "Read-only ServiceAccount-token kubeconfig for the cluster. " +
					"Stored sealed server-side and **never returned by the API** — there is no " +
					"rotation endpoint, so changing it forces replacement (deregister + " +
					"re-register; the target cluster itself is never touched). After " +
					"`terraform import` this attribute is empty and the next apply will plan a " +
					"replacement — expected for an unreadable credential.",
				Required:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"api_server_url": schema.StringAttribute{
				MarkdownDescription: "API server URL extracted from the kubeconfig.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"kubernetes_version": schema.StringAttribute{
				MarkdownDescription: "Kubernetes version read from the live cluster at registration.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Cluster status (`running` after successful registration).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
			"last_sync_at": schema.StringAttribute{
				MarkdownDescription: "Timestamp of the last successful live read (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{k8sVolatileString{}},
			},
		},
	}
}

func (r *KubernetesObserveClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// setK8sObserveState maps the API cluster onto the model. kubeconfig is
// write-only (never echoed) and left untouched.
func setK8sObserveState(m *KubernetesObserveClusterResourceModel, c *client.KubernetesCluster) {
	m.ID = types.StringValue(c.ID)
	m.Name = types.StringValue(c.Name)
	m.Description = k8sStringPtrOrNull(c.Description)
	m.APIServerURL = k8sStringPtrOrNull(c.APIServerURL)
	m.KubernetesVersion = stringOrNull(c.KubernetesVersion)
	m.Status = types.StringValue(c.Status)
	m.LastSyncAt = k8sStringPtrOrNull(c.LastSyncAt)
}

func (r *KubernetesObserveClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KubernetesObserveClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ClusterRegisterRequest{
		Name:       plan.Name.ValueString(),
		Kubeconfig: plan.Kubeconfig.ValueString(),
	}
	if !plan.Description.IsNull() {
		in.Description = ptr(plan.Description.ValueString())
	}
	cluster, err := r.client.RegisterKubernetesCluster(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to register observe cluster",
			err.Error()+" — the kubeconfig must be a reachable, read-only ServiceAccount-token "+
				"credential (apply the RBAC manifest first), and the API token must have the org admin role.")
		return
	}
	setK8sObserveState(&plan, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesObserveClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KubernetesObserveClusterResourceModel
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
		resp.Diagnostics.AddError("Failed to read observe cluster", err.Error())
		return
	}
	setK8sObserveState(&state, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *KubernetesObserveClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan KubernetesObserveClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	upd := client.KubernetesClusterUpdate{Name: ptr(plan.Name.ValueString())}
	if !plan.Description.IsNull() {
		upd.Description = ptr(plan.Description.ValueString())
	} else {
		// Removing description from config must clear it server-side; the
		// API's partial update skips null, so clear via "" (same pattern as
		// cloudops_kubernetes_cluster). The mapper folds "" back to null.
		upd.Description = ptr("")
	}
	cluster, err := r.client.UpdateKubernetesCluster(ctx, plan.ID.ValueString(), upd)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update observe cluster", err.Error())
		return
	}
	setK8sObserveState(&plan, cluster)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesObserveClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KubernetesObserveClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Deregistration only removes the platform record + sealed credential;
	// the customer cluster is never touched.
	if err := r.client.DeleteKubernetesCluster(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to deregister observe cluster", err.Error())
	}
}

func (r *KubernetesObserveClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
