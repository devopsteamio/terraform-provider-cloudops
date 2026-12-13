package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &CustomDomainResource{}
	_ resource.ResourceWithConfigure      = &CustomDomainResource{}
	_ resource.ResourceWithImportState    = &CustomDomainResource{}
	_ resource.ResourceWithValidateConfig = &CustomDomainResource{}
)

func init() { registerResource(NewCustomDomainResource) }

// NewCustomDomainResource registers cloudops_custom_domain.
func NewCustomDomainResource() resource.Resource {
	return &CustomDomainResource{}
}

// CustomDomainResource manages a user-provided domain pointed at the tenant.
type CustomDomainResource struct {
	client *client.Client
}

type CustomDomainResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Domain            types.String `tfsdk:"domain"`
	TenantID          types.String `tfsdk:"tenant_id"`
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

// edgeDomainPattern mirrors the server-side format check. The server also
// lowercases input before validating; the provider requires lowercase up
// front so state always matches configuration.
var edgeDomainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

func (r *CustomDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_domain"
}

func (r *CustomDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom domain attached to the tenant. Creating it registers the " +
			"domain in `pending_verification` and returns the CNAME target you must publish " +
			"(`target_cname`). Verification is **not** automatic: publish a CNAME from your domain " +
			"to `target_cname`, then trigger verification via the console or " +
			"`POST /api/custom-domains/{id}/verify`.\n\n" +
			"The API has **no update endpoint** — changing `domain` forces replacement. The " +
			"`status` and `ssl_status` lifecycles run out-of-band (verify action, background " +
			"re-verification); they are computed attributes that refresh silently without drift errors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Custom domain identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "Fully-qualified domain name, lowercase (4-255 chars). " +
					"`*.cloud-ops.io` domains are rejected. Changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"verification_type": schema.StringAttribute{
				MarkdownDescription: "How ownership is verified (always `cname` today).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"verification_value": schema.StringAttribute{
				MarkdownDescription: "The CNAME target to publish (same as `target_cname`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Domain status: `pending_verification` → `verified` (via the " +
					"out-of-band verify action) → `active`; `dns_failed` after 3 consecutive " +
					"background re-verification failures. Transitions happen outside Terraform.",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable DNS failure reason, if any.",
				Computed:            true,
			},
			"ssl_status": schema.StringAttribute{
				MarkdownDescription: "TLS provisioning status for the domain (starts `none`; " +
					"driven outside this resource).",
				Computed: true,
			},
			"target_cname": schema.StringAttribute{
				MarkdownDescription: "Publish a CNAME record from `domain` to this value to verify ownership.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"dns_check_failures": schema.Int64Attribute{
				MarkdownDescription: "Consecutive background re-verification failures (3 → `dns_failed`).",
				Computed:            true,
			},
			"last_verified_at": schema.StringAttribute{
				MarkdownDescription: "When ownership was last verified (RFC 3339), null if never.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp.",
				Computed:            true,
			},
		},
	}
}

func (r *CustomDomainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig rejects domains the API would reject — and uppercase input,
// which the API silently lowercases (that normalization would otherwise make
// state disagree with configuration).
func (r *CustomDomainResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg CustomDomainResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Domain.IsNull() || cfg.Domain.IsUnknown() {
		return
	}
	domain := cfg.Domain.ValueString()
	if len(domain) < 4 || len(domain) > 255 {
		resp.Diagnostics.AddAttributeError(path.Root("domain"), "Invalid domain",
			"`domain` must be 4-255 characters.")
		return
	}
	if domain != strings.ToLower(domain) {
		resp.Diagnostics.AddAttributeError(path.Root("domain"), "Domain must be lowercase",
			fmt.Sprintf("The API normalizes domains to lowercase; use %q instead of %q so "+
				"Terraform state matches your configuration.", strings.ToLower(domain), domain))
		return
	}
	if !edgeDomainPattern.MatchString(domain) {
		resp.Diagnostics.AddAttributeError(path.Root("domain"), "Invalid domain",
			fmt.Sprintf("%q is not a valid domain name (letters, digits, hyphens, at least one dot).", domain))
		return
	}
	if strings.HasSuffix(domain, ".cloud-ops.io") {
		resp.Diagnostics.AddAttributeError(path.Root("domain"), "Reserved domain",
			"`*.cloud-ops.io` subdomains cannot be used as custom domains.")
	}
}

func (r *CustomDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CustomDomainResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.CreateCustomDomain(ctx, client.CustomDomainCreate{
		Domain: plan.Domain.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create custom domain", err.Error())
		return
	}
	edgeCustomDomainToModel(created, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *CustomDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CustomDomainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	domain, err := r.client.GetCustomDomain(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read custom domain", err.Error())
		return
	}
	edgeCustomDomainToModel(domain, &state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *CustomDomainResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// The API has no update endpoint; `domain` (the only input) carries
	// RequiresReplace, so the framework should never route an update here.
	resp.Diagnostics.AddError("Custom domains cannot be updated in place",
		"The Cloud-Ops API has no update endpoint for custom domains; changing the domain forces "+
			"replacement. Reaching this code is a provider bug.")
}

func (r *CustomDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CustomDomainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteCustomDomain(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete custom domain", err.Error())
	}
}

func (r *CustomDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func edgeCustomDomainToModel(d *client.CustomDomain, m *CustomDomainResourceModel) {
	m.ID = types.StringValue(d.ID)
	m.Domain = types.StringValue(d.Domain)
	m.TenantID = types.StringValue(d.TenantID)
	m.VerificationType = types.StringValue(d.VerificationType)
	m.VerificationValue = types.StringValue(d.VerificationValue)
	m.Status = types.StringValue(d.Status)
	m.StatusMessage = edgeStrPtrOrNull(d.StatusMessage)
	m.SSLStatus = types.StringValue(d.SSLStatus)
	m.TargetCNAME = types.StringValue(d.TargetCNAME)
	m.DNSCheckFailures = types.Int64Value(int64(d.DNSCheckFailures))
	m.LastVerifiedAt = edgeStrPtrOrNull(d.LastVerifiedAt)
	m.CreatedAt = types.StringValue(d.CreatedAt)
	m.UpdatedAt = types.StringValue(d.UpdatedAt)
}
