// fakeapi runs the in-memory tenant API fake as a standalone process, for
// manually exercising the built provider binary through the real terraform
// CLI (dev_overrides). Not part of the shipped provider.
//
//	go run ./internal/fake/cmd/fakeapi
//
// prints the base URL + token, then serves until interrupted.
package main

import (
	"fmt"
	"os"
	"os/signal"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/fake"
)

func main() {
	s := fake.New()
	defer s.Close()

	// Enough surface for a smoke config: ssh keys, networks, secrets.
	s.Register(fake.Collection{
		Path: "/api/ssh-keys", ListEnvelope: "keys",
		OnCreate: func(item fake.Item) {
			item["fingerprint"] = "SHA256:fake"
			item["has_private_key"] = false
		},
	})
	s.Register(fake.Collection{Path: "/api/networks", ListEnvelope: "networks",
		OnCreate: func(item fake.Item) {
			if item["network_type"] == nil {
				item["network_type"] = "bridge"
			}
			item["status"] = "active"
			item["available_ips"] = 250
		},
	})
	s.Register(fake.Collection{Path: "/api/secrets", ListEnvelope: "secrets"})

	fmt.Printf("CLOUDOPS_ENDPOINT=%s\nCLOUDOPS_API_TOKEN=%s\n", s.URL, fake.Token)

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	<-ch
}
