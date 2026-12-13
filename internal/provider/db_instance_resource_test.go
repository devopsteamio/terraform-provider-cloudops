package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

const dbTestHostID = "aaaaaaaa-0000-0000-0000-000000000001"

// dbTransitional mirrors the backend's TRANSITIONAL set
// (backend/app/modules/database/service/_common.py:47) — the statuses in which
// _guard_stable refuses a modify (instances.py:141 -> _common.py:50-61).
var dbTransitional = map[string]bool{
	"creating":   true,
	"modifying":  true,
	"rebooting":  true,
	"deleting":   true,
	"backing-up": true,
}

// dbTakeKey mirrors the API's handling of an outside S3 bucket's key:
// write-only — recorded for the test in *keys, never stored on the item — and
// `backup_credentials_set` true while the target is an outside bucket.
func dbTakeKey(item fake.Item, keys *[]map[string]any) {
	bt, _ := item["backup_target"].(map[string]any)
	if bt == nil {
		return
	}
	cp := map[string]any{}
	for k, v := range bt {
		cp[k] = v
	}
	external := cp["kind"] == "s3" && cp["object_store_id"] == nil && cp["endpoint_url"] != nil
	if c, ok := cp["credentials"].(map[string]any); ok {
		if keys != nil {
			*keys = append(*keys, c)
		}
		delete(cp, "credentials")
		item["backup_credentials_set"] = external
	} else if !external {
		item["backup_credentials_set"] = false
	}
	item["backup_target"] = cp
}

