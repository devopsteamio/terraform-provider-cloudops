package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

// The configuration export (the CloudOps console's "Export configuration")
// renders an environment as Terraform with an import block per resource. This
// test is its round trip: the fake APIs are seeded with the fixture environment
// (testdata/config_export/qa-fixture.tenant.json) and the fixture org's
// marketplace listings and provider SSH keys (qa-fixture.marketplace.json), the
// rendered files (qa-fixture.tf and qa-fixture.marketplace.tf, generated from
// the same fixtures by the exporter's own test) are planned and applied against
// them, and every resource must be imported with
// no change: nothing created, updated, replaced or destroyed, and the fake's
// stored objects unchanged afterwards.

type exportFixture struct {
	ID               string           `json:"id"`
	SSHKeys          []map[string]any `json:"ssh_keys"`
	Networks         []map[string]any `json:"networks"`
	SecurityGroups   []map[string]any `json:"security_groups"`
	FirewallPolicies []map[string]any `json:"firewall_policies"`
	Volumes          []map[string]any `json:"volumes"`
	ObjectStores     []map[string]any `json:"object_stores"`
	LoadBalancers    []map[string]any `json:"load_balancers"`
}

// marketplaceFixture is the export's `marketplace` section (camelCase, like
// the control-plane API it comes from).
type marketplaceFixture struct {
	Listings []map[string]any `json:"listings"`
	SSHKeys  []map[string]any `json:"sshKeys"`
}

func loadMarketplaceFixture(t *testing.T) (marketplaceFixture, string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/config_export/qa-fixture.marketplace.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx marketplaceFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	tf, err := os.ReadFile("testdata/config_export/qa-fixture.marketplace.tf")
	if err != nil {
		t.Fatal(err)
	}
	return fx, string(tf)
}

// seedMarketplaceFixture stores the fixture's listings and keys the way the
// control plane holds them: the export nests the declared bandwidth and the
// discovered hardware under `hardware`, the API answers them at the top level.
func seedMarketplaceFixture(cp *fake.ControlPlane, fx marketplaceFixture) {
	for _, l := range fx.Listings {
		row := without(l, "hardware")
		delete(row, "maintenanceWindows")
		for k, v := range l["hardware"].(map[string]any) {
			switch k {
			case "storage":
				row["storageJson"] = v
			case "gpu":
				row["gpuJson"] = v
			default:
				row[k] = v
			}
		}
		if l["status"] != "draft" {
			row["publishedAt"] = "2026-12-01T00:00:00.000Z"
			row["lastVerifiedAt"] = "2026-12-01T00:00:00.000Z"
		}
		cp.SeedListing(row)
	}
	for _, k := range fx.SSHKeys {
		cp.SeedKey(k)
	}
}

func snapshotMarketplace(cp *fake.ControlPlane) map[string]any {
	out := map[string]any{"keys": cp.KeyCount()}
	for _, id := range cp.ListingIDs() {
		out[id] = cp.Listing(id)
	}
	return out
}

func loadExportFixture(t *testing.T) (exportFixture, string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/config_export/qa-fixture.tenant.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx exportFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	tf, err := os.ReadFile("testdata/config_export/qa-fixture.tf")
	if err != nil {
		t.Fatal(err)
	}
	return fx, string(tf)
}

func without(m map[string]any, key string) fake.Item {
	out := fake.Item{}
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}

func seedExportFixture(f *secfwFake, fx exportFixture) {
	for _, k := range fx.SSHKeys {
		item := fake.Item(k)
		item["fingerprint"] = "SHA256:fixture"
		item["has_private_key"] = false
		f.Seed("/api/ssh-keys", item)
	}
	for _, n := range fx.Networks {
		item := fake.Item(n)
		item["available_ips"] = 250
		item["used_ips"] = 3
		f.Seed("/api/networks", item)
	}
	for _, g := range fx.SecurityGroups {
		item := without(g, "rules")
		item["vlan_id"] = 101
		f.Seed("/api/security-groups", item)
		sgID := g["id"].(string)
		f.sgRules[sgID] = map[string]fake.Item{}
		for _, r := range g["rules"].([]any) {
			rule := fake.Item(r.(map[string]any))
			rule["security_group_id"] = sgID
			f.sgRules[sgID][rule["id"].(string)] = rule
		}
	}
	for _, p := range fx.FirewallPolicies {
		item := without(p, "rules")
		item["is_system"] = false
		f.Seed("/api/firewall/policies", item)
		policyID := p["id"].(string)
		f.policyRules[policyID] = map[string]fake.Item{}
		for _, r := range p["rules"].([]any) {
			rule := fake.Item(r.(map[string]any))
			rule["policy_id"] = policyID
			f.policyRules[policyID][rule["id"].(string)] = rule
		}
	}
}

