terraform {
  required_providers {
    cloudops = {
      source  = "cloud-ops.io/cloud-ops/cloudops"
      version = ">= 0.1.0"
    }
  }
}

# Credentials come from the environment in real use:
#   CLOUDOPS_ENDPOINT  = https://<tenant>.cloud-ops.io
#   CLOUDOPS_API_TOKEN = cop_...   (IAM -> API tokens)
provider "cloudops" {}

variable "deploy_public_key" {
  description = "OpenSSH public key line, e.g. contents of ~/.ssh/id_ed25519.pub"
  type        = string
}

resource "cloudops_ssh_key" "deploy" {
  key_name   = "terraform-deploy"
  public_key = var.deploy_public_key
}
