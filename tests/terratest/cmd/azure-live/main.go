// Command azure-live provisions, qualifies and retires a disposable AKS installation.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

type manifest struct {
	Run          string `json:"run"`
	Subscription string `json:"subscription"`
	Group        string `json:"group"`
	Nodes        string `json:"nodes"`
	VaultGroup   string `json:"vault_group"`
	Vault        string `json:"vault"`
	VaultID      string `json:"vault_id"`
}

type options struct{ region, vmSize, ip, operator, image, gatewayImage, backendEnv, gitops string }

func newManifest(sub, id string) manifest {
	v := "kv-" + id
	g := "rg-gaia-vault-" + id
	return manifest{
		Run: id, Subscription: sub,
		Group: "rg-gaia-" + id, Nodes: "rg-gaia-nodes-" + id,
		VaultGroup: g, Vault: v,
		VaultID: "/subscriptions/" + sub + "/resourceGroups/" + g + "/providers/Microsoft.KeyVault/vaults/" + v,
	}
}

func randomID(n int) (string, error) {
	v := make([]byte, n)
	_, err := rand.Read(v)
	return hex.EncodeToString(v), err
}

func repository() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, e := os.Stat(filepath.Join(dir, "terraform", "azure", "stacks", "aks", "main.tf")); e == nil {
			return dir, nil
		}
		p := filepath.Dir(dir)
		if p == dir {
			return "", errors.New("run from the infrastructure checkout")
		}
		dir = p
	}
}

func (l *lab) selected(ctx context.Context) error {
	var acct struct{ ID string }
	if err := l.az(ctx, &acct, "account", "show"); err != nil {
		return err
	}
	if !strings.EqualFold(acct.ID, l.Subscription) {
		return errors.New("select the test subscription in Azure CLI first")
	}
	return nil
}

func cleanupDir(dir string) (string, error) {
	p, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	p, err = filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return "", err
	}
	if filepath.Dir(p) != filepath.Clean(temp) || !strings.HasPrefix(filepath.Base(p), "gaia-aks-live-") {
		return "", errors.New("expected the private rehearsal directory printed by azure-live")
	}
	return p, nil
}

var subID = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func loadManifest(dir string) (manifest, error) {
	var m manifest
	b, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	if !subID.MatchString(m.Subscription) || !regexp.MustCompile("^q[a-f0-9]{10}$").MatchString(m.Run) || m != newManifest(m.Subscription, m.Run) {
		return m, errors.New("invalid rehearsal manifest")
	}
	return m, nil
}

func (o options) validateProvisioning(subscription string) error {
	ip, err := netip.ParseAddr(o.ip)
	if err != nil || !ip.Is4() {
		return errors.New("supply --operator-ip as an IPv4 address")
	}
	acrImage := regexp.MustCompile("^[a-z0-9]+[.]azurecr[.]io/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$")
	if !subID.MatchString(subscription) || !acrImage.MatchString(o.image) || (o.gatewayImage != "" && !acrImage.MatchString(o.gatewayImage)) {
		return errors.New("supply a subscription ID and an ACR image pinned by digest")
	}
	if o.gitops != "" && o.gitops != "byo" && o.gitops != "managed" {
		return errors.New("--gitops must be byo or managed")
	}
	return nil
}

func launch(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("azure-live", flag.ContinueOnError)
	l := lab{}
	o := &l.opts
	var cleanup string
	fs.StringVar(&cleanup, "cleanup", "", "resume teardown in the printed rehearsal directory")
	fs.StringVar(&l.Subscription, "subscription", "", "Azure subscription ID")
	fs.StringVar(&o.region, "region", "eastus2", "Azure region")
	fs.StringVar(&o.vmSize, "node-vm-size", "", "optional AKS node VM size available to this subscription and region")
	fs.StringVar(&o.ip, "operator-ip", "", "public IPv4 of the test runner")
	fs.StringVar(&o.operator, "operator-object-id", "", "object ID when directory lookup is unavailable")
	fs.StringVar(&o.image, "image", "", "source ACR image pinned by sha256")
	fs.StringVar(&o.gatewayImage, "mcp-gateway-image", "", "opt in to the MCP acceptance fixture with a private ACR digest")
	fs.StringVar(&o.backendEnv, "backend-env", "", "disposable example-app environment file")
	fs.StringVar(&o.gitops, "gitops", "", "public GitOps gateway mode: byo or managed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	root, err := repository()
	if err != nil {
		return err
	}
	l.root = root
	if cleanup != "" {
		if fs.NFlag() != 1 {
			return errors.New("use --cleanup alone")
		}
		l.work, err = cleanupDir(cleanup)
		if err != nil {
			return err
		}
		l.manifest, err = loadManifest(l.work)
		if err != nil {
			return err
		}
		if err = l.selected(ctx); err != nil {
			return err
		}
		return l.finish(ctx)
	}
	if err := o.validateProvisioning(l.Subscription); err != nil {
		return err
	}
	l.goExe, err = resolveGo(root)
	if err != nil {
		return fmt.Errorf("locate Go for acceptance tests: %w", err)
	}
	l.owner, err = readOwner(o.backendEnv)
	if err != nil {
		return err
	}
	tools := []string{"az", "terraform", "helm", "kubectl"}
	if o.gitops != "" {
		tools = append(tools, "cmctl")
	}
	for _, tool := range tools {
		if _, err = exec.LookPath(tool); err != nil {
			return err
		}
	}
	if err = l.selected(ctx); err != nil {
		return err
	}
	id, err := randomID(5)
	if err != nil {
		return err
	}
	l.manifest = newManifest(l.Subscription, "q"+id)
	for _, g := range []string{l.Group, l.Nodes, l.VaultGroup} {
		exists, e := l.exists(ctx, g)
		if e != nil {
			return e
		}
		if exists {
			return fmt.Errorf("group %s already exists", g)
		}
	}
	l.work, err = os.MkdirTemp("", "gaia-aks-live-")
	if err != nil {
		return err
	}
	if err = writeJSON(l.file("run.json"), l.manifest); err != nil {
		return err
	}
	fmt.Println("Private rehearsal directory:", l.work)
	err = copyTree(filepath.Join(root, "terraform", "azure"), l.file("terraform", "azure"))
	if err == nil {
		err = l.provision(ctx)
	}
	if err == nil {
		err = l.qualify(ctx)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("interrupted: resume with --cleanup %q: %w", l.work, ctx.Err())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Rehearsal failed; beginning cleanup:", err)
	}
	return errors.Join(err, l.finish(ctx))
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := launch(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
