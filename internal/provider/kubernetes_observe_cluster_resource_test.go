package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const k8sObserveKubeconfig = "apiVersion: v1\nkind: Config\nclusters:\n- name: customer\n  cluster:\n    server: https://10.10.9.60:6443\n"

func TestAccKubernetesObserveClusterResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	k8sRegisterFake(srv)

	config := func(name string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_kubernetes_observe_cluster" "test" {
  name        = %q
  description = "customer cluster, read-only"
  kubeconfig  = %q
}
`, name, k8sObserveKubeconfig)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Register (synchronous — the backend validates the credential live).
				Config: config("customer-prod"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_kubernetes_observe_cluster.test", "id"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "name", "customer-prod"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "status", "running"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "api_server_url", "https://10.10.9.60:6443"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "kubernetes_version", "v1.31.4"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "kubeconfig", k8sObserveKubeconfig),
				),
			},
			{ // Import round-trip — the sealed credential can never be read back.
				ResourceName:            "cloudops_kubernetes_observe_cluster.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"kubeconfig"},
			},
			{ // In-place metadata update (PUT — no replacement, credential untouched).
				Config: config("customer-prod-renamed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "name", "customer-prod-renamed"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_observe_cluster.test", "api_server_url", "https://10.10.9.60:6443"),
				),
			},
		},
	})

	if n := srv.Len(k8sColl); n != 0 {
		t.Fatalf("expected destroy to deregister the observe cluster, %d left", n)
	}
}
