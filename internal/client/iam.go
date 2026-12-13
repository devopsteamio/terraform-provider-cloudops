package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// The IAM module is mounted at /api/iam with routes declared as "/roles",
// "/users", ... on the router — collection paths therefore have NO trailing
// slash (unlike ssh-keys, whose router registers "/").
//
// List endpoints use the shared PageParams (limit 1..1000, offset >= 0) and
// return keyed objects without totals or cursors, so the client pages blindly
// by offset until it gets a short page.

const iamPageLimit = 1000

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

// IAMRole is the tenant API's role representation (TenantRoleResponse).
type IAMRole struct {
	ID          string   `json:"id"`
	TenantID    string   `json:"tenant_id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsSystem    bool     `json:"is_system"`
	Permissions []string `json:"permissions"`
	UserCount   int      `json:"user_count"`
	GroupCount  int      `json:"group_count"`
}

// IAMRoleCreate is the POST /api/iam/roles body.
type IAMRoleCreate struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// IAMRoleUpdate is the PATCH body; nil fields are omitted (left untouched).
type IAMRoleUpdate struct {
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	Permissions *[]string `json:"permissions,omitempty"`
}

func (c *Client) CreateIAMRole(ctx context.Context, in IAMRoleCreate) (*IAMRole, error) {
	if in.Permissions == nil {
		in.Permissions = []string{}
	}
	var out IAMRole
	if err := c.Do(ctx, http.MethodPost, "/api/iam/roles", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetIAMRole(ctx context.Context, id string) (*IAMRole, error) {
	var out IAMRole
	if err := c.Do(ctx, http.MethodGet, "/api/iam/roles/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateIAMRole(ctx context.Context, id string, in IAMRoleUpdate) (*IAMRole, error) {
	var out IAMRole
	if err := c.Do(ctx, http.MethodPatch, "/api/iam/roles/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteIAMRole(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/iam/roles/"+id, nil, nil, nil)
}

// ListIAMRoles returns every tenant role (all pages), ordered by name.
func (c *Client) ListIAMRoles(ctx context.Context) ([]IAMRole, error) {
	var all []IAMRole
	for offset := 0; ; offset += iamPageLimit {
		var out struct {
			Roles []IAMRole `json:"roles"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/iam/roles", iamPageQuery(offset), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Roles...)
		if len(out.Roles) < iamPageLimit {
			return all, nil
		}
	}
}

// ---------------------------------------------------------------------------
// Groups
// ---------------------------------------------------------------------------

// IAMGroup is the tenant API's group representation (TenantGroupResponse).
// Note the read model exposes role NAMES; the write side (SetIAMGroupRoles)
// takes role IDs — callers must map via ListIAMRoles.
type IAMGroup struct {
	ID          string   `json:"id"`
	TenantID    string   `json:"tenant_id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	IsSystem    bool     `json:"is_system"`
	MemberCount int      `json:"member_count"`
	RoleNames   []string `json:"role_names"`
}

// IAMGroupCreate is the POST /api/iam/groups body.
type IAMGroupCreate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// IAMGroupUpdate is the PATCH body; nil fields are omitted.
type IAMGroupUpdate struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

func (c *Client) CreateIAMGroup(ctx context.Context, in IAMGroupCreate) (*IAMGroup, error) {
	var out IAMGroup
	if err := c.Do(ctx, http.MethodPost, "/api/iam/groups", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetIAMGroup(ctx context.Context, id string) (*IAMGroup, error) {
	var out IAMGroup
	if err := c.Do(ctx, http.MethodGet, "/api/iam/groups/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateIAMGroup(ctx context.Context, id string, in IAMGroupUpdate) (*IAMGroup, error) {
	var out IAMGroup
	if err := c.Do(ctx, http.MethodPatch, "/api/iam/groups/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteIAMGroup(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/iam/groups/"+id, nil, nil, nil)
}

// ListIAMGroups returns every tenant group (all pages), ordered by name.
func (c *Client) ListIAMGroups(ctx context.Context) ([]IAMGroup, error) {
	var all []IAMGroup
	for offset := 0; ; offset += iamPageLimit {
		var out struct {
			Groups []IAMGroup `json:"groups"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/iam/groups", iamPageQuery(offset), nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Groups...)
		if len(out.Groups) < iamPageLimit {
			return all, nil
		}
	}
}

// SetIAMGroupMembers authoritatively replaces the group's member list.
// The API validates every id (any miss rejects the whole request with 400)
// and returns the group — note the response carries only member_count, not
// the ids. A missing group also surfaces as 400 "Group not found" here.
func (c *Client) SetIAMGroupMembers(ctx context.Context, groupID string, userIDs []string) (*IAMGroup, error) {
	if userIDs == nil {
		userIDs = []string{}
	}
	in := struct {
		UserIDs []string `json:"user_ids"`
	}{UserIDs: userIDs}
	var out IAMGroup
	if err := c.Do(ctx, http.MethodPut, "/api/iam/groups/"+groupID+"/members", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetIAMGroupRoles authoritatively replaces the group's role assignments
// (by role id). Missing group/role surfaces as 400.
func (c *Client) SetIAMGroupRoles(ctx context.Context, groupID string, roleIDs []string) (*IAMGroup, error) {
	if roleIDs == nil {
		roleIDs = []string{}
	}
	in := struct {
		RoleIDs []string `json:"role_ids"`
	}{RoleIDs: roleIDs}
	var out IAMGroup
	if err := c.Do(ctx, http.MethodPut, "/api/iam/groups/"+groupID+"/roles", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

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

// AssignIAMUserRole assigns a role to a user (204, idempotent — re-POST of an
// existing assignment is a silent no-op).
func (c *Client) AssignIAMUserRole(ctx context.Context, userID, roleID string) error {
	return c.Do(ctx, http.MethodPost, "/api/iam/users/"+userID+"/roles/"+roleID, nil, nil, nil)
}

// RemoveIAMUserRole removes a direct role assignment (204; 404 "Role
// assignment not found" if already gone).
func (c *Client) RemoveIAMUserRole(ctx context.Context, userID, roleID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/iam/users/"+userID+"/roles/"+roleID, nil, nil, nil)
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
