package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ControlPlaneTokenPrefix is the fixed prefix of org API tokens (cpt_...),
// the credential the control-plane (marketplace) API takes.
const ControlPlaneTokenPrefix = "cpt_"

// DefaultControlPlaneEndpoint is the production control plane.
const DefaultControlPlaneEndpoint = "https://cloud-ops.io"

// MarketplaceConfig holds what NewMarketplace needs.
type MarketplaceConfig struct {
	// Endpoint is the control-plane base URL, e.g. https://cloud-ops.io.
	Endpoint string
	// Token is the org API token (cpt_...). Sent as a Bearer token.
	Token     string
	UserAgent string
	// Timeout is the per-request timeout. Defaults to 120s: the hardware check
	// a first publish runs is synchronous and can take up to a minute.
	Timeout  time.Duration
	RetryMax int
}

// MarketplaceClient talks to the control-plane API with an org API token. Its
// error envelope is {"error": "...", "code": "...", "field": "..."}, unlike the
// tenant API's FastAPI {"detail": ...}.
type MarketplaceClient struct {
	baseURL   *url.URL
	token     string
	userAgent string
	retryMax  int
	http      *http.Client
}

// NewMarketplace validates cfg and returns a ready MarketplaceClient.
func NewMarketplace(cfg MarketplaceConfig) (*MarketplaceClient, error) {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = DefaultControlPlaneEndpoint
	}
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil {
		return nil, fmt.Errorf("invalid control_plane_endpoint %q: %w", endpoint, err)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return nil, fmt.Errorf("control_plane_endpoint must use https (plain http is only allowed for loopback addresses)")
		}
	default:
		return nil, fmt.Errorf("control_plane_endpoint must be an http(s) URL, got %q", endpoint)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("control_plane_token is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	retryMax := cfg.RetryMax
	if retryMax < 0 {
		retryMax = 0
	} else if retryMax == 0 {
		retryMax = 4
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = "terraform-provider-cloudops"
	}
	return &MarketplaceClient{
		baseURL:   u,
		token:     cfg.Token,
		userAgent: ua,
		retryMax:  retryMax,
		http:      &http.Client{Timeout: timeout},
	}, nil
}

// do performs one JSON call. GET and DELETE are retried on 429/5xx. Any method
// is retried on 429 RATE_LIMITED and 503 AUDIT_UNAVAILABLE: the server answers
// those before the handler runs, so a retried POST cannot act twice.
func (c *MarketplaceClient) do(ctx context.Context, method, path string, in, out any) error {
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
	idempotent := method == http.MethodGet || method == http.MethodDelete

	var lastErr error
	for attempt := 0; attempt <= c.retryMax; attempt++ {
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
			if !idempotent {
				return err // the request may have reached the handler
			}
			lastErr = err
			continue
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			if !idempotent {
				return readErr
			}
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
		apiErr := parseControlPlaneError(resp.StatusCode, respBody, method, path)
		notRun := resp.StatusCode == http.StatusTooManyRequests ||
			(resp.StatusCode == http.StatusServiceUnavailable && apiErr.Code == "AUDIT_UNAVAILABLE")
		if notRun || (idempotent && resp.StatusCode >= 500) {
			lastErr = withRetryAfter(apiErr, resp.Header.Get("Retry-After"))
			continue
		}
		return apiErr
	}
	return lastErr
}

