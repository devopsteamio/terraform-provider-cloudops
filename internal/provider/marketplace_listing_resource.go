package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ resource.Resource                   = &MarketplaceListingResource{}
	_ resource.ResourceWithConfigure      = &MarketplaceListingResource{}
	_ resource.ResourceWithImportState    = &MarketplaceListingResource{}
	_ resource.ResourceWithModifyPlan     = &MarketplaceListingResource{}
	_ resource.ResourceWithValidateConfig = &MarketplaceListingResource{}
)

func init() { registerResource(NewMarketplaceListingResource) }

// NewMarketplaceListingResource registers cloudops_marketplace_listing.
func NewMarketplaceListingResource() resource.Resource {
	return &MarketplaceListingResource{}
}

// MarketplaceListingResource manages one of the org's marketplace listings
// through the control-plane API (org API token, cpt_).
//
// The schema is curated: it is published on the Terraform Registry and kept
// in state, so it never carries the stored SSH credential (listings reference
// a provider SSH key by id instead of taking a private key), the owning org,
// turnover findings, stability internals, disk scans, link probes or job logs.
type MarketplaceListingResource struct {
	client *client.MarketplaceClient
}

// Listing statuses (control plane): draft → active ↔ paused, active → rented
// while booked, delisted once deleted with rental history.
const (
	listingDraft    = "draft"
	listingActive   = "active"
	listingPaused   = "paused"
	listingRented   = "rented"
	listingDelisted = "delisted"
	pauseManual     = "manual"
)

type MarketplaceListingModel struct {
	ID                  types.String `tfsdk:"id"`
	Title               types.String `tfsdk:"title"`
	Description         types.String `tfsdk:"description"`
	LocationCountry     types.String `tfsdk:"location_country"`
	LocationCity        types.String `tfsdk:"location_city"`
	PricePerDayCents    types.Int64  `tfsdk:"price_per_day_cents"`
	Currency            types.String `tfsdk:"currency"`
	BandwidthCapGbMonth types.Int64  `tfsdk:"bandwidth_cap_gb_month"`
	CryptoMiningAllowed types.Bool   `tfsdk:"crypto_mining_allowed"`
	AllowReimage        types.Bool   `tfsdk:"allow_reimage"`
	AllowDiskWipe       types.Bool   `tfsdk:"allow_disk_wipe"`
	HostKind            types.String `tfsdk:"host_kind"`
	OneTimeOnly         types.Bool   `tfsdk:"one_time_only"`
	MaxTermDays         types.Int64  `tfsdk:"max_term_days"`
	DelistAfterRental   types.Bool   `tfsdk:"delist_after_rental"`
	Spot                types.Bool   `tfsdk:"spot"`
	UplinkMbps          types.Int64  `tfsdk:"uplink_mbps"`
	DownlinkMbps        types.Int64  `tfsdk:"downlink_mbps"`
	SSHHost             types.String `tfsdk:"ssh_host"`
	SSHPort             types.Int64  `tfsdk:"ssh_port"`
	SSHUser             types.String `tfsdk:"ssh_user"`
	SSHKeyID            types.String `tfsdk:"ssh_key_id"`
	Published           types.Bool   `tfsdk:"published"`

	Status                 types.String  `tfsdk:"status"`
	PauseReason            types.String  `tfsdk:"pause_reason"`
	SSHValidationState     types.String  `tfsdk:"ssh_validation_state"`
	SSHValidationError     types.String  `tfsdk:"ssh_validation_error"`
	PublishedAt            types.String  `tfsdk:"published_at"`
	LastVerifiedAt         types.String  `tfsdk:"last_verified_at"`
	CreatedAt              types.String  `tfsdk:"created_at"`
	UpdatedAt              types.String  `tfsdk:"updated_at"`
	CPUModel               types.String  `tfsdk:"cpu_model"`
	CPUCores               types.Int64   `tfsdk:"cpu_cores"`
	CPUGhz                 types.Float64 `tfsdk:"cpu_ghz"`
	RAMGb                  types.Int64   `tfsdk:"ram_gb"`
	RAMType                types.String  `tfsdk:"ram_type"`
	VirtualizationPlatform types.String  `tfsdk:"virtualization_platform"`
	NestedVirtualization   types.Bool    `tfsdk:"nested_virtualization"`
	Storage                types.List    `tfsdk:"storage"`
	GPU                    types.List    `tfsdk:"gpu"`
}

