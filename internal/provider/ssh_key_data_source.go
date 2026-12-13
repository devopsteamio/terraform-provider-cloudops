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
	_ datasource.DataSource              = &SSHKeyDataSource{}
	_ datasource.DataSourceWithConfigure = &SSHKeyDataSource{}
)

func init() { registerDataSource(NewSSHKeyDataSource) }

// NewSSHKeyDataSource registers data.cloudops_ssh_key.
func NewSSHKeyDataSource() datasource.DataSource {
	return &SSHKeyDataSource{}
}

// SSHKeyDataSource looks up an SSH key by id or key_name.
type SSHKeyDataSource struct {
	client *client.Client
}

type SSHKeyDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	KeyName     types.String `tfsdk:"key_name"`
	PublicKey   types.String `tfsdk:"public_key"`
	Fingerprint types.String `tfsdk:"fingerprint"`
}

func (d *SSHKeyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (d *SSHKeyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up an existing SSH key by `id` or `key_name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Key UUID. Exactly one of `id` or `key_name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"key_name": schema.StringAttribute{
				MarkdownDescription: "Key name. Exactly one of `id` or `key_name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"public_key": schema.StringAttribute{
				MarkdownDescription: "OpenSSH public key line.",
				Computed:            true,
			},
			"fingerprint": schema.StringAttribute{
				MarkdownDescription: "SHA256 fingerprint.",
				Computed:            true,
			},
		},
	}
}

func (d *SSHKeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SSHKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SSHKeyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasID := !data.ID.IsNull() && data.ID.ValueString() != ""
	hasName := !data.KeyName.IsNull() && data.KeyName.ValueString() != ""
	if hasID == hasName {
		resp.Diagnostics.AddError("Invalid lookup",
			"Exactly one of `id` or `key_name` must be set.")
		return
	}

	var key *client.SSHKey
	var err error
	if hasID {
		key, err = d.client.GetSSHKey(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read SSH key", err.Error())
			return
		}
	} else {
		keys, lerr := d.client.ListSSHKeys(ctx)
		if lerr != nil {
			resp.Diagnostics.AddError("Failed to list SSH keys", lerr.Error())
			return
		}
		want := data.KeyName.ValueString()
		for _, k := range keys {
			if k.KeyName == want {
				key, err = d.client.GetSSHKey(ctx, k.ID)
				if err != nil {
					resp.Diagnostics.AddError("Failed to read SSH key", err.Error())
					return
				}
				break
			}
		}
		if key == nil {
			resp.Diagnostics.AddError("SSH key not found",
				fmt.Sprintf("no SSH key named %q exists in this tenant", want))
			return
		}
	}

	data.ID = types.StringValue(key.ID)
	data.KeyName = types.StringValue(key.KeyName)
	data.PublicKey = types.StringValue(key.PublicKey)
	data.Fingerprint = types.StringValue(key.Fingerprint)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
