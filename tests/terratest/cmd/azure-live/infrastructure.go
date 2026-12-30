package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const terraformNoInput = "-input=false"
const terraformDirectoryFlag = "-chdir="
const managedGatewayNamespace = "gaia-managed"
const byoGatewayNamespace = "gaia-byo"

func (l *lab) exists(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := l.accountCommand(ctx, &exists, "group", "exists", "-n", name)
	return exists, err
}

func (l *lab) owned(ctx context.Context, name string) (bool, error) {
	exists, err := l.exists(ctx, name)
	if err != nil || !exists {
		return exists, err
	}
	var tag string
	err = l.accountCommand(ctx, &tag, "group", "show", "-n", name, "--query", "tags.\"gaia-test\"")
	if err != nil {
		return false, err
	}
	if tag != l.Run {
		return false, fmt.Errorf("unexpected owner on %s", name)
	}
	return true, nil
}

func (l *lab) provision(ctx context.Context) error {
	if err := l.accountCommand(ctx, nil, "group", "create", "-n", l.VaultGroup, "-l", l.opts.region, "--tags", "gaia-test="+l.Run); err != nil {
		return err
	}
	if err := l.accountCommand(ctx, nil, "keyvault", "create", "-n", l.Vault, "-g", l.VaultGroup, "-l", l.opts.region, "--enable-rbac-authorization", "true", "--default-action", "Deny", "--bypass", "None", "--retention-days", "7", "--tags", "gaia-test="+l.Run); err != nil {
		return err
	}
	if err := l.allowVaultIP(ctx, l.opts.ip); err != nil {
		return err
	}
	if err := l.prepareVault(ctx); err != nil {
		return err
	}
	matchURI := map[string]any{
		"match_variables": map[string]string{"variable_name": "RequestUri"},
		"operator":        "Contains",
		"match_values":    []string{"/gaia-qualification-marker"},
	}
	blockMarker := map[string]any{
		"name": "AcceptanceMarker", "priority": 5, "rule_type": "MatchRule",
		"action": "Block", "match_conditions": []any{matchURI},
	}
	vaultReader := map[string]any{
		"vault_id": l.VaultID,
		"name":     "gaia-vault-reader",
		"service_accounts": map[string]any{
			"reader": map[string]string{"namespace": "gaia", "name": "gaia-eso-reader"},
		},
	}
	vars := map[string]any{
		"subscription_id":          l.Subscription,
		"suffix":                   l.Run,
		"region":                   l.opts.region,
		"operator_ip":              l.opts.ip,
		"gateway_modes":            []string{"byo", "managed"},
		"enable_secrets_store_csi": true,
		"tags":                     map[string]string{"gaia-test": l.Run},
		"names":                    map[string]string{"resource_group": l.Group, "nodes_rg": l.Nodes},
		"vault_reader":             vaultReader,
		"csi_reader": map[string]string{
			"name": "gaia-csi-reader", "secret_id": l.VaultID + "/secrets/gaia-runtime",
			"namespace": "gaia", "service_account": "gaia-csi-reader",
		},
		"gateway_waf": map[string]any{"name": "waf-" + l.Run, "custom_rules": []any{blockMarker}},
	}
	if l.opts.vmSize != "" {
		vars["vm_size"] = l.opts.vmSize
	}
	if l.opts.gatewayImage != "" {
		vars["network_policy"] = "calico"
	}
	if l.opts.gitops != "" {
		vars["argocd_registry_reader"] = map[string]string{"identity_name": "argocd-chart-reader"}
	}
	if err := writeJSON(filepath.Join(l.stack(), "test.auto.tfvars.json"), vars); err != nil {
		return err
	}
	for _, args := range [][]string{{"init", "-backend=false", terraformNoInput, "-lockfile=readonly"}, {"plan", terraformNoInput, "-out=create.plan"}, {"apply", terraformNoInput, "create.plan"}} {
		if err := l.tf(ctx, args...); err != nil {
			return err
		}
	}
	data, err := l.capture(ctx, "terraform", terraformDirectoryFlag+l.stack(), "output", "-json")
	if err != nil {
		return err
	}
	if err := l.loadProvisionOutputs(data); err != nil {
		return err
	}
	return l.accountCommand(ctx, nil, "aks", "get-credentials", "-g", l.Group, "-n", l.output["cluster"], "--file", l.file("kube"))
}

func (l *lab) loadProvisionOutputs(data []byte) error {
	var outputs map[string]struct{ Value json.RawMessage }
	if err := json.Unmarshal(data, &outputs); err != nil {
		return err
	}
	required := []string{"cluster", "registry", "controller_client_id", "byo_id", "byo_frontend", "managed_subnet", "gateway_waf_id", "vault_reader_client_id", "csi_reader_client_id"}
	if l.opts.gitops != "" {
		required = append(required, "argocd_registry_reader_client_id")
	}
	l.output = map[string]string{}
	for _, name := range required {
		var value string
		if err := json.Unmarshal(outputs[name].Value, &value); err != nil || value == "" {
			return fmt.Errorf("missing Terraform output %s", name)
		}
		l.output[name] = value
	}
	return nil
}

func (l *lab) allowVaultIP(ctx context.Context, ip string) error {
	return l.accountCommand(ctx, nil, "keyvault", "network-rule", "add", "-n", l.Vault, "--ip-address", ip+"/32")
}

