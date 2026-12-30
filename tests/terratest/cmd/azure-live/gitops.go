package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const trafficManagerCommand = "traffic-manager"
const chartRepositoryPath = "/charts"

func (l *lab) bootstrap(ctx context.Context) error {
	base := l.file("gitops", "bootstrap")
	if err := os.WriteFile(filepath.Join(base, "argocd-azure", "settings.env"), []byte("clientId="+l.output["argocd_registry_reader_client_id"]+"\nchartRepository="+l.output["registry"]+"/charts\n"), 0600); err != nil {
		return err
	}
	controllers := filepath.Join(base, "controllers")
	if err := os.WriteFile(filepath.Join(controllers, "settings.env"), []byte("controllerClientId="+l.output["controller_client_id"]+"\n"), 0600); err != nil {
		return err
	}
	if err := l.steps(ctx,
		[]string{"kubectl", "create", "namespace", "argocd"},
		[]string{"kubectl", "apply", "--server-side", "-k", filepath.Join(base, "argocd-azure")},
		[]string{"kubectl", "-n", "argocd", "rollout", "status", "deployment/argocd-repo-server", "--timeout=5m"},
		[]string{"kubectl", "apply", "-f", filepath.Join(controllers, "project.yaml"), "-f", filepath.Join(controllers, "gateway-api.yaml")},
	); err != nil {
		return err
	}
	syncApp := func(name string) error {
		return l.until(ctx, "Argo reconciliation of "+name, 15*time.Minute, func() (bool, error) {
			raw, err := l.capture(ctx, "kubectl", "-n", "argocd", "get", "application", name, "-o", "jsonpath={.status.sync.status}/{.status.health.status}")
			return string(raw) == "Synced/Healthy", err
		})
	}
	if err := syncApp("gateway-api"); err != nil {
		return err
	}
	if err := l.k(ctx, "apply", "-k", controllers); err != nil {
		return err
	}
	for _, app := range []string{"alb-controller", "cert-manager", "external-secrets"} {
		if err := syncApp(app); err != nil {
			return err
		}
	}
	return nil
}