var (
	listingStorageAttrTypes = map[string]attr.Type{
		"type": types.StringType, "size_gb": types.Float64Type, "model": types.StringType,
	}
	listingGPUAttrTypes = map[string]attr.Type{
		"model": types.StringType, "vram_gb": types.Float64Type,
	}
)

func (r *MarketplaceListingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_marketplace_listing"
}

// replaceIfKnownPriorString etc.: the API cannot change these after create, so a
// change replaces the listing. A null prior value (right after import, where
// ssh_key_id is not readable) adopts the configured value instead of replacing.
func replaceIfKnownPriorString() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	}, "Cannot be changed through the API: a change replaces the listing.",
		"Cannot be changed through the API: a change replaces the listing.")
}

// replaceIfBothKnownString is replaceIfKnownPriorString for ssh_key_id, which
// the API never returns: a value that is null on either side (imported and not
// yet configured, or removed from configuration) is not a change to the
// listing, only to what Terraform remembers, so it never replaces it.
func replaceIfBothKnownString() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull() && !req.PlanValue.IsNull()
	}, "Cannot be changed through the API: a change replaces the listing.",
		"Cannot be changed through the API: a change replaces the listing.")
}

func replaceIfKnownPriorInt64() planmodifier.Int64 {
	return int64planmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	}, "Cannot be changed through the API: a change replaces the listing.",
		"Cannot be changed through the API: a change replaces the listing.")
}

func replaceIfKnownPriorBool() planmodifier.Bool {
	return boolplanmodifier.RequiresReplaceIf(func(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
		resp.RequiresReplace = !req.StateValue.IsNull()
	}, "Cannot be changed through the API: a change replaces the listing.",
		"Cannot be changed through the API: a change replaces the listing.")
}

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
}

