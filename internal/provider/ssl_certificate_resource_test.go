package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	edgeFakeCertPEM  = "-----BEGIN CERTIFICATE-----\nFAKECERTDATA\n-----END CERTIFICATE-----\n"
	edgeFakeKeyPEM   = "-----BEGIN PRIVATE KEY-----\nFAKEKEYDATA\n-----END PRIVATE KEY-----\n"
	edgeFakeChainPEM = "-----BEGIN CERTIFICATE-----\nFAKECHAINDATA\n-----END CERTIFICATE-----\n"
)

func edgeWriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// registerEdgeSSLCertificatesFake wires the ssl-certificates family into the
// fake: the generic collection handles list/get/delete, and custom routes
// imitate the three type-specific create endpoints (the real API has no
// generic POST /api/ssl-certificates/).
func registerEdgeSSLCertificatesFake(s *fake.Server) {
	s.Register(fake.Collection{
		Path:         "/api/ssl-certificates",
		ListEnvelope: "certificates",
	})

	s.Handle("/api/ssl-certificates/self-signed", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			edgeWriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "method not allowed"})
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			edgeWriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "invalid body"})
			return
		}
		item := fake.Item{
			"name":                 in["name"],
			"domain":               in["domain"],
			"sans":                 in["sans"], // absent/empty -> nil, mirroring `sans or None`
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
			"days_until_expiry":    180,
			"is_expiring_soon":     false,
			"is_expired":           false,
			"cert_pem":             edgeFakeCertPEM,
			"chain_pem":            nil,
			"created_at":           "2026-01-01T00:00:00Z",
			"updated_at":           "2026-01-01T00:00:00Z",
		}
		id := s.Seed("/api/ssl-certificates", item)
		item["id"] = id
		item["tenant_id"] = "test-tenant"
		edgeWriteJSON(w, http.StatusCreated, item)
	})

	s.Handle("/api/ssl-certificates/upload", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			edgeWriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "method not allowed"})
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			edgeWriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "invalid body"})
			return
		}
		// key_pem is deliberately NOT stored: the real API seals it and never
		// returns it from any endpoint.
		item := fake.Item{
			"name":                 in["name"],
			"domain":               "uploaded.example.com", // "parsed" from the cert CN
			"sans":                 []any{"www.uploaded.example.com"},
			"cert_type":            "uploaded",
			"status":               "active",
			"status_message":       nil,
			"issuer":               "Fake Intermediate CA",
			"not_before":           "2026-01-01T00:00:00Z",
			"not_after":            "2027-01-01T00:00:00Z",
			"auto_renew":           false,
			"challenge_type":       nil,
			"http_challenge_lb_id": nil,
			"contact_email":        nil,
			"acme_provider":        nil,
			"challenges":           []any{},
			"days_until_expiry":    180,
			"is_expiring_soon":     false,
			"is_expired":           false,
			"cert_pem":             in["cert_pem"],
			"chain_pem":            in["chain_pem"],
			"created_at":           "2026-01-01T00:00:00Z",
			"updated_at":           "2026-01-01T00:00:00Z",
		}
		id := s.Seed("/api/ssl-certificates", item)
		item["id"] = id
		item["tenant_id"] = "test-tenant"
		edgeWriteJSON(w, http.StatusCreated, item)
	})

	s.Handle("/api/ssl-certificates/letsencrypt", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			edgeWriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"detail": "method not allowed"})
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			edgeWriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "invalid body"})
			return
		}
		domain, _ := in["domain"].(string)
		challengeType, _ := in["challenge_type"].(string)
		useStaging, _ := in["use_staging"].(bool)
		autoRenew := true
		if v, ok := in["auto_renew"].(bool); ok {
			autoRenew = v
		}
		acmeProvider := "letsencrypt"
		if useStaging {
			acmeProvider = "letsencrypt_staging"
		}
		certID := uuid.NewString()
		challenge := map[string]any{
			"id":               uuid.NewString(),
			"certificate_id":   certID,
			"challenge_type":   challengeType,
			"identifier":       domain,
			"status":           "pending",
			"dns_record_name":  "_acme-challenge." + domain,
			"dns_record_value": "fake-acme-token",
			"http_path":        nil,
			"http_content":     nil,
			"verified_at":      nil,
			"created_at":       "2026-01-01T00:00:00Z",
			"updated_at":       "2026-01-01T00:00:00Z",
		}
		item := fake.Item{
			"id":                   certID,
			"name":                 in["name"],
			"domain":               domain,
			"sans":                 in["sans"],
			"cert_type":            "letsencrypt",
			"status":               "validation_pending",
			"status_message":       nil,
			"issuer":               "Let's Encrypt",
			"not_before":           nil,
			"not_after":            nil,
			"auto_renew":           autoRenew,
			"challenge_type":       challengeType,
			"http_challenge_lb_id": in["http_challenge_lb_id"],
			"contact_email":        in["contact_email"],
			"acme_provider":        acmeProvider,
			"challenges":           []any{challenge},
			"days_until_expiry":    nil,
			"is_expiring_soon":     false,
			"is_expired":           false,
			"cert_pem":             nil,
			"chain_pem":            nil,
			"created_at":           "2026-01-01T00:00:00Z",
			"updated_at":           "2026-01-01T00:00:00Z",
		}
		s.Seed("/api/ssl-certificates", item)
		item["tenant_id"] = "test-tenant"
		edgeWriteJSON(w, http.StatusCreated, item)
	})
}