func (l *lab) retireGateway(ctx context.Context) error {
	// Read only the API endpoint; a stale kubeconfig must not target another cluster.
	var clusters []struct{ Name, Fqdn string }
	if err := l.accountCommand(ctx, &clusters, "aks", "list", "-g", l.Group); err != nil {
		return err
	}
	var endpoint string
	for _, cluster := range clusters {
		if cluster.Name == "gaia-"+l.Run {
			endpoint = cluster.Fqdn
			break
		}
	}
	if len(clusters) == 0 {
		return nil
	}
	if endpoint == "" {
		return errors.New("could not identify the rehearsal AKS endpoint")
	}
	server, err := l.capture(ctx, "kubectl", "config", "view", "--minify", "-o", "jsonpath={.clusters[0].cluster.server}")
	if err != nil {
		return err
	}
	address, err := url.Parse(string(server))
	if err != nil || address.Scheme != "https" || !strings.EqualFold(address.Hostname(), endpoint) {
		return errors.New("kubeconfig does not match the rehearsal AKS endpoint")
	}
	raw, err := l.capture(ctx, "kubectl", "api-resources", "-o", "name")
	if err != nil {
		return err
	}
	kinds := strings.Fields(string(raw))
	for _, r := range []struct {
		kind  string
		names []string
	}{
		{"webapplicationfirewallpolicy.alb.networking.azure.io", []string{byoGatewayNamespace, managedGatewayNamespace}},
		{"httproutes.gateway.networking.k8s.io", []string{byoGatewayNamespace, managedGatewayNamespace}},
		{"gateways.gateway.networking.k8s.io", []string{byoGatewayNamespace, managedGatewayNamespace}},
		{"applicationloadbalancer.alb.networking.azure.io", []string{managedGatewayNamespace}},
	} {
		if slices.Contains(kinds, r.kind) {
			args := append([]string{"-n", "gaia", "delete", r.kind}, r.names...)
			if err := l.k(ctx, append(args, "--ignore-not-found", "--timeout=15m")...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *lab) finish(ctx context.Context) error {
	if err := l.cleanup(ctx); err != nil {
		return fmt.Errorf("keep %s and retry --cleanup: %w", l.work, err)
	}
	dir, err := cleanupDir(l.work)
	if err != nil {
		return err
	}
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	fmt.Println("Verified empty test groups and removed the private rehearsal directory.")
	return nil
}

func (l *lab) cleanup(ctx context.Context) error {
	mainExists, err := l.owned(ctx, l.Group)
	if err != nil {
		return err
	}
	vaultExists, err := l.owned(ctx, l.VaultGroup)
	if err != nil {
		return err
	}
	if err = l.ensureRetired(ctx, mainExists); err != nil {
		return err
	}
	if err = l.destroyStack(ctx); err != nil {
		return err
	}
	if err = l.deleteResidualGroups(ctx, vaultExists); err != nil {
		return err
	}
	return l.verifyGroupsGone(ctx)
}

func (l *lab) ensureRetired(ctx context.Context, mainExists bool) error {
	marker := l.file("gateways-retired")
	if _, err := os.Stat(marker); err == nil {
		if data, e := os.ReadFile(marker); e != nil || string(data) != l.Run {
			return errors.New("invalid gateway retirement checkpoint")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if mainExists {
		if err := l.retireAndWait(ctx); err != nil {
			return err
		}
	}
	// Once the controller has retired its gateway, Terraform can destroy AKS.
	// A resumed cleanup no longer needs a Kubernetes API that may already be gone.
	return os.WriteFile(marker, []byte(l.Run), 0600)
}

func (l *lab) retireAndWait(ctx context.Context) error {
	if _, err := os.Stat(l.file("kube")); err == nil {
		if err := l.retireGateway(ctx); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	exists, err := l.exists(ctx, l.Nodes)
	if err != nil || !exists {
		return err
	}
	return l.until(ctx, "controller-owned Azure gateway retirement", 18*time.Minute, func() (bool, error) {
		var ids []string
		err := l.accountCommand(ctx, &ids, "resource", "list", "-g", l.Nodes, "--resource-type", "Microsoft.ServiceNetworking/trafficControllers", "--query", "[].id")
		return len(ids) == 0, err
	})
}

func (l *lab) destroyStack(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(l.stack(), "terraform.tfstate")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := l.tf(ctx, "plan", "-destroy", terraformNoInput, "-out=destroy.plan"); err != nil {
		return err
	}
	plan, err := l.capture(ctx, "terraform", terraformDirectoryFlag+l.stack(), "show", "-json", "destroy.plan")
	if err != nil {
		return err
	}
	if err = l.checkDestroyPlan(plan); err != nil {
		return err
	}
	if err = l.tf(ctx, "apply", terraformNoInput, "destroy.plan"); err != nil {
		return err
	}
	state, err := l.capture(ctx, "terraform", terraformDirectoryFlag+l.stack(), "state", "list")
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(state))) != 0 {
		return errors.New("Terraform still has resources in state")
	}
	return nil
}

func (l *lab) deleteResidualGroups(ctx context.Context, vaultExists bool) error {
	// A process can stop after Azure creates the tagged group and before Terraform records it.
	if err := l.deleteOwnedGroup(ctx, l.Group); err != nil {
		return err
	}
	if vaultExists {
		return l.deleteOwnedGroup(ctx, l.VaultGroup)
	}
	return nil
}

func (l *lab) deleteOwnedGroup(ctx context.Context, name string) error {
	// Gateway retirement and Terraform destruction can outlast the initial ownership check.
	owned, err := l.owned(ctx, name)
	if err != nil || !owned {
		return err
	}
	return l.accountCommand(ctx, nil, "group", "delete", "-n", name, "--yes")
}

func (l *lab) verifyGroupsGone(ctx context.Context) error {
	for _, name := range []string{l.Group, l.Nodes, l.VaultGroup} {
		if exists, e := l.exists(ctx, name); e != nil {
			return e
		} else if exists {
			return fmt.Errorf("resource group remains: %s", name)
		}
	}
	return nil
}
