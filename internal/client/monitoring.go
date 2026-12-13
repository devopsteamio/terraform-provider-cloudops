package client

import (
	"context"
	"net/http"
	"net/url"
)

// ---------------------------------------------------------------------------
// Alert rules (/api/alerts/rules)
// ---------------------------------------------------------------------------

// AlertRule is the tenant API's alert rule representation (AlertRuleResponse).
// Nullable strings decode as "" — the backend coerces empty strings to NULL on
// create, so the two are equivalent server-side.
type AlertRule struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	AlertType   string  `json:"alert_type"`
	Threshold   float64 `json:"threshold"`
	WebhookURL  string  `json:"webhook_url"`
	Email       string  `json:"email"`
	Enabled     bool    `json:"enabled"`
	Description string  `json:"description"`
	ServerID    string  `json:"server_id"`
	ServerName  string  `json:"server_name"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// AlertRuleCreate is the POST body. NOTE: the create schema has no "enabled"
// field — rules are always created enabled; disabling requires a follow-up
// update (the provider does this create-then-update dance automatically).
type AlertRuleCreate struct {
	Name        string   `json:"name"`
	AlertType   string   `json:"alert_type"`
	Threshold   *float64 `json:"threshold,omitempty"`
	WebhookURL  *string  `json:"webhook_url,omitempty"`
	Email       *string  `json:"email,omitempty"`
	Description *string  `json:"description,omitempty"`
	ServerID    *string  `json:"server_id,omitempty"`
}

// AlertRuleUpdate is the PUT body; nil fields are omitted (exclude_unset).
// GOTCHA: the backend skips None values, so optional fields can never be
// cleared back to null via update — clearing requires delete+recreate.
type AlertRuleUpdate struct {
	Name        *string  `json:"name,omitempty"`
	AlertType   *string  `json:"alert_type,omitempty"`
	Threshold   *float64 `json:"threshold,omitempty"`
	WebhookURL  *string  `json:"webhook_url,omitempty"`
	Email       *string  `json:"email,omitempty"`
	Description *string  `json:"description,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
	ServerID    *string  `json:"server_id,omitempty"`
}

func (c *Client) CreateAlertRule(ctx context.Context, in AlertRuleCreate) (*AlertRule, error) {
	var out AlertRule
	if err := c.Do(ctx, http.MethodPost, "/api/alerts/rules", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetAlertRule(ctx context.Context, id string) (*AlertRule, error) {
	var out AlertRule
	if err := c.Do(ctx, http.MethodGet, "/api/alerts/rules/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateAlertRule(ctx context.Context, id string, in AlertRuleUpdate) (*AlertRule, error) {
	var out AlertRule
	if err := c.Do(ctx, http.MethodPut, "/api/alerts/rules/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteAlertRule(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/alerts/rules/"+id, nil, nil, nil)
}

// GetAlertRuleWebhookSecret returns the key a receiver verifies
// X-CloudOps-Signature with (HMAC-SHA256 over "<timestamp>.<body>"). The API
// mints it on first use; members and above only (403 for viewers), 404 when the
// rule has no webhook_url.
func (c *Client) GetAlertRuleWebhookSecret(ctx context.Context, id string) (string, error) {
	var out struct {
		WebhookSecret string `json:"webhook_secret"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/alerts/rules/"+id+"/webhook-secret", nil, nil, &out); err != nil {
		return "", err
	}
	return out.WebhookSecret, nil
}

func (c *Client) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	var out struct {
		Rules []AlertRule `json:"rules"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/alerts/rules", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Rules, nil
}

// ---------------------------------------------------------------------------
// Notification mutes (/api/notifications/mutes)
// ---------------------------------------------------------------------------

// ListNotificationMutes returns the muted alert types ({"muted_types": [...]}).
// There is no read-one endpoint — existence checks are membership checks here.
func (c *Client) ListNotificationMutes(ctx context.Context) ([]string, error) {
	var out struct {
		MutedTypes []string `json:"muted_types"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/notifications/mutes", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.MutedTypes, nil
}

// CreateNotificationMute mutes an alert type. Idempotent: the API returns 200
// whether the mute is new or already present, and returns no object/ID.
func (c *Client) CreateNotificationMute(ctx context.Context, alertType string) error {
	in := struct {
		AlertType string `json:"alert_type"`
	}{AlertType: alertType}
	return c.Do(ctx, http.MethodPost, "/api/notifications/mutes", nil, in, nil)
}

// DeleteNotificationMute unmutes an alert type. Idempotent: unknown types
// still return 200.
func (c *Client) DeleteNotificationMute(ctx context.Context, alertType string) error {
	return c.Do(ctx, http.MethodDelete, "/api/notifications/mutes/"+url.PathEscape(alertType), nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Active alerts (/api/alerts/active)
// ---------------------------------------------------------------------------

// ActiveAlert is a currently-firing alert proxied from Alertmanager (v2
// GettableAlert, reduced to the fields the provider exposes).
type ActiveAlert struct {
	Fingerprint string            `json:"fingerprint"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	Status      ActiveAlertStatus `json:"status"`
	StartsAt    string            `json:"startsAt"`
	EndsAt      string            `json:"endsAt"`
}

// ActiveAlertStatus is the nested Alertmanager status object.
type ActiveAlertStatus struct {
	State string `json:"state"`
}

// ActiveAlertsResponse wraps GET /api/alerts/active. Available is false (with
// an empty alert list, not an error) when Alertmanager is not configured for
// the tenant.
type ActiveAlertsResponse struct {
	Alerts    []ActiveAlert `json:"alerts"`
	Available bool          `json:"available"`
}

func (c *Client) GetActiveAlerts(ctx context.Context) (*ActiveAlertsResponse, error) {
	var out ActiveAlertsResponse
	if err := c.Do(ctx, http.MethodGet, "/api/alerts/active", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
