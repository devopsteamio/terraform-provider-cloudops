package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccEdgeCustomDomainsDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerEdgeCustomDomainsFake(srv)

	srv.Seed("/api/custom-domains", fake.Item{
		"domain":             "seeded-a.example.com",
		"verification_type":  "cname",
		"verification_value": "test-tenant.cloud-ops.io",
		"target_cname":       "test-tenant.cloud-ops.io",
		"status":             "verified",
		"status_message":     nil,
		"ssl_status":         "active",
		"dns_check_failures": 0,
		"last_verified_at":   "2026-01-03T00:00:00Z",
		"created_at":         "2026-01-01T00:00:00Z",
		"updated_at":         "2026-01-03T00:00:00Z",
	})
	srv.Seed("/api/custom-domains", fake.Item{
		"domain":             "seeded-b.example.com",
		"verification_type":  "cname",
		"verification_value": "test-tenant.cloud-ops.io",
		"target_cname":       "test-tenant.cloud-ops.io",
		"status":             "pending_verification",
		"status_message":     nil,
		"ssl_status":         "none",
		"dns_check_failures": 0,
		"last_verified_at":   nil,
		"created_at":         "2026-01-02T00:00:00Z",
		"updated_at":         "2026-01-02T00:00:00Z",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_custom_domains" "all" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_custom_domains.all", "domains.#", "2"),
					// the fake's list order is nondeterministic — match set-wise
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_custom_domains.all", "domains.*", map[string]string{
						"domain":     "seeded-a.example.com",
						"status":     "verified",
						"ssl_status": "active",
					}),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_custom_domains.all", "domains.*", map[string]string{
						"domain":       "seeded-b.example.com",
						"status":       "pending_verification",
						"target_cname": "test-tenant.cloud-ops.io",
					}),
				),
			},
		},
	})
}
