package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cliStep struct{ Prefix, Output string }

func (s cliStep) withOutput(output string) cliStep {
	s.Output = output
	return s
}

var fixtureTools = []string{"az", "kubectl", "terraform", "go"}

const (
	commandFile   = "GAIA_TEST_CLI_STEPS"
	waitForCancel = "<wait for cancellation>"
)

// Only the copies on the fixture's private PATH act as command helpers.
func TestMain(m *testing.M) {
	tool := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if !slices.Contains(fixtureTools, tool) {
		m.Run()
		return
	}
	if err := runFixtureCommand(os.Getenv(commandFile), tool+" "+strings.Join(os.Args[1:], " ")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runFixtureCommand(file, command string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var steps []cliStep
	if err = json.Unmarshal(data, &steps); err != nil {
		return err
	}
	if len(steps) == 0 || !strings.HasPrefix(command+" ", steps[0].Prefix+" ") {
		return fmt.Errorf("unexpected command %q, remaining steps: %s", command, data)
	}
	if err = writeJSON(file, steps[1:]); err != nil {
		return err
	}
	if steps[0].Output == waitForCancel {
		if err = os.WriteFile(file+".waiting", nil, 0600); err != nil {
			return err
		}
		time.Sleep(30 * time.Second)
		return fmt.Errorf("%s was never canceled", command)
	}
	_, err = fmt.Print(steps[0].Output)
	return err
}

func installFixtureCLI(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	require.NoError(t, err)
	binary, err := os.ReadFile(exe)
	require.NoError(t, err)
	bin := t.TempDir()
	for _, tool := range fixtureTools {
		if runtime.GOOS == "windows" {
			tool += ".exe"
		}
		require.NoError(t, os.WriteFile(filepath.Join(bin, tool), binary, 0700))
	}
	t.Setenv("PATH", bin)
}

func expectCLI(t *testing.T, steps ...[]cliStep) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "steps.json")
	require.NoError(t, writeJSON(file, slices.Concat(steps...)))
	t.Setenv(commandFile, file)
	t.Cleanup(func() {
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.JSONEq(t, "[]", string(data), "unexecuted commands")
	})
	return file
}

func TestLauncherCancellation(t *testing.T) {
	installFixtureCLI(t)
	l := lab{work: t.TempDir(), root: t.TempDir()}
	require.NoError(t, os.MkdirAll(filepath.Join(l.root, "tests", "terratest"), 0700))
	var err error
	l.goExe, err = resolveGo(l.root)
	require.NoError(t, err)
	expectCLI(t, []cliStep{{"go test", ""}})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err = l.until(ctx, "fixture", time.Second, func() (bool, error) {
		cancel()
		return false, nil
	})
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, l.test(ctx, "TestProbe", "1m", nil), context.Canceled)
	require.NoError(t, l.test(t.Context(), "TestProbe", "1m", nil))
}
