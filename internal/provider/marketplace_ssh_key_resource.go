package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &MarketplaceSSHKeyResource{}
	_ resource.ResourceWithConfigure   = &MarketplaceSSHKeyResource{}
	_ resource.ResourceWithImportState = &MarketplaceSSHKeyResource{}
)

func init() { registerResource(NewMarketplaceSSHKeyResource) }

// NewMarketplaceSSHKeyResource registers cloudops_marketplace_ssh_key.
func NewMarketplaceSSHKeyResource() resource.Resource {
	return &MarketplaceSSHKeyResource{}
}

// MarketplaceSSHKeyResource manages a provider SSH key on the control plane:
// the key marketplace listings log in to their servers with. The private half
// never reaches Terraform state: the server generates it and never answers it
// to a token, or it is imported through a write-only argument.
type MarketplaceSSHKeyResource struct {
	client *client.MarketplaceClient
}

type MarketplaceSSHKeyModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	PrivateKeyWO        types.String `tfsdk:"private_key_wo"`
	PrivateKeyWOVersion types.Int64  `tfsdk:"private_key_wo_version"`
	PublicKey           types.String `tfsdk:"public_key"`
	Fingerprint         types.String `tfsdk:"fingerprint"`
	CreatedAt           types.String `tfsdk:"created_at"`
}

func (r *MarketplaceSSHKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_marketplace_ssh_key"
}

func (r *MarketplaceSSHKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A provider SSH key: the key the platform logs in to your marketplace servers with. " +
			"By default the server generates the key pair and keeps the private half; install the returned " +
			"`public_key` in the server's `authorized_keys`. Listings reference it by `ssh_key_id`. " +
			"Keys cannot be changed in place: a change replaces the key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Key identifier.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Key name. Changing it replaces the key.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"private_key_wo": schema.StringAttribute{
				MarkdownDescription: "Private key to import (OpenSSH or PEM) instead of letting the server " +
					"generate one. Write-only: sent once at creation and never stored in state or plan " +
					"(requires Terraform 1.11 or later). Bump `private_key_wo_version` to import a new key, " +
					"which replaces this one.",
				Optional:  true,
				Sensitive: true,
				WriteOnly: true,
			},
			"private_key_wo_version": schema.Int64Attribute{
				MarkdownDescription: "Any number; changing it replaces the key, re-sending `private_key_wo`.",
				Optional:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"public_key": schema.StringAttribute{
				MarkdownDescription: "OpenSSH public key line, to install on the server.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"fingerprint": schema.StringAttribute{
				MarkdownDescription: "SHA256 fingerprint.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation time (RFC 3339).",
				Computed:            true,
				PlanModifiers:       keep,
			},
		},
	}
}

func (r *MarketplaceSSHKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = marketplaceClient(req.ProviderData, &resp.Diagnostics)
}

func (r *MarketplaceSSHKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var plan MarketplaceSSHKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	// Write-only values are only in the configuration.
	var privateKey types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("private_key_wo"), &privateKey)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := r.client.CreateSSHKey(ctx, client.MarketplaceSSHKeyCreate{
		Name:       plan.Name.ValueString(),
		PrivateKey: privateKey.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Failed to create marketplace SSH key", marketplaceErrorDetail(err))
		return
	}
	setMarketplaceSSHKeyState(&plan, key)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MarketplaceSSHKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var state MarketplaceSSHKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// There is no single-key route: find it in the org's list.
	keys, err := r.client.ListSSHKeys(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read marketplace SSH keys", marketplaceErrorDetail(err))
		return
	}
	for i := range keys {
		if keys[i].ID == state.ID.ValueString() {
			setMarketplaceSSHKeyState(&state, &keys[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

// Update only runs for nothing the API can change (every argument replaces);
// carry the plan over so Terraform's view stays consistent.
func (r *MarketplaceSSHKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan MarketplaceSSHKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MarketplaceSSHKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var state MarketplaceSSHKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Listings created from this key keep their own encrypted copy, so deleting
	// it does not break them.
	if err := r.client.DeleteSSHKey(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Failed to delete marketplace SSH key", marketplaceErrorDetail(err))
	}
}

func (r *MarketplaceSSHKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setMarketplaceSSHKeyState(m *MarketplaceSSHKeyModel, k *client.MarketplaceSSHKey) {
	m.ID = types.StringValue(k.ID)
	m.Name = types.StringValue(k.Name)
	m.PublicKey = types.StringValue(k.PublicKey)
	m.Fingerprint = stringOrNull(k.Fingerprint)
	m.CreatedAt = stringOrNull(k.CreatedAt)
	m.PrivateKeyWO = types.StringNull() // write-only: never stored
}
