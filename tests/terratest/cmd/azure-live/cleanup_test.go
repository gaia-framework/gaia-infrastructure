package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type cleanupFixture struct {
	lab
	args                     []string
	ownership, retirement    []cliStep
	plan, show, apply, state cliStep
}

func groupExists(group string, exists bool) cliStep {
	return cliStep{"az group exists -n " + group, strconv.FormatBool(exists)}
}

func groupOwner(group, run string) cliStep {
	return cliStep{"az group show -n " + group, strconv.Quote(run)}
}

func newCleanupFixture(t *testing.T) cleanupFixture {
	t.Helper()
	installFixtureCLI(t)
	temp := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, temp)
	}
	l := lab{
		work:     filepath.Join(temp, "gaia-aks-live-fixture"),
		manifest: newManifest("00000000-0000-0000-0000-000000000001", "q1234567890"),
	}
	require.NoError(t, os.MkdirAll(l.stack(), 0700))
	var err error
	l.work, err = cleanupDir(l.work)
	require.NoError(t, err)
	require.NoError(t, writeJSON(l.file("run.json"), l.manifest))
	require.NoError(t, os.WriteFile(l.file("kube"), nil, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(l.stack(), "terraform.tfstate"), nil, 0600))

	tf := "terraform -chdir=" + l.stack() + " "
	return cleanupFixture{
		lab:  l,
		args: []string{"--cleanup", l.work},
		ownership: []cliStep{
			{"az account show", `{"id":"` + l.Subscription + `"}`},
			groupExists(l.Group, true), groupOwner(l.Group, l.Run),
			groupExists(l.VaultGroup, true), groupOwner(l.VaultGroup, l.Run),
		},
		retirement: []cliStep{
			{"az aks list -g " + l.Group, `[{"name":"gaia-` + l.Run + `","fqdn":"test.invalid"}]`},
			{"kubectl config view", "https://test.invalid"},
			{"kubectl api-resources", "gateways.gateway.networking.k8s.io"},
			{"kubectl -n gaia delete gateways.gateway.networking.k8s.io", ""},
			groupExists(l.Nodes, true),
		},
		plan:  cliStep{tf + "plan -destroy -input=false -out=destroy.plan", ""},
		show:  cliStep{tf + "show -json destroy.plan", `{"resource_changes":[]}`},
		apply: cliStep{tf + "apply -input=false destroy.plan", ""},
		state: cliStep{tf + "state list", ""},
	}
}

func (f cleanupFixture) interrupt(t *testing.T, steps ...[]cliStep) {
	t.Helper()
	file := expectCLI(t, steps...)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- launch(ctx, f.args) }()
	require.Eventually(t, func() bool {
		_, err := os.Stat(file + ".waiting")
		return err == nil
	}, 30*time.Second, 10*time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "retry --cleanup")
	case <-time.After(5 * time.Second):
		t.Fatal("cleanup did not stop its active command")
	}
	require.FileExists(t, f.file("run.json"))
}

func TestInterruptedCleanupResumesAtRetirementCheckpoint(t *testing.T) {
	f := newCleanupFixture(t)
	marker := f.file("gateways-retired")
	poll := "az resource list -g " + f.Nodes
	f.interrupt(t, f.ownership, f.retirement, []cliStep{{poll, waitForCancel}})
	require.NoFileExists(t, marker)

	f.interrupt(t, f.ownership, f.retirement, []cliStep{
		{poll, "[]"}, f.plan, f.show, f.apply.withOutput(waitForCancel),
	})
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, f.Run, string(data))

	// AKS may be gone. Re-check ownership and the destroy plan without kubectl.
	expectCLI(t, f.ownership, []cliStep{
		f.plan, f.show, f.apply, f.state,
		groupExists(f.Group, true), groupOwner(f.Group, f.Run),
		{"az group delete -n " + f.Group, ""},
		groupExists(f.VaultGroup, true), groupOwner(f.VaultGroup, f.Run),
		{"az group delete -n " + f.VaultGroup, ""},
		groupExists(f.Group, false), groupExists(f.Nodes, false), groupExists(f.VaultGroup, false),
	})
	require.NoError(t, launch(t.Context(), f.args))
	require.NoDirExists(t, f.work)
}

func TestCleanupRetainsUnsafeState(t *testing.T) {
	f := newCleanupFixture(t)
	const foreignPlan = `{"resource_changes":[{"address":"other","mode":"managed","change":{"actions":["delete"],"before":{"id":"/outside"}}}]}`
	for _, tc := range []struct {
		name, marker, want string
		commands           []cliStep
	}{
		{"wrong checkpoint", "another-run", "invalid gateway retirement checkpoint", nil},
		{"foreign resource", f.Run, "unexpected destroy plan", []cliStep{f.plan, f.show.withOutput(foreignPlan)}},
		{"nonempty state", f.Run, "still has resources in state", []cliStep{
			f.plan, f.show, f.apply, f.state.withOutput("resource.remains"),
		}},
		{"main owner changed", f.Run, "unexpected owner on " + f.Group, []cliStep{
			f.plan, f.show, f.apply, f.state,
			groupExists(f.Group, true), groupOwner(f.Group, "another-run"),
		}},
		{"vault owner changed", f.Run, "unexpected owner on " + f.VaultGroup, []cliStep{
			f.plan, f.show, f.apply, f.state,
			groupExists(f.Group, false),
			groupExists(f.VaultGroup, true), groupOwner(f.VaultGroup, "another-run"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			marker := f.file("gateways-retired")
			require.NoError(t, os.WriteFile(marker, []byte(tc.marker), 0600))
			expectCLI(t, f.ownership, tc.commands)
			err := launch(t.Context(), f.args)
			require.ErrorContains(t, err, tc.want)
			require.FileExists(t, f.file("run.json"))
			data, err := os.ReadFile(marker)
			require.NoError(t, err)
			require.Equal(t, tc.marker, string(data))
		})
	}
}

func TestCleanupSkipsVaultGroupAlreadyRemoved(t *testing.T) {
	f := newCleanupFixture(t)
	require.NoError(t, os.WriteFile(f.file("gateways-retired"), []byte(f.Run), 0600))
	expectCLI(t, f.ownership, []cliStep{
		f.plan, f.show, f.apply, f.state,
		groupExists(f.Group, false), groupExists(f.VaultGroup, false),
		groupExists(f.Group, false), groupExists(f.Nodes, false), groupExists(f.VaultGroup, false),
	})
	require.NoError(t, launch(t.Context(), f.args))
	require.NoDirExists(t, f.work)
}