// seedExportVolumes stores the fixture's volumes as the block-storage API
// answers them: size in bytes (one of them not a whole GiB, which the provider
// floors), plus the host-side fields the export leaves out.
func seedExportVolumes(srv *fake.Server, fx exportFixture) {
	for i, v := range fx.Volumes {
		item := without(v, "size_gb")
		item["size_bytes"] = int64(v["size_gb"].(float64))*blockstoreGiB + int64(i%2)*4096
		item["host_server_id"] = blockstoreTestServerID
		item["backing_type"] = "zfs_zvol"
		item["backing_ref"] = "tank/vms/" + v["name"].(string)
		item["status"] = "available"
		item["transport"] = "local"
		srv.Seed(blockstoreVolumesPath, item)
	}
}

// seedExportObjectStores stores the fixture's object stores as the API answers
// them: active, with the nodes, endpoint and usage the export leaves out; and
// their buckets, each store's under its own bucket collection.
func seedExportObjectStores(srv *fake.Server, fx exportFixture) {
	for _, st := range fx.ObjectStores {
		item := without(st, "buckets")
		item["status"] = "active"
		item["endpoint_url"] = "http://192.0.2.10:8333"
		item["replication"] = "000"
		item["filer_backend"] = "leveldb"
		item["total_capacity_bytes"] = 2199023255552
		item["used_bytes"] = 1024
		item["capacity_alert_fired"] = false
		item["bucket_count"] = len(st["buckets"].([]any))
		item["object_count"] = 3
		item["created_at"] = "2026-12-01T00:00:00Z"
		item["updated_at"] = "2026-12-01T00:00:00Z"
		item["nodes"] = []any{map[string]any{"server_id": lbTestServerID, "is_gateway": true, "data_center": "dc1"}}
		srv.Seed("/api/object-stores", item)
		seedExportBuckets(srv, st)
	}
}

func exportBucketsPath(storeID string) string {
	return "/api/object-stores/" + storeID + "/buckets"
}

// seedExportBuckets stores a fixture store's buckets as the API answers them:
// with the owner and usage the export leaves out, a lifecycle rule with only
// the keys it has, and, for a bucket flagged lifecycle_rules_legacy, a rule of
// the pre-T-0643 shape that the export cannot write back.
func seedExportBuckets(srv *fake.Server, st map[string]any) {
	storeID := st["id"].(string)
	srv.Register(fake.Collection{Path: exportBucketsPath(storeID), ListEnvelope: "buckets"})
	for _, raw := range st["buckets"].([]any) {
		b := raw.(map[string]any)
		item := without(without(b, "lifecycle_rules"), "lifecycle_rules_legacy")
		item["object_store_id"] = storeID
		item["owner"] = "qa-m7-owner@example.invalid"
		item["size_bytes"] = 0
		item["object_count"] = 0 // the test's own teardown deletes it
		item["created_at"] = "2026-12-01T00:00:00Z"
		item["updated_at"] = "2026-12-01T00:00:00Z"
		if b["lifecycle_rules_legacy"].(bool) {
			item["lifecycle_rules"] = []any{map[string]any{"ID": "old", "Status": "Enabled",
				"Transition": map[string]any{"Days": 30}}}
		} else if rules, ok := b["lifecycle_rules"].([]any); ok {
			stored := []any{}
			for _, r := range rules {
				rule := map[string]any{}
				for k, v := range r.(map[string]any) {
					if v != nil {
						rule[k] = v
					}
				}
				stored = append(stored, rule)
			}
			item["lifecycle_rules"] = stored
		}
		srv.Seed(exportBucketsPath(storeID), item)
	}
}