func (r *MarketplaceListingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	createOnly := " Cannot be changed through the API after creation: changing it replaces the listing " +
		"(refused while the listing is rented)."
	resp.Schema = schema.Schema{
		MarkdownDescription: "A server your organization lists on the CloudOps marketplace. Managed on the " +
			"control plane with an org API token (`control_plane_token`); needs no tenant `endpoint`/`token`. " +
			"The listing logs in to the server with a provider SSH key (`cloudops_marketplace_ssh_key`) " +
			"referenced by `ssh_key_id`, so no private key is ever in Terraform state. " +
			"Repricing, pausing and publishing from Terraform are recorded in the organization's audit " +
			"log and visible to its owners and admins, like the same change made in the console.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Listing identifier.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Title shown on the marketplace.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Free-text description shown on the listing page.",
				Optional:            true,
			},
			"location_country": schema.StringAttribute{
				MarkdownDescription: "ISO 3166-1 alpha-2 country code of the server, upper case (e.g. `DE`).",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(2, 2),
					stringvalidator.RegexMatches(upperAlpha2, "must be an upper-case ISO 3166-1 alpha-2 code, e.g. DE"),
				},
			},
			"location_city": schema.StringAttribute{
				MarkdownDescription: "City or region label.",
				Optional:            true,
			},
			"price_per_day_cents": schema.Int64Attribute{
				MarkdownDescription: "Price per day in the smallest currency unit (cents); at least `100`. " +
					"Repricing changes the price for rentals booked afterwards; running rentals keep theirs.",
				Required:   true,
				Validators: []validator.Int64{int64validator.AtLeast(100)},
			},
			"currency": schema.StringAttribute{
				MarkdownDescription: "Price currency (ISO 4217). The server default is `USD`.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"bandwidth_cap_gb_month": schema.Int64Attribute{
				MarkdownDescription: "Monthly traffic cap in GB. Unset means uncapped.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"crypto_mining_allowed": schema.BoolAttribute{
				MarkdownDescription: "Whether renters may mine cryptocurrency. Default `false`.",
				Optional:            true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"allow_reimage": schema.BoolAttribute{
				MarkdownDescription: "Whether renters may reinstall the operating system. Default `false`." + createOnly,
				Optional:            true, Computed: true, Default: booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{replaceIfKnownPriorBool()},
			},
			"allow_disk_wipe": schema.BoolAttribute{
				MarkdownDescription: "Whether renters may wipe the disks. Default `false`." + createOnly,
				Optional:            true, Computed: true, Default: booldefault.StaticBool(false),
				PlanModifiers: []planmodifier.Bool{replaceIfKnownPriorBool()},
			},
			"host_kind": schema.StringAttribute{
				MarkdownDescription: "`bare_metal` (default) or `virtual` for a virtual machine. When hardware " +
					"discovery detects a hypervisor the listing cannot be relabelled `bare_metal`.",
				Optional: true, Computed: true, Default: stringdefault.StaticString("bare_metal"),
				Validators: []validator.String{stringvalidator.OneOf("bare_metal", "virtual")},
			},
			"one_time_only": schema.BoolAttribute{
				MarkdownDescription: "Rental term: the server is rented once and not again. Default `false`.",
				Optional:            true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"max_term_days": schema.Int64Attribute{
				MarkdownDescription: "Rental term: the longest rental in days, `1` to `3650`. Unset means no limit.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 3650)},
			},
			"delist_after_rental": schema.BoolAttribute{
				MarkdownDescription: "Rental term: take the listing off the marketplace when the current rental " +
					"ends. The only argument that can change while the listing is rented. Default `false`.",
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"spot": schema.BoolAttribute{
				MarkdownDescription: "Spot listing: rentals can be reclaimed at short notice. Binds rentals booked " +
					"after the change. Default `false`.",
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"uplink_mbps": schema.Int64Attribute{
				MarkdownDescription: "Declared uplink bandwidth in Mbps." + createOnly,
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{replaceIfKnownPriorInt64()},
			},
			"downlink_mbps": schema.Int64Attribute{
				MarkdownDescription: "Declared downlink bandwidth in Mbps." + createOnly,
				Optional:            true,
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{replaceIfKnownPriorInt64()},
			},
			"ssh_host": schema.StringAttribute{
				MarkdownDescription: "Address the platform reaches the server's SSH on." + createOnly,
				Required:            true,
				PlanModifiers:       []planmodifier.String{replaceIfKnownPriorString()},
			},
			"ssh_port": schema.Int64Attribute{
				MarkdownDescription: "SSH port. Default `22`." + createOnly,
				Optional:            true, Computed: true, Default: int64default.StaticInt64(22),
				Validators:    []validator.Int64{int64validator.Between(1, 65535)},
				PlanModifiers: []planmodifier.Int64{replaceIfKnownPriorInt64()},
			},
			"ssh_user": schema.StringAttribute{
				MarkdownDescription: "SSH user; it needs passwordless root (sudo) for the platform's checks." + createOnly,
				Required:            true,
				PlanModifiers:       []planmodifier.String{replaceIfKnownPriorString()},
			},
			"ssh_key_id": schema.StringAttribute{
				MarkdownDescription: "Id of the provider SSH key (`cloudops_marketplace_ssh_key`) the platform logs " +
					"in with. The listing keeps its own encrypted copy, so deleting the key later does not break it. " +
					"Required to create a listing (and so to replace one). The API does not return it: an imported " +
					"listing may leave it out, and setting it afterwards records it without replacing the listing." +
					createOnly,
				Optional:      true,
				PlanModifiers: []planmodifier.String{replaceIfBothKnownString()},
			},
			"published": schema.BoolAttribute{
				MarkdownDescription: "Desired marketplace presence. `true` publishes the listing (running the " +
					"hardware check first if it never had one); `false` (default) keeps a new listing as a draft " +
					"and pauses a published one. See the resource documentation for how rented and " +
					"platform-paused listings are handled.",
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
			},

			"status":               computedString("`draft`, `active` (published), `paused` or `rented`."),
			"pause_reason":         computedString("Why a paused listing is paused: `manual`, or set by the platform (e.g. `unreachable`, `turnover`)."),
			"ssh_validation_state": computedString("Result of the platform's SSH access check: `pending`, `ok` or `failed`."),
			"ssh_validation_error": computedString("What the last failed SSH access check found."),
			"published_at":         computedString("When the listing was first published (RFC 3339)."),
			"last_verified_at":     computedString("When the hardware check last ran (RFC 3339)."),
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation time (RFC 3339).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"updated_at":              computedString("Last change (RFC 3339)."),
			"cpu_model":               computedString("CPU model, as hardware discovery found it."),
			"cpu_cores":               schema.Int64Attribute{MarkdownDescription: "CPU cores, as hardware discovery found them.", Computed: true},
			"cpu_ghz":                 schema.Float64Attribute{MarkdownDescription: "CPU clock in GHz, as hardware discovery found it.", Computed: true},
			"ram_gb":                  schema.Int64Attribute{MarkdownDescription: "Memory in GB, as hardware discovery found it.", Computed: true},
			"ram_type":                computedString("Memory type."),
			"virtualization_platform": computedString("Hypervisor discovery detected, for a virtual host."),
			"nested_virtualization":   schema.BoolAttribute{MarkdownDescription: "Whether discovery found nested virtualization available.", Computed: true},
			"storage": schema.ListNestedAttribute{
				MarkdownDescription: "Disks, as hardware discovery found them.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":    schema.StringAttribute{MarkdownDescription: "Disk type.", Computed: true},
					"size_gb": schema.Float64Attribute{MarkdownDescription: "Size in GB.", Computed: true},
					"model":   schema.StringAttribute{MarkdownDescription: "Disk model.", Computed: true},
				}},
			},
			"gpu": schema.ListNestedAttribute{
				MarkdownDescription: "GPUs, as hardware discovery found them.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"model":   schema.StringAttribute{MarkdownDescription: "GPU model.", Computed: true},
					"vram_gb": schema.Float64Attribute{MarkdownDescription: "Video memory in GB.", Computed: true},
				}},
			},
		},
	}
}