// registerDBInstances teaches the fake the /api/databases contract: computed
// fields on create, the creating->available flip on first read (the async
// provisioning task), and the PATCH-side derived-field rewrites.
func registerDBInstances(s *fake.Server, keys ...*[]map[string]any) {
	var keyLog *[]map[string]any
	if len(keys) > 0 {
		keyLog = keys[0]
	}
	classes := map[string][2]float64{
		"db.small":  {2, 4096},
		"db.medium": {4, 8192},
		"db.large":  {8, 16384},
		"db.xlarge": {16, 32768},
	}
	engines := map[string]struct {
		version  string
		port     float64
		category string
	}{
		"postgresql": {"16", 5432, "relational"},
		"mysql":      {"8.0", 3306, "relational"},
		"mariadb":    {"11.4", 3306, "relational"},
		"redis":      {"7.2", 6379, "nosql"},
	}

	s.Register(fake.Collection{
		Path:         "/api/databases",
		ListEnvelope: "instances",
		PreUpdate: func(current fake.Item, _ fake.Item) error {
			// Real backend: modify_instance calls _guard_stable, which 400s a
			// PATCH while the instance is mid-transition (creating/rebooting/...).
			// The provider must therefore wait for `available` before issuing the
			// post-create preferred_backup_window/parameter_group PATCH.
			if st, _ := current["status"].(string); dbTransitional[st] {
				return fmt.Errorf("Cannot modify: the instance is '%s'. Wait for it to settle.", st)
			}
			return nil
		},
		OnCreate: func(item fake.Item) {
			eng, _ := item["engine"].(string)
			spec := engines[eng]
			if v, ok := item["engine_version"].(string); !ok || v == "" {
				item["engine_version"] = spec.version
			}
			item["category"] = spec.category
			item["status"] = "creating"
			item["status_message"] = "Provisioning"

			cl, _ := item["instance_class"].(string)
			item["vcpus"] = classes[cl][0]
			item["ram_mb"] = classes[cl][1]

			storage, _ := item["storage"].(map[string]any)
			item["allocated_storage_gb"] = storage["size_gb"]
			st, _ := storage["storage_type"].(string)
			if st == "" {
				st = "ssd"
			}
			item["storage_type"] = st

			bt, _ := item["backup_target"].(map[string]any)
			if bt == nil {
				bt = map[string]any{"kind": "none", "retention_days": float64(7)}
				item["backup_target"] = bt
			}
			rd, ok := bt["retention_days"].(float64)
			if !ok {
				rd = 7
			}
			item["backup_retention_days"] = rd

			if _, ok := item["host_server_id"]; !ok {
				item["host_server_id"] = dbTestHostID // auto-placement
			}
			item["host_server_name"] = "fake-host-1"
			if _, ok := item["standby_host_server_id"]; !ok {
				item["standby_host_server_id"] = nil
			}
			item["standby_host_server_name"] = nil
			item["endpoint_host"] = nil
			item["port"] = spec.port
			if _, ok := item["publicly_accessible"]; !ok {
				item["publicly_accessible"] = false
			}
			if _, ok := item["multi_az"]; !ok {
				item["multi_az"] = false
			}
			if _, ok := item["security_group_ids"]; !ok {
				item["security_group_ids"] = []any{}
			}
			item["replica_count"] = float64(0)
			item["source_instance_id"] = nil

			dbCount := float64(0)
			if v, ok := item["initial_database"].(string); ok && v != "" && eng != "redis" {
				dbCount = 1
			}
			item["databases_count"] = dbCount

			if v, ok := item["preferred_maintenance_window"].(string); !ok || v == "" {
				item["preferred_maintenance_window"] = "sun:05:00-sun:06:00"
			}
			item["preferred_backup_window"] = "03:00-04:00"
			if _, ok := item["auto_minor_version_upgrade"]; !ok {
				item["auto_minor_version_upgrade"] = true
			}
			item["parameter_group"] = "default." + eng + item["engine_version"].(string)

			// Write-only inputs the real API never echoes back.
			delete(item, "master_password")
			delete(item, "initial_database")
			item["backup_credentials_set"] = false
			dbTakeKey(item, keyLog)
		},
		OnRead: func(item fake.Item) {
			// The durable db_provision task: first poll flips to available.
			if item["status"] == "creating" {
				item["status"] = "available"
				item["status_message"] = nil
				name, _ := item["name"].(string)
				item["endpoint_host"] = name + ".db.test-tenant.cloud-ops.internal"
			}
		},
		OnUpdate: func(item fake.Item) {
			dbTakeKey(item, keyLog)
			// Server-side derived rewrites on PATCH (service.modify_instance).
			if cl, ok := item["instance_class"].(string); ok {
				item["vcpus"] = classes[cl][0]
				item["ram_mb"] = classes[cl][1]
			}
			if v, ok := item["allocated_storage_gb"].(float64); ok {
				if old, ok := item["storage"].(map[string]any); ok {
					st := map[string]any{}
					for k, val := range old {
						st[k] = val
					}
					st["size_gb"] = v
					item["storage"] = st
				}
			}
			if v, ok := item["backup_retention_days"].(float64); ok {
				if old, ok := item["backup_target"].(map[string]any); ok {
					bt := map[string]any{}
					for k, val := range old {
						bt[k] = val
					}
					bt["retention_days"] = v
					item["backup_target"] = bt
				}
			}
		},
	})
}

// dbSeedInstance builds a full DbInstanceResponse-shaped item for Seed.
func dbSeedInstance(id, name, engine, version, category string, port int) fake.Item {
	return fake.Item{
		"id":                           id,
		"name":                         name,
		"engine":                       engine,
		"engine_version":               version,
		"category":                     category,
		"status":                       "available",
		"status_message":               nil,
		"instance_class":               "db.small",
		"vcpus":                        2,
		"ram_mb":                       4096,
		"allocated_storage_gb":         20,
		"storage_type":                 "ssd",
		"storage":                      map[string]any{"preset": "standard", "backend": "local", "size_gb": 20, "storage_type": "ssd"},
		"backup_target":                map[string]any{"kind": "none", "retention_days": 7},
		"host_server_id":               dbTestHostID,
		"host_server_name":             "fake-host-1",
		"standby_host_server_id":       nil,
		"standby_host_server_name":     nil,
		"endpoint_host":                name + ".db.test-tenant.cloud-ops.internal",
		"port":                         port,
		"publicly_accessible":          false,
		"network_id":                   nil,
		"security_group_ids":           []any{},
		"multi_az":                     false,
		"replica_count":                0,
		"source_instance_id":           nil,
		"master_username":              "dbadmin",
		"backup_retention_days":        7,
		"preferred_backup_window":      "03:00-04:00",
		"preferred_maintenance_window": "sun:05:00-sun:06:00",
		"auto_minor_version_upgrade":   true,
		"parameter_group":              "default." + engine + version,
		"databases_count":              0,
		"created_at":                   "2026-01-01T00:00:00Z",
		"updated_at":                   "2026-01-01T00:00:00Z",
	}
}

