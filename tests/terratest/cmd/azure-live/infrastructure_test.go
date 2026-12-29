package main

import (
	"encoding/json"
	"testing"
)

func TestProvisionOutputs(t *testing.T) {
	values := map[string]map[string]any{}
	for _, name := range []string{"cluster", "registry", "controller_client_id", "byo_id", "byo_frontend", "managed_subnet", "gateway_waf_id", "vault_reader_client_id", "csi_reader_client_id"} {
		values[name] = map[string]any{"value": name + "-test"}
	}
	var l lab
	load := func() error {
		data, err := json.Marshal(values)
		if err != nil {
			t.Fatal(err)
		}
		return l.loadProvisionOutputs(data)
	}
	if err := load(); err != nil {
		t.Fatal(err)
	}
	for name, output := range values {
		if l.output[name] != output["value"] {
			t.Fatalf("wrong output for %s", name)
		}
	}

	l.opts.gitops = "enabled"
	const reader = "argocd_registry_reader_client_id"
	if err := load(); err == nil {
		t.Fatal("accepted GitOps without its registry reader")
	}
	values[reader] = map[string]any{"value": "reader"}
	if err := load(); err != nil || l.output[reader] != "reader" {
		t.Fatalf("GitOps reader was not loaded (%v)", err)
	}
	for _, invalid := range []any{nil, "", 1} {
		values["registry"]["value"] = invalid
		if err := load(); err == nil {
			t.Fatalf("accepted invalid registry value %v", invalid)
		}
	}
	if err := l.loadProvisionOutputs([]byte("{")); err == nil {
		t.Fatal("accepted invalid Terraform JSON")
	}
}
