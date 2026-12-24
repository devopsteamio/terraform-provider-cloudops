package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// Family-scoped helpers for the IAM data sources. There are no IAM resources:
// every IAM write route refuses an API token (backend/app/modules/iam/api.py,
// _reject_token_principal), and the provider has nothing else. Prefixed iam* to
// avoid symbol collisions with other resource families (per repo convention:
// generic helpers live in helpers.go only).

// iamStringsToList converts an API string slice to a known types.List.
func iamStringsToList(ss []string) types.List {
	vals := make([]attr.Value, 0, len(ss))
	for _, s := range ss {
		vals = append(vals, types.StringValue(s))
	}
	return types.ListValueMust(types.StringType, vals)
}

// iamUserModel is the shared TF view of a tenant user, used by both the
// cloudops_iam_user and cloudops_iam_users data sources.
type iamUserModel struct {
	ID         types.String `tfsdk:"id"`
	TenantID   types.String `tfsdk:"tenant_id"`
	ExternalID types.String `tfsdk:"external_id"`
	Email      types.String `tfsdk:"email"`
	Name       types.String `tfsdk:"name"`
	OrgRole    types.String `tfsdk:"org_role"`
	Status     types.String `tfsdk:"status"`
	LastSeenAt types.String `tfsdk:"last_seen_at"`
	CreatedAt  types.String `tfsdk:"created_at"`
	UpdatedAt  types.String `tfsdk:"updated_at"`
	Roles      types.List   `tfsdk:"roles"`
	Groups     types.List   `tfsdk:"groups"`
}

func iamUserToModel(u *client.IAMUser) iamUserModel {
	last := types.StringNull()
	if u.LastSeenAt != nil && *u.LastSeenAt != "" {
		last = types.StringValue(*u.LastSeenAt)
	}
	return iamUserModel{
		ID:         types.StringValue(u.ID),
		TenantID:   types.StringValue(u.TenantID),
		ExternalID: types.StringValue(u.ExternalID),
		Email:      types.StringValue(u.Email),
		Name:       types.StringValue(u.Name),
		OrgRole:    types.StringValue(u.OrgRole),
		Status:     types.StringValue(u.Status),
		LastSeenAt: last,
		CreatedAt:  types.StringValue(u.CreatedAt),
		UpdatedAt:  types.StringValue(u.UpdatedAt),
		Roles:      iamStringsToList(u.Roles),
		Groups:     iamStringsToList(u.Groups),
	}
}

// iamUserComputedAttributes returns the all-computed data-source attribute set
// for a tenant user. Callers may override id/email to make them lookup inputs.
func iamUserComputedAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"id": dschema.StringAttribute{
			MarkdownDescription: "User UUID (tenant-local).",
			Computed:            true,
		},
		"tenant_id": dschema.StringAttribute{
			MarkdownDescription: "Owning tenant.",
			Computed:            true,
		},
		"external_id": dschema.StringAttribute{
			MarkdownDescription: "Control-plane user id (JWT `sub`).",
			Computed:            true,
		},
		"email": dschema.StringAttribute{
			MarkdownDescription: "User email (synced from the identity provider).",
			Computed:            true,
		},
		"name": dschema.StringAttribute{
			MarkdownDescription: "Display name (synced from the identity provider).",
			Computed:            true,
		},
		"org_role": dschema.StringAttribute{
			MarkdownDescription: "Organization role (`viewer`, `billing`, `member`, `admin`, `owner`). " +
				"Synced from the JWT on every login.",
			Computed: true,
		},
		"status": dschema.StringAttribute{
			MarkdownDescription: "Account status (e.g. `active`, `suspended`).",
			Computed:            true,
		},
		"last_seen_at": dschema.StringAttribute{
			MarkdownDescription: "Last authenticated activity (RFC 3339), or null.",
			Computed:            true,
		},
		"created_at": dschema.StringAttribute{
			MarkdownDescription: "Creation timestamp (RFC 3339).",
			Computed:            true,
		},
		"updated_at": dschema.StringAttribute{
			MarkdownDescription: "Last update timestamp (RFC 3339).",
			Computed:            true,
		},
		"roles": dschema.ListAttribute{
			MarkdownDescription: "Names of directly assigned roles.",
			ElementType:         types.StringType,
			Computed:            true,
		},
		"groups": dschema.ListAttribute{
			MarkdownDescription: "Names of groups the user belongs to.",
			ElementType:         types.StringType,
			Computed:            true,
		},
	}
}
