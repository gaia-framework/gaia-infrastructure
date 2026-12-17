package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Hosted runners may make cached tools world-writable. Give the fixture
// its own executable without changing the shared cache or the preflight.
func installTestGo(t *testing.T) {
	t.Helper()
	installed, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	goroot, err := exec.CommandContext(t.Context(), installed, "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(installed)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, filepath.Base(installed)), binary, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROOT", strings.TrimSpace(string(goroot)))
	t.Setenv("PATH", dir)
}

func TestPinnedGoRunsAcceptanceAfterPathChange(t *testing.T) {
	installTestGo(t)
	root := t.TempDir()
	tool, err := resolveGo(root)
	if err != nil {
		t.Fatal(err)
	}
	module := filepath.Join(root, "tests", "terratest")
	if err := os.MkdirAll(module, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(module, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.invalid/probe\n\ngo 1.27.4\n")
	write("probe_test.go", `package probe
import ("os"; "testing")
func TestProbe(t *testing.T) {
	if os.Getenv("INITIAL_OWNER_PASSWORD") != "fixture" || os.Getenv("PROBE") != "yes" {
		t.Fatal("missing rehearsal environment")
	}
	if err := os.WriteFile("done", nil, 0600); err != nil { t.Fatal(err) }
}
func TestNotSelected(t *testing.T) { t.Fatal("filter was ignored") }
`)
	t.Setenv("GOWORK", "off")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("PATH", t.TempDir())
	l := lab{Context: t.Context(), root: root, work: t.TempDir(), goExe: tool,
		owner: map[string]string{"INITIAL_OWNER_EMAIL": "test@example.invalid", "INITIAL_OWNER_PASSWORD": "fixture"}}
	if err := l.test("TestProbe", "1m", map[string]string{"PROBE": "yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(module, "done")); err != nil {
		t.Fatal(err)
	}
}

func TestGoPreflight(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	name := "go"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	t.Setenv("PATH", dir)
	if _, err := resolveGo(root); err == nil {
		t.Fatal("missing executable accepted")
	}
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveGo(dir); err == nil {
		t.Fatal("repository-local executable accepted")
	}
	external, err := resolveGo(root)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	link := filepath.Join(root, name)
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	if _, err := resolveGo(dir); err == nil {
		t.Fatal("symlink to repository accepted")
	}
	if resolved, err := resolveGo(t.TempDir()); err != nil || resolved != external {
		t.Fatalf("external Go symlink resolved to %q: %v", resolved, err)
	}
}

func TestWorldWritable(t *testing.T) {
	for mode, want := range map[os.FileMode]bool{
		0755:                              false,
		0777:                              true,
		os.ModeDir | 0777:                 true,
		os.ModeDir | os.ModeSticky | 0777: false,
		os.ModeSticky | 0777:              true,
	} {
		if worldWritable(mode) != want {
			t.Errorf("unexpected trust decision for %v", mode)
		}
	}
}
