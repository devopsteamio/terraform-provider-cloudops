package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ---------------------------------------------------------------------------
// Secrets (/api/secrets)
// ---------------------------------------------------------------------------

// Secret is the tenant API's secret representation. The decrypted value is
// returned ONLY by GET /api/secrets/{id}; list/create/update responses carry
// metadata only (Value stays "").
type Secret struct {
	ID          string  `json:"id"`
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Description *string `json:"description"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// SecretCreate is the POST /api/secrets/ body. Key and Value must be non-empty.
type SecretCreate struct {
	Key         string  `json:"key"`
	Value       string  `json:"value"`
	Description *string `json:"description,omitempty"`
}

// SecretUpdate is the PUT /api/secrets/{id} body. nil fields are omitted and
// left unchanged server-side (the API treats null as "not provided", so a
// description can never be reset to null once set). Key is immutable.
type SecretUpdate struct {
	Value       *string `json:"value,omitempty"`
	Description *string `json:"description,omitempty"`
}

// CreateSecret creates an encrypted secret. The response omits the value.
func (c *Client) CreateSecret(ctx context.Context, in SecretCreate) (*Secret, error) {
	var out Secret
	if err := c.Do(ctx, http.MethodPost, "/api/secrets/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSecret fetches one secret including its decrypted value.
func (c *Client) GetSecret(ctx context.Context, id string) (*Secret, error) {
	var out Secret
	if err := c.Do(ctx, http.MethodGet, "/api/secrets/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateSecret updates value and/or description. The response omits the value.
func (c *Client) UpdateSecret(ctx context.Context, id string, in SecretUpdate) (*Secret, error) {
	var out Secret
	if err := c.Do(ctx, http.MethodPut, "/api/secrets/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListSecrets returns secret metadata (values are omitted by the API). Pages
// at limit=1000 like the other collection endpoints.
func (c *Client) ListSecrets(ctx context.Context) ([]Secret, error) {
	const pageSize = 1000
	var all []Secret
	for offset := 0; ; offset += pageSize {
		q := url.Values{
			"limit":  []string{strconv.Itoa(pageSize)},
			"offset": []string{strconv.Itoa(offset)},
		}
		var out struct {
			Secrets []Secret `json:"secrets"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/secrets/", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Secrets...)
		if len(out.Secrets) < pageSize {
			return all, nil
		}
	}
}

// DeleteSecret hard-deletes a secret.
func (c *Client) DeleteSecret(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/secrets/"+id, nil, nil, nil)
}

// ---------------------------------------------------------------------------
// OS images (/api/images) — pure catalog metadata, no image bytes.
// ---------------------------------------------------------------------------

// OSImage is the tenant API's OS image catalog entry. The API exposes no
// updated_at or tenant_id on this resource.
type OSImage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	OSType      string `json:"os_type"`
	OSVariant   string `json:"os_variant"`
	Version     string `json:"version"`
	Format      string `json:"format"`
	MinDiskGB   *int   `json:"min_disk_gb"`
	MinRAMMB    *int   `json:"min_ram_mb"`
	CreatedAt   string `json:"created_at"`
}

// OSImageCreate is the POST /api/images/ body. The string fields always carry
// a value (the provider resolves schema defaults before calling).
type OSImageCreate struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	OSType      string `json:"os_type"`
	OSVariant   string `json:"os_variant"`
	Version     string `json:"version"`
	Format      string `json:"format"`
	MinDiskGB   *int   `json:"min_disk_gb,omitempty"`
	MinRAMMB    *int   `json:"min_ram_mb,omitempty"`
}

// OSImageUpdate is the PUT /api/images/{id} body. The backend applies
// exclude_unset semantics: omitted fields stay untouched, while an explicit
// null DOES write null. min_disk_gb/min_ram_mb are therefore always sent so
// they can be cleared; nil string pointers are omitted (never nullable).
type OSImageUpdate struct {
	Name        *string `json:"name,omitempty"`
	DisplayName *string `json:"display_name,omitempty"`
	OSType      *string `json:"os_type,omitempty"`
	OSVariant   *string `json:"os_variant,omitempty"`
	Version     *string `json:"version,omitempty"`
	Format      *string `json:"format,omitempty"`
	MinDiskGB   *int    `json:"min_disk_gb"`
	MinRAMMB    *int    `json:"min_ram_mb"`
}

func (c *Client) CreateOSImage(ctx context.Context, in OSImageCreate) (*OSImage, error) {
	var out OSImage
	if err := c.Do(ctx, http.MethodPost, "/api/images/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetOSImage(ctx context.Context, id string) (*OSImage, error) {
	var out OSImage
	if err := c.Do(ctx, http.MethodGet, "/api/images/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateOSImage(ctx context.Context, id string, in OSImageUpdate) (*OSImage, error) {
	var out OSImage
	if err := c.Do(ctx, http.MethodPut, "/api/images/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteOSImage(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/images/"+id, nil, nil, nil)
}

// ListOSImages lists the whole catalog (unpaginated, ordered by display_name).
func (c *Client) ListOSImages(ctx context.Context) ([]OSImage, error) {
	var out struct {
		Images []OSImage `json:"images"`
	}
	if err := c.Do(ctx, http.MethodGet, "/api/images/", nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Images, nil
}
