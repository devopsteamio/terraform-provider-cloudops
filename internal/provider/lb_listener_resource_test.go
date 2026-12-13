package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	lbTestSSLCert = "-----BEGIN CERTIFICATE-----\nMIIFAKE\n-----END CERTIFICATE-----"
	lbTestSSLKey  = "-----BEGIN PRIVATE KEY-----\nMIIFAKEKEY\n-----END PRIVATE KEY-----"
	lbTestCertID  = "11111111-2222-3333-4444-555555555555"
)

func lbListenerBaseConfig(srv *fake.Server) string {
	return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_load_balancer" "test" {
  name      = "listener-lb"
  server_id = %q
  lb_type   = "external"
}

resource "cloudops_lb_backend_pool" "web" {
  lb_id = cloudops_load_balancer.test.id
  name  = "web"
}
`, lbTestServerID)
}

func TestAccLBListenerResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	f := lbRegisterFake(srv)
	base := lbListenerBaseConfig(srv)

	httpListener := func(name string, maxConn int) string {
		extra := ""
		if maxConn > 0 {
			extra = fmt.Sprintf("\n  max_connections = %d\n  rate_limit_rps  = 100", maxConn)
		}
		return base + fmt.Sprintf(`
resource "cloudops_lb_listener" "http" {
  lb_id           = cloudops_load_balancer.test.id
  name            = %q
  port            = 80
  protocol        = "HTTP"
  default_pool_id = cloudops_lb_backend_pool.web.id%s
}
`, name, extra)
	}
	withHTTPS := httpListener("http-front", 5000) + fmt.Sprintf(`
resource "cloudops_lb_listener" "https" {
  lb_id              = cloudops_load_balancer.test.id
  name               = "https"
  port               = 443
  protocol           = "HTTPS"
  default_pool_id    = cloudops_lb_backend_pool.web.id
  ssl_cert           = %q
  ssl_key            = %q
  ssl_certificate_id = %q
}
`, lbTestSSLCert, lbTestSSLKey, lbTestCertID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Child-of-parent create.
				Config: httpListener("http", 0),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_lb_listener.http", "id"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "name", "http"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "port", "80"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "protocol", "HTTP"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "has_tls", "false"),
					resource.TestCheckResourceAttrPair(
						"cloudops_lb_listener.http", "default_pool_id",
						"cloudops_lb_backend_pool.web", "id"),
					resource.TestCheckResourceAttrPair(
						"cloudops_lb_listener.http", "lb_id",
						"cloudops_load_balancer.test", "id"),
				),
			},
			{ // Import round-trip via composite "<lb_id>:<listener_id>".
				ResourceName:      "cloudops_lb_listener.http",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources["cloudops_lb_listener.http"]
					if !ok {
						return "", fmt.Errorf("cloudops_lb_listener.http not in state")
					}
					return rs.Primary.Attributes["lb_id"] + ":" + rs.Primary.ID, nil
				},
				// ssl_cert/ssl_key are write-only — never refreshable on import.
				ImportStateVerifyIgnore: []string{"ssl_cert", "ssl_key"},
			},
			{ // In-place update.
				Config: httpListener("http-front", 5000),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "name", "http-front"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "max_connections", "5000"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.http", "rate_limit_rps", "100"),
				),
			},
			{ // HTTPS listener: sensitive inline PEM + managed cert workaround.
				Config: withHTTPS,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_lb_listener.https", "has_tls", "true"),
					resource.TestCheckResourceAttr("cloudops_lb_listener.https", "ssl_cert", lbTestSSLCert),
					resource.TestCheckResourceAttr("cloudops_lb_listener.https", "ssl_certificate_id", lbTestCertID),
					func(s *terraform.State) error {
						rs, ok := s.RootModule().Resources["cloudops_lb_listener.https"]
						if !ok {
							return fmt.Errorf("cloudops_lb_listener.https not in state")
						}
						cert, key, certID := f.listenerSSL(rs.Primary.Attributes["lb_id"], rs.Primary.ID)
						if cert != lbTestSSLCert || key != lbTestSSLKey {
							return fmt.Errorf("inline PEM not stored server-side (cert=%q key=%q)", cert, key)
						}
						if certID != lbTestCertID {
							return fmt.Errorf("ssl_certificate_id not attached at create, got %q", certID)
						}
						return nil
					},
				),
			},
		},
	})

	if n := f.lbCount(); n != 0 {
		t.Fatalf("expected destroy to remove the load balancer, %d left", n)
	}
}