func TestAccEdgeSSLCertificateSelfSigned(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeSSLCertificatesFake(srv)

	config := func(name string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_ssl_certificate" "test" {
  type   = "self_signed"
  name   = %q
  domain = "web.example.com"
  sans   = ["api.example.com"]
  days   = 730
}
`, name)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("web-cert"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_ssl_certificate.test", "id"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "type", "self_signed"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "name", "web-cert"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "domain", "web.example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "sans.#", "1"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "sans.0", "api.example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "days", "730"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "status", "active"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "issuer", "Self-Signed"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "auto_renew", "false"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "cert_pem", edgeFakeCertPEM),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "challenges.#", "0"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip (days is create-only and never echoed by the API)
				ResourceName:            "cloudops_ssl_certificate.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"days"},
			},
			{ // No update endpoint: a name change must plan a replacement
				Config: config("web-cert-renamed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_ssl_certificate.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.test", "name", "web-cert-renamed"),
				),
			},
		},
	})

	if n := srv.Len("/api/ssl-certificates"); n != 0 {
		t.Fatalf("expected destroy to remove all certificates, %d left", n)
	}
}

func TestAccEdgeSSLCertificateUpload(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeSSLCertificatesFake(srv)

	config := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_ssl_certificate" "up" {
  type      = "upload"
  name      = "byo-cert"
  cert_pem  = %q
  key_pem   = %q
  chain_pem = %q
}
`, edgeFakeCertPEM, edgeFakeKeyPEM, edgeFakeChainPEM)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_ssl_certificate.up", "id"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "type", "upload"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "cert_pem", edgeFakeCertPEM),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "key_pem", edgeFakeKeyPEM),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "chain_pem", edgeFakeChainPEM),
					// domain/sans are parsed server-side from the certificate
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "domain", "uploaded.example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "sans.0", "www.uploaded.example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.up", "status", "active"),
					// the API must never see key_pem again after create
					func(st *terraform.State) error {
						rs, ok := st.RootModule().Resources["cloudops_ssl_certificate.up"]
						if !ok {
							return fmt.Errorf("resource not in state")
						}
						item := srv.Get("/api/ssl-certificates", rs.Primary.ID)
						if item == nil {
							return fmt.Errorf("certificate %s not stored in fake", rs.Primary.ID)
						}
						if _, leaked := item["key_pem"]; leaked {
							return fmt.Errorf("key_pem must not be stored/returned by the API")
						}
						return nil
					},
				),
			},
			{ // Import round-trip: key_pem is write-only and can't be imported
				ResourceName:            "cloudops_ssl_certificate.up",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"key_pem"},
			},
		},
	})

	if n := srv.Len("/api/ssl-certificates"); n != 0 {
		t.Fatalf("expected destroy to remove all certificates, %d left", n)
	}
}

func TestAccEdgeSSLCertificateLetsEncrypt(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeSSLCertificatesFake(srv)

	config := srv.ProviderConfig() + `
resource "cloudops_ssl_certificate" "le" {
  type           = "letsencrypt"
  name           = "le-cert"
  domain         = "le.example.com"
  contact_email  = "ops@example.com"
  challenge_type = "dns-01"
  use_staging    = true
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: returns immediately in validation_pending with challenges
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_ssl_certificate.le", "id"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "type", "letsencrypt"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "status", "validation_pending"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "acme_provider", "letsencrypt_staging"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "auto_renew", "true"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "contact_email", "ops@example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "challenge_type", "dns-01"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "challenges.#", "1"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "challenges.0.dns_record_name", "_acme-challenge.le.example.com"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "challenges.0.dns_record_value", "fake-acme-token"),
					resource.TestCheckResourceAttr("cloudops_ssl_certificate.le", "challenges.0.status", "pending"),
					resource.TestCheckNoResourceAttr("cloudops_ssl_certificate.le", "cert_pem"),
				),
			},
			{ // Import round-trip: use_staging is create-only and never echoed
				ResourceName:            "cloudops_ssl_certificate.le",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"use_staging"},
			},
		},
	})

	if n := srv.Len("/api/ssl-certificates"); n != 0 {
		t.Fatalf("expected destroy to remove all certificates, %d left", n)
	}
}
