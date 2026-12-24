# ── SSH keys (public halves only) ──

import {
  to = cloudops_ssh_key.qa_m7_deploy
  id = "4b1c0d2e-0000-4000-8000-000000000001"
}

resource "cloudops_ssh_key" "qa_m7_deploy" {
  key_name   = "qa-m7-deploy"
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPLACEHOLDERKEYDATAAAAAAAAAAAAAAAAAAAAAAAAA1 qa-m7"
}

import {
  to = cloudops_ssh_key.qa_m7_ops
  id = "4b1c0d2e-0000-4000-8000-000000000002"
}

resource "cloudops_ssh_key" "qa_m7_ops" {
  key_name   = "qa-m7-ops"
  public_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPLACEHOLDERKEYDATAAAAAAAAAAAAAAAAAAAAAAAAA2 qa-m7"
}

# ── Networks ──

import {
  to = cloudops_network.qa_web
  id = "5c2d1e3f-0000-4000-8000-000000000001"
}

resource "cloudops_network" "qa_web" {
  name         = "qa web"
  cidr         = "10.61.1.0/24"
  bridge_name  = "br0"
  network_type = "bridge"
  notes        = "Notes with \"quotes\", a $${template} and %%{directive} that must stay literal"
}

# Its parent is the environment's Nebula supernet, which the platform manages.
import {
  to = cloudops_network.qa_web_2
  id = "5c2d1e3f-0000-4000-8000-000000000003"
}

resource "cloudops_network" "qa_web_2" {
  name              = "qa-web"
  cidr              = "10.61.2.0/24"
  gateway           = "10.61.2.1"
  bridge_name       = "virbr0"
  network_type      = "bridge"
  parent_network_id = "5c2d1e3f-0000-4000-8000-000000000002"
}

# ── Security groups and their rules ──

# The environment's default security group.
import {
  to = cloudops_security_group.default
  id = "6d3e2f40-0000-4000-8000-000000000001"
}

resource "cloudops_security_group" "default" {
  name       = "default"
  group_type = "baremetal"
}

import {
  to = cloudops_security_group.qa_m7_web
  id = "6d3e2f40-0000-4000-8000-000000000002"
}

resource "cloudops_security_group" "qa_m7_web" {
  name       = "qa-m7-web"
  notes      = "Public web tier"
  group_type = "virtual"
}

import {
  to = cloudops_security_group_rule.qa_m7_web_inbound_0
  id = "6d3e2f40-0000-4000-8000-000000000002:7e4f3051-0000-4000-8000-000000000001"
}

resource "cloudops_security_group_rule" "qa_m7_web_inbound_0" {
  security_group_id = cloudops_security_group.qa_m7_web.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "443"
  source            = "0.0.0.0/0"
  destination       = "0.0.0.0/0"
  action            = "allow"
  position          = 0
  description       = "HTTPS"
}

import {
  to = cloudops_security_group_rule.qa_m7_web_inbound_1
  id = "6d3e2f40-0000-4000-8000-000000000002:7e4f3051-0000-4000-8000-000000000002"
}

resource "cloudops_security_group_rule" "qa_m7_web_inbound_1" {
  security_group_id = cloudops_security_group.qa_m7_web.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "22"
  source            = "10.61.0.0/16"
  destination       = "0.0.0.0/0"
  action            = "allow"
  position          = 1
}

import {
  to = cloudops_security_group_rule.qa_m7_web_inbound_2
  id = "6d3e2f40-0000-4000-8000-000000000002:7e4f3051-0000-4000-8000-000000000003"
}

resource "cloudops_security_group_rule" "qa_m7_web_inbound_2" {
  security_group_id = cloudops_security_group.qa_m7_web.id
  direction         = "inbound"
  protocol          = "any"
  source            = "0.0.0.0/0"
  destination       = "0.0.0.0/0"
  action            = "deny"
  position          = 2
}

# ── Host firewall policies and their rules ──

import {
  to = cloudops_firewall_policy.qa_m7_hosts
  id = "8f504162-0000-4000-8000-000000000001"
}

resource "cloudops_firewall_policy" "qa_m7_hosts" {
  name        = "qa-m7-hosts"
  description = "Host baseline"
}

import {
  to = cloudops_firewall_policy_rule.qa_m7_hosts_inbound_0
  id = "8f504162-0000-4000-8000-000000000001:9a615273-0000-4000-8000-000000000001"
}

resource "cloudops_firewall_policy_rule" "qa_m7_hosts_inbound_0" {
  policy_id   = cloudops_firewall_policy.qa_m7_hosts.id
  direction   = "inbound"
  protocol    = "tcp"
  port_range  = "22"
  source      = "10.61.0.0/16"
  destination = "0.0.0.0/0"
  action      = "allow"
  position    = 0
  description = "SSH from the mesh"
}