// exportResourceCount is how many resources the fixture's tenant section
// becomes in the Terraform file (a listener without a default pool, and its
// rules, are left out of it).
func exportResourceCount(fx exportFixture) int {
	n := len(fx.SSHKeys) + len(fx.Networks) + len(fx.SecurityGroups) + len(fx.FirewallPolicies) +
		len(fx.Volumes) + len(fx.ObjectStores) + len(fx.LoadBalancers)
	for _, g := range fx.SecurityGroups {
		n += len(g["rules"].([]any))
	}
	for _, p := range fx.FirewallPolicies {
		n += len(p["rules"].([]any))
	}
	for _, st := range fx.ObjectStores {
		n += len(st["buckets"].([]any))
	}
	for _, lb := range fx.LoadBalancers {
		for _, p := range lb["backend_pools"].([]any) {
			n += 1 + len(p.(map[string]any)["targets"].([]any))
		}
		for _, l := range lb["listeners"].([]any) {
			if l.(map[string]any)["default_pool_id"] != nil {
				n += 1 + len(l.(map[string]any)["rules"].([]any))
			}
		}
	}
	return n
}

// seedExportLoadBalancers stores the fixture's load balancers with their
// pools, targets, listeners and rules; a listener with inline TLS holds a
// certificate and key the export leaves out.
func seedExportLoadBalancers(lbs *lbFake, fx exportFixture) {
	for _, l := range fx.LoadBalancers {
		lbs.seedExported(l)
	}
}

