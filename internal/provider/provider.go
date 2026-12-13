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
			"(create one under IAM → API tokens, or `POST /api/iam/api-tokens`).",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Tenant API base URL, e.g. `https://acme.cloud-ops.io`. " +
					"May also be set via the `CLOUDOPS_ENDPOINT` environment variable.",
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
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing endpoint",
			"Set the provider `endpoint` attribute or the CLOUDOPS_ENDPOINT environment variable "+
				"to your tenant base URL (e.g. https://acme.cloud-ops.io).")
	}

	token := data.Token.ValueString()
	if token == "" {
		token = os.Getenv("CLOUDOPS_API_TOKEN")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing API token",
			"Set the provider `token` attribute or the CLOUDOPS_API_TOKEN environment variable. "+
				"Create a token under IAM → API tokens in the tenant console.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if !strings.HasPrefix(token, client.TokenPrefix) {
		// Not fatal — future token formats may differ — but almost certainly a
		// pasted session cookie or wrong secret, so say something actionable.
		resp.Diagnostics.AddAttributeWarning(path.Root("token"), "Unexpected token format",
			fmt.Sprintf("Cloud-Ops API tokens normally start with %q. "+
				"If authentication fails, re-check that this is an API token, not a session cookie.",
				client.TokenPrefix))
	}

	cfg := client.Config{
		Endpoint:  endpoint,
		Token:     token,
		UserAgent: "terraform-provider-cloudops/" + p.version,
	}
	if !data.RequestTimeout.IsNull() {
		cfg.Timeout = time.Duration(data.RequestTimeout.ValueInt64()) * time.Second
	}
	if !data.RetryMax.IsNull() {
		cfg.RetryMax = int(data.RetryMax.ValueInt64())
	}

	c, err := client.New(cfg)
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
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
