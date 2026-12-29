package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// The Argo Application lives on the management cluster and the selected Deployment lives on AKS.
func TestRemoteArgoReconciliation(t *testing.T) {
	if os.Getenv("GAIA_REMOTE_ARGO_LIVE") != "1" {
		t.Skip("requires an isolated Argo installation managing a remote cluster")
	}
	opts, work := workloadCluster(t)
	ctx := t.Context()
	ns := opts.Namespace
	target, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(&clientcmd.ClientConfigLoadingRules{ExplicitPath: variable(t, "KUBECONFIG")}, &clientcmd.ConfigOverrides{CurrentContext: variable(t, "GAIA_KUBE_CONTEXT")}).ClientConfig()
	require.NoError(t, err)
	management, err := clientcmd.BuildConfigFromFlags("", variable(t, "GAIA_ARGO_KUBECONFIG"))
	require.NoError(t, err)
	require.NotEqual(t, target.Host, management.Host)
	control, err := kubernetes.NewForConfig(management)
	require.NoError(t, err)
	controlSystem, err := control.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	require.NoError(t, err)
	targetSystem, err := work.CoreV1().Namespaces().Get(ctx, "kube-system", metav1.GetOptions{})
	require.NoError(t, err)
	require.NotEqual(t, controlSystem.UID, targetSystem.UID, "both kubeconfigs identify the same Kubernetes cluster")
	dyn, err := dynamic.NewForConfig(management)
	require.NoError(t, err)
	apps := dyn.Resource(schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}).Namespace("argocd")
	app := variable(t, "GAIA_ARGO_APPLICATION")
	revision := variable(t, "GAIA_GIT_REVISION")
	require.Regexp(t, "^[0-9a-f]{40}$", revision)
	name := variable(t, "GAIA_API_DEPLOYMENT")
	namespace, err := work.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, "recovery", namespace.Labels["gaia-test"])
	healthy := func(c context.Context) (bool, error) {
		a, e := apps.Get(c, app, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		return remoteAppReady(t, a, target.Host, ns, revision, name)
	}
	require.NoError(t, wait.PollUntilContextTimeout(ctx, 2*time.Second, 5*time.Minute, true, healthy))
	ds := work.AppsV1().Deployments(ns)
	dep, err := ds.Get(ctx, name, metav1.GetOptions{})
	require.NoError(t, err)
	const key = "gaia-test-revision"
	original := dep.Labels[key]
	require.NotEmpty(t, original, "declare the rehearsal label in Git")
	drift := "drift-" + marker(t)
	patch := func(c context.Context, from, to string) error {
		p, e := json.Marshal([]map[string]string{
			{"op": "test", "path": "/metadata/uid", "value": string(dep.UID)},
			{"op": "test", "path": "/metadata/labels/" + key, "value": from},
			{"op": "replace", "path": "/metadata/labels/" + key, "value": to},
		})
		if e != nil {
			return e
		}
		changed, e := ds.Patch(c, name, types.JSONPatchType, p, metav1.PatchOptions{})
		if e != nil {
			return e
		}
		if changed.UID != dep.UID || changed.Labels[key] != to {
			return fmt.Errorf("API server did not persist the requested %s label on Deployment %s", key, name)
		}
		return nil
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		current, e := ds.Get(c, name, metav1.GetOptions{})
		require.NoError(t, e)
		if current.UID == dep.UID && current.Labels[key] == drift {
			require.NoError(t, patch(c, drift, original))
		}
	})
	require.NoError(t, patch(ctx, original, drift))
	require.NoError(t, wait.PollUntilContextTimeout(ctx, 2*time.Second, 4*time.Minute, true, func(c context.Context) (bool, error) {
		current, e := ds.Get(c, name, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		require.Equal(t, dep.UID, current.UID)
		if current.Labels[key] != original {
			return false, nil
		}
		return healthy(c)
	}))
}

func remoteAppReady(t *testing.T, a *unstructured.Unstructured, host, ns, revision, name string) (bool, error) {
	t.Helper()
	field := func(parts ...string) string { v, _, _ := unstructured.NestedString(a.Object, parts...); return v }
	require.Equal(t, host, field("spec", "destination", "server"))
	require.Equal(t, ns, field("spec", "destination", "namespace"))
	heal, _, _ := unstructured.NestedBool(a.Object, "spec", "syncPolicy", "automated", "selfHeal")
	require.True(t, heal)
	if field("status", "sync", "revision") != revision || field("status", "sync", "status") != "Synced" || field("status", "health", "status") != "Healthy" {
		return false, nil
	}
	resources, _, e := unstructured.NestedSlice(a.Object, "status", "resources")
	if e != nil {
		return false, e
	}
	for _, x := range resources {
		m, ok := x.(map[string]any)
		if ok && m["kind"] == "Deployment" && m["name"] == name && m["namespace"] == ns {
			return true, nil
		}
	}
	return false, nil
}
