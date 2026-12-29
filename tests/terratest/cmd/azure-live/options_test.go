package main

import (
	"strings"
	"testing"
)

func TestProvisioningOptions(t *testing.T) {
	const subscription = "00000000-0000-0000-0000-000000000001"
	const address = "192.0.2.1"
	image := "fixture.azurecr.io/example@sha256:" + strings.Repeat("a", 64)
	for _, mode := range []string{"", "byo", "managed"} {
		o := options{ip: address, image: image, gitops: mode}
		if err := o.validateProvisioning(subscription); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []options{
		{ip: "::1", image: image},
		{ip: address, image: "fixture.azurecr.io/example:latest"},
		{ip: address, image: image, gatewayImage: "unpinned"},
		{ip: address, image: image, gitops: "other"},
	} {
		if invalid.validateProvisioning(subscription) == nil {
			t.Fatalf("accepted invalid provisioning options: %+v", invalid)
		}
	}
}