# ── Block volumes (their storage pools are referenced by id: pools are host configuration) ──

import {
  to = cloudops_block_volume.qa_m7_data
  id = "a1726384-0000-4000-8000-000000000001"
}

resource "cloudops_block_volume" "qa_m7_data" {
  name               = "qa-m7-data"
  pool_id            = "b2837495-0000-4000-8000-000000000001"
  size_gb            = 100
  description        = "Postgres data, a $${template} that must stay literal"
  encryption_enabled = true
  tags = {
    "env"       = "qa"
    "team name" = "m7"
  }
  iops_limit       = 3000
  throughput_limit = 200
}

import {
  to = cloudops_block_volume.qa_m7_scratch
  id = "a1726384-0000-4000-8000-000000000002"
}

resource "cloudops_block_volume" "qa_m7_scratch" {
  name               = "qa-m7-scratch"
  pool_id            = "b2837495-0000-4000-8000-000000000001"
  size_gb            = 20
  encryption_enabled = false
}

# ── Object stores and their buckets ──

# No node_configs or data_center: the provider does not read them back, and import
# does not need them. Add them only to create this store again. Its credentials stay
# on the platform.
import {
  to = cloudops_object_store.qa_m7_archive
  id = "c3948506-0000-4000-8000-000000000101"
}

resource "cloudops_object_store" "qa_m7_archive" {
  name               = "qa-m7-archive"
  tier               = "M"
  region             = "eu-central-1"
  capacity_alert_pct = 90
}

import {
  to = cloudops_object_bucket.qa_m7_cold
  id = "c3948506-0000-4000-8000-000000000101:cb011d84-0000-4000-8000-000000000001"
}

resource "cloudops_object_bucket" "qa_m7_cold" {
  object_store_id    = cloudops_object_store.qa_m7_archive.id
  name               = "qa-m7-cold"
  versioning_enabled = false
  encryption_enabled = false
  public_read        = false
  storage_class      = "cold"
}

# Its lifecycle rules predate the current rule format and cannot be written back as
# the same JSON, so they are not in this file and Terraform leaves them as they are.
import {
  to = cloudops_object_bucket.qa_m7_legacy
  id = "c3948506-0000-4000-8000-000000000101:cb011d84-0000-4000-8000-000000000002"
}

resource "cloudops_object_bucket" "qa_m7_legacy" {
  object_store_id    = cloudops_object_store.qa_m7_archive.id
  name               = "qa-m7-legacy"
  versioning_enabled = false
  encryption_enabled = true
  public_read        = false
  storage_class      = "standard"

  lifecycle {
    ignore_changes = [lifecycle_rules]
  }
}

# No node_configs or data_center: the provider does not read them back, and import
# does not need them. Add them only to create this store again. Its credentials stay
# on the platform.
import {
  to = cloudops_object_store.qa_m7_media
  id = "c3948506-0000-4000-8000-000000000102"
}

resource "cloudops_object_store" "qa_m7_media" {
  name               = "qa-m7-media"
  description        = "Media assets, a $${template} that must stay literal"
  tier               = "S"
  region             = "us-east-1"
  quota_bytes        = 1099511627776
  capacity_alert_pct = 85
}

import {
  to = cloudops_object_bucket.qa_m7_assets
  id = "c3948506-0000-4000-8000-000000000102:cb011d84-0000-4000-8000-000000000003"
}

resource "cloudops_object_bucket" "qa_m7_assets" {
  object_store_id    = cloudops_object_store.qa_m7_media.id
  name               = "qa-m7-assets"
  versioning_enabled = true
  encryption_enabled = true
  public_read        = true
  storage_class      = "standard"
  quota_bytes        = 10737418240
  tags = {
    "team" = "m7"
  }
  lifecycle_rules = jsonencode([
    { id = "expire-30d", expiration_days = 30 },
    { prefix = "tmp/$${x}/", expiration_days = 1 },
  ])
}

# ── Load balancers with their pools, targets, listeners and rules (servers referenced by id) ──

import {
  to = cloudops_load_balancer.qa_m7_internal
  id = "d4a59617-0000-4000-8000-000000000001"
}

resource "cloudops_load_balancer" "qa_m7_internal" {
  name       = "qa-m7-internal"
  server_id  = "e5b6a728-0000-4000-8000-000000000001"
  lb_type    = "internal"
  stats_port = 8404
}

