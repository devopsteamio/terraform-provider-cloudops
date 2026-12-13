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
	_ datasource.DataSource              = &CustomDomainsDataSource{}
	_ datasource.DataSourceWithConfigure = &CustomDomainsDataSource{}
)

func init() { registerDataSource(NewCustomDomainsDataSource) }

// NewCustomDomainsDataSource registers data.cloudops_custom_domains.
func NewCustomDomainsDataSource() datasource.DataSource {
	return &CustomDomainsDataSource{}
}

// CustomDomainsDataSource lists all tenant custom domains.
type CustomDomainsDataSource struct {
	client *client.Client
}

type CustomDomainsDataSourceModel struct {
	Domains []edgeCustomDomainDSItem `tfsdk:"domains"`
}

// edgeCustomDomainDSItem mirrors CustomDomainResponse.
type edgeCustomDomainDSItem struct {
	ID                types.String `tfsdk:"id"`
	TenantID          types.String `tfsdk:"tenant_id"`
	Domain            types.String `tfsdk:"domain"`
	VerificationType  types.String `tfsdk:"verification_type"`
	VerificationValue types.String `tfsdk:"verification_value"`
	Status            types.String `tfsdk:"status"`
	StatusMessage     types.String `tfsdk:"status_message"`
	SSLStatus         types.String `tfsdk:"ssl_status"`
	TargetCNAME       types.String `tfsdk:"target_cname"`
	DNSCheckFailures  types.Int64  `tfsdk:"dns_check_failures"`
	LastVerifiedAt    types.String `tfsdk:"last_verified_at"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
}

func (d *CustomDomainsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_domains"
}

func (d *CustomDomainsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "All custom domains registered for the tenant, newest first. The API " +
			"offers no server-side filtering — look a domain up client-side with a `for` expression.",
		Attributes: map[string]schema.Attribute{
			"domains": schema.ListNestedAttribute{
				MarkdownDescription: "Custom domain list (created_at descending).",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Custom domain identifier (UUID).",
							Computed:            true,
						},
						"tenant_id": schema.StringAttribute{
							MarkdownDescription: "Owning tenant.",
							Computed:            true,
						},
						"domain": schema.StringAttribute{
							MarkdownDescription: "Fully-qualified domain name (lowercase).",
							Computed:            true,
						},
						"verification_type": schema.StringAttribute{
							MarkdownDescription: "How ownership is verified (always `cname` today).",
							Computed:            true,
						},
						"verification_value": schema.StringAttribute{
							MarkdownDescription: "The CNAME target to publish (same as `target_cname`).",
							Computed:            true,
						},
						"status": schema.StringAttribute{
							MarkdownDescription: "Domain status (`pending_verification`, `verified`, `active`, `dns_failed`).",
							Computed:            true,
						},
						"status_message": schema.StringAttribute{
							MarkdownDescription: "Human-readable DNS failure reason, if any.",
							Computed:            true,
						},
						"ssl_status": schema.StringAttribute{
							MarkdownDescription: "TLS provisioning status for the domain.",
							Computed:            true,
						},
						"target_cname": schema.StringAttribute{
							MarkdownDescription: "CNAME target proving ownership.",
							Computed:            true,
						},
						"dns_check_failures": schema.Int64Attribute{
							MarkdownDescription: "Consecutive background re-verification failures.",
							Computed:            true,
						},
						"last_verified_at": schema.StringAttribute{
							MarkdownDescription: "When ownership was last verified (RFC 3339), null if never.",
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
				},
			},
		},
	}
}

func (d *CustomDomainsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *CustomDomainsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	domains, err := d.client.ListCustomDomains(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list custom domains", err.Error())
		return
	}

	data := CustomDomainsDataSourceModel{Domains: make([]edgeCustomDomainDSItem, 0, len(domains))}
	for i := range domains {
		dom := &domains[i]
		data.Domains = append(data.Domains, edgeCustomDomainDSItem{
			ID:                types.StringValue(dom.ID),
			TenantID:          types.StringValue(dom.TenantID),
			Domain:            types.StringValue(dom.Domain),
			VerificationType:  types.StringValue(dom.VerificationType),
			VerificationValue: types.StringValue(dom.VerificationValue),
			Status:            types.StringValue(dom.Status),
			StatusMessage:     edgeStrPtrOrNull(dom.StatusMessage),
			SSLStatus:         types.StringValue(dom.SSLStatus),
			TargetCNAME:       types.StringValue(dom.TargetCNAME),
			DNSCheckFailures:  types.Int64Value(int64(dom.DNSCheckFailures)),
			LastVerifiedAt:    edgeStrPtrOrNull(dom.LastVerifiedAt),
			CreatedAt:         types.StringValue(dom.CreatedAt),
			UpdatedAt:         types.StringValue(dom.UpdatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
