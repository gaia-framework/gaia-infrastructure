package acceptance

import (
	"context"
	"encoding/json"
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
)

func TestArgoControllerRecovery(t *testing.T) {
	if os.Getenv("GAIA_AKS_LIVE") != "1" || os.Getenv("GAIA_ARGO_SELF_HEAL") != "1" {
		t.Skip("requires a disposable Argo-managed ALB controller")
	}
	l := newLab(t)
	ctx := t.Context()
	run := variable(t, "GAIA_AKS_RUN_ID")
	require.Regexp(t, "^q[0-9a-f]{10}$", run)
	ns, err := l.client.CoreV1().Namespaces().Get(ctx, "azure-alb-system", metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, run, ns.Labels["gaia-test"], "refusing to change an unmarked namespace")
	dyn, err := dynamic.NewForConfig(l.config)
	require.NoError(t, err)
	apps := dyn.Resource(schema.GroupVersionResource{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}).Namespace("argocd")
	app, err := apps.Get(ctx, "alb-controller", metav1.GetOptions{})
	require.NoError(t, err)
	heal, _, err := unstructured.NestedBool(app.Object, "spec", "syncPolicy", "automated", "selfHeal")
	require.NoError(t, err)
	require.True(t, heal)
	resources, _, err := unstructured.NestedSlice(app.Object, "status", "resources")
	require.NoError(t, err)
	name := controllerDeployment(resources, ns.Name)
	require.NotEmpty(t, name, "Argo must own a controller Deployment in the marked namespace")
	deployments := l.client.AppsV1().Deployments(ns.Name)
	dep, err := deployments.Get(ctx, name, metav1.GetOptions{})
	require.NoError(t, err)
	const key = "app"
	original := dep.Labels[key]
	require.NotEmpty(t, original)
	// Change Deployment metadata only. Pod template, selectors and routing stay intact.
	label := "drift-" + marker(t)
	patch, err := json.Marshal([]map[string]string{
		{"op": "test", "path": "/metadata/uid", "value": string(dep.UID)},
		{"op": "test", "path": "/metadata/labels/app", "value": original},
		{"op": "replace", "path": "/metadata/labels/app", "value": label},
	})
	require.NoError(t, err)
	changed, err := deployments.Patch(ctx, name, types.JSONPatchType, patch, metav1.PatchOptions{})
	require.NoError(t, err)
	require.Equal(t, label, changed.Labels[key])
	err = wait.PollUntilContextTimeout(ctx, 2*time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		now, err := deployments.Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		if now.UID != dep.UID || now.Labels[key] != original {
			return false, nil
		}
		current, err := apps.Get(ctx, app.GetName(), metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		sync, _, err := unstructured.NestedString(current.Object, "status", "sync", "status")
		if err != nil {
			return false, err
		}
		health, _, err := unstructured.NestedString(current.Object, "status", "health", "status")
		return sync == "Synced" && health == "Healthy", err
	})
	require.NoError(t, err, "Argo must restore the label on the same Deployment and report Synced/Healthy")
}

func controllerDeployment(resources []any, namespace string) string {
	for _, resource := range resources {
		r, ok := resource.(map[string]any)
		if ok && r["group"] == "apps" && r["kind"] == "Deployment" && r["namespace"] == namespace {
			name, _ := r["name"].(string)
			return name
		}
	}
	return ""
}