func parseControlPlaneError(status int, body []byte, method, path string) *APIError {
	e := &APIError{StatusCode: status, Method: method, Path: path}
	var envelope struct {
		Error string `json:"error"`
		Code  string `json:"code"`
		Field string `json:"field"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error != "" {
		e.Detail, e.Code, e.Field = envelope.Error, envelope.Code, envelope.Field
		return e
	}
	e.Detail = truncate(strings.TrimSpace(string(body)), 500)
	return e
}

// ---------------------------------------------------------------------------
// Listings
// ---------------------------------------------------------------------------

// Listing is the control plane's token-facing listing shape. It is an
// allowlist server-side: never the stored SSH credential, the owning org,
// turnover findings, stability internals, disk scans or link probes. A field
// the server leaves out decodes as nil.
type Listing struct {
	ID                     string           `json:"id"`
	Status                 string           `json:"status"`
	PauseReason            *string          `json:"pauseReason"`
	Title                  *string          `json:"title"`
	Description            *string          `json:"description"`
	LocationCountry        *string          `json:"locationCountry"`
	LocationCity           *string          `json:"locationCity"`
	PricePerDayCents       *int64           `json:"pricePerDayCents"`
	Currency               *string          `json:"currency"`
	BandwidthCapGbMonth    *int64           `json:"bandwidthCapGbMonth"`
	CryptoMiningAllowed    *bool            `json:"cryptoMiningAllowed"`
	AllowReimage           *bool            `json:"allowReimage"`
	AllowDiskWipe          *bool            `json:"allowDiskWipe"`
	CPUModel               *string          `json:"cpuModel"`
	CPUCores               *int64           `json:"cpuCores"`
	CPUGhz                 *float64         `json:"cpuGhz"`
	RAMGb                  *int64           `json:"ramGb"`
	RAMType                *string          `json:"ramType"`
	UplinkMbps             *int64           `json:"uplinkMbps"`
	DownlinkMbps           *int64           `json:"downlinkMbps"`
	HostKind               *string          `json:"hostKind"`
	VirtualizationPlatform *string          `json:"virtualizationPlatform"`
	NestedVirtualization   *bool            `json:"nestedVirtualization"`
	OneTimeOnly            *bool            `json:"oneTimeOnly"`
	MaxTermDays            *int64           `json:"maxTermDays"`
	DelistAfterRental      *bool            `json:"delistAfterRental"`
	Spot                   *bool            `json:"spot"`
	SSHHost                *string          `json:"sshHost"`
	SSHPort                *int64           `json:"sshPort"`
	SSHUser                *string          `json:"sshUser"`
	SSHValidationState     *string          `json:"sshValidationState"`
	SSHValidationError     *string          `json:"sshValidationError"`
	SSHValidatedAt         *string          `json:"sshValidatedAt"`
	PublishedAt            *string          `json:"publishedAt"`
	LastVerifiedAt         *string          `json:"lastVerifiedAt"`
	CreatedAt              *string          `json:"createdAt"`
	UpdatedAt              *string          `json:"updatedAt"`
	Storage                []ListingStorage `json:"storage"`
	GPU                    []ListingGPU     `json:"gpu"`
}

// ListingStorage is one disk as discovery found it.
type ListingStorage struct {
	Type   *string  `json:"type"`
	SizeGb *float64 `json:"sizeGb"`
	Model  *string  `json:"model"`
}

// ListingGPU is one GPU as discovery found it.
type ListingGPU struct {
	Model  *string  `json:"model"`
	VramGb *float64 `json:"vramGb"`
}

// ListingCreate is the listings.create body. The provider only ever sends a
// saved provider SSH key (SSHKeyID), never a raw private key.
type ListingCreate struct {
	Title               string  `json:"title"`
	Description         *string `json:"description,omitempty"`
	LocationCountry     string  `json:"locationCountry"`
	LocationCity        *string `json:"locationCity,omitempty"`
	PricePerDayCents    int64   `json:"pricePerDayCents"`
	BandwidthCapGbMonth *int64  `json:"bandwidthCapGbMonth,omitempty"`
	CryptoMiningAllowed *bool   `json:"cryptoMiningAllowed,omitempty"`
	AllowReimage        *bool   `json:"allowReimage,omitempty"`
	AllowDiskWipe       *bool   `json:"allowDiskWipe,omitempty"`
	HostKind            *string `json:"hostKind,omitempty"`
	OneTimeOnly         *bool   `json:"oneTimeOnly,omitempty"`
	MaxTermDays         *int64  `json:"maxTermDays,omitempty"`
	DelistAfterRental   *bool   `json:"delistAfterRental,omitempty"`
	Spot                *bool   `json:"spot,omitempty"`
	UplinkMbps          *int64  `json:"uplinkMbps,omitempty"`
	DownlinkMbps        *int64  `json:"downlinkMbps,omitempty"`
	SSHHost             string  `json:"sshHost"`
	SSHPort             *int64  `json:"sshPort,omitempty"`
	SSHUser             string  `json:"sshUser"`
	SSHKeyID            string  `json:"sshKeyId"`
}

// ListingValidation is the SSH check listings.create runs on the new draft.
type ListingValidation struct {
	OK           *bool   `json:"ok"`
	SSHReachable *bool   `json:"sshReachable"`
	RootOK       *bool   `json:"rootOk"`
	Error        *string `json:"error"`
}

// ListingVerifyResult is the part of the listings.verify answer the provider uses.
type ListingVerifyResult struct {
	Detected struct {
		Errors []string `json:"errors"`
	} `json:"detected"`
}

// ListingDeleteResult is the listings.delete answer: hardDeleted is false when
// the listing had rentals and was delisted (kept for history) instead.
type ListingDeleteResult struct {
	Deleted     bool `json:"deleted"`
	HardDeleted bool `json:"hardDeleted"`
}

const listingsPath = "/api/marketplace/listings"

func (c *MarketplaceClient) CreateListing(ctx context.Context, in ListingCreate) (*Listing, *ListingValidation, error) {
	var out struct {
		Listing    Listing           `json:"listing"`
		Validation ListingValidation `json:"validation"`
	}
	if err := c.do(ctx, http.MethodPost, listingsPath, in, &out); err != nil {
		return nil, nil, err
	}
	return &out.Listing, &out.Validation, nil
}

// GetListing is listings.get. A listing of another org, or none, is a 404.
func (c *MarketplaceClient) GetListing(ctx context.Context, id string) (*Listing, error) {
	var out struct {
		Listing Listing `json:"listing"`
	}
	if err := c.do(ctx, http.MethodGet, listingsPath+"/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out.Listing, nil
}

// ListListings is listings.list: the org's listings, delisted ones excluded.
func (c *MarketplaceClient) ListListings(ctx context.Context) ([]Listing, error) {
	var out struct {
		Listings []Listing `json:"listings"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/marketplace/provider/listings", nil, &out); err != nil {
		return nil, err
	}
	return out.Listings, nil
}

