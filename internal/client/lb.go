package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// Load balancer family — HAProxy instances on tenant servers plus their
// listener/pool/target/rule sub-objects (/api/load-balancers/...).
//
// Only the top-level LB has GET endpoints; children are read by fetching the
// parent LB and locating them inside the embedded arrays. Child "not found"
// conditions surface as 400 ValueError from the backend, not 404 — use
// IsLBChildGone to detect them.

// LoadBalancer is the full LB representation (LoadBalancerResponse).
type LoadBalancer struct {
	ID            string          `json:"id"`
	TenantID      string          `json:"tenant_id"`
	Name          string          `json:"name"`
	Description   *string         `json:"description"`
	ServerID      string          `json:"server_id"`
	LBType        string          `json:"lb_type"`
	Status        string          `json:"status"`
	StatusMessage *string         `json:"status_message"`
	BindAddress   *string         `json:"bind_address"`
	StatsPort     int             `json:"stats_port"`
	Listeners     []LBListener    `json:"listeners"`
	BackendPools  []LBBackendPool `json:"backend_pools"`
	ListenerCount int             `json:"listener_count"`
	PoolCount     int             `json:"pool_count"`
	TotalTargets  int             `json:"total_targets"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
}

// LBListener is a frontend listener (LBListenerResponse). ssl_cert/ssl_key
// are write-only server-side and never appear here.
type LBListener struct {
	ID               string   `json:"id"`
	LBID             string   `json:"lb_id"`
	Name             string   `json:"name"`
	Port             int      `json:"port"`
	Protocol         string   `json:"protocol"`
	SSLCertificateID *string  `json:"ssl_certificate_id"`
	DefaultPoolID    *string  `json:"default_pool_id"`
	MaxConnections   *int     `json:"max_connections"`
	RateLimitRPS     *int     `json:"rate_limit_rps"`
	RateLimitBurst   *int     `json:"rate_limit_burst"`
	Rules            []LBRule `json:"rules"`
	RuleCount        int      `json:"rule_count"`
	HasTLS           bool     `json:"has_tls"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
}

// LBBackendPool is a backend pool (LBBackendPoolResponse).
type LBBackendPool struct {
	ID                            string     `json:"id"`
	LBID                          string     `json:"lb_id"`
	Name                          string     `json:"name"`
	Algorithm                     string     `json:"algorithm"`
	HealthCheckEnabled            bool       `json:"health_check_enabled"`
	HealthCheckType               string     `json:"health_check_type"`
	HealthCheckPath               *string    `json:"health_check_path"`
	HealthCheckInterval           int        `json:"health_check_interval"`
	HealthCheckTimeout            int        `json:"health_check_timeout"`
	HealthCheckHealthyThreshold   int        `json:"health_check_healthy_threshold"`
	HealthCheckUnhealthyThreshold int        `json:"health_check_unhealthy_threshold"`
	HealthCheckExpectedStatus     string     `json:"health_check_expected_status"`
	StickyEnabled                 bool       `json:"sticky_enabled"`
	StickyType                    *string    `json:"sticky_type"`
	StickyCookieName              *string    `json:"sticky_cookie_name"`
	StickyTTL                     *int       `json:"sticky_ttl"`
	ConnectionLimit               *int       `json:"connection_limit"`
	Targets                       []LBTarget `json:"targets"`
	TargetCount                   int        `json:"target_count"`
	HealthyTargets                int        `json:"healthy_targets"`
	CreatedAt                     string     `json:"created_at"`
	UpdatedAt                     string     `json:"updated_at"`
}