func TestAccDBInstanceResource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)

	createConfig := srv.ProviderConfig() + `
resource "cloudops_db_instance" "test" {
  name           = "tf-acc-db"
  engine         = "postgresql"
  instance_class = "db.small"
  storage = {
    size_gb = 20
  }
  master_username  = "dbadmin"
  master_password  = "supersecret123"
  initial_database = "appdb"
}
`

	updateConfig := func(password string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_db_instance" "test" {
  name           = "tf-acc-db"
  engine         = "postgresql"
  instance_class = "db.medium"
  storage = {
    size_gb = 40
  }
  backup_target = {
    retention_days = 14
  }
  master_username  = "dbadmin"
  master_password  = %q
  initial_database = "appdb"

  preferred_backup_window      = "04:00-05:00"
  preferred_maintenance_window = "mon:02:00-mon:03:00"
  auto_minor_version_upgrade   = false
  parameter_group              = "custom-params"
}
`, password)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{ // Create: async wait to available + computed fields.
				Config: createConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudops_db_instance.test", "id"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "status", "available"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "engine_version", "16"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "category", "relational"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "vcpus", "2"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "ram_mb", "4096"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "port", "5432"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "allocated_storage_gb", "20"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "storage.preset", "standard"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "storage.backend", "local"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "storage.storage_type", "ssd"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "backup_target.kind", "none"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "backup_target.retention_days", "7"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "backup_retention_days", "7"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "parameter_group", "default.postgresql16"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "endpoint_host", "tf-acc-db.db.test-tenant.cloud-ops.internal"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "preferred_backup_window", "03:00-04:00"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "preferred_maintenance_window", "sun:05:00-sun:06:00"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "auto_minor_version_upgrade", "true"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "publicly_accessible", "false"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "multi_az", "false"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "databases_count", "1"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "host_server_id", dbTestHostID),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "master_username", "dbadmin"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "tenant_id", "test-tenant"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "security_group_ids.#", "0"),
				),
			},
			{ // Import round-trip. Write-only fields can't come back from the API.
				ResourceName:      "cloudops_db_instance.test",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"master_password",
					"initial_database",
					"create_timeout_minutes",
				},
			},
			{ // In-place update of every PATCHable knob — must NOT replace.
				Config: updateConfig("supersecret123"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_db_instance.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "instance_class", "db.medium"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "vcpus", "4"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "ram_mb", "8192"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "storage.size_gb", "40"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "allocated_storage_gb", "40"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "backup_target.retention_days", "14"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "backup_retention_days", "14"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "preferred_backup_window", "04:00-05:00"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "preferred_maintenance_window", "mon:02:00-mon:03:00"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "auto_minor_version_upgrade", "false"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "parameter_group", "custom-params"),
				),
			},
			{ // master_password is create-only: changing it must force replacement.
				Config: updateConfig("differentsecret456"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudops_db_instance.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "status", "available"),
					resource.TestCheckResourceAttr("cloudops_db_instance.test", "instance_class", "db.medium"),
				),
			},
		},
	})

	if n := srv.Len("/api/databases"); n != 0 {
		t.Fatalf("expected destroy to remove all database instances, %d left", n)
	}
}

// TestAccDBInstanceCreateModifyOnlyFields sets preferred_backup_window and
// parameter_group AT CREATE. Both are modify-only server-side, so the provider
// must wait for `available` and then apply them with a follow-up PATCH — the
// fake's PreUpdate guard 400s any PATCH issued while the instance is still
// `creating`, so this proves the wait-then-PATCH ordering, not just that the
// values round-trip.
func TestAccDBInstanceCreateModifyOnlyFields(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)

	config := srv.ProviderConfig() + `
