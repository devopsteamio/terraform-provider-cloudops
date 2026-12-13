package provider

import (
	"context"
	"fmt"
	"regexp"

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
	_ resource.Resource                = &SecretResource{}
	_ resource.ResourceWithConfigure   = &SecretResource{}
	_ resource.ResourceWithImportState = &SecretResource{}
)

func init() { registerResource(NewSecretResource) }

// NewSecretResource registers cloudops_secret.
func NewSecretResource() resource.Resource {
	return &SecretResource{}
}

// SecretResource manages an encrypted key-value secret in the tenant's
// secret store.
type SecretResource struct {
	client *client.Client
}

type SecretResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Key         types.String `tfsdk:"key"`
	Value       types.String `tfsdk:"value"`
	Description types.String `tfsdk:"description"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (r *SecretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_secret"
}

func (r *SecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An encrypted key-value secret in the tenant secret store. Values are " +
			"encrypted at rest server-side and returned decrypted only on single-secret reads, which " +
			"the provider uses for drift detection — the value therefore also lives in the Terraform " +
			"state (protect your state accordingly). All operations on secrets, including reads, " +
			"require the org `admin` role.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Secret identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"key": schema.StringAttribute{
				MarkdownDescription: "Secret key, unique per tenant. Changing it forces replacement " +
					"(the API cannot rename a secret). Leading/trailing whitespace is rejected — " +
					"the API would silently trim it and the apply would fail as inconsistent.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^\S(.*\S)?$`),
						"must not start or end with whitespace",
					),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"value": schema.StringAttribute{
				MarkdownDescription: "Secret value. Stored encrypted server-side; sensitive in plans " +
					"and state.",
				Required:  true,
				Sensitive: true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-form description. Note: the API cannot clear a description " +
					"once set — removing this attribute keeps the last value.",
				Optional: true,
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (ISO 8601).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *SecretResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *SecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SecretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.SecretCreate{
		Key:   plan.Key.ValueString(),
		Value: plan.Value.ValueString(),
	}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		in.Description = plan.Description.ValueStringPointer()
	}

	created, err := r.client.CreateSecret(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create secret", err.Error())
		return
	}
	// The create response omits the value by design — keep the planned one.
	setSecretResourceState(&plan, created, plan.Value)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SecretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sec, err := r.client.GetSecret(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read secret", err.Error())
		return
	}
	// The single-secret GET returns the decrypted value — full drift detection.
	setSecretResourceState(&state, sec, types.StringValue(sec.Value))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *SecretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SecretResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	value := plan.Value.ValueString()
	in := client.SecretUpdate{Value: &value}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		in.Description = plan.Description.ValueStringPointer()
	}

	updated, err := r.client.UpdateSecret(ctx, plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update secret", err.Error())
		return
	}
	// The update response omits the value by design — keep the planned one.
	setSecretResourceState(&plan, updated, plan.Value)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *SecretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SecretResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteSecret(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete secret", err.Error())
	}
}

func (r *SecretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Import by secret UUID; the follow-up Read fills everything including
	// the decrypted value.
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setSecretResourceState(m *SecretResourceModel, s *client.Secret, value types.String) {
	m.ID = types.StringValue(s.ID)
	m.Key = types.StringValue(s.Key)
	m.Value = value
	m.Description = secretsImagesStrPtrOrNull(s.Description)
	m.CreatedAt = stringOrNull(s.CreatedAt)
}

// secretsImagesStrPtrOrNull maps a nullable API string to types.String.
// (Family-prefixed to avoid symbol clashes across resource families.)
func secretsImagesStrPtrOrNull(p *string) types.String {
	if p == nil {
		return types.StringNull()
	}
	return types.StringValue(*p)
}
