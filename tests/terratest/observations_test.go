package acceptance

import (
	"testing"

	"github.com/stretchr/testify/require"
	autoscaling "k8s.io/api/autoscaling/v2"
	core "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	gateway "sigs.k8s.io/gateway-api/apis/v1"
)

func TestControllerDeploymentScope(t *testing.T) {
	const namespace = "controllers"
	deployment := func(ns string, name any) map[string]any {
		return map[string]any{"group": "apps", "kind": "Deployment", "namespace": ns, "name": name}
	}
	valid := deployment(namespace, "controller")
	require.Equal(t, "controller", controllerDeployment([]any{nil, deployment("other", "foreign"), valid}, namespace))
	// A malformed first match must fail validation instead of selecting a later resource.
	require.Empty(t, controllerDeployment([]any{deployment(namespace, nil), valid}, namespace))
}

func TestBackendTLSLogsCheckEveryActivePod(t *testing.T) {
	deleted := metav1.Now()
	pods := []core.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "old", DeletionTimestamp: &deleted}},
		{ObjectMeta: metav1.ObjectMeta{Name: "first"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "last"}},
	}
	logs := map[string]string{"old": "canary", "first": "GET /probe HTTP/1.1"}
	check := func() (bool, error) {
		return checkBackendTLSLogs(pods, "/probe", "canary", func(name string) ([]byte, error) {
			return []byte(logs[name]), nil
		})
	}
	found, err := check()
	require.NoError(t, err)
	require.True(t, found)

	logs["last"] = "GET /probe?token=canary HTTP/1.1"
	_, err = check()
	require.ErrorContains(t, err, "logged a synthetic query token")

	logs["first"], logs["last"] = "GET /probe-other HTTP/1.1", ""
	found, err = check()
	require.NoError(t, err)
	require.False(t, found)
}

func TestCurrentRouteAddress(t *testing.T) {
	const name = "frontend"
	ip, host := gateway.IPAddressType, gateway.HostnameAddressType
	g := &gateway.Gateway{}
	g.Status.Addresses = []gateway.GatewayStatusAddress{
		{Type: &ip, Value: "192.0.2.1"},
		{Type: &host},
		{Type: &host, Value: "first.example.test"},
		{Type: &host, Value: "second.example.test"},
	}
	route := &gateway.HTTPRoute{}
	route.Generation = 2
	parent := gateway.RouteParentStatus{
		ParentRef: gateway.ParentReference{Name: name},
		Conditions: []metav1.Condition{
			{Type: "Accepted", Status: metav1.ConditionTrue, ObservedGeneration: 2},
			{Type: "ResolvedRefs", Status: metav1.ConditionTrue, ObservedGeneration: 1},
		},
	}
	route.Status.Parents = []gateway.RouteParentStatus{parent}
	require.Empty(t, routeAddress(g, route, name))
	route.Status.Parents[0].Conditions[1].ObservedGeneration = route.Generation
	require.Empty(t, routeAddress(g, route, "other"))
	require.Equal(t, "first.example.test", routeAddress(g, route, name))
}

func TestDisruptionRequiresMatchingPodsAndCurrentCPU(t *testing.T) {
	selector := map[string]string{"app": "api"}
	pods := []core.Pod{{ObjectMeta: metav1.ObjectMeta{Labels: selector}}, {}}
	pdb := &policy.PodDisruptionBudget{}
	pdb.Spec.Selector = &metav1.LabelSelector{MatchLabels: selector}
	pdb.Status.CurrentHealthy = 2
	pdb.Status.DisruptionsAllowed = 1
	hpa := &autoscaling.HorizontalPodAutoscaler{}
	cpu := &autoscaling.ResourceMetricStatus{Name: core.ResourceCPU}
	hpa.Status.CurrentMetrics = []autoscaling.MetricStatus{{Resource: cpu}}
	canDisrupt := func() bool { return apiCanDisrupt(hpa, pdb, pods, 2) }

	require.False(t, canDisrupt())
	pods[1].Labels = selector
	require.False(t, canDisrupt())
	utilization := int32(20)
	cpu.Current.AverageUtilization = &utilization
	require.True(t, canDisrupt())
	pods[1].Labels = nil
	require.False(t, canDisrupt())
	pods[1].Labels = selector
	pdb.Status.DisruptionsAllowed = 0
	require.False(t, canDisrupt())
}

func TestReplacementRequiresVictimGoneAndNewUID(t *testing.T) {
	const victim = "victim"
	original := map[types.UID]bool{victim: true, "retained": true}
	pod := func(uid types.UID) core.Pod { return core.Pod{ObjectMeta: metav1.ObjectMeta{UID: uid}} }
	require.False(t, hasReplacementPod([]core.Pod{pod("new"), pod(victim)}, victim, original))
	require.False(t, hasReplacementPod([]core.Pod{pod("retained")}, victim, original))
	require.True(t, hasReplacementPod([]core.Pod{pod("retained"), pod("new")}, victim, original))
}

func TestRecoveryReplicaThresholds(t *testing.T) {
	var counts recoveryReplicas
	require.True(t, counts.ready(false, 2))
	require.False(t, counts.ready(true, 2))
	counts = recoveryReplicas{redis: 1, worker: 1, api: 1}
	require.False(t, counts.ready(false, 2))
	require.False(t, counts.ready(true, 2))
	counts.api = 2
	require.True(t, counts.ready(true, 2))
	counts.worker = 0
	require.False(t, counts.ready(true, 2))
}

func TestFederatedTokenRequiresNonemptyPath(t *testing.T) {
	token := core.EnvVar{Name: "AZURE_FEDERATED_TOKEN_FILE"}
	pods := []core.Pod{{}, {Spec: core.PodSpec{Containers: []core.Container{{}, {Env: []core.EnvVar{token}}}}}}
	require.False(t, hasFederatedTokenFile(pods))
	pods[1].Spec.Containers[1].Env[0].Value = "/fixture"
	require.True(t, hasFederatedTokenFile(pods))
}
