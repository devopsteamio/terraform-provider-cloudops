package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccEdgeSSLCertificatesDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeSSLCertificatesFake(srv)

	srv.Seed("/api/ssl-certificates", fake.Item{
		"name":                 "seeded-self-signed",
		"domain":               "one.example.com",
		"sans":                 []any{"alt.one.example.com"},
		"cert_type":            "self_signed",
		"status":               "active",
		"status_message":       nil,
		"issuer":               "Self-Signed",
		"not_before":           "2026-01-01T00:00:00Z",
		"not_after":            "2027-01-01T00:00:00Z",
		"auto_renew":           false,
		"challenge_type":       nil,
		"http_challenge_lb_id": nil,
		"contact_email":        nil,
		"acme_provider":        nil,
		"challenges":           []any{},
		"days_until_expiry":    170,
		"is_expiring_soon":     false,
		"is_expired":           false,
		"created_at":           "2026-01-01T00:00:00Z",
		"updated_at":           "2026-01-01T00:00:00Z",
	})
	srv.Seed("/api/ssl-certificates", fake.Item{
		"name":                 "seeded-letsencrypt",
		"domain":               "two.example.com",
		"sans":                 nil,
		"cert_type":            "letsencrypt",
		"status":               "validation_pending",
		"status_message":       nil,
		"issuer":               "Let's Encrypt",
		"not_before":           nil,
		"not_after":            nil,
		"auto_renew":           true,
		"challenge_type":       "dns-01",
		"http_challenge_lb_id": nil,
		"contact_email":        "ops@example.com",
		"acme_provider":        "letsencrypt",
		"challenges": []any{map[string]any{
			"id":               "11111111-2222-3333-4444-555555555555",
			"certificate_id":   "66666666-7777-8888-9999-000000000000",
			"challenge_type":   "dns-01",
			"identifier":       "two.example.com",
			"status":           "pending",
			"dns_record_name":  "_acme-challenge.two.example.com",
			"dns_record_value": "seeded-token",
			"http_path":        nil,
			"http_content":     nil,
			"verified_at":      nil,
			"created_at":       "2026-01-01T00:00:00Z",
			"updated_at":       "2026-01-01T00:00:00Z",
		}},
		"days_until_expiry": nil,
		"is_expiring_soon":  false,
		"is_expired":        false,
		"created_at":        "2026-01-02T00:00:00Z",
		"updated_at":        "2026-01-02T00:00:00Z",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_ssl_certificates" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_ssl_certificates.all", "certificates.#", "2"),
					// the fake's list order is nondeterministic — match set-wise
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_ssl_certificates.all", "certificates.*", map[string]string{
						"name":      "seeded-self-signed",
						"domain":    "one.example.com",
						"cert_type": "self_signed",
						"status":    "active",
						"sans.#":    "1",
						"sans.0":    "alt.one.example.com",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_ssl_certificates.all", "certificates.*", map[string]string{
						"name":                          "seeded-letsencrypt",
						"cert_type":                     "letsencrypt",
						"status":                        "validation_pending",
						"acme_provider":                 "letsencrypt",
						"challenges.#":                  "1",
						"challenges.0.dns_record_name":  "_acme-challenge.two.example.com",
						"challenges.0.dns_record_value": "seeded-token",
					}),
				),
			},
		},
	})
}