resource "cloudops_db_instance" "modonly" {
  name           = "tf-acc-db-modonly"
  engine         = "postgresql"
  instance_class = "db.small"
  storage = {
    size_gb = 20
  }
  master_username = "dbadmin"
  master_password = "supersecret123"

  # Both modify-only: the create must PATCH them in AFTER provisioning settles.
  preferred_backup_window = "07:00-08:00"
  parameter_group         = "custom-create-params"
}
`

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.modonly", "status", "available"),
					// Custom (non-default) values can only be present if the
					// follow-up PATCH ran — the fake seeds the server defaults
					// ("03:00-04:00" / "default.postgresql16") on create.
					resource.TestCheckResourceAttr("cloudops_db_instance.modonly", "preferred_backup_window", "07:00-08:00"),
					resource.TestCheckResourceAttr("cloudops_db_instance.modonly", "parameter_group", "custom-create-params"),
					// updated_at advances only on PATCH in the fake, so this
					// witnesses that a PATCH actually reached the backend.
					resource.TestCheckResourceAttr("cloudops_db_instance.modonly", "updated_at", "2026-01-02T00:00:00Z"),
				),
			},
		},
	})

	if n := srv.Len("/api/databases"); n != 0 {
		t.Fatalf("expected destroy to remove all database instances, %d left", n)
	}
}

func TestAccDBInstancesDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)
	srv.Seed("/api/databases", dbSeedInstance(
		"11111111-1111-1111-1111-111111111111", "seed-pg", "postgresql", "16", "relational", 5432))
	srv.Seed("/api/databases", dbSeedInstance(
		"22222222-2222-2222-2222-222222222222", "seed-redis", "redis", "7.2", "nosql", 6379))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_db_instances" "all" {}

data "cloudops_db_instances" "nosql" {
  category = "nosql"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_db_instances.all", "instances.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("data.cloudops_db_instances.all", "instances.*", map[string]string{
						"name":   "seed-pg",
						"engine": "postgresql",
						"port":   "5432",
					}),
					resource.TestCheckResourceAttr("data.cloudops_db_instances.nosql", "instances.#", "1"),
					resource.TestCheckResourceAttr("data.cloudops_db_instances.nosql", "instances.0.name", "seed-redis"),
					resource.TestCheckResourceAttr("data.cloudops_db_instances.nosql", "instances.0.category", "nosql"),
				),
			},
		},
	})
}

func TestAccDBInstanceDataSource(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)
	srv.Seed("/api/databases", dbSeedInstance(
		"11111111-1111-1111-1111-111111111111", "seed-pg", "postgresql", "16", "relational", 5432))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: srv.ProviderConfig() + `
data "cloudops_db_instance" "byname" {
  name = "seed-pg"
}

data "cloudops_db_instance" "byid" {
  id = "11111111-1111-1111-1111-111111111111"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byname", "id", "11111111-1111-1111-1111-111111111111"),
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byname", "engine", "postgresql"),
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byname", "port", "5432"),
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byname", "endpoint_host", "seed-pg.db.test-tenant.cloud-ops.internal"),
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byid", "name", "seed-pg"),
					resource.TestCheckResourceAttr("data.cloudops_db_instance.byid", "master_username", "dbadmin"),
				),
			},
		},
	})
}

// TestAccDBInstanceBackupTargetInPlace: backups are real now, so
// pointing them somewhere else must NOT destroy and recreate the database —
// which is what RequiresReplace on backup_target used to plan.
func TestAccDBInstanceBackupTargetInPlace(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)

	config := func(target string) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_db_instance" "bk" {
  name           = "tf-acc-db-bk"
  engine         = "postgresql"
  instance_class = "db.small"
  storage = {
    size_gb = 20
  }
  %s
  master_username = "dbadmin"
  master_password = "supersecret123"
}
`, target)
	}

	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("cloudops_db_instance.bk", plancheck.ResourceActionUpdate),
	}}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("")},
			{
				Config:           config(`backup_target = { kind = "local", local_path = "/srv/backups" }`),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.bk", "backup_target.kind", "local"),
					resource.TestCheckResourceAttr("cloudops_db_instance.bk", "backup_target.local_path", "/srv/backups"),
				),
			},
			{
				Config: config(`backup_target = {
    kind            = "s3"
    object_store_id = "bbbbbbbb-0000-0000-0000-000000000002"
    retention_days  = 14
  }`),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.bk", "backup_target.kind", "s3"),
					resource.TestCheckResourceAttr("cloudops_db_instance.bk", "backup_target.object_store_id", "bbbbbbbb-0000-0000-0000-000000000002"),
					resource.TestCheckNoResourceAttr("cloudops_db_instance.bk", "backup_target.local_path"),
					resource.TestCheckResourceAttr("cloudops_db_instance.bk", "backup_target.retention_days", "14"),
				),
			},
		},
	})
}

// TestAccDBInstanceOutsideBucketKey: the key to your own S3 bucket is
// write-only — sent on create and when its version changes, never in the plan
// or the state, and never re-sent when nothing changed.
func TestAccDBInstanceOutsideBucketKey(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	var keys []map[string]any
	registerDBInstances(srv, &keys)

	const secret1, secret2 = "tf-acc-secret-ONE-0123456789", "tf-acc-secret-TWO-0123456789"
	config := func(secret string, version int) string {
		return srv.ProviderConfig() + fmt.Sprintf(`