// LBTarget is a backend target (LBTargetResponse).
type LBTarget struct {
	ID        string  `json:"id"`
	PoolID    string  `json:"pool_id"`
	ServerID  *string `json:"server_id"`
	IPAddress string  `json:"ip_address"`
	Port      int     `json:"port"`
	Weight    int     `json:"weight"`
	Enabled   bool    `json:"enabled"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

// LBRule is an ACL routing rule (LBRuleResponse).
type LBRule struct {
	ID             string `json:"id"`
	ListenerID     string `json:"listener_id"`
	Name           string `json:"name"`
	Priority       int    `json:"priority"`
	ConditionType  string `json:"condition_type"`
	ConditionValue string `json:"condition_value"`
	TargetPoolID   string `json:"target_pool_id"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// LBListenerInline is the create-time nested listener shape (LBListenerCreate):
// it references its default pool by NAME, not id.
type LBListenerInline struct {
	Name            string `json:"name"`
	Port            int    `json:"port"`
	Protocol        string `json:"protocol"`
	DefaultPoolName string `json:"default_pool_name"`
}

// LBBackendPoolInline is the create-time nested pool shape. Only the name is
// needed for the provider's bootstrap pool; everything else defaults server-side.
type LBBackendPoolInline struct {
	Name string `json:"name"`
}

// LoadBalancerCreate is the POST /api/load-balancers/ body. The API mandates
// at least one inline listener and one inline pool (min_length=1).
type LoadBalancerCreate struct {
	Name         string                `json:"name"`
	Description  *string               `json:"description,omitempty"`
	ServerID     string                `json:"server_id"`
	LBType       string                `json:"lb_type"`
	StatsPort    *int                  `json:"stats_port,omitempty"`
	Listeners    []LBListenerInline    `json:"listeners"`
	BackendPools []LBBackendPoolInline `json:"backend_pools"`
}

// LoadBalancerUpdate is the PUT body — only description and stats_port are
// updatable, and the change is DB-only until an apply.
type LoadBalancerUpdate struct {
	Description *string `json:"description,omitempty"`
	StatsPort   *int    `json:"stats_port,omitempty"`
}

// LBListenerCreate is LBListenerDirectCreate (default pool by UUID).
// Note: the backend's add_listener endpoint silently drops ssl_certificate_id
// — set it via UpdateLBListener afterwards.
type LBListenerCreate struct {
	Name             string  `json:"name"`
	Port             int     `json:"port"`
	Protocol         string  `json:"protocol"`
	SSLCert          *string `json:"ssl_cert,omitempty"`
	SSLKey           *string `json:"ssl_key,omitempty"`
	SSLCertificateID *string `json:"ssl_certificate_id,omitempty"`
	DefaultPoolID    string  `json:"default_pool_id"`
	MaxConnections   *int    `json:"max_connections,omitempty"`
	RateLimitRPS     *int    `json:"rate_limit_rps,omitempty"`
	RateLimitBurst   *int    `json:"rate_limit_burst,omitempty"`
}

// LBListenerUpdate is the listener PUT body. Nil fields are left unchanged
// server-side (fields cannot be cleared back to null). port/protocol are
// immutable — absent from the schema entirely.
type LBListenerUpdate struct {
	Name             *string `json:"name,omitempty"`
	SSLCert          *string `json:"ssl_cert,omitempty"`
	SSLKey           *string `json:"ssl_key,omitempty"`
	SSLCertificateID *string `json:"ssl_certificate_id,omitempty"`
	DefaultPoolID    *string `json:"default_pool_id,omitempty"`
	MaxConnections   *int    `json:"max_connections,omitempty"`
	RateLimitRPS     *int    `json:"rate_limit_rps,omitempty"`
	RateLimitBurst   *int    `json:"rate_limit_burst,omitempty"`
}

// LBBackendPoolCreate is the POST /pools body (inline targets are NOT
// honored on this sub-endpoint — manage targets via the target resource).
type LBBackendPoolCreate struct {
	Name                          string  `json:"name"`
	Algorithm                     string  `json:"algorithm"`
	HealthCheckEnabled            bool    `json:"health_check_enabled"`
	HealthCheckType               string  `json:"health_check_type"`
	HealthCheckPath               *string `json:"health_check_path,omitempty"`
	HealthCheckInterval           int     `json:"health_check_interval"`
	HealthCheckTimeout            int     `json:"health_check_timeout"`
	HealthCheckHealthyThreshold   int     `json:"health_check_healthy_threshold"`
	HealthCheckUnhealthyThreshold int     `json:"health_check_unhealthy_threshold"`
	HealthCheckExpectedStatus     string  `json:"health_check_expected_status"`
	StickyEnabled                 bool    `json:"sticky_enabled"`
	StickyType                    *string `json:"sticky_type,omitempty"`
	StickyCookieName              *string `json:"sticky_cookie_name,omitempty"`
	StickyTTL                     *int    `json:"sticky_ttl,omitempty"`
	ConnectionLimit               *int    `json:"connection_limit,omitempty"`
}

// LBBackendPoolUpdate is the pool PUT body; nil fields are left unchanged.
type LBBackendPoolUpdate struct {
	Name                          *string `json:"name,omitempty"`
	Algorithm                     *string `json:"algorithm,omitempty"`
	HealthCheckEnabled            *bool   `json:"health_check_enabled,omitempty"`
	HealthCheckType               *string `json:"health_check_type,omitempty"`
	HealthCheckPath               *string `json:"health_check_path,omitempty"`
	HealthCheckInterval           *int    `json:"health_check_interval,omitempty"`
	HealthCheckTimeout            *int    `json:"health_check_timeout,omitempty"`
	HealthCheckHealthyThreshold   *int    `json:"health_check_healthy_threshold,omitempty"`
	HealthCheckUnhealthyThreshold *int    `json:"health_check_unhealthy_threshold,omitempty"`
	HealthCheckExpectedStatus     *string `json:"health_check_expected_status,omitempty"`
	StickyEnabled                 *bool   `json:"sticky_enabled,omitempty"`
	StickyType                    *string `json:"sticky_type,omitempty"`
	StickyCookieName              *string `json:"sticky_cookie_name,omitempty"`
	StickyTTL                     *int    `json:"sticky_ttl,omitempty"`
	ConnectionLimit               *int    `json:"connection_limit,omitempty"`
}

// LBTargetCreate is the POST /targets body. Either server_id or ip_address is
// required; when only server_id is given the backend resolves the IP from the
// server (external → ipv4, internal → nebula_ip). There is no enabled field
// at create — targets start enabled; toggle via UpdateLBTarget.
type LBTargetCreate struct {
	ServerID  *string `json:"server_id,omitempty"`
	IPAddress *string `json:"ip_address,omitempty"`
	Port      int     `json:"port"`
	Weight    int     `json:"weight"`
}

// LBTargetUpdate is the target PUT body; nil fields are left unchanged.
type LBTargetUpdate struct {
	ServerID  *string `json:"server_id,omitempty"`
	IPAddress *string `json:"ip_address,omitempty"`
	Port      *int    `json:"port,omitempty"`
	Weight    *int    `json:"weight,omitempty"`
	Enabled   *bool   `json:"enabled,omitempty"`
}

// LBRuleCreate is LBRuleDirectCreate (target pool by UUID).
type LBRuleCreate struct {
	Name           string `json:"name"`
	Priority       int    `json:"priority"`
	ConditionType  string `json:"condition_type"`
	ConditionValue string `json:"condition_value"`
	TargetPoolID   string `json:"target_pool_id"`
}

// LBRuleUpdate is the rule PUT body; nil fields are left unchanged.
type LBRuleUpdate struct {
	Name           *string `json:"name,omitempty"`
	Priority       *int    `json:"priority,omitempty"`
	ConditionType  *string `json:"condition_type,omitempty"`
	ConditionValue *string `json:"condition_value,omitempty"`
	TargetPoolID   *string `json:"target_pool_id,omitempty"`
}

// IsLBChildGone reports whether err means an LB child object (listener, pool,
// target, rule) or its parent no longer exists. The backend maps child lookup
// failures to 400 ValueError("... not found"), not 404.
func IsLBChildGone(err error) bool {
	if IsNotFound(err) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusBadRequest {
		return strings.Contains(strings.ToLower(apiErr.Detail), "not found")
	}
	return false
}

// --- Load balancers ---------------------------------------------------------

func (c *Client) CreateLoadBalancer(ctx context.Context, in LoadBalancerCreate) (*LoadBalancer, error) {
	var out LoadBalancer
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetLoadBalancer(ctx context.Context, id string) (*LoadBalancer, error) {
	var out LoadBalancer
	if err := c.Do(ctx, http.MethodGet, "/api/load-balancers/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateLoadBalancer(ctx context.Context, id string, in LoadBalancerUpdate) (*LoadBalancer, error) {
	var out LoadBalancer
	if err := c.Do(ctx, http.MethodPut, "/api/load-balancers/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteLoadBalancer starts the async decommission (status → deleting; the
// row is hard-deleted once the host-side job succeeds, so poll GET until 404).
func (c *Client) DeleteLoadBalancer(ctx context.Context, id string, purge bool) error {
	var q url.Values
	if purge {
		q = url.Values{"purge": []string{"true"}}
	}
	return c.Do(ctx, http.MethodDelete, "/api/load-balancers/"+id, q, nil, nil)
}

// ApplyLoadBalancer pushes the staged (DB-only) listener/pool/rule config to
// the live HAProxy instance.
func (c *Client) ApplyLoadBalancer(ctx context.Context, id string) (*LoadBalancer, error) {
	var out LoadBalancer
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/"+id+"/apply", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListLoadBalancers(ctx context.Context) ([]LoadBalancer, error) {
	var out struct {
		LoadBalancers []LoadBalancer `json:"load_balancers"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/load-balancers/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.LoadBalancers, nil
}

// --- Listeners --------------------------------------------------------------

func (c *Client) AddLBListener(ctx context.Context, lbID string, in LBListenerCreate) (*LBListener, error) {
	var out LBListener
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/"+lbID+"/listeners", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateLBListener(ctx context.Context, lbID, listenerID string, in LBListenerUpdate) (*LBListener, error) {
	var out LBListener
	if err := c.Do(ctx, http.MethodPut, "/api/load-balancers/"+lbID+"/listeners/"+listenerID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteLBListener(ctx context.Context, lbID, listenerID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/load-balancers/"+lbID+"/listeners/"+listenerID, nil, nil, nil)
}

// --- Backend pools ----------------------------------------------------------

func (c *Client) AddLBPool(ctx context.Context, lbID string, in LBBackendPoolCreate) (*LBBackendPool, error) {
	var out LBBackendPool
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/"+lbID+"/pools", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateLBPool(ctx context.Context, lbID, poolID string, in LBBackendPoolUpdate) (*LBBackendPool, error) {
	var out LBBackendPool
	if err := c.Do(ctx, http.MethodPut, "/api/load-balancers/"+lbID+"/pools/"+poolID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteLBPool(ctx context.Context, lbID, poolID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/load-balancers/"+lbID+"/pools/"+poolID, nil, nil, nil)
}

// --- Targets ----------------------------------------------------------------

func (c *Client) AddLBTarget(ctx context.Context, lbID, poolID string, in LBTargetCreate) (*LBTarget, error) {
	var out LBTarget
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/"+lbID+"/pools/"+poolID+"/targets", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateLBTarget(ctx context.Context, lbID, poolID, targetID string, in LBTargetUpdate) (*LBTarget, error) {
	var out LBTarget
	if err := c.Do(ctx, http.MethodPut, "/api/load-balancers/"+lbID+"/pools/"+poolID+"/targets/"+targetID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteLBTarget(ctx context.Context, lbID, poolID, targetID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/load-balancers/"+lbID+"/pools/"+poolID+"/targets/"+targetID, nil, nil, nil)
}

// --- Rules ------------------------------------------------------------------

func (c *Client) AddLBRule(ctx context.Context, lbID, listenerID string, in LBRuleCreate) (*LBRule, error) {
	var out LBRule
	if err := c.Do(ctx, http.MethodPost, "/api/load-balancers/"+lbID+"/listeners/"+listenerID+"/rules", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateLBRule(ctx context.Context, lbID, listenerID, ruleID string, in LBRuleUpdate) (*LBRule, error) {
	var out LBRule
	if err := c.Do(ctx, http.MethodPut, "/api/load-balancers/"+lbID+"/listeners/"+listenerID+"/rules/"+ruleID, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteLBRule(ctx context.Context, lbID, listenerID, ruleID string) error {
	return c.Do(ctx, http.MethodDelete, "/api/load-balancers/"+lbID+"/listeners/"+listenerID+"/rules/"+ruleID, nil, nil, nil)
}
