package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// registerEdgeCustomDomainsFake wires /api/custom-domains into the fake with
// the computed fields the real create path fills in.
func registerEdgeCustomDomainsFake(s *fake.Server) {
	s.Register(fake.Collection{
		Path:         "/api/custom-domains",
		ListEnvelope: "domains",
		OnCreate: func(item fake.Item) {
			item["verification_type"] = "cname"
			item["verification_value"] = "test-tenant.cloud-ops.io"
			item["target_cname"] = "test-tenant.cloud-ops.io"
			item["status"] = "pending_verification"
			item["status_message"] = nil
			item["ssl_status"] = "none"
			item["dns_check_failures"] = 0
			item["last_verified_at"] = nil
		},
	})
}

func TestAccEdgeCustomDomainResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeCustomDomainsFake(srv)

	config := func(domain string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_custom_domain" "test" {
  domain = %q
}
`, domain)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create
				Config: config("app.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_custom_domain.test", "id"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "domain", "app.example.com"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "status", "pending_verification"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "verification_type", "cname"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "target_cname", "test-tenant.cloud-ops.io"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "ssl_status", "none"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "dns_check_failures", "0"),
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "tenant_id", "test-tenant"),
				),
			},
			{ // Import round-trip (everything is readable — full verify)
				ResourceName:      "cloudops_custom_domain.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{ // No update endpoint: a domain change must plan a replacement
				Config: config("app2.example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_custom_domain.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_custom_domain.test", "domain", "app2.example.com"),
				),
			},
		},
	})

	if n := srv.Len("/api/custom-domains"); n != 0 {
		t.Fatalf("expected destroy to remove all custom domains, %d left", n)
	}
}
