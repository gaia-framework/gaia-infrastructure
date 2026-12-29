package acceptance

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	autoscaling "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
)

func podReady(p *core.Pod) bool {
	if p.DeletionTimestamp != nil {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == core.PodReady {
			return c.Status == core.ConditionTrue
		}
	}
	return false
}

func readyOwnedPods(ctx context.Context, client kubernetes.Interface, ns string, uid types.UID) ([]core.Pod, error) {
	sets, err := client.AppsV1().ReplicaSets(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	owned := map[types.UID]bool{}
	for _, rs := range sets.Items {
		if owner := metav1.GetControllerOf(&rs); owner != nil && owner.UID == uid {
			owned[rs.UID] = true
		}
	}
	pods, err := client.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var ready []core.Pod
	for _, p := range pods.Items {
		if owner := metav1.GetControllerOf(&p); owner != nil && owned[owner.UID] && podReady(&p) {
			ready = append(ready, p)
		}
	}
	return ready, nil
}

func TestAPIAvailability(t *testing.T) {
	if os.Getenv("GAIA_AVAILABILITY_LIVE") != "1" {
		t.Skip("requires a distributed GAIA deployment")
	}
	opts, client := workloadCluster(t)
	ns := opts.Namespace
	ctx := t.Context()
	deploy := variable(t, "GAIA_API_DEPLOYMENT")
	hpas := client.AutoscalingV2().HorizontalPodAutoscalers(ns)
	hpaName, pdbName := variable(t, "GAIA_HPA"), variable(t, "GAIA_PDB")
	d, err := client.AppsV1().Deployments(ns).Get(ctx, deploy, metav1.GetOptions{})
	require.NoError(t, err)
	h, err := hpas.Get(ctx, hpaName, metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, "Deployment", h.Spec.ScaleTargetRef.Kind)
	require.Equal(t, deploy, h.Spec.ScaleTargetRef.Name)
	require.NotNil(t, h.Spec.MinReplicas)
	minimum := *h.Spec.MinReplicas
	require.GreaterOrEqual(t, minimum, int32(2))
	var pods []core.Pod
	observe := func(ctx context.Context) (bool, error) {
		h, e := hpas.Get(ctx, hpaName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		p, e := client.PolicyV1().PodDisruptionBudgets(ns).Get(ctx, pdbName, metav1.GetOptions{})
		if e != nil {
			return false, e
		}
		require.NotNil(t, p.Spec.Selector)
		require.NotEmpty(t, p.Spec.Selector.MatchLabels)
		require.Empty(t, p.Spec.Selector.MatchExpressions)
		list, e := readyOwnedPods(ctx, client, ns, d.UID)
		if e != nil {
			return false, e
		}
		if apiCanDisrupt(h, p, list, minimum) {
			pods = list
			return true, nil
		}
		return false, nil
	}
	require.NoError(t, wait.PollUntilContextTimeout(ctx, 2*time.Second, 8*time.Minute, true, observe), "CPU measurement, ready API replicas and disruption budget")
	if os.Getenv("GAIA_EVICT_ONE") != "1" {
		return
	}
	victim := pods[0]
	original := map[types.UID]bool{}
	for _, p := range pods {
		original[p.UID] = true
	}
	eviction := &policy.Eviction{ObjectMeta: metav1.ObjectMeta{Name: victim.Name, Namespace: ns}, DeleteOptions: &metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &victim.UID}}}
	require.NoError(t, client.PolicyV1().Evictions(ns).Evict(ctx, eviction))
	err = wait.PollUntilContextTimeout(ctx, 2*time.Second, 8*time.Minute, true, func(ctx context.Context) (bool, error) {
		ok, err := observe(ctx)
		if !ok || err != nil {
			return false, err
		}
		return hasReplacementPod(pods, victim.UID, original), nil
	})
	require.NoError(t, err, "ready replacement pod and restored disruption budget")
}

func apiCanDisrupt(h *autoscaling.HorizontalPodAutoscaler, p *policy.PodDisruptionBudget, list []core.Pod, minimum int32) bool {
	selector := labels.SelectorFromSet(p.Spec.Selector.MatchLabels)
	for _, pod := range list {
		if !selector.Matches(labels.Set(pod.Labels)) {
			return false
		}
	}
	for _, metric := range h.Status.CurrentMetrics {
		r := metric.Resource
		if r != nil && r.Name == core.ResourceCPU && r.Current.AverageUtilization != nil && len(list) >= int(minimum) && p.Status.DisruptionsAllowed > 0 && p.Status.CurrentHealthy >= minimum {
			return true
		}
	}
	return false
}

func hasReplacementPod(pods []core.Pod, victim types.UID, original map[types.UID]bool) bool {
	fresh := false
	for _, p := range pods {
		if p.UID == victim {
			return false
		}
		if !original[p.UID] {
			fresh = true
		}
	}
	return fresh
}
