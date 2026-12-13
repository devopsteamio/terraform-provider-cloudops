package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &KubernetesKubeconfigDataSource{}
	_ datasource.DataSourceWithConfigure = &KubernetesKubeconfigDataSource{}
)

func init() { registerDataSource(NewKubernetesKubeconfigDataSource) }

// NewKubernetesKubeconfigDataSource registers data.cloudops_kubernetes_kubeconfig.
func NewKubernetesKubeconfigDataSource() datasource.DataSource {
	return &KubernetesKubeconfigDataSource{}
}

// KubernetesKubeconfigDataSource fetches the cluster-admin kubeconfig of a
// platform-deployed cluster.
type KubernetesKubeconfigDataSource struct {
	client *client.Client
}

type KubernetesKubeconfigDataSourceModel struct {
	ClusterID   types.String `tfsdk:"cluster_id"`
	ClusterName types.String `tfsdk:"cluster_name"`
	Kubeconfig  types.String `tfsdk:"kubeconfig"`
}

func (d *KubernetesKubeconfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_kubeconfig"
}

func (d *KubernetesKubeconfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The cluster-admin kubeconfig captured after a successful deploy of a " +
			"`cloudops_kubernetes_cluster`. The API returns **404 until the deploy has finished** " +
			"(and for observe-registered clusters, whose credential is never returned) — reference " +
			"the cluster resource so Terraform orders the read after the deploy. Requires an API " +
			"token with the org **admin** role. The kubeconfig is a full cluster-admin credential " +
			"and is stored in the Terraform state — protect the state accordingly.",
		Attributes: map[string]schema.Attribute{
			"cluster_id": schema.StringAttribute{
				MarkdownDescription: "Cluster UUID (`cloudops_kubernetes_cluster.<name>.id`).",
				Required:            true,
			},
			"cluster_name": schema.StringAttribute{
				MarkdownDescription: "Cluster name.",
				Computed:            true,
			},
			"kubeconfig": schema.StringAttribute{
				MarkdownDescription: "Cluster-admin kubeconfig YAML.",
				Computed:            true,
				Sensitive:           true,
			},
		},
	}
}

func (d *KubernetesKubeconfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *KubernetesKubeconfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data KubernetesKubeconfigDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	kc, err := d.client.GetKubernetesKubeconfig(ctx, data.ClusterID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			// The backend 404s BOTH for a missing cluster and for a kubeconfig
			// that hasn't been captured yet — disambiguate for the practitioner.
			resp.Diagnostics.AddError("Kubeconfig not available",
				fmt.Sprintf("The API returned 404 for cluster %q. This means either the cluster "+
					"does not exist, or its kubeconfig has not been captured yet — it only becomes "+
					"available after a successful deploy (status \"running\"). Observe-registered "+
					"clusters never expose their kubeconfig. If the cluster is still deploying, "+
					"retry once it reaches \"running\".", data.ClusterID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Failed to read kubeconfig", err.Error())
		return
	}

	data.ClusterID = types.StringValue(kc.ClusterID)
	data.ClusterName = types.StringValue(kc.ClusterName)
	data.Kubeconfig = types.StringValue(kc.Kubeconfig)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
