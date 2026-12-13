package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

var (
	_ datasource.DataSource              = &IAMUserDataSource{}
	_ datasource.DataSourceWithConfigure = &IAMUserDataSource{}
)

func init() { registerDataSource(NewIAMUserDataSource) }

// NewIAMUserDataSource registers data.cloudops_iam_user.
func NewIAMUserDataSource() datasource.DataSource {
	return &IAMUserDataSource{}
}

// IAMUserDataSource looks up a tenant user by id or email. Users cannot be
// created or deleted via the API (they materialize on first login), which is
// why there is no user resource.
type IAMUserDataSource struct {
	client *client.Client
}

func (d *IAMUserDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_iam_user"
}

func (d *IAMUserDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := iamUserComputedAttributes()
	attrs["id"] = schema.StringAttribute{
		MarkdownDescription: "User UUID. Exactly one of `id` or `email` must be set.",
		Optional:            true,
		Computed:            true,
	}
	attrs["email"] = schema.StringAttribute{
		MarkdownDescription: "User email (case-insensitive match). Exactly one of `id` or `email` must be set.",
		Optional:            true,
		Computed:            true,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Look up a tenant IAM user by `id` or `email` — typically to feed " +
			"`cloudops_iam_user_role_assignment` or `cloudops_iam_group_membership`. " +
			"Email lookup scans the user list (there is no lookup-by-email endpoint).",
		Attributes: attrs,
	}
}

func (d *IAMUserDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *IAMUserDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data iamUserModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasID := !data.ID.IsNull() && data.ID.ValueString() != ""
	hasEmail := !data.Email.IsNull() && data.Email.ValueString() != ""
	if hasID == hasEmail {
		resp.Diagnostics.AddError("Invalid lookup",
			"Exactly one of `id` or `email` must be set.")
		return
	}

	var user *client.IAMUser
	if hasID {
		u, err := d.client.GetIAMUser(ctx, data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Failed to read IAM user", err.Error())
			return
		}
		user = u
	} else {
		users, err := d.client.ListIAMUsers(ctx)
		if err != nil {
			resp.Diagnostics.AddError("Failed to list IAM users", err.Error())
			return
		}
		want := data.Email.ValueString()
		var matches []*client.IAMUser
		for i := range users {
			if strings.EqualFold(users[i].Email, want) {
				matches = append(matches, &users[i])
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddError("IAM user not found",
				fmt.Sprintf("no tenant user with email %q exists (users appear after their first login)", want))
			return
		case 1:
			user = matches[0]
		default:
			// Emails are not unique (identity key is the external id, and users
			// are never deleted) — a recreated control-plane account leaves
			// multiple rows. Guessing could bind roles to a stale identity.
			ids := make([]string, 0, len(matches))
			for _, m := range matches {
				ids = append(ids, m.ID)
			}
			resp.Diagnostics.AddError("IAM user email is ambiguous",
				fmt.Sprintf("%d tenant users share email %q (ids: %s) — look the user up by `id` instead",
					len(matches), want, strings.Join(ids, ", ")))
			return
		}
	}

	data = iamUserToModel(user)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