import {
  to = cloudops_lb_backend_pool.qa_m7_internal_qa_m7_db
  id = "d4a59617-0000-4000-8000-000000000001:e7c8d940-0000-4000-8000-000000000001"
}

resource "cloudops_lb_backend_pool" "qa_m7_internal_qa_m7_db" {
  lb_id                            = cloudops_load_balancer.qa_m7_internal.id
  name                             = "qa-m7-db"
  algorithm                        = "roundrobin"
  health_check_enabled             = true
  health_check_type                = "tcp"
  health_check_interval            = 10
  health_check_timeout             = 5
  health_check_healthy_threshold   = 3
  health_check_unhealthy_threshold = 3
  health_check_expected_status     = "200"
  sticky_enabled                   = false
  connection_limit                 = 200
}

import {
  to = cloudops_lb_target.qa_m7_internal_qa_m7_db_5432
  id = "d4a59617-0000-4000-8000-000000000001:e7c8d940-0000-4000-8000-000000000001:f8d9ea51-0000-4000-8000-000000000001"
}

resource "cloudops_lb_target" "qa_m7_internal_qa_m7_db_5432" {
  lb_id      = cloudops_load_balancer.qa_m7_internal.id
  pool_id    = cloudops_lb_backend_pool.qa_m7_internal_qa_m7_db.id
  ip_address = "10.61.0.5"
  port       = 5432
  weight     = 100
  enabled    = true
}

import {
  to = cloudops_lb_listener.qa_m7_internal_pg
  id = "d4a59617-0000-4000-8000-000000000001:a9eafb62-0000-4000-8000-000000000001"
}

resource "cloudops_lb_listener" "qa_m7_internal_pg" {
  lb_id           = cloudops_load_balancer.qa_m7_internal.id
  name            = "pg"
  port            = 5432
  protocol        = "TCP"
  default_pool_id = cloudops_lb_backend_pool.qa_m7_internal_qa_m7_db.id
  max_connections = 500
}

import {
  to = cloudops_load_balancer.qa_m7_web
  id = "d4a59617-0000-4000-8000-000000000002"
}

resource "cloudops_load_balancer" "qa_m7_web" {
  name        = "qa-m7-web"
  description = "Public web tier"
  server_id   = "e5b6a728-0000-4000-8000-000000000001"
  lb_type     = "external"
  stats_port  = 9404
}

import {
  to = cloudops_lb_backend_pool.qa_m7_web_qa_m7_api
  id = "d4a59617-0000-4000-8000-000000000002:e7c8d940-0000-4000-8000-000000000002"
}

resource "cloudops_lb_backend_pool" "qa_m7_web_qa_m7_api" {
  lb_id                            = cloudops_load_balancer.qa_m7_web.id
  name                             = "qa-m7-api"
  algorithm                        = "leastconn"
  health_check_enabled             = true
  health_check_type                = "tcp"
  health_check_interval            = 10
  health_check_timeout             = 5
  health_check_healthy_threshold   = 3
  health_check_unhealthy_threshold = 3
  health_check_expected_status     = "200"
  sticky_enabled                   = false
}

import {
  to = cloudops_lb_target.qa_m7_web_qa_m7_api_9000
  id = "d4a59617-0000-4000-8000-000000000002:e7c8d940-0000-4000-8000-000000000002:f8d9ea51-0000-4000-8000-000000000002"
}

resource "cloudops_lb_target" "qa_m7_web_qa_m7_api_9000" {
  lb_id      = cloudops_load_balancer.qa_m7_web.id
  pool_id    = cloudops_lb_backend_pool.qa_m7_web_qa_m7_api.id
  ip_address = "10.0.0.21"
  port       = 9000
  weight     = 50
  enabled    = false
}

import {
  to = cloudops_lb_backend_pool.qa_m7_web_qa_m7_www
  id = "d4a59617-0000-4000-8000-000000000002:e7c8d940-0000-4000-8000-000000000003"
}

resource "cloudops_lb_backend_pool" "qa_m7_web_qa_m7_www" {
  lb_id                            = cloudops_load_balancer.qa_m7_web.id
  name                             = "qa-m7-www"
  algorithm                        = "roundrobin"
  health_check_enabled             = true
  health_check_type                = "http"
  health_check_path                = "/healthz"
  health_check_interval            = 15
  health_check_timeout             = 5
  health_check_healthy_threshold   = 3
  health_check_unhealthy_threshold = 3
  health_check_expected_status     = "200-299"
  sticky_enabled                   = true
  sticky_type                      = "cookie"
  sticky_cookie_name               = "SRVID"
  sticky_ttl                       = 3600
}

