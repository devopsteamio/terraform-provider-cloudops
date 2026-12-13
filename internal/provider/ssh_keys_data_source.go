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
	_ datasource.DataSource              = &SSHKeysDataSource{}
	_ datasource.DataSourceWithConfigure = &SSHKeysDataSource{}
)

func init() { registerDataSource(NewSSHKeysDataSource) }

// NewSSHKeysDataSource registers data.cloudops_ssh_keys.
func NewSSHKeysDataSource() datasource.DataSource {
	return &SSHKeysDataSource{}
}

// SSHKeysDataSource lists every SSH key in the tenant.
type SSHKeysDataSource struct {
	client *client.Client
}

type sshKeysDataSourceKeyModel struct {
	ID            types.String `tfsdk:"id"`
	KeyName       types.String `tfsdk:"key_name"`
	PublicKey     types.String `tfsdk:"public_key"`
	Fingerprint   types.String `tfsdk:"fingerprint"`
	HasPrivateKey types.Bool   `tfsdk:"has_private_key"`
}

type SSHKeysDataSourceModel struct {
	Keys []sshKeysDataSourceKeyModel `tfsdk:"keys"`
}

func (d *SSHKeysDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_keys"
}

func (d *SSHKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all SSH keys registered in the tenant (most recently created " +
			"first). The API offers no server-side filtering — narrow the result with Terraform " +
			"expressions (`for` / `one()`), or use the singular `cloudops_ssh_key` data source for " +
			"a by-name lookup.",
		Attributes: map[string]schema.Attribute{
			"keys": schema.ListNestedAttribute{
				MarkdownDescription: "All SSH keys in the tenant.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							MarkdownDescription: "Key identifier (UUID).",
							Computed:            true,
						},
						"key_name": schema.StringAttribute{
							MarkdownDescription: "Human-readable key name.",
							Computed:            true,
						},
						"public_key": schema.StringAttribute{
							MarkdownDescription: "OpenSSH public key line.",
							Computed:            true,
						},
						"fingerprint": schema.StringAttribute{
							MarkdownDescription: "SHA256 fingerprint computed by the platform.",
							Computed:            true,
						},
						"has_private_key": schema.BoolAttribute{
							MarkdownDescription: "Whether the platform holds the private half " +
								"(server-generated or completed keys).",
							Computed: true,
						},
					},
				},
			},
		},
	}
}

func (d *SSHKeysDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SSHKeysDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SSHKeysDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	keys, err := d.client.ListSSHKeys(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list SSH keys", err.Error())
		return
	}

	data.Keys = make([]sshKeysDataSourceKeyModel, 0, len(keys))
	for _, k := range keys {
		data.Keys = append(data.Keys, sshKeysDataSourceKeyModel{
			ID:            types.StringValue(k.ID),
			KeyName:       types.StringValue(k.KeyName),
			PublicKey:     types.StringValue(k.PublicKey),
			Fingerprint:   types.StringValue(k.Fingerprint),
			HasPrivateKey: types.BoolValue(k.HasPrivateKey),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
