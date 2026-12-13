package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &SSLCertificateResource{}
	_ resource.ResourceWithConfigure      = &SSLCertificateResource{}
	_ resource.ResourceWithImportState    = &SSLCertificateResource{}
	_ resource.ResourceWithValidateConfig = &SSLCertificateResource{}
)

func init() { registerResource(NewSSLCertificateResource) }

// NewSSLCertificateResource registers cloudops_ssl_certificate.
func NewSSLCertificateResource() resource.Resource {
	return &SSLCertificateResource{}
}

// SSLCertificateResource manages a TLS certificate (self-signed, uploaded, or
// Let's Encrypt) in the tenant certificate store.
type SSLCertificateResource struct {
	client *client.Client
}

type SSLCertificateResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Type              types.String `tfsdk:"type"`
	Name              types.String `tfsdk:"name"`
	Domain            types.String `tfsdk:"domain"`
	SANs              types.List   `tfsdk:"sans"`
	Days              types.Int64  `tfsdk:"days"`
	CertPEM           types.String `tfsdk:"cert_pem"`
	KeyPEM            types.String `tfsdk:"key_pem"`
	ChainPEM          types.String `tfsdk:"chain_pem"`
	ContactEmail      types.String `tfsdk:"contact_email"`
	ChallengeType     types.String `tfsdk:"challenge_type"`
	HTTPChallengeLBID types.String `tfsdk:"http_challenge_lb_id"`
	UseStaging        types.Bool   `tfsdk:"use_staging"`
	AutoRenew         types.Bool   `tfsdk:"auto_renew"`
	TenantID          types.String `tfsdk:"tenant_id"`
	Status            types.String `tfsdk:"status"`
	StatusMessage     types.String `tfsdk:"status_message"`
	Issuer            types.String `tfsdk:"issuer"`
	NotBefore         types.String `tfsdk:"not_before"`
	NotAfter          types.String `tfsdk:"not_after"`
	AcmeProvider      types.String `tfsdk:"acme_provider"`
	DaysUntilExpiry   types.Int64  `tfsdk:"days_until_expiry"`
	IsExpiringSoon    types.Bool   `tfsdk:"is_expiring_soon"`
	IsExpired         types.Bool   `tfsdk:"is_expired"`
	Challenges        types.List   `tfsdk:"challenges"`
	CreatedAt         types.String `tfsdk:"created_at"`
	UpdatedAt         types.String `tfsdk:"updated_at"`
}

// Certificate type values accepted by the `type` attribute, and their
// mapping to the API's cert_type ("upload" is stored as "uploaded").
const (
	edgeCertTypeSelfSigned  = "self_signed"
	edgeCertTypeUpload      = "upload"
	edgeCertTypeLetsEncrypt = "letsencrypt"
)

// edgeCertTypeToTF maps the API cert_type to the resource's `type` value.
func edgeCertTypeToTF(apiCertType string) string {
	if apiCertType == "uploaded" {
		return edgeCertTypeUpload
	}
	return apiCertType
}

func (r *SSLCertificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssl_certificate"
}

