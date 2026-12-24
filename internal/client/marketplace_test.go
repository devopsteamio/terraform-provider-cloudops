package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestMarketplaceErrorShapeAndRetries(t *testing.T) {
	var posts, patches int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cpt_test" {
			t.Errorf("missing bearer token: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			// Refused before the handler ran: safe to retry even a POST.
			if atomic.AddInt32(&posts, 1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":"The call could not be logged.","code":"AUDIT_UNAVAILABLE"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"key":{"id":"k1","name":"n","publicKey":"ssh-ed25519 AAAA","fingerprint":"SHA256:x"}}`))
		case http.MethodPatch:
			// A handler 500 on a non-idempotent call is not retried.
			atomic.AddInt32(&patches, 1)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"The request was refused.","code":"INTERNAL_ERROR"}`))
		case http.MethodGet:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"needs listings:write","code":"INSUFFICIENT_SCOPE"}`))
		case http.MethodDelete:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"Listing not found","code":"LISTING_NOT_FOUND"}`))
		}
	}))
	defer srv.Close()

	c, err := NewMarketplace(MarketplaceConfig{Endpoint: srv.URL, Token: "cpt_test", RetryMax: 2})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	key, err := c.CreateSSHKey(ctx, MarketplaceSSHKeyCreate{Name: "n"})
	if err != nil || key.ID != "k1" || posts != 2 {
		t.Fatalf("create after AUDIT_UNAVAILABLE: key=%v err=%v posts=%d", key, err, posts)
	}

	_, err = c.UpdateListing(ctx, "l1", map[string]any{"title": "x"})
	if ErrorCode(err) != "INTERNAL_ERROR" || patches != 1 {
		t.Fatalf("PATCH 500: err=%v patches=%d", err, patches)
	}

	_, err = c.ListListings(ctx)
	if ErrorCode(err) != "INSUFFICIENT_SCOPE" || IsNotFound(err) {
		t.Fatalf("scope error: %v", err)
	}

	_, err = c.DeleteListing(ctx, "l1")
	if !IsNotFound(err) || ErrorCode(err) != "LISTING_NOT_FOUND" {
		t.Fatalf("404: %v", err)
	}
}

func TestNewMarketplaceRefusesPlainHTTP(t *testing.T) {
	if _, err := NewMarketplace(MarketplaceConfig{Endpoint: "http://cloud-ops.example", Token: "cpt_x"}); err == nil {
		t.Fatal("plain http to a non-loopback host must be refused")
	}
	c, err := NewMarketplace(MarketplaceConfig{Token: "cpt_x"})
	if err != nil || c.baseURL.String() != DefaultControlPlaneEndpoint {
		t.Fatalf("default endpoint: %v %v", c, err)
	}
}
