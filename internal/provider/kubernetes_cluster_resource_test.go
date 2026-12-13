package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const (
	k8sColl           = "/api/kubernetes"
	k8sTestServerCP   = "11111111-1111-1111-1111-111111111111"
	k8sTestServerWk   = "22222222-2222-2222-2222-222222222222"
	k8sFakeKubeconfig = "apiVersion: v1\nkind: Config\nclusters:\n- name: test\n  cluster:\n    server: https://10.10.9.50:6443\n"
)

func k8sJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func k8sErr(w http.ResponseWriter, code int, detail string) {
	k8sJSON(w, code, map[string]string{"detail": detail})
}

// k8sPathID extracts the {id} segment of /api/kubernetes/{id}[/action].
// The fake dispatches custom handlers via mux.Handler(r), which does not
// populate r.PathValue, so wildcards must be parsed by hand.
func k8sPathID(r *http.Request) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}

// k8sRegisterFake wires the /api/kubernetes surface onto a fake server:
// generic CRUD for the cluster collection plus the custom lifecycle routes
// (deploy/destroy/config/upgrade/register/kubeconfig/rbac-manifest) with the
// same status machine as the backend. Async operations advance on the next
// read, mimicking the background kubespray runs. Returns a flag recording
// whether deploy was called with ?force=true.
func k8sRegisterFake(srv *fake.Server) *atomic.Bool {
	forceSeen := &atomic.Bool{}

	srv.Register(fake.Collection{
		Path:         k8sColl,
		ListEnvelope: "clusters",
		OnCreate: func(item fake.Item) {
			// enable_monitoring is stashed in extra_vars server-side and NEVER
			// echoed back (write-only).
			delete(item, "enable_monitoring")
			item["status"] = "pending"
			item["status_message"] = "Cluster created; deploy to provision"
			def := func(k string, v any) {
				if _, ok := item[k]; !ok {
					item[k] = v
				}
			}
			def("kubernetes_version", "v1.34.3")
			def("cni_plugin", "calico")
			def("container_runtime", "containerd")
			def("kube_proxy_mode", "ipvs")
			def("pod_cidr", "10.233.64.0/18")
			def("service_cidr", "10.233.0.0/18")
			def("dns_domain", "cluster.local")
			def("addons", map[string]any{
				"dashboard": false, "helm_enabled": true, "ingress_nginx_enabled": true,
				"metallb_enabled": false, "metallb_ip_range": "", "metrics_server_enabled": true,
			})
			def("auto_renew_certificates", true)
			item["is_imported"] = false
		},
		OnRead: func(item fake.Item) {
			// Advance async operations one step per read, like the real
			// background pollers landing.
			switch item["status"] {
			case "provisioning":
				item["status"] = "running"
				item["status_message"] = "Cluster deployed successfully"
				item["deploy_finished_at"] = "2026-01-01T00:20:00Z"
			case "reconfiguring", "upgrading":
				item["status"] = "running"
				item["status_message"] = "Configuration applied successfully"
			case "destroying":
				item["status"] = "destroyed"
			}
		},
	})

	srv.Handle("POST /api/kubernetes/{id}/deploy", func(w http.ResponseWriter, r *http.Request) {
		id := k8sPathID(r)
		it := srv.Get(k8sColl, id)
		if it == nil {
			k8sErr(w, 404, "Cluster not found")
			return
		}
		if st := it["status"]; st != "pending" && st != "failed" {
			k8sErr(w, 400, fmt.Sprintf("Cannot deploy from status '%v'", st))
			return
		}
		if r.URL.Query().Get("force") == "true" {
			forceSeen.Store(true)
		}
		it["status"] = "provisioning"
		it["status_message"] = "Queued for deployment..."
		it["deploy_started_at"] = "2026-01-01T00:10:00Z"
		// The kubeconfig is captured once the deploy succeeds; exposed only
		// via the dedicated endpoint, never in the cluster body.
		it["kubeconfig"] = k8sFakeKubeconfig
		srv.Seed(k8sColl, it)
		k8sJSON(w, 200, it)
	})

	srv.Handle("POST /api/kubernetes/{id}/destroy", func(w http.ResponseWriter, r *http.Request) {
		id := k8sPathID(r)
		it := srv.Get(k8sColl, id)
		if it == nil {
			k8sErr(w, 404, "Cluster not found")
			return
		}
		switch it["status"] {
		case "running", "failed", "destroying", "scaling":
		default:
			k8sErr(w, 400, fmt.Sprintf("Cannot destroy from status '%v'", it["status"]))
			return
		}
		it["status"] = "destroying"
		it["status_message"] = "Queued for destruction..."
		srv.Seed(k8sColl, it)
		k8sJSON(w, 200, it)
	})

	srv.Handle("PATCH /api/kubernetes/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		id := k8sPathID(r)
		it := srv.Get(k8sColl, id)
		if it == nil {
			k8sErr(w, 404, "Cluster not found")
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			k8sErr(w, 422, "invalid body")
			return
		}
		tier2 := false
		for k, v := range in {
			if v == nil {
				continue
			}
			switch k {
			case "name", "description":
				it[k] = v
			case "kube_proxy_mode", "auto_renew_certificates", "addons":
				it[k] = v
				tier2 = true
			}
		}
		if tier2 {
			if st := it["status"]; st != "running" && st != "failed" {
				k8sErr(w, 409, fmt.Sprintf("Cannot reconfigure from status '%v'", st))
				return
			}
			it["status"] = "reconfiguring"
			it["status_message"] = "Applying configuration changes (cluster.yml re-run)..."
		}
		srv.Seed(k8sColl, it)
		k8sJSON(w, 200, it)
	})

	srv.Handle("POST /api/kubernetes/{id}/upgrade", func(w http.ResponseWriter, r *http.Request) {
		id := k8sPathID(r)
		it := srv.Get(k8sColl, id)
		if it == nil {
			k8sErr(w, 404, "Cluster not found")
			return
		}
		if it["status"] != "running" {
			k8sErr(w, 409, fmt.Sprintf("Cluster must be 'running' to upgrade (currently '%v')", it["status"]))
			return
		}
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			k8sErr(w, 422, "invalid body")
			return
		}
		it["kubernetes_version"] = in["kubernetes_version"]
		it["status"] = "upgrading"
		it["status_message"] = "Rolling upgrade in progress..."
		srv.Seed(k8sColl, it)
		k8sJSON(w, 200, it)
	})

	srv.Handle("POST /api/kubernetes/register", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name        string  `json:"name"`
			Description *string `json:"description"`
			Kubeconfig  string  `json:"kubeconfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" || in.Kubeconfig == "" {
			k8sErr(w, 422, "invalid body")
			return
		}
		// The credential is validated live and stored SEALED — never echoed.
		item := fake.Item{
			"name":                      in.Name,
			"status":                    "running",
			"status_message":            "Registered (read-only, observe mode)",
			"is_imported":               true,
			"kubespray_management_mode": "observe",
			"kubernetes_version":        "v1.31.4",
			"cni_plugin":                "unknown",
			"container_runtime":         "unknown",
			"kube_proxy_mode":           "ipvs",
			"pod_cidr":                  "",
			"service_cidr":              "",
			"dns_domain":                "",
			"api_server_url":            "https://10.10.9.60:6443",
			"last_sync_at":              "2026-01-01T00:00:00Z",
			"auto_renew_certificates":   true,
			"created_at":                "2026-01-01T00:00:00Z",
			"updated_at":                "2026-01-01T00:00:00Z",
		}
		if in.Description != nil {
			item["description"] = *in.Description
		}
		id := srv.Seed(k8sColl, item)
		k8sJSON(w, 201, srv.Get(k8sColl, id))
	})

	srv.Handle("GET /api/kubernetes/{id}/kubeconfig", func(w http.ResponseWriter, r *http.Request) {
		id := k8sPathID(r)
		it := srv.Get(k8sColl, id)
		if it == nil {
			k8sErr(w, 404, "Cluster not found")
			return
		}
		kc, _ := it["kubeconfig"].(string)
		if kc == "" {
			k8sErr(w, 404, "Kubeconfig not available yet")
			return
		}
		k8sJSON(w, 200, map[string]any{
			"cluster_id":   id,
			"cluster_name": it["name"],
			"kubeconfig":   kc,
		})
	})

	srv.Handle("GET /api/kubernetes/rbac-manifest", func(w http.ResponseWriter, r *http.Request) {
		sa := r.URL.Query().Get("sa_name")
		if sa == "" {
			sa = "cloudops-observer"
		}
		ns := r.URL.Query().Get("namespace")
		if ns == "" {
			ns = "kube-system"
		}
		k8sJSON(w, 200, map[string]any{
			"manifest": fmt.Sprintf(
				"apiVersion: v1\nkind: ServiceAccount\nmetadata:\n  name: %s\n  namespace: %s\n", sa, ns),
			"instructions": fmt.Sprintf("kubectl apply the manifest, then mint a token for %s/%s", ns, sa),
			"sa_name":      sa,
			"namespace":    ns,
		})
	})

	return forceSeen
}

func TestAccKubernetesClusterResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	forceSeen := k8sRegisterFake(srv)

	baseConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_kubernetes_cluster" "test" {
  name        = "prod-cluster"
  description = "managed by terraform"

  kubernetes_version = "v1.34.3"

  nodes = [
    { server_id = %q, role = "control_plane" },
    { server_id = %q, role = "worker" },
  ]

  addons = {
    metallb_enabled  = true
    metallb_ip_range = "10.10.9.100-10.10.9.120"
  }

  auto_renew_certificates = false
  enable_monitoring       = true
  force_deploy            = true
  deploy_timeout_minutes  = 5
}
`, k8sTestServerCP, k8sTestServerWk)

	updatedConfig := srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_kubernetes_cluster" "test" {
  name        = "prod-cluster-renamed"
  description = "managed by terraform"

  kubernetes_version = "v1.35.0"
  kube_proxy_mode    = "iptables"

  nodes = [
    { server_id = %q, role = "control_plane" },
    { server_id = %q, role = "worker" },
  ]

  addons = {
    dashboard        = true
    metallb_enabled  = true
    metallb_ip_range = "10.10.9.100-10.10.9.120"
  }

  auto_renew_certificates = false
  enable_monitoring       = true
  force_deploy            = true
  deploy_timeout_minutes  = 5
}
`, k8sTestServerCP, k8sTestServerWk)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: record + deploy + poll to running + post-deploy reconfigure.
				Config: baseConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_kubernetes_cluster.test", "id"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "name", "prod-cluster"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "status", "running"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "kubernetes_version", "v1.34.3"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "cni_plugin", "calico"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "kube_proxy_mode", "ipvs"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "pod_cidr", "10.233.64.0/18"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "addons.metallb_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "addons.helm_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "addons.dashboard", "false"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "auto_renew_certificates", "false"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "enable_monitoring", "true"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "nodes.#", "2"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "tenant_id", "test-tenant"),
					resource.TestCheckResourceAttrSet("cloudops_kubernetes_cluster.test", "deploy_finished_at"),
				),
			},
			{ // Import round-trip. Write-only / provider-side knobs can't come back.
				ResourceName:      "cloudops_kubernetes_cluster.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"enable_monitoring", "force_deploy", "deploy_timeout_minutes",
				},
			},
			{ // In-place update: rename + kube-proxy flip + addon change (PATCH
				// /config) and a rolling version upgrade (POST /upgrade).
				Config: updatedConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "name", "prod-cluster-renamed"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "kubernetes_version", "v1.35.0"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "kube_proxy_mode", "iptables"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "addons.dashboard", "true"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "addons.metallb_enabled", "true"),
					resource.TestCheckResourceAttr("cloudops_kubernetes_cluster.test", "status", "running"),
				),
			},
			{ // Child-of-parent: kubeconfig data source reads the deployed
				// cluster's admin credential.
				Config: updatedConfig + `
data "cloudops_kubernetes_kubeconfig" "kc" {
  cluster_id = cloudops_kubernetes_cluster.test.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_kubeconfig.kc", "kubeconfig", k8sFakeKubeconfig),
					resource.TestCheckResourceAttr("data.cloudops_kubernetes_kubeconfig.kc", "cluster_name", "prod-cluster-renamed"),
				),
			},
		},
	})

	if n := srv.Len(k8sColl); n != 0 {
		t.Fatalf("expected destroy to tear down and remove the cluster record, %d left", n)
	}
	if !forceSeen.Load() {
		t.Fatal("expected deploy to be called with ?force=true (force_deploy = true)")
	}
}