func (r *MarketplaceListingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = marketplaceClient(req.ProviderData, &resp.Diagnostics)
}

func (r *MarketplaceListingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg MarketplaceListingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !cfg.Currency.IsNull() && !cfg.Currency.IsUnknown() && !upperAlpha3.MatchString(cfg.Currency.ValueString()) {
		resp.Diagnostics.AddAttributeError(path.Root("currency"), "Invalid currency",
			"currency must be an upper-case ISO 4217 code, e.g. USD or EUR.")
	}
}

// ModifyPlan refuses, at plan time, what would touch a rented listing: a
// renter is on the box, so it must never be deleted or replaced by a plan,
// and its price and terms are frozen for them (only delist_after_rental may
// change). The server enforces the same rules; refusing here keeps a plan from
// promising what apply cannot do.
func (r *MarketplaceListingResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() && req.State.Raw.IsNull() {
		return
	}
	if !req.Plan.Raw.IsNull() {
		// ssh_key_id is optional so that an imported listing (whose key the API
		// never returns) plans no change; creating a listing still needs it.
		var plan MarketplaceListingModel
		resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if plan.SSHKeyID.IsNull() {
			creates := req.State.Raw.IsNull()
			if !creates {
				var prior MarketplaceListingModel
				resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
				if resp.Diagnostics.HasError() {
					return
				}
				creates = len(listingReplaceKeys(&plan, &prior)) > 0
			}
			if creates {
				resp.Diagnostics.AddAttributeError(path.Root("ssh_key_id"), "Missing ssh_key_id",
					"Creating a marketplace listing (or replacing one, which creates it again) needs "+
						"`ssh_key_id`: the id of the cloudops_marketplace_ssh_key the platform logs in with. "+
						"Only an imported listing may leave it out.")
				return
			}
		}
	}
	if req.State.Raw.IsNull() {
		return // create
	}
	var state MarketplaceListingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || state.Status.ValueString() != listingRented {
		return
	}
	id := state.ID.ValueString()
	if req.Plan.Raw.IsNull() {
		resp.Diagnostics.AddError("Refusing to delete a rented listing",
			fmt.Sprintf("Listing %s is rented: a renter is using the server. Terraform will not delete it. "+
				"Set `delist_after_rental = true` to take it off the marketplace when the rental ends, and "+
				"destroy it after that. If you only want Terraform to stop managing it, use "+
				"`terraform state rm` (the listing stays as it is).", id))
		return
	}
	var plan MarketplaceListingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if replaced := listingReplaceKeys(&plan, &state); len(replaced) > 0 {
		resp.Diagnostics.AddError("Refusing to replace a rented listing",
			fmt.Sprintf("Listing %s is rented, and changing %s would delete and recreate it under the "+
				"renter. Revert that change until the rental has ended.", id, strings.Join(replaced, ", ")))
		return
	}
	if changed := listingPatchKeys(&plan, &state); len(changed) > 0 {
		var other []string
		for _, k := range changed {
			if k != "delistAfterRental" {
				other = append(other, k)
			}
		}
		if len(other) > 0 {
			resp.Diagnostics.AddError("Listing is rented",
				fmt.Sprintf("Listing %s is rented: renters keep the terms they booked under, so only "+
					"`delist_after_rental` can change until the rental ends. This plan would change: %s.",
					id, strings.Join(other, ", ")))
			return
		}
	}
	if state.Published.ValueBool() && !plan.Published.IsUnknown() && !plan.Published.ValueBool() {
		resp.Diagnostics.AddWarning("Rented listing cannot be paused now",
			fmt.Sprintf("Listing %s is rented, and a rented listing cannot be paused. Terraform records "+
				"`published = false` and pauses the listing once the rental ends and it is back on the "+
				"marketplace. To take it off the marketplace when the rental ends instead, set "+
				"`delist_after_rental = true`.", id))
	}
}

