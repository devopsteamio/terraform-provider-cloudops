// Package client is the typed HTTP client for the Cloud-Ops tenant API.
//
// One Client per provider configuration. All calls carry the API token as
// Authorization: Bearer and speak the FastAPI JSON contract ({"detail": ...}
// error envelope). Retries are limited to idempotent requests on 429/5xx
// with exponential backoff honoring Retry-After.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TokenPrefix is the fixed prefix of Cloud-Ops API tokens (cop_<40 hex>).
const TokenPrefix = "cop_"

// Config holds everything needed to construct a Client.
type Config struct {
	// Endpoint is the tenant base URL, e.g. https://acme.cloud-ops.io.
	// The client appends /api/... paths to it.
	Endpoint string
	// Token is the Cloud-Ops API token (cop_...). Sent as a Bearer token.
	Token string
	// UserAgent is sent on every request; defaults to terraform-provider-cloudops.
	UserAgent string
	// Timeout is the per-request timeout. Defaults to 60s.
	Timeout time.Duration
	// RetryMax is the max number of retries for retryable failures. Defaults to 4.
	RetryMax int
}

// Client is a thin, safe wrapper over net/http for the tenant API.
type Client struct {
	baseURL   *url.URL
	token     string
	userAgent string
	retryMax  int
	http      *http.Client

	// unconfigured, when set, is returned by every tenant API call: the
	// provider was configured without a tenant endpoint/token (a config that
	// only manages marketplace listings), so a tenant resource fails at plan
	// or apply time with an actionable message instead of the whole provider
	// failing to configure.
	unconfigured error

	// marketplace is the control-plane client (org API token, cpt_...), or
	// nil with marketplaceErr saying why it is not available.
	marketplace    *MarketplaceClient
	marketplaceErr error
}

// Unconfigured returns a Client whose every tenant API call fails with reason.
// The provider hands it to resources when no tenant endpoint/token is set, so
// marketplace-only configurations work and tenant resources fail clearly.
func Unconfigured(reason error) *Client {
	return &Client{unconfigured: reason}
}

// SetMarketplace attaches the control-plane client, or the reason there is
// none (err), for the marketplace resources to pick up via Marketplace().
func (c *Client) SetMarketplace(m *MarketplaceClient, err error) {
	c.marketplace = m
	c.marketplaceErr = err
}

// Marketplace returns the control-plane client, or an error explaining why the
// provider has none (typically: control_plane_token is not set).
func (c *Client) Marketplace() (*MarketplaceClient, error) {
	if c.marketplace == nil {
		if c.marketplaceErr != nil {
			return nil, c.marketplaceErr
		}
		return nil, fmt.Errorf("the control-plane API is not configured")
	}
	return c.marketplace, nil
}

// APIError is a non-2xx response from the API.
type APIError struct {
	StatusCode int
	// Detail is FastAPI's {"detail": "..."} message when present, else the raw body (truncated).
	// For the control-plane API it is the {"error": "..."} message.
	Detail string
	// Code is the control-plane API's machine-readable {"code": "..."}
	// (INSUFFICIENT_SCOPE, INVALID_STATE, ...). Empty for the tenant API.
	Code string
	// Field is the control-plane API's {"field": "..."}, when the refusal names one.
	Field  string
	Method string
	Path   string
}

func (e *APIError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("cloudops api: %s %s: %d %s: %s", e.Method, e.Path, e.StatusCode, e.Code, e.Detail)
	}
	return fmt.Sprintf("cloudops api: %s %s: %d: %s", e.Method, e.Path, e.StatusCode, e.Detail)
}

// ErrorCode returns the control-plane API error code carried by err, or "".
func ErrorCode(err error) string {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code
	}
	return ""
}

// IsNotFound reports whether err is an APIError with status 404. Resources use
// this to drop vanished objects from state instead of failing the refresh.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

// IsGone reports whether err means "this object no longer exists" for DELETE
// tolerance. Several backend modules map missing-object ValueErrors to 400
// (networks, firewall policies/rules, SG attachments, block storage, SSL
// certs) rather than 404, and some 404s are NOT missing-object errors (e.g.
// deleting the default security group is a 404 with a different detail) — so
// both statuses additionally require a "not found" detail before a destroy
// treats the object as already gone.
func IsGone(err error) bool {
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.StatusCode != http.StatusNotFound && apiErr.StatusCode != http.StatusBadRequest {
		return false
	}
	return strings.Contains(strings.ToLower(apiErr.Detail), "not found")
}

