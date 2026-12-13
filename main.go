// terraform-provider-cloudops — Terraform provider for the Cloud-Ops tenant platform.
//
// Serves the provider over the Terraform plugin protocol (v6). The provider
// address must match what consumers put in required_providers; for this
// private provider that is cloud-ops.io/cloud-ops/cloudops.
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/provider"
)

// version is set by the linker at release time (-ldflags "-X main.version=v0.1.0").
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run with support for debuggers like delve")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "cloud-ops.io/cloud-ops/cloudops",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
