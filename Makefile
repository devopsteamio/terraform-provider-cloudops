# terraform-provider-cloudops build/test targets.
# CI uses the golang image; locally you need Go >= 1.26 and (for acceptance
# tests) a terraform binary — point TF_ACC_TERRAFORM_PATH at it if not on PATH.

BINARY  = terraform-provider-cloudops
VERSION ?= dev

.PHONY: build test testacc lint fmt vet tidy install-dev

build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) .

test:
	go test ./... -count=1

# Acceptance tests run real terraform plan/apply against the in-memory fake
# API (internal/fake) — no live tenant is touched.
testacc:
	TF_ACC=1 go test ./internal/provider/ -count=1 -timeout 30m

fmt:
	gofmt -s -w .

vet:
	go vet ./...

tidy:
	go mod tidy

lint: vet
	@gofmt -s -l . | tee /dev/stderr | wc -l | grep -q '^0$$' || (echo "gofmt issues found"; exit 1)

# Build + install into the local Terraform plugin dir layout for manual testing
# together with the dev_overrides block from examples/dev.tfrc.
install-dev: build
	@echo "Use dev_overrides (examples/dev.tfrc) pointing at $(CURDIR)"
