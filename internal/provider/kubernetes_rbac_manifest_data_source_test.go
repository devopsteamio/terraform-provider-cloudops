package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccKubernetesRbacManifestDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	k8sRegisterFake(srv)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_kubernetes_rbac_manifest" "defaults" {}

data "cloudops_kubernetes_rbac_manifest" "custom" {
  sa_name   = "acme-observer"
  namespace = "monitoring"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					// Server-side defaults are echoed back.
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_rbac_manifest.defaults", "sa_name", "cloudops-observer"),
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_rbac_manifest.defaults", "namespace", "kube-system"),
					resource.TestMatchResourceAttr("data.cloudops_kubernetes_rbac_manifest.defaults", "manifest",
						regexp.MustCompile("cloudops-observer")),
					// Custom inputs are a pure render.
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_rbac_manifest.custom", "sa_name", "acme-observer"),
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_rbac_manifest.custom", "namespace", "monitoring"),
					resource.TestMatchResourceAttr("data.cloudops_kubernetes_rbac_manifest.custom", "manifest",
						regexp.MustCompile("acme-observer")),
					resource.TestCheckResourceAttrSet("data.cloudops_kubernetes_rbac_manifest.custom", "instructions"),
				),
			},
		},
	})
}
