package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// This file covers the security & firewall family:
// security groups (+rules, +server attachments), networks,
// firewall policies (+rules, +server attachments).
//
// Collection-path conventions (FastAPI mounts):
//   /api/security-groups/          (trailing slash on the collection)
//   /api/networks/                 (trailing slash on the collection)
//   /api/firewall/policies         (NO trailing slash — sub-route of /api/firewall)

// ---------------------------------------------------------------------------
// Security groups
// ---------------------------------------------------------------------------

// SecurityGroup is the API's security group representation
// (SecurityGroupResponse / SecurityGroupListItem).
type SecurityGroup struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Notes          *string `json:"notes"`
	GroupType      string  `json:"group_type"`
	VlanID         *int    `json:"vlan_id"`
	IsDefault      bool    `json:"is_default"`
	AWXInventoryID *int    `json:"awx_inventory_id"`
	AWXGroupID     *int    `json:"awx_group_id"`
	TenantID       string  `json:"tenant_id"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// SecurityGroupCreate is the POST body (SecurityGroupCreate schema).
type SecurityGroupCreate struct {
	Name      string  `json:"name"`
	Notes     *string `json:"notes,omitempty"`
	GroupType string  `json:"group_type,omitempty"`
}

// SecurityGroupUpdate is the PUT body. The API skips null fields, so callers
// clear notes by sending "" (stored as empty, read back as null by the provider).
type SecurityGroupUpdate struct {
	Name  string `json:"name"`
	Notes string `json:"notes"`
}

func (c *Client) CreateSecurityGroup(ctx context.Context, in SecurityGroupCreate) (*SecurityGroup, error) {
	var out SecurityGroup
	if err := c.Do(ctx, http.MethodPost, "/api/security-groups/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetSecurityGroup(ctx context.Context, id string) (*SecurityGroup, error) {
	var out SecurityGroup
	if err := c.Do(ctx, http.MethodGet, "/api/security-groups/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateSecurityGroup(ctx context.Context, id string, in SecurityGroupUpdate) (*SecurityGroup, error) {
	var out SecurityGroup
	if err := c.Do(ctx, http.MethodPut, "/api/security-groups/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSecurityGroup(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/security-groups/"+id, nil, nil, nil)
}

// ListSecurityGroups returns all security groups (bare-array list, no rules).
func (c *Client) ListSecurityGroups(ctx context.Context) ([]SecurityGroup, error) {
	var out []SecurityGroup
	if err := c.Do(ctx, http.MethodGet, "/api/security-groups/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Security group rules
// ---------------------------------------------------------------------------

// SecurityGroupRule is a firewall rule inside a security group
// (FirewallRuleResponse).
type SecurityGroupRule struct {
	ID              string  `json:"id"`
	SecurityGroupID string  `json:"security_group_id"`
	Direction       string  `json:"direction"`
	Protocol        string  `json:"protocol"`
	PortRange       *string `json:"port_range"`
	Source          string  `json:"source"`
	Destination     string  `json:"destination"`
	Action          string  `json:"action"`
	Position        int     `json:"position"`
	Description     *string `json:"description"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

// SecurityGroupRuleCreate is the POST body (FirewallRuleCreate schema).
type SecurityGroupRuleCreate struct {
	Direction   string  `json:"direction"`
	Protocol    string  `json:"protocol"`
	PortRange   *string `json:"port_range,omitempty"`
	Source      string  `json:"source"`
	Destination string  `json:"destination"`
	Action      string  `json:"action"`
	Position    int     `json:"position"`
	Description *string `json:"description,omitempty"`
}

// SecurityGroupRuleUpdate is the PUT body. All fields are always sent;
// port_range/description use "" as the clear sentinel because the API
// ignores explicit nulls on partial updates.
type SecurityGroupRuleUpdate struct {
	Direction   string `json:"direction"`
	Protocol    string `json:"protocol"`
	PortRange   string `json:"port_range"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Action      string `json:"action"`
	Position    int    `json:"position"`
	Description string `json:"description"`
}

func (c *Client) CreateSecurityGroupRule(ctx context.Context, sgID string, in SecurityGroupRuleCreate) (*SecurityGroupRule, error) {
	var out SecurityGroupRule
	if err := c.Do(ctx, http.MethodPost, "/api/security-groups/"+sgID+"/rules", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSecurityGroupRules lists a group's rules. There is no single-rule GET
// endpoint; callers filter this list by rule id.
func (c *Client) ListSecurityGroupRules(ctx context.Context, sgID string) ([]SecurityGroupRule, error) {
	var out []SecurityGroupRule
	if err := c.Do(ctx, http.MethodGet, "/api/security-groups/"+sgID+"/rules", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) UpdateSecurityGroupRule(ctx context.Context, sgID, ruleID string, in SecurityGroupRuleUpdate) (*SecurityGroupRule, error) {
	var out SecurityGroupRule
	if err := c.Do(ctx, http.MethodPut, "/api/security-groups/"+sgID+"/rules/"+ruleID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSecurityGroupRule(ctx context.Context, sgID, ruleID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/security-groups/"+sgID+"/rules/"+ruleID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Security group <-> server attachments
// ---------------------------------------------------------------------------

// SGServerRef is a server entry in a security group's member list.
type SGServerRef struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	NebulaIP   *string `json:"nebula_ip"`
	Status     *string `json:"status"`
	ServerType string  `json:"server_type"`
}

// ListSecurityGroupServers lists servers assigned to a security group.
func (c *Client) ListSecurityGroupServers(ctx context.Context, sgID string) ([]SGServerRef, error) {
	var out struct {
		Servers []SGServerRef `json:"servers"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/security-groups/"+sgID+"/servers", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Servers, nil
}