// New validates cfg and returns a ready Client.
func New(cfg Config) (*Client, error) {
	if cfg.Endpoint == "" {
		return nil, fmt.Errorf("endpoint is required")
	}
	u, err := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint %q: %w", cfg.Endpoint, err)
	}
	switch u.Scheme {
	case "https":
		// always fine
	case "http":
		// Plain HTTP would leak the bearer token on the wire; only allow it
		// where it cannot leave the machine (dev servers, test fakes).
		if !isLoopbackHost(u.Hostname()) {
			return nil, fmt.Errorf("endpoint must use https (plain http is only allowed for loopback addresses)")
		}
	default:
		return nil, fmt.Errorf("endpoint must be an http(s) URL, got %q", cfg.Endpoint)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("token is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	retryMax := cfg.RetryMax
	if retryMax < 0 {
		retryMax = 0
	} else if cfg.RetryMax == 0 {
		retryMax = 4
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "terraform-provider-cloudops"
	}
	return &Client{
		baseURL:   u,
		token:     cfg.Token,
		userAgent: ua,
		retryMax:  retryMax,
		http:      &http.Client{Timeout: timeout},
	}, nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Do performs a JSON request. path must start with /api/. in (optional) is
// marshaled as the JSON body; out (optional) receives the decoded response.
// query (optional) is appended. 2xx with empty body and out != nil is fine.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, in, out any) error {
	if c.unconfigured != nil {
		return c.unconfigured
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("path must be absolute, got %q", path)
	}
	var bodyBytes []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request body: %w", err)
		}
		bodyBytes = b
	}

	u := *c.baseURL
	u.Path = strings.TrimRight(u.Path, "/") + path
	if query != nil {
		u.RawQuery = query.Encode()
	}

	idempotent := method == http.MethodGet || method == http.MethodHead ||
		method == http.MethodPut || method == http.MethodDelete

	var lastErr error
	attempts := 1
	if idempotent {
		attempts = c.retryMax + 1
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleepBackoff(ctx, attempt, lastErr); err != nil {
				return err
			}
		}
		var body io.Reader
		if bodyBytes != nil {
			body = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			continue // transport error: retry if idempotent
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out != nil && len(bytes.TrimSpace(respBody)) > 0 {
				if err := json.Unmarshal(respBody, out); err != nil {
					return fmt.Errorf("decode %s %s response: %w", method, path, err)
				}
			}
			return nil
		}

		apiErr := &APIError{
			StatusCode: resp.StatusCode,
			Detail:     parseDetail(respBody),
			Method:     method,
			Path:       path,
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = withRetryAfter(apiErr, resp.Header.Get("Retry-After"))
			continue
		}
		return apiErr
	}
	return lastErr
}

// retryAfterError wraps an APIError with a server-requested delay.
type retryAfterError struct {
	*APIError
	after time.Duration
}

func withRetryAfter(e *APIError, header string) error {
	if header == "" {
		return e
	}
	secs, err := strconv.Atoi(header)
	if err != nil || secs <= 0 {
		return e
	}
	return &retryAfterError{APIError: e, after: time.Duration(secs) * time.Second}
}

func sleepBackoff(ctx context.Context, attempt int, lastErr error) error {
	// 500ms * 2^attempt with jitter, capped at 10s; Retry-After wins when longer.
	d := time.Duration(500*(1<<attempt)) * time.Millisecond
	if d > 10*time.Second {
		d = 10 * time.Second
	}
	d += time.Duration(rand.Int63n(int64(250 * time.Millisecond)))
	var ra *retryAfterError
	if errors.As(lastErr, &ra) && ra.after > d {
		d = ra.after
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func parseDetail(body []byte) string {
	var envelope struct {
		Detail json.RawMessage `json:"detail"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && len(envelope.Detail) > 0 {
		var s string
		if json.Unmarshal(envelope.Detail, &s) == nil {
			return s
		}
		return truncate(string(envelope.Detail), 500)
	}
	return truncate(strings.TrimSpace(string(body)), 500)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
