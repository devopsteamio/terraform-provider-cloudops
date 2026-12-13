package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// SSHKey is the tenant API's full SSH key representation
// (GET/POST/PUT /api/ssh-keys). The private key is never returned here.
type SSHKey struct {
	ID            string `json:"id"`
	KeyName       string `json:"key_name"`
	PublicKey     string `json:"public_key"`
	TenantID      string `json:"tenant_id"`
	Fingerprint   string `json:"fingerprint"`
	HasPrivateKey bool   `json:"has_private_key"`
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

// SSHKeyBrief is the list-endpoint representation.
type SSHKeyBrief struct {
	ID            string `json:"id"`
	KeyName       string `json:"key_name"`
	PublicKey     string `json:"public_key"`
	Fingerprint   string `json:"fingerprint"`
	HasPrivateKey bool   `json:"has_private_key"`
}

// SSHKeyCreate is the request body for importing a public key.
type SSHKeyCreate struct {
	KeyName   string `json:"key_name"`
	PublicKey string `json:"public_key"`
}

// SSHKeyUpdate is the request body for PUT; nil fields are omitted.
type SSHKeyUpdate struct {
	KeyName   *string `json:"key_name,omitempty"`
	PublicKey *string `json:"public_key,omitempty"`
}

func (c *Client) CreateSSHKey(ctx context.Context, in SSHKeyCreate) (*SSHKey, error) {
	var out SSHKey
	if err := c.Do(ctx, http.MethodPost, "/api/ssh-keys/", nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) GetSSHKey(ctx context.Context, id string) (*SSHKey, error) {
	var out SSHKey
	if err := c.Do(ctx, http.MethodGet, "/api/ssh-keys/"+id, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateSSHKey(ctx context.Context, id string, in SSHKeyUpdate) (*SSHKey, error) {
	var out SSHKey
	if err := c.Do(ctx, http.MethodPut, "/api/ssh-keys/"+id, nil, in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteSSHKey(ctx context.Context, id string) error {
	return c.Do(ctx, http.MethodDelete, "/api/ssh-keys/"+id, nil, nil, nil)
}

func (c *Client) ListSSHKeys(ctx context.Context) ([]SSHKeyBrief, error) {
	// The endpoint caps pages at 1000 — loop so tenants with more keys don't
	// get a silently truncated list.
	const pageSize = 1000
	var all []SSHKeyBrief
	for offset := 0; ; offset += pageSize {
		q := url.Values{
			"limit":  []string{strconv.Itoa(pageSize)},
			"offset": []string{strconv.Itoa(offset)},
		}
		var out struct {
			Keys []SSHKeyBrief `json:"keys"`
		}
		if err := c.Do(ctx, http.MethodGet, "/api/ssh-keys/", q, nil, &out); err != nil {
			return nil, err
		}
		all = append(all, out.Keys...)
		if len(out.Keys) < pageSize {
			return all, nil
		}
	}
}