// AssignServerToSecurityGroup attaches a server to a group. The returned
// warning (may be empty) signals that membership was recorded but the host
// has no firewall backend, so rules are NOT enforced yet.
func (c *Client) AssignServerToSecurityGroup(ctx context.Context, sgID, serverID string) (string, error) {
	var out struct {
		Message string `json:"message"`
		Warning string `json:"warning"`
	}
	err := c.Do(ctx, http.MethodPost, "/api/security-groups/"+sgID+"/servers/"+serverID, nil, nil, &out)
	return out.Warning, err
}

// RemoveServerFromSecurityGroup detaches a server. The API refuses (400) to
// remove a server's LAST group — attach the replacement first.
func (c *Client) RemoveServerFromSecurityGroup(ctx context.Context, sgID, serverID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/security-groups/"+sgID+"/servers/"+serverID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Networks
// ---------------------------------------------------------------------------

// Network is the API's network representation (NetworkResponse).
type Network struct {
	ID              string  `json:"id"`
	TenantID        string  `json:"tenant_id"`
	Name            string  `json:"name"`
	Cidr            string  `json:"cidr"`
	Gateway         *string `json:"gateway"`
	DNSServers      *string `json:"dns_servers"`
	BridgeName      string  `json:"bridge_name"`
	NetworkType     string  `json:"network_type"`
	ParentNetworkID *string `json:"parent_network_id"`
	Notes           *string `json:"notes"`
	AvailableIPs    int     `json:"available_ips"`
	UsedIPs         int     `json:"used_ips"`
	CreatedAt       string  `json:"created_at"`
	UpdatedAt       string  `json:"updated_at"`
}

// NetworkCreate is the POST body (NetworkCreate schema).
type NetworkCreate struct {
	Name            string  `json:"name"`
	Cidr            string  `json:"cidr"`
	Gateway         *string `json:"gateway,omitempty"`
	DNSServers      *string `json:"dns_servers,omitempty"`
	BridgeName      string  `json:"bridge_name,omitempty"`
	NetworkType     string  `json:"network_type,omitempty"`
	ParentNetworkID *string `json:"parent_network_id,omitempty"`
	Notes           *string `json:"notes,omitempty"`
}

// NetworkUpdate is the PUT body. gateway/dns_servers cannot be cleared in
// place (the API skips nulls and rejects/ignores ""); notes clears via "".
type NetworkUpdate struct {
	Name       string  `json:"name"`
	Gateway    *string `json:"gateway,omitempty"`
	DNSServers *string `json:"dns_servers,omitempty"`
	BridgeName string  `json:"bridge_name"`
	Notes      string  `json:"notes"`
}

func (c *Client) CreateNetwork(ctx context.Context, in NetworkCreate) (*Network, error) {
	var out Network
	if err := c.Do(ctx, http.MethodPost, "/api/networks/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetNetwork(ctx context.Context, id string) (*Network, error) {
	var out Network
	if err := c.Do(ctx, http.MethodGet, "/api/networks/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateNetwork(ctx context.Context, id string, in NetworkUpdate) (*Network, error) {
	var out Network
	if err := c.Do(ctx, http.MethodPut, "/api/networks/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteNetwork(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/networks/"+id, nil, nil, nil)
}

// ListNetworks returns every network. The endpoint pages at limit=1000, so
// loop rather than silently truncating a large tenant's list.
func (c *Client) ListNetworks(ctx context.Context) ([]Network, error) {
	const pageSize = 1000
	var all []Network
	for offset := 0; ; offset += pageSize {
		q := url.Values{
			"limit":  []string{strconv.Itoa(pageSize)},
			"offset": []string{strconv.Itoa(offset)},
		}
		var out struct {
			Networks []Network `json:"networks"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/networks/", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Networks...)
		if len(out.Networks) < pageSize {
			return all, nil
		}
	}
}

// ---------------------------------------------------------------------------
// Firewall policies
// ---------------------------------------------------------------------------

// FirewallPolicy is the API's host firewall policy (FirewallPolicyResponse).
type FirewallPolicy struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	Description *string              `json:"description"`
	IsSystem    bool                 `json:"is_system"`
	TenantID    string               `json:"tenant_id"`
	Rules       []FirewallPolicyRule `json:"rules"`
	CreatedAt   string               `json:"created_at"`
	UpdatedAt   string               `json:"updated_at"`
}

// FirewallPolicyCreate is the POST body.
type FirewallPolicyCreate struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

// FirewallPolicyUpdate is the PUT body; description clears via "".
type FirewallPolicyUpdate struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (c *Client) CreateFirewallPolicy(ctx context.Context, in FirewallPolicyCreate) (*FirewallPolicy, error) {
	var out FirewallPolicy
	if err := c.Do(ctx, http.MethodPost, "/api/firewall/policies", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetFirewallPolicy(ctx context.Context, id string) (*FirewallPolicy, error) {
	var out FirewallPolicy
	if err := c.Do(ctx, http.MethodGet, "/api/firewall/policies/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateFirewallPolicy(ctx context.Context, id string, in FirewallPolicyUpdate) (*FirewallPolicy, error) {
	var out FirewallPolicy
	if err := c.Do(ctx, http.MethodPut, "/api/firewall/policies/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteFirewallPolicy(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/firewall/policies/"+id, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Firewall policy rules
// ---------------------------------------------------------------------------

// FirewallPolicyRule is a host firewall rule (HostFirewallRuleResponse).
type FirewallPolicyRule struct {
	ID          string  `json:"id"`
	PolicyID    string  `json:"policy_id"`
	Direction   string  `json:"direction"`
	Protocol    string  `json:"protocol"`
	PortRange   *string `json:"port_range"`
	Source      string  `json:"source"`
	Destination string  `json:"destination"`
	Action      string  `json:"action"`
	Position    int     `json:"position"`
	Description *string `json:"description"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// FirewallPolicyRuleCreate is the POST body (HostFirewallRuleCreate schema).
type FirewallPolicyRuleCreate struct {
	Direction   string  `json:"direction"`
	Protocol    string  `json:"protocol"`
	PortRange   *string `json:"port_range,omitempty"`
	Source      string  `json:"source"`
	Destination string  `json:"destination"`
	Action      string  `json:"action"`
	Position    int     `json:"position"`
	Description *string `json:"description,omitempty"`
}

// FirewallPolicyRuleUpdate is the PUT body ("" clears port_range/description).
type FirewallPolicyRuleUpdate struct {
	Direction   string `json:"direction"`
	Protocol    string `json:"protocol"`
	PortRange   string `json:"port_range"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Action      string `json:"action"`
	Position    int    `json:"position"`
	Description string `json:"description"`
}

func (c *Client) CreateFirewallPolicyRule(ctx context.Context, policyID string, in FirewallPolicyRuleCreate) (*FirewallPolicyRule, error) {
	var out FirewallPolicyRule
	if err := c.Do(ctx, http.MethodPost, "/api/firewall/policies/"+policyID+"/rules", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListFirewallPolicyRules lists a policy's rules (404 if the policy is gone).
func (c *Client) ListFirewallPolicyRules(ctx context.Context, policyID string) ([]FirewallPolicyRule, error) {
	var out []FirewallPolicyRule
	if err := c.Do(ctx, http.MethodGet, "/api/firewall/policies/"+policyID+"/rules", nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) UpdateFirewallPolicyRule(ctx context.Context, policyID, ruleID string, in FirewallPolicyRuleUpdate) (*FirewallPolicyRule, error) {
	var out FirewallPolicyRule
	if err := c.Do(ctx, http.MethodPut, "/api/firewall/policies/"+policyID+"/rules/"+ruleID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteFirewallPolicyRule(ctx context.Context, policyID, ruleID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/firewall/policies/"+policyID+"/rules/"+ruleID, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Firewall policy <-> server attachments
// ---------------------------------------------------------------------------

// FirewallPolicyBrief is a policy entry embedded in ServerFirewall.
type FirewallPolicyBrief struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	IsSystem    bool    `json:"is_system"`
	TenantID    string  `json:"tenant_id"`
}

// ServerFirewall is a server's firewall state (ServerFirewallResponse).
type ServerFirewall struct {
	ID          string                `json:"id"`
	ServerID    string                `json:"server_id"`
	Status      string                `json:"status"`
	UserConsent bool                  `json:"user_consent"`
	Policies    []FirewallPolicyBrief `json:"policies"`
}

// GetServerFirewall returns a server's firewall state, or nil when the server
// has no firewall record yet (the API returns JSON null, not 404).
func (c *Client) GetServerFirewall(ctx context.Context, serverID string) (*ServerFirewall, error) {
	var out *ServerFirewall
	if err := c.Do(ctx, http.MethodGet, "/api/firewall/servers/"+serverID, nil, nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// AssignFirewallPolicy attaches a policy to a server (idempotent on the API
// side) and best-effort pushes the combined ruleset to the host.
func (c *Client) AssignFirewallPolicy(ctx context.Context, serverID, policyID string) (*ServerFirewall, error) {
	in := map[string]string{"policy_id": policyID}
	var out ServerFirewall
	if err := c.Do(ctx, http.MethodPost, "/api/firewall/servers/"+serverID+"/assign", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UnassignFirewallPolicy detaches a policy from a server; unassigning a
// policy that is not attached is not an error on the API side.
func (c *Client) UnassignFirewallPolicy(ctx context.Context, serverID, policyID string) (*ServerFirewall, error) {
	var out ServerFirewall
	if err := c.Do(ctx, http.MethodDelete, "/api/firewall/servers/"+serverID+"/policies/"+policyID, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