resource "cloudops_db_instance" "ext" {
  name           = "tf-acc-db-ext"
  engine         = "postgresql"
  instance_class = "db.small"
  storage = {
    size_gb = 20
  }
  backup_target = {
    kind         = "s3"
    endpoint_url = "https://s3.eu-west-1.amazonaws.com"
    bucket       = "acme-db-backups"
    region       = "eu-west-1"
  }
  backup_access_key_id_wo       = "AKIATFACC000000001"
  backup_secret_access_key_wo   = %q
  backup_credentials_wo_version = %d
  master_username = "dbadmin"
  master_password = "supersecret123"
}
`, secret, version)
	}
	noSecretInState := func(s *terraform.State) error {
		for _, rs := range s.RootModule().Resources {
			for k, v := range rs.Primary.Attributes {
				if strings.Contains(v, "tf-acc-secret") || strings.Contains(v, "AKIATFACC") {
					return fmt.Errorf("the write-only key is in the state under %q", k)
				}
			}
		}
		return nil
	}
	sent := func(n int, secret string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if len(keys) != n {
				return fmt.Errorf("the API got the key %d times, want %d", len(keys), n)
			}
			if got := keys[n-1]["secret_access_key"]; got != secret {
				return fmt.Errorf("the API got the wrong secret")
			}
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(secret1, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("cloudops_db_instance.ext", "backup_target.endpoint_url", "https://s3.eu-west-1.amazonaws.com"),
					resource.TestCheckResourceAttr("cloudops_db_instance.ext", "backup_target.region", "eu-west-1"),
					resource.TestCheckResourceAttr("cloudops_db_instance.ext", "backup_target.path_style", "false"),
					resource.TestCheckResourceAttr("cloudops_db_instance.ext", "backup_credentials_set", "true"),
					resource.TestCheckNoResourceAttr("cloudops_db_instance.ext", "backup_access_key_id_wo"),
					resource.TestCheckNoResourceAttr("cloudops_db_instance.ext", "backup_secret_access_key_wo"),
					noSecretInState, sent(1, secret1),
				),
			},
			// Nothing changed: no diff, and the key is not sent again.
			{
				Config:           config(secret1, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            sent(1, secret1),
			},
			// A new version sends the new key in place (rotation).
			{
				Config: config(secret2, 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("cloudops_db_instance.ext", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(noSecretInState, sent(2, secret2)),
			},
		},
	})
}

func TestAccDBInstanceOutsideBucketKeyNeedsAnOutsideBucket(t *testing.T) {
	srv := fake.New()
	defer srv.Close()
	registerDBInstances(srv)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: srv.ProviderConfig() + `
resource "cloudops_db_instance" "bad" {
  name            = "tf-acc-db-badkey"
  engine          = "postgresql"
  instance_class  = "db.small"
  storage         = { size_gb = 20 }
  backup_target   = { kind = "local" }
  backup_access_key_id_wo     = "AKIATFACC000000002"
  backup_secret_access_key_wo = "tf-acc-secret-THREE-012345"
  master_username = "dbadmin"
  master_password = "supersecret123"
}
`,
			ExpectError: regexp.MustCompile(`S3 key without an outside bucket`),
		}},
	})
}
