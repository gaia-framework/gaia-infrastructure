package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDestroyPlanScope(t *testing.T) {
	m := newManifest("00000000-0000-0000-0000-000000000001", "q1234567890")
	root := "/subscriptions/" + m.Subscription + "/resourceGroups/"
	for _, tc := range []struct {
		id, action string
		allowed    bool
	}{
		{root + m.Group, "delete", true}, {root + m.Nodes + "/providers/Microsoft.Authorization/roleAssignments/example", "delete", true}, {strings.ToUpper(m.VaultID), "delete", true},
		{root + m.Group + "-other", "delete", false}, {strings.Replace(m.VaultID, m.Subscription, "wrong", 1), "delete", false}, {"", "delete", false}, {root + m.Group, "create", false},
	} {
		t.Run(tc.id+tc.action, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"resource_changes": []any{map[string]any{"address": "test.example", "mode": "managed", "change": map[string]any{"actions": []string{tc.action}, "before": map[string]string{"id": tc.id}}}}})
			if err != nil {
				t.Fatal(err)
			}
			if err := m.checkDestroyPlan(raw); (err == nil) != tc.allowed {
				t.Fatalf("allowed=%t, got %v", tc.allowed, err)
			}
		})
	}
}

func TestManifestOwnership(t *testing.T) {
	dir := t.TempDir()
	m := newManifest("00000000-0000-0000-0000-000000000001", "q1234567890")
	if err := writeJSON(filepath.Join(dir, "run.json"), m); err != nil {
		t.Fatal(err)
	}
	if actual, err := loadManifest(dir); err != nil || actual != m {
		t.Fatalf("manifest readback: %v", err)
	}
	m.VaultGroup = "shared"
	if err := writeJSON(filepath.Join(dir, "run.json"), m); err != nil {
		t.Fatal(err)
	}
	if _, err := loadManifest(dir); err == nil {
		t.Fatal("accepted a mismatched auxiliary group")
	}
}

func TestTerraformRehearsalEnvironment(t *testing.T) {
	l := lab{work: t.TempDir()}
	env := l.terraformEnv([]string{
		"TF_WORKSPACE=production", "TF_DATA_DIR=shared", "TF_CLI_ARGS=-lock=false",
		"TF_CLI_ARGS_init=-backend-config=production", "TF_CLI_ARGS_plan=-state=shared",
		"TF_VAR_names=custom", "ARM_TENANT_ID=tenant", "TF_PLUGIN_CACHE_DIR=cache",
	})
	want := []string{"ARM_TENANT_ID=tenant", "TF_PLUGIN_CACHE_DIR=cache", "TF_WORKSPACE=default", "TF_DATA_DIR=" + filepath.Join(l.stack(), ".terraform")}
	if !slices.Equal(env, want) {
		t.Fatalf("unexpected Terraform environment: %v", env)
	}
}
