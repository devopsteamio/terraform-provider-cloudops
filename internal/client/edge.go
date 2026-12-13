package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ---------------------------------------------------------------------------
// SSL certificates (/api/ssl-certificates)
// ---------------------------------------------------------------------------

// AcmeChallenge is one ACME challenge row attached to a Let's Encrypt
// certificate (AcmeChallengeResponse).
type AcmeChallenge struct {
	ID             string  `json:"id"`
	CertificateID  string  `json:"certificate_id"`
	ChallengeType  string  `json:"challenge_type"`
	Identifier     string  `json:"identifier"`
	Status         string  `json:"status"`
	DNSRecordName  *string `json:"dns_record_name"`
	DNSRecordValue *string `json:"dns_record_value"`
	HTTPPath       *string `json:"http_path"`
	HTTPContent    *string `json:"http_content"`
	VerifiedAt     *string `json:"verified_at"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// SSLCertificate is the API certificate representation. cert_pem/chain_pem
// are only present on GET /{id} (SslCertificateWithPemResponse) — the list
// and create responses omit them. key_pem is never returned by any endpoint.
type SSLCertificate struct {
	ID                string          `json:"id"`
	TenantID          string          `json:"tenant_id"`
	Name              string          `json:"name"`
	Domain            string          `json:"domain"`
	SANs              []string        `json:"sans"`
	CertType          string          `json:"cert_type"`
	Status            string          `json:"status"`
	StatusMessage     *string         `json:"status_message"`
	Issuer            *string         `json:"issuer"`
	NotBefore         *string         `json:"not_before"`
	NotAfter          *string         `json:"not_after"`
	AutoRenew         bool            `json:"auto_renew"`
	ChallengeType     *string         `json:"challenge_type"`
	HTTPChallengeLBID *string         `json:"http_challenge_lb_id"`
	ContactEmail      *string         `json:"contact_email"`
	AcmeProvider      *string         `json:"acme_provider"`
	Challenges        []AcmeChallenge `json:"challenges"`
	DaysUntilExpiry   *int            `json:"days_until_expiry"`
	IsExpiringSoon    bool            `json:"is_expiring_soon"`
	IsExpired         bool            `json:"is_expired"`
	CertPEM           *string         `json:"cert_pem"`
	ChainPEM          *string         `json:"chain_pem"`
	CreatedAt         string          `json:"created_at"`
	UpdatedAt         string          `json:"updated_at"`
}

// SelfSignedCertCreate is POST /api/ssl-certificates/self-signed.
type SelfSignedCertCreate struct {
	Name   string   `json:"name"`
	Domain string   `json:"domain"`
	SANs   []string `json:"sans,omitempty"`
	Days   *int     `json:"days,omitempty"`
}

// UploadCertCreate is POST /api/ssl-certificates/upload.
type UploadCertCreate struct {
	Name     string  `json:"name"`
	CertPEM  string  `json:"cert_pem"`
	KeyPEM   string  `json:"key_pem"`
	ChainPEM *string `json:"chain_pem,omitempty"`
}

// LetsEncryptCertCreate is POST /api/ssl-certificates/letsencrypt.
type LetsEncryptCertCreate struct {
	Name              string   `json:"name"`
	Domain            string   `json:"domain"`
	SANs              []string `json:"sans,omitempty"`
	ContactEmail      string   `json:"contact_email"`
	ChallengeType     string   `json:"challenge_type"`
	HTTPChallengeLBID *string  `json:"http_challenge_lb_id,omitempty"`
	UseStaging        *bool    `json:"use_staging,omitempty"`
	AutoRenew         *bool    `json:"auto_renew,omitempty"`
}

func (c *Client) CreateSelfSignedCertificate(ctx context.Context, in SelfSignedCertCreate) (*SSLCertificate, error) {
	var out SSLCertificate
	if err := c.Do(ctx, http.MethodPost, "/api/ssl-certificates/self-signed", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateUploadedCertificate(ctx context.Context, in UploadCertCreate) (*SSLCertificate, error) {
	var out SSLCertificate
	if err := c.Do(ctx, http.MethodPost, "/api/ssl-certificates/upload", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateLetsEncryptCertificate(ctx context.Context, in LetsEncryptCertCreate) (*SSLCertificate, error) {
	var out SSLCertificate
	if err := c.Do(ctx, http.MethodPost, "/api/ssl-certificates/letsencrypt", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSSLCertificate returns one certificate including cert_pem/chain_pem
// (never key_pem — the private key is sealed server-side).
func (c *Client) GetSSLCertificate(ctx context.Context, id string) (*SSLCertificate, error) {
	var out SSLCertificate
	if err := c.Do(ctx, http.MethodGet, "/api/ssl-certificates/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSSLCertificates pages through all certificates (created_at DESC).
// List items carry no cert_pem/chain_pem.
func (c *Client) ListSSLCertificates(ctx context.Context) ([]SSLCertificate, error) {
	var all []SSLCertificate
	err := edgePage(ctx, c, "/api/ssl-certificates/", func(out *struct {
		Certificates []SSLCertificate `json:"certificates"`
	}) []SSLCertificate {
		return out.Certificates
	}, &all)
	return all, err
}

func (c *Client) DeleteSSLCertificate(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/ssl-certificates/"+id, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Custom domains (/api/custom-domains)
// ---------------------------------------------------------------------------

// CustomDomain is CustomDomainResponse.
type CustomDomain struct {
	ID                string  `json:"id"`
	TenantID          string  `json:"tenant_id"`
	Domain            string  `json:"domain"`
	VerificationType  string  `json:"verification_type"`
	VerificationValue string  `json:"verification_value"`
	Status            string  `json:"status"`
	StatusMessage     *string `json:"status_message"`
	SSLStatus         string  `json:"ssl_status"`
	TargetCNAME       string  `json:"target_cname"`
	DNSCheckFailures  int     `json:"dns_check_failures"`
	LastVerifiedAt    *string `json:"last_verified_at"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

// CustomDomainCreate is POST /api/custom-domains/.
type CustomDomainCreate struct {
	Domain string `json:"domain"`
}

func (c *Client) CreateCustomDomain(ctx context.Context, in CustomDomainCreate) (*CustomDomain, error) {
	var out CustomDomain
	if err := c.Do(ctx, http.MethodPost, "/api/custom-domains/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetCustomDomain(ctx context.Context, id string) (*CustomDomain, error) {
	var out CustomDomain
	if err := c.Do(ctx, http.MethodGet, "/api/custom-domains/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListCustomDomains pages through all custom domains (created_at DESC).
func (c *Client) ListCustomDomains(ctx context.Context) ([]CustomDomain, error) {
	var all []CustomDomain
	err := edgePage(ctx, c, "/api/custom-domains/", func(out *struct {
		Domains []CustomDomain `json:"domains"`
	}) []CustomDomain {
		return out.Domains
	}, &all)
	return all, err
}

func (c *Client) DeleteCustomDomain(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/custom-domains/"+id, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// Pagination
// ---------------------------------------------------------------------------

// edgePageLimit is the max page size the API accepts (limit 1-1000).
const edgePageLimit = 1000

// edgePage pages through a wrapped-array list endpoint. The API returns no
// total/next-page metadata, so it fetches offset += limit until a short page.
func edgePage[E any, T any](ctx context.Context, c *Client, path string, items func(*E) []T, all *[]T) error {
	offset := 0
	for {
		q := url.Values{
			"limit":  {strconv.Itoa(edgePageLimit)},
			"offset": {strconv.Itoa(offset)},
		}
		var out E
		if err := c.Do(ctx, http.MethodGet, path, q, nil, &out); err != nil {
			return err
		}
		page := items(&out)
		*all = append(*all, page...)
		if len(page) < edgePageLimit {
			return nil
		}
		offset += edgePageLimit
	}
}