func (r *MarketplaceListingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var plan MarketplaceListingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	in := client.ListingCreate{
		Title:               plan.Title.ValueString(),
		Description:         plan.Description.ValueStringPointer(),
		LocationCountry:     plan.LocationCountry.ValueString(),
		LocationCity:        plan.LocationCity.ValueStringPointer(),
		PricePerDayCents:    plan.PricePerDayCents.ValueInt64(),
		BandwidthCapGbMonth: plan.BandwidthCapGbMonth.ValueInt64Pointer(),
		CryptoMiningAllowed: plan.CryptoMiningAllowed.ValueBoolPointer(),
		AllowReimage:        plan.AllowReimage.ValueBoolPointer(),
		AllowDiskWipe:       plan.AllowDiskWipe.ValueBoolPointer(),
		HostKind:            plan.HostKind.ValueStringPointer(),
		OneTimeOnly:         plan.OneTimeOnly.ValueBoolPointer(),
		MaxTermDays:         plan.MaxTermDays.ValueInt64Pointer(),
		DelistAfterRental:   plan.DelistAfterRental.ValueBoolPointer(),
		Spot:                plan.Spot.ValueBoolPointer(),
		UplinkMbps:          plan.UplinkMbps.ValueInt64Pointer(),
		DownlinkMbps:        plan.DownlinkMbps.ValueInt64Pointer(),
		SSHHost:             plan.SSHHost.ValueString(),
		SSHPort:             plan.SSHPort.ValueInt64Pointer(),
		SSHUser:             plan.SSHUser.ValueString(),
		SSHKeyID:            plan.SSHKeyID.ValueString(),
	}
	listing, validation, err := r.client.CreateListing(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create marketplace listing", marketplaceErrorDetail(err))
		return
	}
	if validation != nil && validation.OK != nil && !*validation.OK {
		detail := "The server could not be reached over SSH with passwordless root."
		if validation.Error != nil {
			detail = *validation.Error
		}
		resp.Diagnostics.AddWarning("SSH access check failed",
			fmt.Sprintf("Listing %s was created as a draft, but its SSH access check failed: %s "+
				"Publishing re-runs the check.", listing.ID, detail))
	}

	// Currency is not a create field: set it right after.
	if !plan.Currency.IsUnknown() && !plan.Currency.IsNull() &&
		(listing.Currency == nil || *listing.Currency != plan.Currency.ValueString()) {
		updated, err := r.client.UpdateListing(ctx, listing.ID, map[string]any{"currency": plan.Currency.ValueString()})
		if err != nil {
			r.saveAfterFailedCreate(ctx, resp, &plan, listing)
			resp.Diagnostics.AddError("Failed to set the listing currency", marketplaceErrorDetail(err))
			return
		}
		listing = updated
	}

	if plan.Published.ValueBool() {
		published, err := r.ensurePublished(ctx, listing)
		if err != nil {
			// Saved, so the draft is tracked (tainted) rather than orphaned.
			r.saveAfterFailedCreate(ctx, resp, &plan, listing)
			resp.Diagnostics.AddError("Listing created, but publishing failed", marketplaceErrorDetail(err))
			return
		}
		listing = published
	}

	resp.Diagnostics.Append(setListingState(ctx, &plan, listing, plan.Published)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MarketplaceListingResource) saveAfterFailedCreate(ctx context.Context, resp *resource.CreateResponse, plan *MarketplaceListingModel, l *client.Listing) {
	resp.Diagnostics.Append(setListingState(ctx, plan, l, types.BoolValue(false))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// ensurePublished takes a draft or paused listing to active: it re-runs the
// SSH access check when it is not ok and the hardware check when there has
// never been one (the server refuses to publish without both), then publishes.
func (r *MarketplaceListingResource) ensurePublished(ctx context.Context, l *client.Listing) (*client.Listing, error) {
	if l.SSHValidationState == nil || *l.SSHValidationState != "ok" {
		if _, err := r.client.ValidateListingSSH(ctx, l.ID); err != nil {
			return nil, err
		}
	}
	if l.LastVerifiedAt == nil {
		if _, err := r.client.VerifyListing(ctx, l.ID); err != nil {
			return nil, err
		}
	}
	return r.client.PublishListing(ctx, l.ID)
}

func (r *MarketplaceListingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var state MarketplaceListingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	l, err := r.client.GetListing(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Failed to read marketplace listing", marketplaceErrorDetail(err))
		return
	}
	if l.Status == listingDelisted {
		resp.State.RemoveResource(ctx) // deleted, kept server-side only for rental history
		return
	}
	resp.Diagnostics.Append(setListingState(ctx, &state, l, observedPublished(l, state.Published))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// observedPublished maps the listing's status to the `published` attribute.
// Drafts and manual pauses are unpublished, active listings published. A
// listing that is rented, or that the PLATFORM paused (unreachable host,
// turnover check, ...), keeps the value Terraform last recorded: the platform
// relists it on its own when the cause clears, and reporting `false` would
// make every plan try to publish it again, fighting the platform in a loop.
// A never-recorded value (import) counts as published: only a published
// listing gets rented or auto-paused.
func observedPublished(l *client.Listing, prior types.Bool) types.Bool {
	switch {
	case l.Status == listingActive:
		return types.BoolValue(true)
	case l.Status == listingDraft:
		return types.BoolValue(false)
	case l.Status == listingPaused && derefString(l.PauseReason) == pauseManual:
		return types.BoolValue(false)
	}
	if prior.IsNull() || prior.IsUnknown() {
		return types.BoolValue(true)
	}
	return prior
}

func (r *MarketplaceListingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var plan, state MarketplaceListingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	var listing *client.Listing
	if patch := listingPatch(&plan, &state); len(patch) > 0 {
		updated, err := r.client.UpdateListing(ctx, id, patch)
		if err != nil {
			resp.Diagnostics.AddError("Failed to update marketplace listing", marketplaceErrorDetail(err))
			return
		}
		listing = updated
	} else {
		got, err := r.client.GetListing(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Failed to read marketplace listing", marketplaceErrorDetail(err))
			return
		}
		listing = got
	}

	want := plan.Published.ValueBool()
	flipped := !state.Published.Equal(plan.Published)
	status, reason := listing.Status, derefString(listing.PauseReason)
	switch {
	case want && (status == listingDraft || (status == listingPaused && (reason == pauseManual || flipped))):
		// A platform pause is only overridden when the configuration itself
		// turned `published` on; otherwise the platform relists it.
		published, err := r.ensurePublished(ctx, listing)
		if err != nil {
			resp.Diagnostics.Append(setListingState(ctx, &plan, listing, state.Published)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Failed to publish marketplace listing", marketplaceErrorDetail(err))
			return
		}
		listing = published
	case !want && status == listingActive:
		paused, err := r.client.PauseListing(ctx, id)
		if err != nil {
			resp.Diagnostics.Append(setListingState(ctx, &plan, listing, state.Published)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("Failed to pause marketplace listing", marketplaceErrorDetail(err))
			return
		}
		listing = paused
	}
	// Rented, or wanted off while already a draft/paused: nothing to call. The
	// desired value is recorded; Read reconciles once the status moves.

	resp.Diagnostics.Append(setListingState(ctx, &plan, listing, plan.Published)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *MarketplaceListingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var state MarketplaceListingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.client.DeleteListing(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Failed to delete marketplace listing", marketplaceErrorDetail(err))
		return
	}
	if out != nil && out.Deleted && !out.HardDeleted {
		resp.Diagnostics.AddWarning("Listing delisted, not erased",
			fmt.Sprintf("Listing %s has rental history, so the platform delisted it (it is off the "+
				"marketplace and out of your listings) and keeps the record for that history.", state.ID.ValueString()))
	}
}

func (r *MarketplaceListingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// listingReplaceKeys names the create-only arguments whose change replaces
// the listing (same rule as the replaceIfKnownPrior* plan modifiers).
func listingReplaceKeys(plan, state *MarketplaceListingModel) []string {
	var keys []string
	differs := func(name string, p, s attr.Value) {
		if !s.IsNull() && !p.IsUnknown() && !p.Equal(s) {
			keys = append(keys, name)
		}
	}
	differs("ssh_host", plan.SSHHost, state.SSHHost)
	differs("ssh_port", plan.SSHPort, state.SSHPort)
	differs("ssh_user", plan.SSHUser, state.SSHUser)
	if !plan.SSHKeyID.IsNull() { // dropping it from configuration only forgets it
		differs("ssh_key_id", plan.SSHKeyID, state.SSHKeyID)
	}
	differs("allow_reimage", plan.AllowReimage, state.AllowReimage)
	differs("allow_disk_wipe", plan.AllowDiskWipe, state.AllowDiskWipe)
	differs("uplink_mbps", plan.UplinkMbps, state.UplinkMbps)
	differs("downlink_mbps", plan.DownlinkMbps, state.DownlinkMbps)
	return keys
}

// listingPatchKeys names (API field names) the updatable fields that differ
// between plan and state.
func listingPatchKeys(plan, state *MarketplaceListingModel) []string {
	var keys []string
	for k := range listingPatch(plan, state) {
		keys = append(keys, k)
	}
	return sortedStrings(keys)
}

// listingPatch builds the listings.update body from what changed. Only changed
// fields are sent: while rented the server refuses any field but
// delistAfterRental even when sent with its current value. A cleared optional
// field is sent as null.
func listingPatch(plan, state *MarketplaceListingModel) map[string]any {
	patch := map[string]any{}
	addStr := func(k string, p, s types.String) {
		if !p.IsUnknown() && !p.Equal(s) {
			if p.IsNull() {
				patch[k] = nil
			} else {
				patch[k] = p.ValueString()
			}
		}
	}
	addInt := func(k string, p, s types.Int64) {
		if !p.IsUnknown() && !p.Equal(s) {
			if p.IsNull() {
				patch[k] = nil
			} else {
				patch[k] = p.ValueInt64()
			}
		}
	}
	addBool := func(k string, p, s types.Bool) {
		if !p.IsUnknown() && !p.IsNull() && !p.Equal(s) {
			patch[k] = p.ValueBool()
		}
	}
	addStr("title", plan.Title, state.Title)
	addStr("description", plan.Description, state.Description)
	addStr("locationCountry", plan.LocationCountry, state.LocationCountry)
	addStr("locationCity", plan.LocationCity, state.LocationCity)
	addInt("pricePerDayCents", plan.PricePerDayCents, state.PricePerDayCents)
	if !plan.Currency.IsNull() {
		addStr("currency", plan.Currency, state.Currency)
	}
	addInt("bandwidthCapGbMonth", plan.BandwidthCapGbMonth, state.BandwidthCapGbMonth)
	addBool("cryptoMiningAllowed", plan.CryptoMiningAllowed, state.CryptoMiningAllowed)
	addStr("hostKind", plan.HostKind, state.HostKind)
	addBool("oneTimeOnly", plan.OneTimeOnly, state.OneTimeOnly)
	addInt("maxTermDays", plan.MaxTermDays, state.MaxTermDays)
	addBool("delistAfterRental", plan.DelistAfterRental, state.DelistAfterRental)
	addBool("spot", plan.Spot, state.Spot)
	return patch
}

// setListingState copies the API listing into m. Inputs the API does not
// return (ssh_key_id) keep their value; `published` is given by the caller.
func setListingState(ctx context.Context, m *MarketplaceListingModel, l *client.Listing, published types.Bool) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(l.ID)
	m.Status = types.StringValue(l.Status)
	m.Published = published
	if l.Title != nil {
		m.Title = types.StringValue(*l.Title)
	}
	m.Description = types.StringPointerValue(l.Description)
	if l.LocationCountry != nil {
		m.LocationCountry = types.StringValue(*l.LocationCountry)
	}
	m.LocationCity = types.StringPointerValue(l.LocationCity)
	if l.PricePerDayCents != nil {
		m.PricePerDayCents = types.Int64Value(*l.PricePerDayCents)
	}
	m.Currency = types.StringPointerValue(l.Currency)
	m.BandwidthCapGbMonth = types.Int64PointerValue(l.BandwidthCapGbMonth)
	m.CryptoMiningAllowed = boolOr(l.CryptoMiningAllowed, m.CryptoMiningAllowed)
	m.AllowReimage = boolOr(l.AllowReimage, m.AllowReimage)
	m.AllowDiskWipe = boolOr(l.AllowDiskWipe, m.AllowDiskWipe)
	if l.HostKind != nil {
		m.HostKind = types.StringValue(*l.HostKind)
	}
	m.OneTimeOnly = boolOr(l.OneTimeOnly, m.OneTimeOnly)
	m.MaxTermDays = types.Int64PointerValue(l.MaxTermDays)
	m.DelistAfterRental = boolOr(l.DelistAfterRental, m.DelistAfterRental)
	m.Spot = boolOr(l.Spot, m.Spot)
	m.UplinkMbps = types.Int64PointerValue(l.UplinkMbps)
	m.DownlinkMbps = types.Int64PointerValue(l.DownlinkMbps)
	if l.SSHHost != nil {
		m.SSHHost = types.StringValue(*l.SSHHost)
	}
	if l.SSHPort != nil {
		m.SSHPort = types.Int64Value(*l.SSHPort)
	}
	if l.SSHUser != nil {
		m.SSHUser = types.StringValue(*l.SSHUser)
	}
	if m.SSHKeyID.IsUnknown() {
		m.SSHKeyID = types.StringNull()
	}

	m.PauseReason = types.StringPointerValue(l.PauseReason)
	m.SSHValidationState = types.StringPointerValue(l.SSHValidationState)
	m.SSHValidationError = types.StringPointerValue(l.SSHValidationError)
	m.PublishedAt = types.StringPointerValue(l.PublishedAt)
	m.LastVerifiedAt = types.StringPointerValue(l.LastVerifiedAt)
	m.CreatedAt = types.StringPointerValue(l.CreatedAt)
	m.UpdatedAt = types.StringPointerValue(l.UpdatedAt)
	m.CPUModel = types.StringPointerValue(l.CPUModel)
	m.CPUCores = types.Int64PointerValue(l.CPUCores)
	m.CPUGhz = types.Float64PointerValue(l.CPUGhz)
	m.RAMGb = types.Int64PointerValue(l.RAMGb)
	m.RAMType = types.StringPointerValue(l.RAMType)
	m.VirtualizationPlatform = types.StringPointerValue(l.VirtualizationPlatform)
	m.NestedVirtualization = types.BoolPointerValue(l.NestedVirtualization)

	storage, d := listingStorageList(ctx, l.Storage)
	diags.Append(d...)
	m.Storage = storage
	gpu, d := listingGPUList(ctx, l.GPU)
	diags.Append(d...)
	m.GPU = gpu
	return diags
}

func listingStorageList(ctx context.Context, in []client.ListingStorage) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: listingStorageAttrTypes}
	elems := make([]attr.Value, 0, len(in))
	for _, s := range in {
		obj, d := types.ObjectValue(listingStorageAttrTypes, map[string]attr.Value{
			"type":    types.StringPointerValue(s.Type),
			"size_gb": types.Float64PointerValue(s.SizeGb),
			"model":   types.StringPointerValue(s.Model),
		})
		if d.HasError() {
			return types.ListNull(objType), d
		}
		elems = append(elems, obj)
	}
	return types.ListValueFrom(ctx, objType, elems)
}

func listingGPUList(ctx context.Context, in []client.ListingGPU) (types.List, diag.Diagnostics) {
	objType := types.ObjectType{AttrTypes: listingGPUAttrTypes}
	elems := make([]attr.Value, 0, len(in))
	for _, g := range in {
		obj, d := types.ObjectValue(listingGPUAttrTypes, map[string]attr.Value{
			"model":   types.StringPointerValue(g.Model),
			"vram_gb": types.Float64PointerValue(g.VramGb),
		})
		if d.HasError() {
			return types.ListNull(objType), d
		}
		elems = append(elems, obj)
	}
	return types.ListValueFrom(ctx, objType, elems)
}

func boolOr(v *bool, prior basetypes.BoolValue) types.Bool {
	if v != nil {
		return types.BoolValue(*v)
	}
	if prior.IsUnknown() {
		return types.BoolNull()
	}
	return prior
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