func (r *SSLCertificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A TLS certificate in the tenant certificate store, usable by load " +
			"balancer listeners. `type` selects how the certificate is obtained: `self_signed` " +
			"(generated server-side), `upload` (bring your own cert + key), or `letsencrypt` " +
			"(ACME order — returns validation challenges).\n\n" +
			"The API has **no update endpoint** for certificates: every input change forces " +
			"replacement. The private key is sealed server-side and never returned. For " +
			"`letsencrypt` certificates the ACME **verify** and **renew** actions are *not* " +
			"modeled by this resource — after publishing the challenge records from `challenges`, " +
			"complete validation via the console or `POST /api/ssl-certificates/{id}/verify`. " +
			"Auto-renewal rotates `cert_pem`/`not_after` outside Terraform; those attributes are " +
			"computed and refresh silently without drift errors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Certificate identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "How the certificate is obtained: `self_signed`, `upload`, or " +
					"`letsencrypt`. Changing this forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Certificate name, unique per tenant (1-255 chars, `^[a-zA-Z0-9_.-]+$`). " +
					"Immutable — changing it forces replacement.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"domain": schema.StringAttribute{
				MarkdownDescription: "Primary domain (CN). Required for `self_signed` and `letsencrypt`; " +
					"computed (parsed from `cert_pem`) for `upload`. Changing it forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"sans": schema.ListAttribute{
				MarkdownDescription: "Subject Alternative Names. Optional input for `self_signed` " +
					"(IPs allowed) and `letsencrypt` (IP entries are silently dropped by the ACME " +
					"flow); computed (parsed from `cert_pem`) for `upload`. Changing it forces replacement.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.RequiresReplace(),
					listplanmodifier.UseStateForUnknown(),
				},
			},
			"days": schema.Int64Attribute{
				MarkdownDescription: "Validity in days for `self_signed` certificates (1-3650, API " +
					"default 365). Create-only: the API does not echo it back, so it is kept from " +
					"configuration and is empty after import. Changing it forces replacement.",
				Optional:      true,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"cert_pem": schema.StringAttribute{
				MarkdownDescription: "Certificate PEM. Required input for `upload`; computed output " +
					"for `self_signed` and `letsencrypt` (null for `letsencrypt` until validation " +
					"completes out-of-band). Changing a configured value forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"key_pem": schema.StringAttribute{
				MarkdownDescription: "Private key PEM for `upload` (must match `cert_pem`). " +
					"**Write-only**: accepted at create, sealed server-side, and never returned by " +
					"the API — Terraform keeps the configured value in state (marked sensitive) but " +
					"cannot detect server-side drift. Empty after import. Changing it forces replacement.",
				Optional:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"chain_pem": schema.StringAttribute{
				MarkdownDescription: "Intermediate chain PEM. Optional input for `upload`; computed " +
					"for `letsencrypt` after validation. Changing a configured value forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"contact_email": schema.StringAttribute{
				MarkdownDescription: "ACME account contact email (required for `letsencrypt`). " +
					"Changing it forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"challenge_type": schema.StringAttribute{
				MarkdownDescription: "ACME challenge type for `letsencrypt`: `dns-01` or `http-01`. " +
					"Changing it forces replacement.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"http_challenge_lb_id": schema.StringAttribute{
				MarkdownDescription: "Load balancer (UUID) that serves `http-01` challenge tokens. " +
					"Only meaningful for `letsencrypt` with `challenge_type = \"http-01\"`. " +
					"Changing it forces replacement. Must be the canonical lowercase hyphenated " +
					"UUID form — the API normalizes to it, and any other spelling would make " +
					"refresh rewrite this force-new attribute and destroy/recreate the certificate.",
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`),
						"must be a canonical lowercase hyphenated UUID",
					),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"use_staging": schema.BoolAttribute{
				MarkdownDescription: "Use the Let's Encrypt staging directory (API default `false`). " +
					"Create-only: not echoed by the API (reflected via `acme_provider`), kept from " +
					"configuration, empty after import. Changing it forces replacement.",
				Optional:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"auto_renew": schema.BoolAttribute{
				MarkdownDescription: "Auto-renew before expiry (`letsencrypt` only, API default `true`; " +
					"always `false` for other types). The API has no endpoint to toggle it later, so " +
					"changing it forces replacement. Only `http-01` certificates renew unattended; " +
					"`dns-01` renewal needs manual DNS updates.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplace(),
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Owning tenant.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Certificate status: `active` immediately for `self_signed`/`upload`; " +
					"`validation_pending` → `active`/`error` for `letsencrypt` (transitions happen " +
					"out-of-band via the verify action).",
				Computed: true,
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable status detail (e.g. ACME failure reason).",
				Computed:            true,
			},
			"issuer": schema.StringAttribute{
				MarkdownDescription: "Certificate issuer.",
				Computed:            true,
			},
			"not_before": schema.StringAttribute{
				MarkdownDescription: "Validity start (RFC 3339). Null for `letsencrypt` until finalized.",
				Computed:            true,
			},
			"not_after": schema.StringAttribute{
				MarkdownDescription: "Validity end (RFC 3339). Null for `letsencrypt` until finalized.",
				Computed:            true,
			},
			"acme_provider": schema.StringAttribute{
				MarkdownDescription: "ACME directory used: `letsencrypt` or `letsencrypt_staging`. " +
					"Null for non-ACME certificates.",
				Computed: true,
			},
			"days_until_expiry": schema.Int64Attribute{
				MarkdownDescription: "Days until `not_after` (server-computed, changes over time).",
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
				MarkdownDescription: "ACME validation challenges (`letsencrypt` only; empty otherwise). " +
					"For `dns-01`, publish a TXT record `dns_record_name` = `dns_record_value` for " +
					"each entry, then complete validation out-of-band.",
				Computed:     true,
				NestedObject: edgeChallengeResourceNestedObject(),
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

func edgeChallengeResourceNestedObject() schema.NestedAttributeObject {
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
				MarkdownDescription: "TXT record name to publish (`_acme-challenge.<identifier>`), for `dns-01`.",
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

func (r *SSLCertificateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig enforces the per-type input contract (the schema alone
// cannot express "required when type = X").
func (r *SSLCertificateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg SSLCertificateResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !cfg.Days.IsNull() && !cfg.Days.IsUnknown() {
		if d := cfg.Days.ValueInt64(); d < 1 || d > 3650 {
			resp.Diagnostics.AddAttributeError(path.Root("days"), "Invalid days",
				"`days` must be between 1 and 3650.")
		}
	}
	if !cfg.ChallengeType.IsNull() && !cfg.ChallengeType.IsUnknown() {
		if v := cfg.ChallengeType.ValueString(); v != "dns-01" && v != "http-01" {
			resp.Diagnostics.AddAttributeError(path.Root("challenge_type"), "Invalid challenge type",
				fmt.Sprintf("`challenge_type` must be \"dns-01\" or \"http-01\", got %q.", v))
		}
	}

	if cfg.Type.IsUnknown() || cfg.Type.IsNull() {
		return // cannot check type-specific rules until the value is known
	}
	certType := cfg.Type.ValueString()

	requireAttr := func(name string, isNull bool) {
		if isNull {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing required attribute",
				fmt.Sprintf("`%s` is required when type = %q.", name, certType))
		}
	}
	forbidAttr := func(name string, isNull bool) {
		if !isNull {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid attribute for certificate type",
				fmt.Sprintf("`%s` must not be set when type = %q.", name, certType))
		}
	}

	switch certType {
	case edgeCertTypeSelfSigned:
		requireAttr("domain", cfg.Domain.IsNull())
		forbidAttr("cert_pem", cfg.CertPEM.IsNull())
		forbidAttr("key_pem", cfg.KeyPEM.IsNull())
		forbidAttr("chain_pem", cfg.ChainPEM.IsNull())
		forbidAttr("contact_email", cfg.ContactEmail.IsNull())
		forbidAttr("challenge_type", cfg.ChallengeType.IsNull())
		forbidAttr("http_challenge_lb_id", cfg.HTTPChallengeLBID.IsNull())
		forbidAttr("use_staging", cfg.UseStaging.IsNull())
		forbidAttr("auto_renew", cfg.AutoRenew.IsNull())
	case edgeCertTypeUpload:
		requireAttr("cert_pem", cfg.CertPEM.IsNull())
		requireAttr("key_pem", cfg.KeyPEM.IsNull())
		forbidAttr("domain", cfg.Domain.IsNull())
		forbidAttr("sans", cfg.SANs.IsNull())
		forbidAttr("days", cfg.Days.IsNull())
		forbidAttr("contact_email", cfg.ContactEmail.IsNull())
		forbidAttr("challenge_type", cfg.ChallengeType.IsNull())
		forbidAttr("http_challenge_lb_id", cfg.HTTPChallengeLBID.IsNull())
		forbidAttr("use_staging", cfg.UseStaging.IsNull())
		forbidAttr("auto_renew", cfg.AutoRenew.IsNull())
	case edgeCertTypeLetsEncrypt:
		requireAttr("domain", cfg.Domain.IsNull())
		requireAttr("contact_email", cfg.ContactEmail.IsNull())
		requireAttr("challenge_type", cfg.ChallengeType.IsNull())
		forbidAttr("cert_pem", cfg.CertPEM.IsNull())
		forbidAttr("key_pem", cfg.KeyPEM.IsNull())
		forbidAttr("chain_pem", cfg.ChainPEM.IsNull())
		forbidAttr("days", cfg.Days.IsNull())
	default:
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Invalid certificate type",
			fmt.Sprintf("`type` must be one of \"self_signed\", \"upload\", \"letsencrypt\"; got %q.", certType))
	}
}

func (r *SSLCertificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SSLCertificateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created *client.SSLCertificate
	var err error
	switch plan.Type.ValueString() {
	case edgeCertTypeSelfSigned:
		in := client.SelfSignedCertCreate{
			Name:   plan.Name.ValueString(),
			Domain: plan.Domain.ValueString(),
			SANs:   edgeListToStringSlice(ctx, plan.SANs, &resp.Diagnostics),
		}
		if !plan.Days.IsNull() {
			in.Days = ptr(int(plan.Days.ValueInt64()))
		}
		if resp.Diagnostics.HasError() {
			return
		}
		created, err = r.client.CreateSelfSignedCertificate(ctx, in)
	case edgeCertTypeUpload:
		in := client.UploadCertCreate{
			Name:    plan.Name.ValueString(),
			CertPEM: plan.CertPEM.ValueString(),
			KeyPEM:  plan.KeyPEM.ValueString(),
		}
		if !plan.ChainPEM.IsNull() && !plan.ChainPEM.IsUnknown() {
			in.ChainPEM = ptr(plan.ChainPEM.ValueString())
		}
		created, err = r.client.CreateUploadedCertificate(ctx, in)
	case edgeCertTypeLetsEncrypt:
		in := client.LetsEncryptCertCreate{
			Name:          plan.Name.ValueString(),
			Domain:        plan.Domain.ValueString(),
			SANs:          edgeListToStringSlice(ctx, plan.SANs, &resp.Diagnostics),
			ContactEmail:  plan.ContactEmail.ValueString(),
			ChallengeType: plan.ChallengeType.ValueString(),
		}
		if !plan.HTTPChallengeLBID.IsNull() && !plan.HTTPChallengeLBID.IsUnknown() {
			in.HTTPChallengeLBID = ptr(plan.HTTPChallengeLBID.ValueString())
		}
		if !plan.UseStaging.IsNull() {
			in.UseStaging = ptr(plan.UseStaging.ValueBool())
		}
		if !plan.AutoRenew.IsNull() && !plan.AutoRenew.IsUnknown() {
			in.AutoRenew = ptr(plan.AutoRenew.ValueBool())
		}
		if resp.Diagnostics.HasError() {
			return
		}
		created, err = r.client.CreateLetsEncryptCertificate(ctx, in)
	default:
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Invalid certificate type",
			fmt.Sprintf("unsupported type %q (provider bug — ValidateConfig should have caught this)", plan.Type.ValueString()))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to create SSL certificate", err.Error())
		return
	}

	// Persist state immediately so a failed read-back below leaves a tracked
	// (tainted) resource instead of a leaked certificate — otherwise the next
	// apply re-POSTs and fails 400 "already exists" until a manual import.
	early := plan
	resp.Diagnostics.Append(edgeSSLCertToModel(created, &early)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &early)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The create response omits cert_pem/chain_pem — fetch the full object.
	full, err := r.client.GetSSLCertificate(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read SSL certificate after create",
			fmt.Sprintf("certificate %s was created but reading it back failed: %s", created.ID, err))
		return
	}

	// Preserve configured values verbatim: the API is echo-exact for these,
	// but Terraform requires state == config for configured attributes, so
	// never risk a formatting mismatch. key_pem/days/use_staging are never
	// echoed and are already in plan.
	cfg := plan
	resp.Diagnostics.Append(edgeSSLCertToModel(full, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	restoreStr := func(dst *types.String, v types.String) {
		if !v.IsNull() && !v.IsUnknown() {
			*dst = v
		}
	}
	restoreStr(&plan.Domain, cfg.Domain)
	restoreStr(&plan.CertPEM, cfg.CertPEM)
	restoreStr(&plan.ChainPEM, cfg.ChainPEM)
	restoreStr(&plan.ContactEmail, cfg.ContactEmail)
	restoreStr(&plan.ChallengeType, cfg.ChallengeType)
	restoreStr(&plan.HTTPChallengeLBID, cfg.HTTPChallengeLBID)
	if !cfg.SANs.IsNull() && !cfg.SANs.IsUnknown() {
		plan.SANs = cfg.SANs
	}
	if !cfg.AutoRenew.IsNull() && !cfg.AutoRenew.IsUnknown() {
		plan.AutoRenew = cfg.AutoRenew
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SSLCertificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SSLCertificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	cert, err := r.client.GetSSLCertificate(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read SSL certificate", err.Error())
		return
	}

	priorSANs := state.SANs
	// key_pem/days/use_staging are never returned by the API;
	// edgeSSLCertToModel leaves them untouched in state.
	resp.Diagnostics.Append(edgeSSLCertToModel(cert, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API stores empty sans as null. If the configuration had an
	// explicitly empty list, keep it to avoid a phantom replacement diff.
	if cert.SANs == nil && !priorSANs.IsNull() && !priorSANs.IsUnknown() && len(priorSANs.Elements()) == 0 {
		state.SANs = priorSANs
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SSLCertificateResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Every input carries RequiresReplace (the API has no update endpoint),
	// so the framework should never route an in-place update here.
	resp.Diagnostics.AddError("SSL certificates cannot be updated in place",
		"The Cloud-Ops API has no update endpoint for certificates; all changes force replacement. "+
			"Reaching this code is a provider bug.")
}

func (r *SSLCertificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SSLCertificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteSSLCertificate(ctx, state.ID.ValueString())
	if err == nil || client.IsNotFound(err) {
		return
	}
	// The API reports a missing certificate on DELETE as 400 "Certificate not
	// found" (not 404) — treat it as already deleted. A 400 mentioning
	// listeners means the cert is still attached to a load balancer.
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == 400 &&
		strings.Contains(strings.ToLower(apiErr.Detail), "not found") {
		return
	}
	resp.Diagnostics.AddError("Failed to delete SSL certificate", err.Error())
}

func (r *SSLCertificateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// edgeSSLCertToModel maps an API certificate onto the model. It deliberately
// leaves key_pem, days, and use_staging untouched — the API never returns
// them, so the configured values (or null after import) stay in state.
func edgeSSLCertToModel(cert *client.SSLCertificate, m *SSLCertificateResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(cert.ID)
	m.Type = types.StringValue(edgeCertTypeToTF(cert.CertType))
	m.Name = types.StringValue(cert.Name)
	m.Domain = types.StringValue(cert.Domain)
	m.SANs = edgeStringSliceToList(cert.SANs)
	m.CertPEM = edgeStrPtrOrNull(cert.CertPEM)
	m.ChainPEM = edgeStrPtrOrNull(cert.ChainPEM)
	m.ContactEmail = edgeStrPtrOrNull(cert.ContactEmail)
	m.ChallengeType = edgeStrPtrOrNull(cert.ChallengeType)
	m.HTTPChallengeLBID = edgeStrPtrOrNull(cert.HTTPChallengeLBID)
	m.AutoRenew = types.BoolValue(cert.AutoRenew)
	m.TenantID = types.StringValue(cert.TenantID)
	m.Status = types.StringValue(cert.Status)
	m.StatusMessage = edgeStrPtrOrNull(cert.StatusMessage)
	m.Issuer = edgeStrPtrOrNull(cert.Issuer)
	m.NotBefore = edgeStrPtrOrNull(cert.NotBefore)
	m.NotAfter = edgeStrPtrOrNull(cert.NotAfter)
	m.AcmeProvider = edgeStrPtrOrNull(cert.AcmeProvider)
	m.DaysUntilExpiry = int64OrNull(cert.DaysUntilExpiry)
	m.IsExpiringSoon = types.BoolValue(cert.IsExpiringSoon)
	m.IsExpired = types.BoolValue(cert.IsExpired)
	m.CreatedAt = types.StringValue(cert.CreatedAt)
	m.UpdatedAt = types.StringValue(cert.UpdatedAt)

	challenges, d := edgeChallengesToList(cert.Challenges)
	diags.Append(d...)
	m.Challenges = challenges
	return diags
}

// ---------------------------------------------------------------------------
// edge family conversion helpers (shared with the edge data sources)
// ---------------------------------------------------------------------------

// edgeChallengeAttrTypes is the attr.Type map of one ACME challenge object.
var edgeChallengeAttrTypes = map[string]attr.Type{
	"id":               types.StringType,
	"certificate_id":   types.StringType,
	"challenge_type":   types.StringType,
	"identifier":       types.StringType,
	"status":           types.StringType,
	"dns_record_name":  types.StringType,
	"dns_record_value": types.StringType,
	"http_path":        types.StringType,
	"http_content":     types.StringType,
	"verified_at":      types.StringType,
	"created_at":       types.StringType,
	"updated_at":       types.StringType,
}

// edgeChallengesToList converts API challenges to a types.List of objects.
func edgeChallengesToList(challenges []client.AcmeChallenge) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: edgeChallengeAttrTypes}
	elems := make([]attr.Value, 0, len(challenges))
	var diags diag.Diagnostics
	for _, ch := range challenges {
		obj, d := types.ObjectValue(edgeChallengeAttrTypes, map[string]attr.Value{
			"id":               types.StringValue(ch.ID),
			"certificate_id":   types.StringValue(ch.CertificateID),
			"challenge_type":   types.StringValue(ch.ChallengeType),
			"identifier":       types.StringValue(ch.Identifier),
			"status":           types.StringValue(ch.Status),
			"dns_record_name":  edgeStrPtrOrNull(ch.DNSRecordName),
			"dns_record_value": edgeStrPtrOrNull(ch.DNSRecordValue),
			"http_path":        edgeStrPtrOrNull(ch.HTTPPath),
			"http_content":     edgeStrPtrOrNull(ch.HTTPContent),
			"verified_at":      edgeStrPtrOrNull(ch.VerifiedAt),
			"created_at":       types.StringValue(ch.CreatedAt),
			"updated_at":       types.StringValue(ch.UpdatedAt),
		})
		diags.Append(d...)
		elems = append(elems, obj)
	}
	list, d := types.ListValue(objType, elems)
	diags.Append(d...)
	return list, diags
}

// edgeStrPtrOrNull maps a nullable API string to types.String.
func edgeStrPtrOrNull(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}

// edgeStringSliceToList maps an API string array to types.List
// (nil → null, [] → empty list).
func edgeStringSliceToList(vals []string) types.List {
	if vals == nil {
		return types.ListNull(types.StringType)
	}
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	list, _ := types.ListValue(types.StringType, elems) // string elems can't mismatch
	return list
}

// edgeListToStringSlice extracts a []string from a possibly null/unknown
// types.List (null/unknown → nil).
func edgeListToStringSlice(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}