func (l *lab) publicGateway(ctx context.Context, mode string) (string, error) {
	alias := "gaia-" + l.Run + "-" + mode
	if err := l.accountCommand(ctx, nil, "network", trafficManagerCommand, "profile", "create", "-g", l.VaultGroup, "-n", alias, "--routing-method", "Priority", "--unique-dns-name", alias, "--ttl", "30", "--protocol", "TCP", "--port", "80"); err != nil {
		return "", err
	}
	var host string
	if err := l.accountCommand(ctx, &host, "network", trafficManagerCommand, "profile", "show", "-g", l.VaultGroup, "-n", alias, "--query", "dnsConfig.fqdn"); err != nil {
		return "", err
	}
	if err := l.settings(mode, host); err != nil {
		return "", err
	}
	if err := l.k(ctx, "apply", "-k", l.file("gitops", "examples", mode+"-public")); err != nil {
		return "", err
	}
	var target string
	err := l.until(ctx, mode+" gateway DNS name", 15*time.Minute, func() (bool, error) {
		data, err := l.capture(ctx, "kubectl", "-n", "gaia", "get", "gateway", "gaia-"+mode, "-o", "json")
		if err != nil {
			return false, err
		}
		var gateway struct {
			Status struct {
				Addresses []struct{ Type, Value string }
			}
		}
		if err = json.Unmarshal(data, &gateway); err != nil {
			return false, err
		}
		for _, addr := range gateway.Status.Addresses {
			if addr.Type == "Hostname" && addr.Value != "" {
				target = addr.Value
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}
	return host, l.accountCommand(ctx, nil, "network", trafficManagerCommand, "endpoint", "create", "-g", l.VaultGroup, "--profile-name", alias, "-n", "gateway", "--type", "externalEndpoints", "--target", target, "--always-serve", "Enabled")
}

func (l *lab) publishChart(ctx context.Context, consumer string) error {
	registry := l.output["registry"]
	chart := l.file("chart")
	if err := os.MkdirAll(filepath.Join(chart, "templates"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: gaia-example\nversion: 0.1.0\n"), 0600); err != nil {
		return err
	}
	yaml, err := l.capture(ctx, "kubectl", "kustomize", consumer)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(chart, "templates", "consumer.yaml"), yaml, 0600); err != nil {
		return err
	}
	var token string
	name, _, _ := strings.Cut(registry, ".")
	if err = l.accountCommand(ctx, &token, "acr", "login", "-n", name, "--expose-token", "--query", "accessToken"); err != nil {
		return err
	}
	defer os.Remove(l.file("registry.json"))
	if err = l.command(ctx, strings.NewReader(token), os.Stdout, "helm", "registry", "login", registry, "--username", "00000000-0000-0000-0000-000000000000", "--password-stdin"); err != nil {
		return err
	}
	return l.steps(ctx,
		[]string{"helm", "package", chart, "--destination", l.work},
		[]string{"helm", "push", l.file("gaia-example-0.1.0.tgz"), "oci://" + registry + chartRepositoryPath},
	)
}

func (l *lab) deployChart(ctx context.Context) error {
	repo := l.output["registry"] + chartRepositoryPath
	raw, err := l.capture(ctx, "kubectl", "create", "--dry-run=client", "-f", l.file("gitops", "examples", "private-helm", "project.yaml"), "-o", "json")
	if err != nil {
		return err
	}
	// Extend the existing AppProject with the namespaced kinds used by this test workload.
	var project map[string]json.RawMessage
	if err = json.Unmarshal(raw, &project); err != nil {
		return err
	}
	var spec map[string]json.RawMessage
	if err = json.Unmarshal(project["spec"], &spec); err != nil {
		return err
	}
	var kinds []map[string]string
	if err = json.Unmarshal(spec["namespaceResourceWhitelist"], &kinds); err != nil {
		return err
	}
	if l.gatewayImage != "" {
		kinds = append(kinds, map[string]string{"group": "", "kind": "ConfigMap"}, map[string]string{"group": "networking.k8s.io", "kind": "NetworkPolicy"})
	}
	if spec["namespaceResourceWhitelist"], err = json.Marshal(append(kinds, map[string]string{"group": "", "kind": "PersistentVolumeClaim"})); err != nil {
		return err
	}
	if spec["sourceRepos"], err = json.Marshal([]string{repo}); err != nil {
		return err
	}
	project["spec"], err = json.Marshal(spec)
	if err != nil {
		return err
	}
	if err = l.object(ctx, "apply", project); err != nil {
		return err
	}
	// Keep the Argo workload as a plain Kubernetes manifest; only its registry varies.
	manifest, err := os.ReadFile(filepath.Join(l.root, "tests", "live", "fixtures", "consumer-application.yaml"))
	if err != nil {
		return err
	}
	data := bytes.ReplaceAll(manifest, []byte("registry.example.com/charts"), []byte(repo))
	return l.command(ctx, bytes.NewReader(data), os.Stdout, "kubectl", "apply", "-f", "-")
}

func (l *lab) gitOps(ctx context.Context, image string) error {
	if err := l.bootstrap(ctx); err != nil {
		return err
	}
	mode := l.opts.gitops
	host, err := l.publicGateway(ctx, mode)
	if err != nil {
		return err
	}
	origin := "https://" + host
	dir, err := l.consumer(ctx, origin, image)
	if err != nil {
		return err
	}
	if err = l.publishChart(ctx, dir); err != nil {
		return err
	}
	if err = l.deployChart(ctx); err != nil {
		return err
	}
	cluster := l.output["cluster"]
	if err = l.test(ctx, "TestPrivateChartFederation", "20m", map[string]string{
		"GAIA_FEDERATION_LIVE": "1",
		"GAIA_KUBE_CONTEXT":    cluster,
		"GAIA_TEST_NAMESPACE":  "argocd",
		"GAIA_HELM_REPO":       l.output["registry"] + chartRepositoryPath,
	}); err != nil {
		return err
	}
	if err = l.test(ctx, "TestPublicCertificate", "90m", map[string]string{
		"GAIA_PUBLIC_CERT_LIVE": "1",
		"GAIA_KUBE_CONTEXT":     cluster,
		"GAIA_TEST_NAMESPACE":   "gaia",
		"GAIA_CERT_HOST":        host,
		"GAIA_PRODUCTION_OVERLAY": l.file("gitops",
			"examples", mode+"-production"),
	}); err != nil {
		return err
	}
	if err = l.verifyMcpTransport(ctx); err != nil {
		return err
	}
	fmt.Println("Checking the public GAIA application on", mode)
	return l.test(ctx, "TestApplicationApproval", "10m", map[string]string{
		"GAIA_APPROVAL_LIVE": "1",
		"GAIA_APP_API":       origin,
		"GAIA_WEB_ORIGIN":    origin,
	})
}
