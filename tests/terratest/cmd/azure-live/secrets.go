package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"time"
)

const queryFlag = "--query"
const externalSecretsRelease = "external-secrets"

func (l *lab) prepareVault(ctx context.Context) error {
	var acct struct {
		User struct{ Name, Type string }
	}
	if err := l.accountCommand(ctx, &acct, "account", "show"); err != nil {
		return err
	}
	kind := "User"
	ad := []string{"ad", "signed-in-user", "show"}
	if strings.EqualFold(acct.User.Type, "serviceprincipal") {
		kind = "ServicePrincipal"
		ad = []string{"ad", "sp", "show", "--id", acct.User.Name}
	}
	id := l.opts.operator
	if id == "" {
		if err := l.az(ctx, &id, append(ad, queryFlag, "id")...); err != nil {
			return fmt.Errorf("operator lookup (or supply --operator-object-id): %w", err)
		}
	}
	if err := l.accountCommand(ctx, nil, "role", "assignment", "create", "--assignee-object-id", id, "--assignee-principal-type", kind, "--role", "Key Vault Secrets Officer", "--scope", l.VaultID); err != nil {
		return err
	}
	// Azure can validate the child resource when assigning the CSI reader.
	// Create a synthetic initial value outside Terraform, before the scoped grant.
	file := l.file("bootstrap-runtime.json")
	if err := writeJSON(file, map[string]string{"TEST_MARKER": "initial"}); err != nil {
		return err
	}
	return l.until(ctx, "initialize synthetic runtime secret", 15*time.Minute, func() (bool, error) {
		err := l.accountCommand(ctx, nil, "keyvault", "secret", "set", "--vault-name", l.Vault, "--name", "gaia-runtime", "--file", file)
		return err == nil, ctx.Err()
	})
}

func (l *lab) configureSecretDelivery(ctx context.Context) error {
	var tenant string
	if err := l.accountCommand(ctx, &tenant, "account", "show", queryFlag, "tenantId"); err != nil {
		return err
	}
	var ips []string
	if err := l.accountCommand(ctx, &ips, "aks", "show", "-g", l.Group, "-n", l.output["cluster"], queryFlag, "networkProfile.loadBalancerProfile.effectiveOutboundIPs[].id"); err != nil {
		return err
	}
	for _, ref := range ips {
		var ip string
		if err := l.accountCommand(ctx, &ip, "network", "public-ip", "show", "--ids", ref, queryFlag, "ipAddress"); err != nil {
			return err
		}
		addr, e := netip.ParseAddr(ip)
		if e != nil || !addr.Is4() {
			return errors.New("unexpected AKS outbound IPv4 address")
		}
		if err := l.allowVaultIP(ctx, ip); err != nil {
			return err
		}
	}
	if l.opts.gitops == "" {
		if err := l.run(ctx, "helm", "upgrade", "--install", externalSecretsRelease, externalSecretsRelease, "--repo", "https://charts.external-secrets.io", "--version", "2.15.0", "--namespace", externalSecretsRelease, "--create-namespace", "--wait", "--timeout", "8m"); err != nil {
			return err
		}
	}
	settings := fmt.Sprintf("clientId=%s\ncsiClientId=%s\ntenantId=%s\nvaultName=%s\nvaultUrl=https://%s.vault.azure.net\n", l.output["vault_reader_client_id"], l.output["csi_reader_client_id"], tenant, l.Vault, l.Vault)
	if err := os.WriteFile(l.file("gitops", "secrets", "settings.env"), []byte(settings), 0600); err != nil {
		return err
	}
	return l.k(ctx, "apply", "-k", l.file("gitops", "secrets"))
}

func (l *lab) secrets(ctx context.Context) error {
	if l.gatewayImage == "" {
		if err := l.configureSecretDelivery(ctx); err != nil {
			return err
		}
	}
	marker, err := randomID(16)
	if err != nil {
		return err
	}
	file := l.file("synthetic.json")
	if err = writeJSON(file, map[string]string{"TEST_MARKER": marker}); err != nil {
		return err
	}
	if err = l.until(ctx, "Key Vault firewall and RBAC propagation", 15*time.Minute, func() (bool, error) {
		err := l.accountCommand(ctx, nil, "keyvault", "secret", "set", "--vault-name", l.Vault, "--name", "gaia-runtime", "--file", file)
		return err == nil, ctx.Err()
	}); err != nil {
		return err
	}
	if err = l.steps(ctx,
		[]string{"kubectl", "-n", "gaia", "annotate", "externalsecret/gaia-runtime", "force-sync=" + marker[:8], "--overwrite"},
		[]string{"kubectl", "-n", "gaia", "patch", "deployment", "gaia-example", "--patch-file", l.file("gitops", "secrets", "csi", "mount.yaml")},
	); err != nil {
		return err
	}
	return l.test(ctx, "TestVaultDelivery", "20m", map[string]string{
		"GAIA_VAULT_LIVE":        "1",
		"GAIA_KUBE_CONTEXT":      l.output["cluster"],
		"GAIA_TEST_NAMESPACE":    "gaia",
		"GAIA_VAULT_MARKER_FILE": file,
		"GAIA_TEST_VAULT":        l.Vault,
		"GAIA_CSI_CLIENT_ID":     l.output["csi_reader_client_id"],
	})
}
