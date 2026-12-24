# terraform-provider-cloudops

Terraform provider for the Cloud-Ops tenant platform — manage servers, VMs, networking,
security groups, firewalls, load balancers, block/object storage, managed databases,
Kubernetes clusters, IAM, monitoring, TLS, and DNS declaratively.

- **User docs**: [docs/](docs/) (Terraform Registry format: [index](docs/index.md), resources/, data-sources/)
- **License**: [MPL-2.0](LICENSE)

## Quick start

Install it once (verifies the release checksum, then drops it in Terraform's filesystem
mirror — no `dev_overrides`):

```sh
export CLOUDOPS_TF_TOKEN=<gitlab pat with read_api>
./scripts/install.sh            # or scripts/install.ps1 on Windows
```

```hcl
terraform {
  required_providers {
    cloudops = {
      source  = "cloud-ops.io/cloud-ops/cloudops"
      version = "~> 0.1"
    }
  }
}

provider "cloudops" {
  # Or set CLOUDOPS_ENDPOINT / CLOUDOPS_API_TOKEN
  endpoint = "https://acme.cloud-ops.io"
  token    = var.cloudops_token # cop_..., create under IAM -> API tokens
}
```

Marketplace listings (`cloudops_marketplace_listing`, `cloudops_marketplace_ssh_key`,
`data.cloudops_marketplace_listings`) live on the control plane and use an **org API token**
(`cpt_…`, `control_plane_token` / `CLOUDOPS_CP_TOKEN`) instead; a listings-only configuration
needs no tenant `endpoint`/`token`. See [docs/index.md](docs/index.md#marketplace-listings-org-api-token)
and [examples/marketplace-listing](examples/marketplace-listing/main.tf).

Create an API token: tenant console → IAM → API tokens, or
`POST /api/iam/api-tokens` with your session. The token is shown once; it inherits at most
your org role and can be scoped lower (e.g. a `member` token for CI). Treat it like a
password — revoke via `DELETE /api/iam/api-tokens/{id}`.

## Development

Requirements: Go ≥ 1.26; a `terraform` binary for acceptance tests.

```sh
cd terraform-provider
make build      # build the provider binary
make test       # unit tests
make testacc    # acceptance tests: real terraform apply against internal/fake
```

Acceptance tests never touch a live tenant — they run against the in-memory API fake
(`internal/fake`), which enforces bearer auth and the FastAPI response envelopes. The
marketplace resources run against its control-plane twin (`fake.NewControlPlane`), which
enforces `Bearer cpt_` auth with scopes, the `{error, code}` envelope and the listing state
rules. If
`terraform` is not on PATH, point `TF_ACC_TERRAFORM_PATH` at a binary.

To run an unreleased build against a real tenant, use a
[dev override](examples/dev.tfrc): `TF_CLI_CONFIG_FILE=examples/dev.tfrc terraform plan`.

### Adding a resource

`cloudops_ssh_key` (client: `internal/client/ssh_keys.go`, resource:
`internal/provider/ssh_key_resource.go`) is the reference implementation. Resources
self-register via `init()` — no shared files to touch.

Every resource and data source needs a page under `docs/` with Registry frontmatter
(`page_title`, `subcategory` from `.docs-subcategories`, `description`); CI runs
`tfplugindocs validate` and fails on a missing page or bad frontmatter.

## Releases

The provider is developed in the CloudOps platform repository. Each release there publishes
this directory to the public `terraform-provider-cloudops` repository and pushes a `v<semver>`
tag, and the GitHub Actions workflow in `.github/workflows/release.yml` builds, checksums and
GPG-signs the release with goreleaser (`.goreleaser.yml`) in the layout the Terraform Registry
ingests (plugin protocol 6.0, `terraform-registry-manifest.json`).
