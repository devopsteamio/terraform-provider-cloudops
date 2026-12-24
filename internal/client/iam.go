package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// Read-only: every IAM write route refuses an API token.
//
// The IAM module is mounted at /api/iam with routes declared as "/users",
// "/permissions", ... on the router — collection paths therefore have NO trailing
// slash (unlike ssh-keys, whose router registers "/").
//
// List endpoints use the shared PageParams (limit 1..1000, offset >= 0) and
// return keyed objects without totals or cursors, so the client pages blindly
// by offset until it gets a short page.

const iamPageLimit = 1000

// ---------------------------------------------------------------------------
// Users
// ---------------------------------------------------------------------------

// IAMUser is the tenant API's user representation (TenantUserResponse).
// Users materialize when they first authenticate (JWT sync); they cannot be
// created or deleted through the API — hence data-source-only in the provider.
type IAMUser struct {
	ID         string   `json:"id"`
	TenantID   string   `json:"tenant_id"`
	ExternalID string   `json:"external_id"`
	Email      string   `json:"email"`
	Name       string   `json:"name"`
	OrgRole    string   `json:"org_role"`
	Status     string   `json:"status"`
	LastSeenAt *string  `json:"last_seen_at"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
	Roles      []string `json:"roles"`  // resolved role NAMES (direct assignments)
	Groups     []string `json:"groups"` // resolved group NAMES (memberships)
}

func (c *Client) GetIAMUser(ctx context.Context, id string) (*IAMUser, error) {
	var out IAMUser
	if err := c.Do(ctx, http.MethodGet, "/api/iam/users/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListIAMUsers returns every tenant user (all pages), ordered by email.
func (c *Client) ListIAMUsers(ctx context.Context) ([]IAMUser, error) {
	var all []IAMUser
	for offset := 0; ; offset += iamPageLimit {
		var out struct {
			Users []IAMUser `json:"users"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/iam/users", iamPageQuery(offset), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Users...)
		if len(out.Users) < iamPageLimit {
			return all, nil
		}
	}
}

// ---------------------------------------------------------------------------
// Permissions catalog
// ---------------------------------------------------------------------------

// IAMPermissionsCatalog is the static vocabulary for role permissions.
type IAMPermissionsCatalog struct {
	Resources []string `json:"resources"`
	Actions   []string `json:"actions"`
	Wildcards []string `json:"wildcards"`
	Format    string   `json:"format"`
}

func (c *Client) GetIAMPermissions(ctx context.Context) (*IAMPermissionsCatalog, error) {
	var out IAMPermissionsCatalog
	if err := c.Do(ctx, http.MethodGet, "/api/iam/permissions", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func iamPageQuery(offset int) url.Values {
	q := url.Values{}
	q.Set("limit", strconv.Itoa(iamPageLimit))
	q.Set("offset", strconv.Itoa(offset))
	return q
}
