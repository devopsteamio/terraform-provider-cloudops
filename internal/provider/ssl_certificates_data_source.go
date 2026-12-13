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
	_ datasource.DataSource              = &SSLCertificatesDataSource{}
	_ datasource.DataSourceWithConfigure = &SSLCertificatesDataSource{}
)

func init() { registerDataSource(NewSSLCertificatesDataSource) }

// NewSSLCertificatesDataSource registers data.cloudops_ssl_certificates.
func NewSSLCertificatesDataSource() datasource.DataSource {
	return &SSLCertificatesDataSource{}
}

// SSLCertificatesDataSource lists all tenant TLS certificates.
type SSLCertificatesDataSource struct {
	client *client.Client
}

type SSLCertificatesDataSourceModel struct {
	Certificates []edgeSSLCertDSItem `tfsdk:"certificates"`
}

// edgeSSLCertDSItem mirrors the list-endpoint item (SslCertificateResponse) —
// list items never carry cert_pem/chain_pem; read a single certificate (or
// the cloudops_ssl_certificate resource) for the PEMs.
type edgeSSLCertDSItem struct {
	ID                types.String `tfsdk:"id"`
	TenantID          types.String `tfsdk:"tenant_id"`
	Name              types.String `tfsdk:"name"`
	Domain            types.String `tfsdk:"domain"`
	SANs              types.List   `tfsdk:"sans"`
	CertType          types.String `tfsdk:"cert_type"`
	Status            types.String `tfsdk:"status"`
	StatusMessage     types.String `tfsdk:"status_message"`
	Issuer            types.String `tfsdk:"issuer"`
	NotBefore         types.String `tfsdk:"not_before"`
	NotAfter          types.String `tfsdk:"not_after"`
	AutoRenew         types.Bool   `tfsdk:"auto_renew"`
	ChallengeType     types.String `tfsdk:"challenge_type"`
	HTTPChallengeLBID types.String `tfsdk:"http_challenge_lb_id"`
	ContactEmail      types.String `tfsdk:"contact_email"`
	AcmeProvider      types.String `tfsdk:"acme_provider"`
	DaysUntilExpiry   types.Int64  `tfsdk:"days_until_expiry"`
	IsExpiringSoon    types.Bool   `tfsdk:"is_expiring_soon"`
	IsExpired         types.Bool   `tfsdk:"is_expired"`
	Challenges        types.List   `tfsdk:"challenges"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
}

func (d *SSLCertificatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssl_certificates"
}

func (d *SSLCertificatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All TLS certificates in the tenant certificate store, newest first. " +
			"The API offers no server-side filtering — filter client-side with a `for` expression. " +
			"List items never include PEM material; use the `cloudops_ssl_certificate` resource " +
			"(or `GET /api/ssl-certificates/{id}`) for `cert_pem`/`chain_pem`.",
		Attributes: map[string]schema.Attribute{
			"certificates": schema.ListNestedAttribute{
				MarkdownDescription: "Certificate list (created_at descending).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Certificate identifier (UUID).",
							Computed:            true,
						},
						"tenant_id": schema.StringAttribute{
							MarkdownDescription: "Owning tenant.",
							Computed:            true,
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Certificate name (unique per tenant).",
							Computed:            true,
						},
						"domain": schema.StringAttribute{
							MarkdownDescription: "Primary domain (CN).",
							Computed:            true,
						},
						"sans": schema.ListAttribute{
							MarkdownDescription: "Subject Alternative Names (null when empty).",
							ElementType:         types.StringType,
							Computed:            true,
						},
						"cert_type": schema.StringAttribute{
							MarkdownDescription: "API certificate type: `self_signed`, `uploaded`, or `letsencrypt`.",
							Computed:            true,
						},
						"status": schema.StringAttribute{
							MarkdownDescription: "Certificate status (`active`, `validation_pending`, `error`, ...).",
							Computed:            true,
						},
						"status_message": schema.StringAttribute{
							MarkdownDescription: "Human-readable status detail.",
							Computed:            true,
						},
						"issuer": schema.StringAttribute{
							MarkdownDescription: "Certificate issuer.",
							Computed:            true,
						},
						"not_before": schema.StringAttribute{
							MarkdownDescription: "Validity start (RFC 3339).",
							Computed:            true,
						},
						"not_after": schema.StringAttribute{
							MarkdownDescription: "Validity end (RFC 3339).",
							Computed:            true,
						},
						"auto_renew": schema.BoolAttribute{
							MarkdownDescription: "Whether the certificate auto-renews (Let's Encrypt only).",
							Computed:            true,
						},
						"challenge_type": schema.StringAttribute{
							MarkdownDescription: "ACME challenge type (`dns-01`/`http-01`), null for non-ACME.",
							Computed:            true,
						},
						"http_challenge_lb_id": schema.StringAttribute{
							MarkdownDescription: "Load balancer serving `http-01` tokens, if any.",
							Computed:            true,
						},
						"contact_email": schema.StringAttribute{
							MarkdownDescription: "ACME account contact email, null for non-ACME.",
							Computed:            true,
						},
						"acme_provider": schema.StringAttribute{
							MarkdownDescription: "`letsencrypt` or `letsencrypt_staging`, null for non-ACME.",
							Computed:            true,
						},
						"days_until_expiry": schema.Int64Attribute{
							MarkdownDescription: "Days until `not_after` (server-computed).",
							Computed:            true,
						},
						"is_expiring_soon": schema.BoolAttribute{
							MarkdownDescription: "True when the certificate expires within 30 days.",
							Computed:            true,
						},
						"is_expired": schema.BoolAttribute{
							MarkdownDescription: "True when the certificate is past `not_after`.",
							Computed:            true,
						},
						"challenges": schema.ListNestedAttribute{
							MarkdownDescription: "ACME validation challenges (empty for non-ACME certificates).",
							Computed:            true,
							NestedObject:        edgeChallengeDataSourceNestedObject(),
						},
						"created_at": schema.StringAttribute{
							MarkdownDescription: "Creation timestamp.",
							Computed:            true,
						},
						"updated_at": schema.StringAttribute{
							MarkdownDescription: "Last update timestamp.",
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

func edgeChallengeDataSourceNestedObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Challenge identifier (UUID).",
				Computed:            true,
			},
			"certificate_id": schema.StringAttribute{
				MarkdownDescription: "Parent certificate UUID.",
				Computed:            true,
			},
			"challenge_type": schema.StringAttribute{
				MarkdownDescription: "`dns-01` or `http-01`.",
				Computed:            true,
			},
			"identifier": schema.StringAttribute{
				MarkdownDescription: "Domain the challenge validates.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Challenge status: `pending`, `valid`, or `invalid`.",
				Computed:            true,
			},
			"dns_record_name": schema.StringAttribute{
				MarkdownDescription: "TXT record name to publish, for `dns-01`.",
				Computed:            true,
			},
			"dns_record_value": schema.StringAttribute{
				MarkdownDescription: "TXT record content to publish, for `dns-01`.",
				Computed:            true,
			},
			"http_path": schema.StringAttribute{
				MarkdownDescription: "Well-known path to serve, for `http-01`.",
				Computed:            true,
			},
			"http_content": schema.StringAttribute{
				MarkdownDescription: "Token content the path must return, for `http-01`.",
				Computed:            true,
			},
			"verified_at": schema.StringAttribute{
				MarkdownDescription: "When the challenge validated (null while pending).",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp.",
				Computed:            true,
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp.",
				Computed:            true,
			},
		},
	}
}

func (d *SSLCertificatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SSLCertificatesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	certs, err := d.client.ListSSLCertificates(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list SSL certificates", err.Error())
		return
	}

	data := SSLCertificatesDataSourceModel{Certificates: make([]edgeSSLCertDSItem, 0, len(certs))}
	for i := range certs {
		c := &certs[i]
		challenges, diags := edgeChallengesToList(c.Challenges)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Certificates = append(data.Certificates, edgeSSLCertDSItem{
			ID:                types.StringValue(c.ID),
			TenantID:          types.StringValue(c.TenantID),
			Name:              types.StringValue(c.Name),
			Domain:            types.StringValue(c.Domain),
			SANs:              edgeStringSliceToList(c.SANs),
			CertType:          types.StringValue(c.CertType),
			Status:            types.StringValue(c.Status),
			StatusMessage:     edgeStrPtrOrNull(c.StatusMessage),
			Issuer:            edgeStrPtrOrNull(c.Issuer),
			NotBefore:         edgeStrPtrOrNull(c.NotBefore),
			NotAfter:          edgeStrPtrOrNull(c.NotAfter),
			AutoRenew:         types.BoolValue(c.AutoRenew),
			ChallengeType:     edgeStrPtrOrNull(c.ChallengeType),
			HTTPChallengeLBID: edgeStrPtrOrNull(c.HTTPChallengeLBID),
			ContactEmail:      edgeStrPtrOrNull(c.ContactEmail),
			AcmeProvider:      edgeStrPtrOrNull(c.AcmeProvider),
			DaysUntilExpiry:   int64OrNull(c.DaysUntilExpiry),
			IsExpiringSoon:    types.BoolValue(c.IsExpiringSoon),
			IsExpired:         types.BoolValue(c.IsExpired),
			Challenges:        challenges,
			CreatedAt:         types.StringValue(c.CreatedAt),
			UpdatedAt:         types.StringValue(c.UpdatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