// snapshot is every stored object the export covers, for a before/after compare.
func snapshotExportFixture(f *secfwFake, fx exportFixture) map[string]fake.Item {
	out := map[string]fake.Item{}
	for _, k := range fx.SSHKeys {
		out["key/"+k["id"].(string)] = f.Get("/api/ssh-keys", k["id"].(string))
	}
	for _, n := range fx.Networks {
		out["net/"+n["id"].(string)] = f.Get("/api/networks", n["id"].(string))
	}
	for _, g := range fx.SecurityGroups {
		out["sg/"+g["id"].(string)] = f.Get("/api/security-groups", g["id"].(string))
	}
	for _, p := range fx.FirewallPolicies {
		out["fp/"+p["id"].(string)] = f.Get("/api/firewall/policies", p["id"].(string))
	}
	for _, v := range fx.Volumes {
		out["vol/"+v["id"].(string)] = f.Get(blockstoreVolumesPath, v["id"].(string))
	}
	for _, st := range fx.ObjectStores {
		out["os/"+st["id"].(string)] = f.Get("/api/object-stores", st["id"].(string))
		for _, b := range st["buckets"].([]any) {
			id := b.(map[string]any)["id"].(string)
			out["bucket/"+id] = f.Get(exportBucketsPath(st["id"].(string)), id)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for sg, rules := range f.sgRules {
		for id, r := range rules {
			out["sgr/"+sg+"/"+id] = copyFakeItem(r)
		}
	}
	for p, rules := range f.policyRules {
		for id, r := range rules {
			out["fpr/"+p+"/"+id] = copyFakeItem(r)
		}
	}
	return out
}

func copyFakeItem(in fake.Item) fake.Item {
	out := fake.Item{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

var exportResourceAddr = regexp.MustCompile(`(?m)^resource "([a-z_]+)" "([a-z0-9_]+)" \{`)

func TestAccConfigExportRoundTrip(t *testing.T) {
	clearTenantEnv(t)
	f := newSecfwFake()
	defer f.Close()
	registerSSHKeys(f.Server)
	blockstoreRegisterFake(f.Server)
	objectstoreRegisterStoresFake(f.Server)
	lbs := lbRegisterFake(f.Server)
	cp := fake.NewControlPlane()
	defer cp.Close()

	fx, tenantTF := loadExportFixture(t)
	seedExportFixture(f, fx)
	seedExportVolumes(f.Server, fx)
	seedExportObjectStores(f.Server, fx)
	seedExportLoadBalancers(lbs, fx)
	before := snapshotExportFixture(f, fx)
	lbBefore := map[string]any{}
	for _, l := range fx.LoadBalancers {
		lbBefore[l["id"].(string)] = lbs.rendered(l["id"].(string))
	}
	tlsBefore := lbs.listenerSecrets()
	mfx, marketTF := loadMarketplaceFixture(t)
	seedMarketplaceFixture(cp, mfx)
	marketBefore := snapshotMarketplace(cp)

	// One file, both APIs: the tenant's and the control plane's. The write
	// token is only for the test's own teardown; the check below proves the
	// round trip itself sent no write.
	providerConfig := fmt.Sprintf(`
provider "cloudops" {
  endpoint               = %q
  token                  = %q
  control_plane_endpoint = %q
  control_plane_token    = %q
}
`, f.URL, fake.Token, cp.URL, fake.CPWriteToken)
	tf := tenantTF + "\n" + marketTF

	var noop []plancheck.PlanCheck
	for _, m := range exportResourceAddr.FindAllStringSubmatch(tf, -1) {
		noop = append(noop, plancheck.ExpectResourceAction(m[1]+"."+m[2], plancheck.ResourceActionNoop))
	}
	if want := exportResourceCount(fx) + len(mfx.Listings) + len(mfx.SSHKeys); len(noop) != want {
		t.Fatalf("expected %d resources in the golden files, found %d", want, len(noop))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Import everything, change nothing. After the apply the framework
				// plans again and fails the step on any non-empty plan.
				Config: providerConfig + tf,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: noop,
				},
			},
			{
				// The same file once more, now from state: still nothing to do.
				Config: providerConfig + tf,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				// Nothing the API stores was written to: no create, update or delete.
				Check: func(_ *terraform.State) error {
					after := snapshotExportFixture(f, fx)
					if !reflect.DeepEqual(before, after) {
						return fmt.Errorf("the round trip changed stored objects:\nbefore %v\nafter  %v", before, after)
					}
					if f.Len("/api/ssh-keys") != len(fx.SSHKeys) || f.Len("/api/networks") != len(fx.Networks) ||
						f.Len("/api/security-groups") != len(fx.SecurityGroups) ||
						f.Len("/api/firewall/policies") != len(fx.FirewallPolicies) ||
						f.Len(blockstoreVolumesPath) != len(fx.Volumes) ||
						f.Len("/api/object-stores") != len(fx.ObjectStores) || lbs.lbCount() != len(fx.LoadBalancers) {
						return fmt.Errorf("the round trip created or deleted objects")
					}
					for _, st := range fx.ObjectStores {
						if f.Len(exportBucketsPath(st["id"].(string))) != len(st["buckets"].([]any)) {
							return fmt.Errorf("the round trip created or deleted buckets of %s", st["name"])
						}
					}
					for _, l := range fx.LoadBalancers {
						listeners, pools := lbs.childCounts(l["id"].(string))
						if listeners != len(l["listeners"].([]any)) || pools != len(l["backend_pools"].([]any)) {
							return fmt.Errorf("the round trip created or deleted listeners or pools of %s", l["name"])
						}
					}
					for id, was := range lbBefore {
						if now := lbs.rendered(id); !reflect.DeepEqual(was, now) {
							return fmt.Errorf("the round trip changed load balancer %s:\nbefore %v\nafter  %v", id, was, now)
						}
					}
					if now := lbs.listenerSecrets(); !reflect.DeepEqual(tlsBefore, now) {
						return fmt.Errorf("the round trip changed a listener's TLS material:\nbefore %v\nafter  %v", tlsBefore, now)
					}
					if n := lbs.writeCount(); n != 0 {
						return fmt.Errorf("the round trip sent %d writes to the load balancer API", n)
					}
					if after := snapshotMarketplace(cp); !reflect.DeepEqual(marketBefore, after) {
						return fmt.Errorf("the round trip changed listings or keys:\nbefore %v\nafter  %v", marketBefore, after)
					}
					if n := cp.WriteCount(); n != 0 {
						return fmt.Errorf("the round trip sent %d writes to the control plane: %v", n, cp.Calls)
					}
					return nil
				},
			},
			{
				// Teardown only. A rented listing cannot be destroyed (by
				// design): end its rental and refresh, so the test's own
				// destroy can remove everything.
				PreConfig: func() {
					for _, l := range mfx.Listings {
						if l["status"] == "rented" {
							cp.SetStatus(l["id"].(string), "active", "")
						}
					}
				},
				RefreshState: true,
			},
		},
		// resource.Test destroys what the config manages after the last step;
		// the compare runs before that, in the last step's check.
	})
}
