// Package provider implements the cloudops Terraform provider.
package provider

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// Ensure CloudOpsProvider satisfies various provider interfaces.
var _ provider.Provider = &CloudOpsProvider{}

// CloudOpsProvider defines the provider implementation.
type CloudOpsProvider struct {
	// version is "dev" for local builds, the release version otherwise.
	version string
}

// CloudOpsProviderModel maps the provider schema to Go types.
type CloudOpsProviderModel struct {
	Endpoint       types.String `tfsdk:"endpoint"`
	Token          types.String `tfsdk:"token"`
	RequestTimeout types.Int64  `tfsdk:"request_timeout_seconds"`
	RetryMax       types.Int64  `tfsdk:"retry_max"`

	ControlPlaneEndpoint types.String `tfsdk:"control_plane_endpoint"`
	ControlPlaneToken    types.String `tfsdk:"control_plane_token"`
}

// New returns a provider constructor bound to the build version.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CloudOpsProvider{version: version}
	}
}

func (p *CloudOpsProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cloudops"
	resp.Version = p.version
}

func (p *CloudOpsProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage Cloud-Ops tenant infrastructure — servers, VMs, networking, " +
			"storage, databases, and IAM — declaratively. Authenticate with a tenant API token " +
			"(create one under IAM → API tokens, or `POST /api/iam/api-tokens`). Marketplace " +
			"listings are managed on the control plane with an org API token " +
			"(`control_plane_token`); a configuration that only manages listings needs no tenant " +
			"`endpoint` or `token`.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Tenant API base URL, e.g. `https://acme.cloud-ops.io`. " +
					"May also be set via the `CLOUDOPS_ENDPOINT` environment variable. Required by " +
					"every tenant resource and data source; not needed for `cloudops_marketplace_*`.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "Cloud-Ops API token (`cop_...`). May also be set via the " +
					"`CLOUDOPS_API_TOKEN` environment variable. Treat as a secret.",
				Optional:  true,
				Sensitive: true,
			},
			"request_timeout_seconds": schema.Int64Attribute{
				MarkdownDescription: "Per-request timeout in seconds. Defaults to `60`.",
				Optional:            true,
			},
			"retry_max": schema.Int64Attribute{
				MarkdownDescription: "Maximum retries for idempotent requests on 429/5xx. Defaults to `4`.",
				Optional:            true,
			},
			"control_plane_endpoint": schema.StringAttribute{
				MarkdownDescription: "Control-plane base URL for the marketplace resources. Defaults to " +
					"`https://cloud-ops.io`. May also be set via the `CLOUDOPS_CP_ENDPOINT` environment variable.",
				Optional: true,
			},
			"control_plane_token": schema.StringAttribute{
				MarkdownDescription: "Org API token (`cpt_...`) for the marketplace resources " +
					"(`cloudops_marketplace_*`). Create one under Developers → Control-plane API tokens; " +
					"tick **Change listings** for a token that must write. May also be set via the " +
					"`CLOUDOPS_CP_TOKEN` environment variable. Treat as a secret.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *CloudOpsProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data CloudOpsProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := data.Endpoint.ValueString()
	if endpoint == "" {
		endpoint = os.Getenv("CLOUDOPS_ENDPOINT")
	}
	token := data.Token.ValueString()
	if token == "" {
		token = os.Getenv("CLOUDOPS_API_TOKEN")
	}
	cpEndpoint := data.ControlPlaneEndpoint.ValueString()
	if cpEndpoint == "" {
		cpEndpoint = os.Getenv("CLOUDOPS_CP_ENDPOINT")
	}
	cpToken := data.ControlPlaneToken.ValueString()
	if cpToken == "" {
		cpToken = os.Getenv("CLOUDOPS_CP_TOKEN")
	}

	timeout := time.Duration(0)
	if !data.RequestTimeout.IsNull() {
		timeout = time.Duration(data.RequestTimeout.ValueInt64()) * time.Second
	}
	retryMax := 0
	if !data.RetryMax.IsNull() {
		retryMax = int(data.RetryMax.ValueInt64())
	}
	userAgent := "terraform-provider-cloudops/" + p.version

	// Nothing configured at all: keep the long-standing configure-time errors,
	// now naming both ways to authenticate.
	if endpoint == "" && token == "" && cpToken == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing endpoint",
			"Set the provider `endpoint` attribute or the CLOUDOPS_ENDPOINT environment variable "+
				"to your tenant base URL (e.g. https://acme.cloud-ops.io). A configuration that only "+
				"manages marketplace listings needs `control_plane_token` (or CLOUDOPS_CP_TOKEN) instead.")
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing API token",
			"Set the provider `token` attribute or the CLOUDOPS_API_TOKEN environment variable. "+
				"Create a token under IAM → API tokens in the tenant console.")
		return
	}

	var c *client.Client
	if endpoint == "" || token == "" {
		// A tenant resource used with this provider fails at plan/apply time with
		// this message; the marketplace resources do not need the tenant API.
		var missing []string
		if endpoint == "" {
			missing = append(missing, "`endpoint` (or CLOUDOPS_ENDPOINT)")
		}
		if token == "" {
			missing = append(missing, "`token` (or CLOUDOPS_API_TOKEN)")
		}
		c = client.Unconfigured(fmt.Errorf("the provider's tenant API is not configured: set %s. "+
			"Tenant resources and data sources need it; only cloudops_marketplace_* work without it",
			strings.Join(missing, " and ")))
	} else {
		if !strings.HasPrefix(token, client.TokenPrefix) {
			// Not fatal — future token formats may differ — but almost certainly a
			// pasted session cookie or wrong secret, so say something actionable.
			resp.Diagnostics.AddAttributeWarning(path.Root("token"), "Unexpected token format",
				fmt.Sprintf("Cloud-Ops API tokens normally start with %q. "+
					"If authentication fails, re-check that this is an API token, not a session cookie.",
					client.TokenPrefix))
		}
		var err error
		c, err = client.New(client.Config{
			Endpoint:  endpoint,
			Token:     token,
			UserAgent: userAgent,
			Timeout:   timeout,
			RetryMax:  retryMax,
		})
		if err != nil {
			resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
			return
		}
	}

	if cpToken == "" {
		c.SetMarketplace(nil, fmt.Errorf("the provider's `control_plane_token` is not set (or "+
			"CLOUDOPS_CP_TOKEN). The cloudops_marketplace_* resources use an org API token (%s...): "+
			"create one in the console under Developers → Control-plane API tokens", client.ControlPlaneTokenPrefix))
	} else {
		if strings.HasPrefix(cpToken, client.TokenPrefix) {
			resp.Diagnostics.AddAttributeWarning(path.Root("control_plane_token"), "Tenant token given as control-plane token",
				fmt.Sprintf("`control_plane_token` looks like a tenant API token (%q). The marketplace "+
					"resources need an org API token, which starts with %q.", client.TokenPrefix, client.ControlPlaneTokenPrefix))
		} else if !strings.HasPrefix(cpToken, client.ControlPlaneTokenPrefix) {
			resp.Diagnostics.AddAttributeWarning(path.Root("control_plane_token"), "Unexpected token format",
				fmt.Sprintf("Org API tokens normally start with %q. If authentication fails, re-check that "+
					"this is a control-plane API token, not a tenant token or a session cookie.",
					client.ControlPlaneTokenPrefix))
		}
		m, err := client.NewMarketplace(client.MarketplaceConfig{
			Endpoint:  cpEndpoint,
			Token:     cpToken,
			UserAgent: userAgent,
			Timeout:   timeout,
			RetryMax:  retryMax,
		})
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("control_plane_endpoint"), "Invalid control-plane configuration", err.Error())
			return
		}
		c.SetMarketplace(m, nil)
	}

	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *CloudOpsProvider) Resources(_ context.Context) []func() resource.Resource {
	return resourceConstructors
}

func (p *CloudOpsProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return dataSourceConstructors
}
