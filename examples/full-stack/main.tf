# A representative Cloud-Ops stack: a bare-metal server with hardening
# primitives (security group + rule), a VM on top of it, ZFS-backed block
# storage attached to the host, and an alert rule watching disk usage.

terraform {
  required_providers {
    cloudops = {
      source  = "cloud-ops.io/cloud-ops/cloudops"
      version = ">= 0.1.0"
    }
  }
}

provider "cloudops" {} # CLOUDOPS_ENDPOINT + CLOUDOPS_API_TOKEN from the environment

variable "ops_public_key" {
  description = "OpenSSH public key line for the deploy key"
  type        = string
}

resource "cloudops_ssh_key" "ops" {
  key_name   = "ops-deploy"
  public_key = var.ops_public_key
}

resource "cloudops_server" "db01" {
  name       = "db01"
  ipv4       = "10.10.20.31"
  user       = "root"
  ssh_key_id = cloudops_ssh_key.ops.id
}

resource "cloudops_security_group" "db" {
  name  = "db-tier"
  notes = "PostgreSQL access from the app tier only"
}

resource "cloudops_security_group_rule" "postgres_in" {
  security_group_id = cloudops_security_group.db.id
  direction         = "inbound"
  protocol          = "tcp"
  port_range        = "5432"
  source            = "10.42.0.0/24"
  action            = "allow"
}

resource "cloudops_security_group_attachment" "db01" {
  security_group_id = cloudops_security_group.db.id
  server_id         = cloudops_server.db01.id
}

resource "cloudops_virtual_machine" "worker" {
  name           = "worker-1"
  user           = "ubuntu"
  host_server_id = cloudops_server.db01.id
  os_image       = "ubuntu-24.04"
  ssh_key_id     = cloudops_ssh_key.ops.id
  ipv4           = "10.10.20.41" # or network_id for an auto-allocated address
  vcpus          = 4
  ram_mb         = 8192
  disk_gb        = 80

  create_timeout_minutes = 30
}

resource "cloudops_storage_pool" "db01_zfs" {
  name      = "db01-zfs"
  server_id = cloudops_server.db01.id
  tier      = "standard"
  disks = [
    { device_path = "/dev/sdb" },
    { device_path = "/dev/sdc" },
  ]
}

resource "cloudops_block_volume" "pgdata" {
  name    = "pgdata"
  pool_id = cloudops_storage_pool.db01_zfs.id
  size_gb = 200
}

resource "cloudops_volume_attachment" "pgdata_db01" {
  volume_id = cloudops_block_volume.pgdata.id
  server_id = cloudops_server.db01.id
}

resource "cloudops_alert_rule" "db01_disk" {
  name       = "db01 disk usage"
  alert_type = "disk_usage"
  threshold  = 85
  server_id  = cloudops_server.db01.id
}