# Its address (10.0.0.11) is resolved from the server; the server is referenced by id.
import {
  to = cloudops_lb_target.qa_m7_web_qa_m7_www_8080
  id = "d4a59617-0000-4000-8000-000000000002:e7c8d940-0000-4000-8000-000000000003:f8d9ea51-0000-4000-8000-000000000003"
}

resource "cloudops_lb_target" "qa_m7_web_qa_m7_www_8080" {
  lb_id     = cloudops_load_balancer.qa_m7_web.id
  pool_id   = cloudops_lb_backend_pool.qa_m7_web_qa_m7_www.id
  server_id = "e5b6a728-0000-4000-8000-000000000002"
  port      = 8080
  weight    = 100
  enabled   = true
}

import {
  to = cloudops_lb_target.qa_m7_web_qa_m7_www_8080_2
  id = "d4a59617-0000-4000-8000-000000000002:e7c8d940-0000-4000-8000-000000000003:f8d9ea51-0000-4000-8000-000000000004"
}

resource "cloudops_lb_target" "qa_m7_web_qa_m7_www_8080_2" {
  lb_id      = cloudops_load_balancer.qa_m7_web.id
  pool_id    = cloudops_lb_backend_pool.qa_m7_web_qa_m7_www.id
  ip_address = "10.0.0.12"
  port       = 8080
  weight     = 150
  enabled    = true
}

import {
  to = cloudops_lb_listener.qa_m7_web_http
  id = "d4a59617-0000-4000-8000-000000000002:a9eafb62-0000-4000-8000-000000000002"
}

resource "cloudops_lb_listener" "qa_m7_web_http" {
  lb_id            = cloudops_load_balancer.qa_m7_web.id
  name             = "http"
  port             = 80
  protocol         = "HTTP"
  default_pool_id  = cloudops_lb_backend_pool.qa_m7_web_qa_m7_www.id
  rate_limit_rps   = 100
  rate_limit_burst = 200
}

import {
  to = cloudops_lb_rule.qa_m7_web_http_api
  id = "d4a59617-0000-4000-8000-000000000002:a9eafb62-0000-4000-8000-000000000002:baf00c73-0000-4000-8000-000000000001"
}

resource "cloudops_lb_rule" "qa_m7_web_http_api" {
  lb_id           = cloudops_load_balancer.qa_m7_web.id
  listener_id     = cloudops_lb_listener.qa_m7_web_http.id
  name            = "api"
  priority        = 10
  condition_type  = "path_prefix"
  condition_value = "/api/"
  target_pool_id  = cloudops_lb_backend_pool.qa_m7_web_qa_m7_api.id
}

import {
  to = cloudops_lb_rule.qa_m7_web_http_tenant_header
  id = "d4a59617-0000-4000-8000-000000000002:a9eafb62-0000-4000-8000-000000000002:baf00c73-0000-4000-8000-000000000002"
}

resource "cloudops_lb_rule" "qa_m7_web_http_tenant_header" {
  lb_id           = cloudops_load_balancer.qa_m7_web.id
  listener_id     = cloudops_lb_listener.qa_m7_web_http.id
  name            = "tenant-header"
  priority        = 20
  condition_type  = "header"
  condition_value = "X-Tpl: $${not-an-expression}"
  target_pool_id  = cloudops_lb_backend_pool.qa_m7_web_qa_m7_api.id
}

# Its certificate is referenced by id: certificates are not in this export.
import {
  to = cloudops_lb_listener.qa_m7_web_https
  id = "d4a59617-0000-4000-8000-000000000002:a9eafb62-0000-4000-8000-000000000003"
}

resource "cloudops_lb_listener" "qa_m7_web_https" {
  lb_id              = cloudops_load_balancer.qa_m7_web.id
  name               = "https"
  port               = 443
  protocol           = "HTTPS"
  ssl_certificate_id = "c0a1b2c3-0000-4000-8000-000000000001"
  default_pool_id    = cloudops_lb_backend_pool.qa_m7_web_qa_m7_www.id
  max_connections    = 5000
}

# It serves its own certificate and key (ssl_cert, ssl_key), which never leave the
# platform: an import does not need them. Add them, or an ssl_certificate_id, only
# to create this listener again.
import {
  to = cloudops_lb_listener.qa_m7_web_https_legacy
  id = "d4a59617-0000-4000-8000-000000000002:a9eafb62-0000-4000-8000-000000000004"
}

resource "cloudops_lb_listener" "qa_m7_web_https_legacy" {
  lb_id           = cloudops_load_balancer.qa_m7_web.id
  name            = "https-legacy"
  port            = 8443
  protocol        = "HTTPS"
  default_pool_id = cloudops_lb_backend_pool.qa_m7_web_qa_m7_api.id
}
