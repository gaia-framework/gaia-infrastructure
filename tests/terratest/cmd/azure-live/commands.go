package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type lab struct {
	root, work string
	goExe      string
	manifest
	gatewayImage string
	opts         options
	output       map[string]string
	owner        map[string]string
}

func (l *lab) file(parts ...string) string {
	return filepath.Join(append([]string{l.work}, parts...)...)
}

func (l *lab) stack() string { return l.file("terraform", "azure", "stacks", "aks") }

func (l *lab) command(ctx context.Context, input io.Reader, out io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = input
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	env := os.Environ()
	if name == "terraform" {
		env = l.terraformEnv(env)
	}
	cmd.Env = append(env, "KUBECONFIG="+l.file("kube"), "HELM_REGISTRY_CONFIG="+l.file("registry.json"))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", filepath.Base(name), first(args), err)
	}
	return nil
}

// Keep plans, state and provider metadata in the rehearsal's own stack.
func (l *lab) terraformEnv(inherited []string) []string {
	env := make([]string, 0, len(inherited)+2)
	for _, entry := range inherited {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		switch {
		case key == "TF_WORKSPACE", key == "TF_DATA_DIR", key == "TF_CLI_ARGS",
			strings.HasPrefix(key, "TF_CLI_ARGS_"), strings.HasPrefix(key, "TF_VAR_"):
			continue
		}
		env = append(env, entry)
	}
	return append(env, "TF_WORKSPACE=default", "TF_DATA_DIR="+filepath.Join(l.stack(), ".terraform"))
}

func first(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func (l *lab) run(ctx context.Context, name string, args ...string) error {
	return l.command(ctx, nil, os.Stdout, name, args...)
}

func (l *lab) capture(ctx context.Context, name string, args ...string) ([]byte, error) {
	var b bytes.Buffer
	err := l.command(ctx, nil, &b, name, args...)
	return b.Bytes(), err
}

func (l *lab) steps(ctx context.Context, commands ...[]string) error {
	for _, c := range commands {
		if err := l.run(ctx, c[0], c[1:]...); err != nil {
			return err
		}
	}
	return nil
}

func (l *lab) az(ctx context.Context, result any, args ...string) error {
	// Windows MSI installs a batch wrapper. Use its own CLI entry point so arguments
	// are passed literally, including query expressions and paths containing spaces.
	operation := first(args)
	if len(args) >= 2 && !strings.HasPrefix(args[1], "-") {
		operation += " " + args[1]
	}
	cli, err := exec.LookPath("az")
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(cli), ".cmd") {
		cli = filepath.Join(filepath.Dir(cli), "..", "python.exe")
		args = append([]string{"-IBm", "azure.cli"}, args...)
	}
	args = append(args, "--only-show-errors")
	if result == nil {
		return l.command(ctx, nil, io.Discard, cli, append(args, "-o", "none")...)
	}
	raw, err := l.capture(ctx, cli, append(args, "-o", "json")...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, result); err != nil {
		return fmt.Errorf("az %s: invalid JSON response: %w", operation, err)
	}
	return nil
}

func (l *lab) accountCommand(ctx context.Context, result any, args ...string) error {
	return l.az(ctx, result, append(args, "--subscription", l.Subscription)...)
}

func (l *lab) tf(ctx context.Context, args ...string) error {
	return l.run(ctx, "terraform", append([]string{"-chdir=" + l.stack()}, args...)...)
}

func (l *lab) k(ctx context.Context, args ...string) error { return l.run(ctx, "kubectl", args...) }

func (l *lab) object(ctx context.Context, verb string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return l.command(ctx, bytes.NewReader(b), os.Stdout, "kubectl", verb, "-f", "-")
}

// Resolve once, before provisioning. An absolute path keeps later credentialed
// tests independent of PATH changes and of the test module's working directory.
func resolveGo(root string) (string, error) {
	name, err := exec.LookPath("go")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(name) {
		return "", errors.New("use an absolute Go installation directory on PATH")
	}
	exe, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", err
	}
	repo, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(repo, exe); err == nil && filepath.IsLocal(rel) {
		return "", errors.New("Go must be installed outside the repository")
	}
	if err := validateGoPath(exe); err != nil {
		return "", err
	}
	return exe, nil
}

// Sticky directories such as /tmp protect owned entries.
func worldWritable(mode fs.FileMode) bool {
	return mode.Perm()&0002 != 0 && !(mode.IsDir() && mode&os.ModeSticky != 0)
}

func validateGoPath(exe string) error {
	for p := exe; ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if p == exe && !info.Mode().IsRegular() {
			return errors.New("expected a regular Go executable")
		}
		// Windows uses ACLs instead of Unix permission bits.
		if runtime.GOOS != "windows" && worldWritable(info.Mode()) {
			return fmt.Errorf("unsafe world-writable Go installation path: %s", p)
		}
		if filepath.Dir(p) == p {
			return nil
		}
	}
}

func (l *lab) test(ctx context.Context, names, timeout string, vars map[string]string) error {
	cmd := exec.CommandContext(ctx, l.goExe, "test", "-count=1", "-v", "-timeout="+timeout, "-run", "^("+names+")$", ".")
	cmd.Dir = filepath.Join(l.root, "tests", "terratest")
	cmd.Env = append(os.Environ(), "KUBECONFIG="+l.file("kube"))
	for _, key := range []string{"INITIAL_OWNER_EMAIL", "INITIAL_OWNER_PASSWORD"} {
		cmd.Env = append(cmd.Env, key+"="+l.owner[key])
	}
	if l.gatewayImage != "" {
		cmd.Env = append(cmd.Env, "GAIA_MCP_LIVE=1", "GAIA_MCP_TRACE_CONTEXT="+l.output["cluster"], "GAIA_MCP_TRACE_NAMESPACE=gaia")
	}
	for k, v := range vars {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", names, err)
	}
	return nil
}

func (l *lab) until(ctx context.Context, label string, timeout time.Duration, check func() (bool, error)) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		ok, err := check()
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("timed out waiting for %s", label)
		case <-time.After(5 * time.Second):
		}
	}
}

func writeJSON(path string, obj any) error {
	b, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0600)
}

func copyTree(source, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.Name() == ".terraform" && entry.IsDir() {
			return filepath.SkipDir
		}
		if strings.Contains(entry.Name(), ".tfstate") || strings.Contains(entry.Name(), ".tfvars") || strings.HasSuffix(entry.Name(), ".plan") {
			return nil
		}
		dest := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(dest, 0700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected file type: %s", rel)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, 0600)
	})
}

func appendText(path, text string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, text)
	return errors.Join(err, f.Close())
}