// UpdateListing is listings.update. patch holds only the fields to change
// (API names); a nil value clears a nullable field. Send only what changed:
// while a listing is rented the server refuses every field but
// delistAfterRental, even one sent with its current value.
func (c *MarketplaceClient) UpdateListing(ctx context.Context, id string, patch map[string]any) (*Listing, error) {
	return c.listingAction(ctx, http.MethodPatch, listingsPath+"/"+url.PathEscape(id), patch)
}

func (c *MarketplaceClient) PublishListing(ctx context.Context, id string) (*Listing, error) {
	return c.listingAction(ctx, http.MethodPost, listingsPath+"/"+url.PathEscape(id)+"/publish", nil)
}

func (c *MarketplaceClient) PauseListing(ctx context.Context, id string) (*Listing, error) {
	return c.listingAction(ctx, http.MethodPost, listingsPath+"/"+url.PathEscape(id)+"/pause", nil)
}

// VerifyListing runs the synchronous hardware check (listings.verify). The
// server refuses to publish a listing that never had one.
func (c *MarketplaceClient) VerifyListing(ctx context.Context, id string) (*ListingVerifyResult, error) {
	var out ListingVerifyResult
	if err := c.do(ctx, http.MethodPost, listingsPath+"/"+url.PathEscape(id)+"/verify", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ValidateListingSSH re-runs the SSH access check (listings.validate-ssh).
// The provider never sends trustNewHostKey: a token may not accept a changed
// host key, a person decides that in the console.
func (c *MarketplaceClient) ValidateListingSSH(ctx context.Context, id string) (*ListingValidation, error) {
	var out struct {
		Validation ListingValidation `json:"validation"`
	}
	if err := c.do(ctx, http.MethodPost, listingsPath+"/"+url.PathEscape(id)+"/validate-ssh", nil, &out); err != nil {
		return nil, err
	}
	return &out.Validation, nil
}

func (c *MarketplaceClient) DeleteListing(ctx context.Context, id string) (*ListingDeleteResult, error) {
	var out ListingDeleteResult
	if err := c.do(ctx, http.MethodDelete, listingsPath+"/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *MarketplaceClient) listingAction(ctx context.Context, method, path string, in any) (*Listing, error) {
	var out struct {
		Listing Listing `json:"listing"`
	}
	if err := c.do(ctx, method, path, in, &out); err != nil {
		return nil, err
	}
	return &out.Listing, nil
}

// ---------------------------------------------------------------------------
// Provider SSH keys
// ---------------------------------------------------------------------------

// MarketplaceSSHKey is a saved provider SSH key. Only the public half is ever
// answered to a token.
type MarketplaceSSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PublicKey   string `json:"publicKey"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   string `json:"createdAt"`
}

// MarketplaceSSHKeyCreate is the ssh-keys.create body. Without PrivateKey the
// server generates the key pair and keeps the private half to itself.
type MarketplaceSSHKeyCreate struct {
	Name       string `json:"name"`
	PrivateKey string `json:"privateKey,omitempty"`
}

const sshKeysPath = "/api/marketplace/ssh-keys"

func (c *MarketplaceClient) CreateSSHKey(ctx context.Context, in MarketplaceSSHKeyCreate) (*MarketplaceSSHKey, error) {
	var out struct {
		Key MarketplaceSSHKey `json:"key"`
	}
	if err := c.do(ctx, http.MethodPost, sshKeysPath, in, &out); err != nil {
		return nil, err
	}
	return &out.Key, nil
}

func (c *MarketplaceClient) ListSSHKeys(ctx context.Context) ([]MarketplaceSSHKey, error) {
	var out struct {
		Keys []MarketplaceSSHKey `json:"keys"`
	}
	if err := c.do(ctx, http.MethodGet, sshKeysPath, nil, &out); err != nil {
		return nil, err
	}
	return out.Keys, nil
}

func (c *MarketplaceClient) DeleteSSHKey(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, sshKeysPath+"/"+url.PathEscape(id), nil, nil)
}
