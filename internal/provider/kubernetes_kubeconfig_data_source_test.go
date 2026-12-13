package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func TestAccKubernetesKubeconfigDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	k8sRegisterFake(srv)

	deployedID := srv.Seed(k8sColl, fake.Item{
		"name":       "deployed",
		"status":     "running",
		"kubeconfig": k8sFakeKubeconfig,
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + fmt.Sprintf(`
data "cloudops_kubernetes_kubeconfig" "kc" {
  cluster_id = %q
}
`, deployedID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_kubeconfig.kc", "cluster_id", deployedID),
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_kubeconfig.kc", "cluster_name", "deployed"),
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_kubeconfig.kc", "kubeconfig", k8sFakeKubeconfig),
				),
			},
		},
	})
}

func TestAccKubernetesKubeconfigDataSourceNotAvailable(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	k8sRegisterFake(srv)

	// A cluster that exists but hasn't finished deploying: the API 404s on the
	// kubeconfig endpoint and the data source must explain why.
	pendingID := srv.Seed(k8sColl, fake.Item{
		"name":   "still-deploying",
		"status": "pending",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + fmt.Sprintf(`
data "cloudops_kubernetes_kubeconfig" "kc" {
  cluster_id = %q
}
`, pendingID),
				ExpectError: regexp.MustCompile(`Kubeconfig not available`),
			},
		},
	})
}
