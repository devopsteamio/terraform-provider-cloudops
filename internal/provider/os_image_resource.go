package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                = &OSImageResource{}
	_ resource.ResourceWithConfigure   = &OSImageResource{}
	_ resource.ResourceWithImportState = &OSImageResource{}
)

func init() { registerResource(NewOSImageResource) }

// NewOSImageResource registers cloudops_os_image.
func NewOSImageResource() resource.Resource {
	return &OSImageResource{}
}

// OSImageResource manages an OS image catalog entry (pure metadata — the
// platform stores no image bytes for these).
type OSImageResource struct {
	client *client.Client
}

type OSImageResourceModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	OSType      types.String `tfsdk:"os_type"`
	OSVariant   types.String `tfsdk:"os_variant"`
	Version     types.String `tfsdk:"version"`
	Format      types.String `tfsdk:"format"`
	MinDiskGB   types.Int64  `tfsdk:"min_disk_gb"`
	MinRAMMB    types.Int64  `tfsdk:"min_ram_mb"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (r *OSImageResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_os_image"
}

func (r *OSImageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An OS image catalog entry, referenced when creating virtual machines. " +
			"This is pure metadata — the platform does not store image bytes for catalog entries. " +
			"All fields are updatable in place; nothing forces replacement. `name` has no server-side " +
			"uniqueness constraint, so import must use the UUID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Image identifier (UUID).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Machine name of the image (e.g. `ubuntu-24.04-minimal`). Not " +
					"unique server-side.",
				Required: true,
			},
			"display_name": schema.StringAttribute{
				MarkdownDescription: "Human-readable name shown in the console.",
				Required:            true,
			},
			"os_type": schema.StringAttribute{
				MarkdownDescription: "Operating system type (free-form). Defaults to `linux`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("linux"),
			},
			"os_variant": schema.StringAttribute{
				MarkdownDescription: "OS variant/distribution (free-form). Defaults to `ubuntu`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("ubuntu"),
			},
			"version": schema.StringAttribute{
				MarkdownDescription: "OS version string (e.g. `24.04`). Defaults to an empty string.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"format": schema.StringAttribute{
				MarkdownDescription: "Image format (free-form, e.g. `qcow2`, `raw`, `iso`). Defaults " +
					"to `qcow2`.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("qcow2"),
			},
			"min_disk_gb": schema.Int64Attribute{
				MarkdownDescription: "Minimum disk size in GB required by this image.",
				Optional:            true,
			},
			"min_ram_mb": schema.Int64Attribute{
				MarkdownDescription: "Minimum RAM in MB required by this image.",
				Optional:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (ISO 8601).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *OSImageResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *OSImageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan OSImageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.OSImageCreate{
		Name:        plan.Name.ValueString(),
		DisplayName: plan.DisplayName.ValueString(),
		OSType:      plan.OSType.ValueString(),
		OSVariant:   plan.OSVariant.ValueString(),
		Version:     plan.Version.ValueString(),
		Format:      plan.Format.ValueString(),
		MinDiskGB:   secretsImagesIntPtr(plan.MinDiskGB),
		MinRAMMB:    secretsImagesIntPtr(plan.MinRAMMB),
	}
	created, err := r.client.CreateOSImage(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create OS image", err.Error())
		return
	}
	setOSImageResourceState(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *OSImageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state OSImageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	img, err := r.client.GetOSImage(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read OS image", err.Error())
		return
	}
	setOSImageResourceState(&state, img)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OSImageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan OSImageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send every field: the backend applies exclude_unset semantics, and the
	// explicit nulls for min_disk_gb/min_ram_mb are how they get cleared.
	in := client.OSImageUpdate{
		Name:        ptr(plan.Name.ValueString()),
		DisplayName: ptr(plan.DisplayName.ValueString()),
		OSType:      ptr(plan.OSType.ValueString()),
		OSVariant:   ptr(plan.OSVariant.ValueString()),
		Version:     ptr(plan.Version.ValueString()),
		Format:      ptr(plan.Format.ValueString()),
		MinDiskGB:   secretsImagesIntPtr(plan.MinDiskGB),
		MinRAMMB:    secretsImagesIntPtr(plan.MinRAMMB),
	}
	updated, err := r.client.UpdateOSImage(ctx, plan.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to update OS image", err.Error())
		return
	}
	setOSImageResourceState(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *OSImageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state OSImageResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteOSImage(ctx, state.ID.ValueString()); err != nil && !client.IsGone(err) {
		resp.Diagnostics.AddError("Failed to delete OS image", err.Error())
	}
}

func (r *OSImageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func setOSImageResourceState(m *OSImageResourceModel, img *client.OSImage) {
	m.ID = types.StringValue(img.ID)
	m.Name = types.StringValue(img.Name)
	m.DisplayName = types.StringValue(img.DisplayName)
	m.OSType = types.StringValue(img.OSType)
	m.OSVariant = types.StringValue(img.OSVariant)
	m.Version = types.StringValue(img.Version)
	m.Format = types.StringValue(img.Format)
	m.MinDiskGB = int64OrNull(img.MinDiskGB)
	m.MinRAMMB = int64OrNull(img.MinRAMMB)
	m.CreatedAt = stringOrNull(img.CreatedAt)
}

// secretsImagesIntPtr maps a types.Int64 to *int (nil when null/unknown).
// (Family-prefixed to avoid symbol clashes across resource families.)
func secretsImagesIntPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}
