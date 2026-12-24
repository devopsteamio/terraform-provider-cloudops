package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &MarketplaceListingsDataSource{}
	_ datasource.DataSourceWithConfigure = &MarketplaceListingsDataSource{}
)

func init() { registerDataSource(NewMarketplaceListingsDataSource) }

// NewMarketplaceListingsDataSource registers data.cloudops_marketplace_listings.
func NewMarketplaceListingsDataSource() datasource.DataSource {
	return &MarketplaceListingsDataSource{}
}

// MarketplaceListingsDataSource lists the organization's marketplace listings
// (delisted ones excluded), curated fields only.
type MarketplaceListingsDataSource struct {
	client *client.MarketplaceClient
}

type marketplaceListingsItemModel struct {
	ID               types.String `tfsdk:"id"`
	Status           types.String `tfsdk:"status"`
	PauseReason      types.String `tfsdk:"pause_reason"`
	Title            types.String `tfsdk:"title"`
	LocationCountry  types.String `tfsdk:"location_country"`
	LocationCity     types.String `tfsdk:"location_city"`
	PricePerDayCents types.Int64  `tfsdk:"price_per_day_cents"`
	Currency         types.String `tfsdk:"currency"`
	CPUModel         types.String `tfsdk:"cpu_model"`
	CPUCores         types.Int64  `tfsdk:"cpu_cores"`
	RAMGb            types.Int64  `tfsdk:"ram_gb"`
	UplinkMbps       types.Int64  `tfsdk:"uplink_mbps"`
	PublishedAt      types.String `tfsdk:"published_at"`
	LastVerifiedAt   types.String `tfsdk:"last_verified_at"`
	CreatedAt        types.String `tfsdk:"created_at"`
}

type MarketplaceListingsDataSourceModel struct {
	Status   types.String                   `tfsdk:"status"`
	Listings []marketplaceListingsItemModel `tfsdk:"listings"`
}

func (d *MarketplaceListingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_marketplace_listings"
}

func (d *MarketplaceListingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	num := func(desc string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists your organization's marketplace listings (drafts, published, paused and " +
			"rented; deleted ones are left out). Needs only `control_plane_token`; a read-only org API token " +
			"is enough. A field the API leaves out of its list answer is null.",
		Attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				MarkdownDescription: "Only listings with this status (`draft`, `active`, `paused`, `rented`).",
				Optional:            true,
			},
			"listings": schema.ListNestedAttribute{
				MarkdownDescription: "The listings, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                  str("Listing identifier."),
					"status":              str("`draft`, `active`, `paused` or `rented`."),
					"pause_reason":        str("Why a paused listing is paused."),
					"title":               str("Title."),
					"location_country":    str("ISO 3166-1 alpha-2 country code."),
					"location_city":       str("City or region label."),
					"price_per_day_cents": num("Price per day in cents."),
					"currency":            str("Price currency."),
					"cpu_model":           str("CPU model."),
					"cpu_cores":           num("CPU cores."),
					"ram_gb":              num("Memory in GB."),
					"uplink_mbps":         num("Declared uplink in Mbps."),
					"published_at":        str("When first published (RFC 3339)."),
					"last_verified_at":    str("When the hardware check last ran (RFC 3339)."),
					"created_at":          str("Creation time (RFC 3339)."),
				}},
			},
		},
	}
}

func (d *MarketplaceListingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = marketplaceClient(req.ProviderData, &resp.Diagnostics)
}

func (d *MarketplaceListingsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Control-plane API token missing", "The provider has no control-plane client configured.")
		return
	}
	var data MarketplaceListingsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	listings, err := d.client.ListListings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list marketplace listings", marketplaceErrorDetail(err))
		return
	}
	data.Listings = make([]marketplaceListingsItemModel, 0, len(listings))
	for _, l := range listings {
		if !data.Status.IsNull() && l.Status != data.Status.ValueString() {
			continue
		}
		data.Listings = append(data.Listings, marketplaceListingsItemModel{
			ID:               types.StringValue(l.ID),
			Status:           types.StringValue(l.Status),
			PauseReason:      types.StringPointerValue(l.PauseReason),
			Title:            types.StringPointerValue(l.Title),
			LocationCountry:  types.StringPointerValue(l.LocationCountry),
			LocationCity:     types.StringPointerValue(l.LocationCity),
			PricePerDayCents: types.Int64PointerValue(l.PricePerDayCents),
			Currency:         types.StringPointerValue(l.Currency),
			CPUModel:         types.StringPointerValue(l.CPUModel),
			CPUCores:         types.Int64PointerValue(l.CPUCores),
			RAMGb:            types.Int64PointerValue(l.RAMGb),
			UplinkMbps:       types.Int64PointerValue(l.UplinkMbps),
			PublishedAt:      types.StringPointerValue(l.PublishedAt),
			LastVerifiedAt:   types.StringPointerValue(l.LastVerifiedAt),
			CreatedAt:        types.StringPointerValue(l.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
