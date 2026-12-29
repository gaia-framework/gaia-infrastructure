package acceptance

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
)

func TestWorkerRedisRecovery(t *testing.T) {
	if os.Getenv("GAIA_RECOVERY_LIVE") != "1" {
		t.Skip("requires a disposable distributed GAIA installation")
	}
	exerciseWorkerRecovery(t, false)
}

func fixtureProcessing(ctx context.Context, client kubernetes.Interface, ns string, fixture types.UID, title string) (bool, error) {
	pods, err := readyOwnedPods(ctx, client, ns, fixture)
	if err != nil {
		return false, err
	}
	for _, p := range pods {
		since := int64(300)
		log, err := client.CoreV1().Pods(ns).GetLogs(p.Name, &core.PodLogOptions{SinceSeconds: &since}).DoRaw(ctx)
		if err != nil {
			return false, err
		}
		if strings.Contains(string(log), title) {
			return true, nil
		}
	}
	return false, nil
}

func exerciseWorkerRecovery(t *testing.T, managed bool) {
	t.Helper()
	opts, client := workloadCluster(t)
	ctx := t.Context()
	ns := opts.Namespace
	namespace, err := client.CoreV1().Namespaces().Get(ctx, ns, metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, "recovery", namespace.Labels["gaia-test"])
	apiName, worker := variable(t, "GAIA_API_DEPLOYMENT"), variable(t, "GAIA_WORKER_DEPLOYMENT")
	service := variable(t, "GAIA_API_SERVICE")
	origin := variable(t, "GAIA_WEB_ORIGIN")
	ds := client.AppsV1().Deployments(ns)
	var redis *apps.StatefulSet
	if managed {
		verifyManagedRedis(t, opts, apiName, worker)
	} else {
		redis, err = client.AppsV1().StatefulSets(ns).Get(ctx, variable(t, "GAIA_REDIS_STATEFULSET"), metav1.GetOptions{})
		require.NoError(t, err)
		require.NotNil(t, redis.Spec.Replicas)
		require.Equal(t, int32(1), *redis.Spec.Replicas)
		require.Equal(t, int32(1), redis.Status.ReadyReplicas)
	}
	d, err := ds.Get(ctx, worker, metav1.GetOptions{})
	require.NoError(t, err)
	a, err := ds.Get(ctx, apiName, metav1.GetOptions{})
	require.NoError(t, err)
	require.NotNil(t, d.Spec.Replicas)
	require.Equal(t, int32(1), *d.Spec.Replicas)
	require.Equal(t, int32(1), d.Status.ReadyReplicas)
	baseline := a.Status.ReadyReplicas
	require.Positive(t, baseline)
	pods, err := readyOwnedPods(ctx, client, ns, d.UID)
	require.NoError(t, err)
	require.Len(t, pods, 1)
	victim := pods[0]
	connect := func() *k8s.Tunnel {
		tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, service, 0, 3001)
		tunnel.ForwardPort(t)
		return tunnel
	}
	first := connect()
	defer first.Close()
	s := appSession(t, "http://"+first.Endpoint(), origin, "", "")
	// GAIA uses secure cookies; the port-forward connects directly to the test API.
	s.login(t)
	const fixtureModel = "lmstudio/gaia-acceptance"
	title := "gaia-recovery-" + marker(t)
	var chat struct{ ID string }
	s.request(t, api+"/conversations", map[string]string{"title": title, "model": fixtureModel}, &chat, 200, 201)
	require.NotEmpty(t, chat.ID)
	submit := func(prompt string) string {
		t.Helper()
		var run struct{ RunID string }
		s.request(t, api+"/runs", map[string]any{"conversationId": chat.ID, "model": fixtureModel, "tools": []string{}, "providerStreamingEnabled": true, "content": []map[string]string{{"type": "text", "text": prompt}}}, &run, 200, 201, 202)
		require.NotEmpty(t, run.RunID)
		return run.RunID
	}
	status := func(id string) string {
		t.Helper()
		var run struct{ Status string }
		s.request(t, api+"/runs/"+url.PathEscape(id), nil, &run, 200)
		return run.Status
	}
	complete := func(id string) {
		t.Helper()
		require.NoError(t, wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(context.Context) (bool, error) {
			state := status(id)
			require.NotContains(t, []string{"failed", "cancelled"}, state)
			return state == "completed", nil
		}))
	}
	id := submit(title)
	fixture, err := ds.Get(ctx, "recovery-model", metav1.GetOptions{})
	require.NoError(t, err)
	require.NoError(t, wait.PollUntilContextTimeout(ctx, time.Second, 90*time.Second, true, func(ctx context.Context) (bool, error) {
		return fixtureProcessing(ctx, client, ns, fixture.UID, title)
	}), "fixture must be processing this run before interruption")
	require.NotContains(t, []string{"completed", "failed", "cancelled"}, status(id))
	grace := int64(1)
	require.NoError(t, client.CoreV1().Pods(ns).Delete(ctx, victim.Name, metav1.DeleteOptions{GracePeriodSeconds: &grace, Preconditions: &metav1.Preconditions{UID: &victim.UID}}))
	require.NoError(t, wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		current, err := ds.Get(ctx, worker, metav1.GetOptions{})
		if err != nil {
			return false, err
		}
		pods, err := readyOwnedPods(ctx, client, ns, d.UID)
		if err != nil {
			return false, err
		}
		for _, p := range pods {
			if current.Status.ReadyReplicas == 1 && p.UID != victim.UID {
				return true, nil
			}
		}
		return false, nil
	}))
	complete(id)
	if redis != nil {
		exerciseRedisOutage(t, client, ns, apiName, worker, baseline, redis)
	}
	second := connect()
	defer second.Close()
	s.base = "http://" + second.Endpoint()
	var read struct{ Title string }
	s.request(t, api+"/conversations/"+url.PathEscape(chat.ID), nil, &read, 200)
	require.Equal(t, title, read.Title)
	require.Equal(t, "completed", status(id))
	complete(submit("Verify the queue after reconnect."))
}

