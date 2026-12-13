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
	_ datasource.DataSource              = &KubernetesRbacManifestDataSource{}
	_ datasource.DataSourceWithConfigure = &KubernetesRbacManifestDataSource{}
)

func init() { registerDataSource(NewKubernetesRbacManifestDataSource) }

// NewKubernetesRbacManifestDataSource registers data.cloudops_kubernetes_rbac_manifest.
func NewKubernetesRbacManifestDataSource() datasource.DataSource {
	return &KubernetesRbacManifestDataSource{}
}

// KubernetesRbacManifestDataSource renders the read-only observer RBAC
// manifest — a pure function of its inputs (no stored state server-side).
type KubernetesRbacManifestDataSource struct {
	client *client.Client
}

type KubernetesRbacManifestDataSourceModel struct {
	SaName       types.String `tfsdk:"sa_name"`
	Namespace    types.String `tfsdk:"namespace"`
	Manifest     types.String `tfsdk:"manifest"`
	Instructions types.String `tfsdk:"instructions"`
}

func (d *KubernetesRbacManifestDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_rbac_manifest"
}

func (d *KubernetesRbacManifestDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The read-only RBAC manifest to apply on a cluster **before** " +
			"registering it with `cloudops_kubernetes_observe_cluster`. Apply the manifest " +
			"(`kubectl apply -f`) on the target cluster, build a kubeconfig from the resulting " +
			"ServiceAccount token, and pass that kubeconfig to the observe-cluster resource. " +
			"Pure render — nothing is stored server-side.",
		Attributes: map[string]schema.Attribute{
			"sa_name": schema.StringAttribute{
				MarkdownDescription: "ServiceAccount name. Defaults to `cloudops-observer`.",
				Optional:            true,
				Computed:            true,
			},
			"namespace": schema.StringAttribute{
				MarkdownDescription: "Namespace for the ServiceAccount. Defaults to `kube-system`.",
				Optional:            true,
				Computed:            true,
			},
			"manifest": schema.StringAttribute{
				MarkdownDescription: "YAML manifest to `kubectl apply` on the target cluster.",
				Computed:            true,
			},
			"instructions": schema.StringAttribute{
				MarkdownDescription: "Step-by-step instructions for producing the read-only kubeconfig.",
				Computed:            true,
			},
		},
	}
}

func (d *KubernetesRbacManifestDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *KubernetesRbacManifestDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data KubernetesRbacManifestDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	out, err := d.client.GetKubernetesRbacManifest(ctx,
		data.SaName.ValueString(), data.Namespace.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Failed to render RBAC manifest", err.Error())
		return
	}

	data.SaName = types.StringValue(out.SaName)
	data.Namespace = types.StringValue(out.Namespace)
	data.Manifest = types.StringValue(out.Manifest)
	data.Instructions = types.StringValue(out.Instructions)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