func exerciseRedisOutage(t *testing.T, client kubernetes.Interface, ns, apiName, worker string, baseline int32, r *apps.StatefulSet) {
	t.Helper()
	ctx := t.Context()
	redis := r.Name
	ds := client.AppsV1().Deployments(ns)
	states := client.AppsV1().StatefulSets(ns)
	scale := func(ctx context.Context, from, to int32) error {
		scale, err := states.GetScale(ctx, redis, metav1.GetOptions{})
		if err != nil {
			return err
		}
		if scale.UID != r.UID || scale.Spec.Replicas != from {
			return fmt.Errorf("unexpected Redis identity or scale before restoring %d replicas", to)
		}
		scale.Spec.Replicas = to
		_, err = states.UpdateScale(ctx, redis, scale, metav1.UpdateOptions{})
		return err
	}
	ready := func(ctx context.Context, after bool) (bool, error) {
		counts, err := readRecoveryReplicas(ctx, states, ds, redis, worker, apiName)
		if err != nil {
			return false, err
		}
		return counts.ready(after, baseline), nil
	}
	// Register restoration before the request: a lost response can still have scaled Redis down.
	restored := false
	t.Cleanup(func() {
		if restored {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		sc, err := states.GetScale(ctx, redis, metav1.GetOptions{})
		require.NoError(t, err)
		if sc.UID == r.UID && sc.Spec.Replicas == 0 {
			require.NoError(t, scale(ctx, 0, 1))
		}
	})
	require.NoError(t, scale(ctx, 1, 0))
	require.NoError(t, wait.PollUntilContextTimeout(ctx, time.Second, 3*time.Minute, true, func(c context.Context) (bool, error) { return ready(c, false) }), "Redis outage must withdraw API and worker readiness")
	require.NoError(t, scale(ctx, 0, 1))
	restored = true
	require.NoError(t, wait.PollUntilContextTimeout(ctx, time.Second, 5*time.Minute, true, func(c context.Context) (bool, error) { return ready(c, true) }))
}

type recoveryReplicas struct {
	redis, worker, api int32
}

func readRecoveryReplicas(ctx context.Context, states appsclient.StatefulSetInterface, ds appsclient.DeploymentInterface, redis, worker, apiName string) (recoveryReplicas, error) {
	rs, e := states.Get(ctx, redis, metav1.GetOptions{})
	if e != nil {
		return recoveryReplicas{}, e
	}
	w, e := ds.Get(ctx, worker, metav1.GetOptions{})
	if e != nil {
		return recoveryReplicas{}, e
	}
	a, e := ds.Get(ctx, apiName, metav1.GetOptions{})
	if e != nil {
		return recoveryReplicas{}, e
	}
	return recoveryReplicas{redis: rs.Status.ReadyReplicas, worker: w.Status.ReadyReplicas, api: a.Status.ReadyReplicas}, nil
}

func (r recoveryReplicas) ready(after bool, baseline int32) bool {
	if after {
		return r.redis == 1 && r.worker == 1 && r.api >= baseline
	}
	return r.redis == 0 && r.worker == 0 && r.api == 0
}
