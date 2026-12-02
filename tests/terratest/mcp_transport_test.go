package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

// Run only on a fresh disposable namespace with the receipt fixture and test identities.
func TestMcpGatewayTransport(t *testing.T) {
	if os.Getenv("GAIA_MCP_TRANSPORT") != "1" {
		t.Skip("requires the isolated gateway rehearsal")
	}
	ctx := variable(t, "GAIA_KUBE_CONTEXT")
	ns := variable(t, "GAIA_TEST_NAMESPACE")
	kubectl := func(input []byte, args ...string) string {
		t.Helper()
		deadline, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(deadline, "kubectl", append([]string{"--kubeconfig", variable(t, "KUBECONFIG"), "--context", ctx, "-n", ns}, args...)...)
		cmd.Stdin = bytes.NewReader(input)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return string(output)
	}
	var service corev1.Service
	require.NoError(t, json.Unmarshal([]byte(kubectl(nil, "get", "service", "mcp-gateway", "-o", "json")), &service))
	require.Equal(t, corev1.ServiceTypeClusterIP, service.Spec.Type)
	require.Empty(t, service.Spec.ExternalIPs)
	require.Empty(t, service.Status.LoadBalancer.Ingress)
	require.Len(t, service.Spec.Ports, 1)
	require.Equal(t, int32(8443), service.Spec.Ports[0].Port)
	require.Zero(t, service.Spec.Ports[0].NodePort)
	verifyMcpRoutes(t, ns, kubectl)
	image := kubectl(nil, "get", "deployment", "mcp-gateway", "-o", "jsonpath={.spec.template.spec.containers[0].image}")
	probe, err := os.ReadFile(filepath.Join("..", "live", "fixtures", "mcp", "probe.cjs"))
	require.NoError(t, err)
	// A listening destination with no ingress policy distinguishes denied egress from a dead port.
	makePod := func(name, secret string, label bool) {
		t.Helper()
		pod := mcpProbePod(name, image, secret, label)
		data, err := json.Marshal(pod)
		require.NoError(t, err)
		kubectl(data, "create", "-f", "-")
		t.Cleanup(func() { kubectl(nil, "delete", "pod", name, "--wait=false", "--ignore-not-found") })
		kubectl(nil, "wait", "--for=condition=Ready", "pod/"+name, "--timeout=180s")
	}
	makePod("mcp-denied", "", false)
	kubectl(nil, "expose", "pod", "mcp-denied", "--port=8080", "--name=mcp-denied")
	t.Cleanup(func() { kubectl(nil, "delete", "svc", "mcp-denied", "--ignore-not-found") })
	run := func(target, mode string) string { return kubectl(probe, "exec", "-i", target, "--", "node", "-", mode) }
	makePod("mcp-probe", "mcp-backend-tls", true)
	require.Contains(t, run("mcp-probe", "control"), "control passed")
	for _, tc := range []struct{ pod, mode string }{{"mcp-denied", "unrelated"}, {"deploy/mcp-gateway", "gateway-egress"}, {"mcp-probe", "authorized"}} {
		out := run(tc.pod, tc.mode)
		require.Contains(t, out, tc.mode+" passed")
		if tc.mode == "authorized" {
			receipt := strings.Split(strings.TrimSpace(out), "\n")[0]
			require.True(t, strings.HasPrefix(receipt, "mcp-"))
			require.Contains(t, kubectl(nil, "logs", "deploy/mcp-fixture"), strings.TrimSpace(receipt))
			t.Log(strings.TrimSpace(receipt))
		}
	}
	for _, item := range []struct{ name, mode string }{{"wrong", "wrong"}, {"untrusted", "untrusted"}, {"rotated", "authorized"}} {
		pod := "mcp-probe-" + item.name
		makePod(pod, "mcp-test-"+item.name, true)
		require.Contains(t, run(pod, item.mode), item.mode+" passed")
	}
}

func mcpProbePod(name, image, secret string, caller bool) corev1.Pod {
	labels := map[string]string{"probe": name}
	if caller {
		labels["gaia-mcp-client"] = "true"
	}
	container := corev1.Container{
		Name: "probe", Image: image, ImagePullPolicy: corev1.PullIfNotPresent,
		Command: []string{"node", "-e", "require('node:net').createServer(s=>s.end()).listen(8080)"},
		SecurityContext: &corev1.SecurityContext{
			ReadOnlyRootFilesystem: ptr.To(true), AllowPrivilegeEscalation: ptr.To(false),
			Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		},
		ReadinessProbe: &corev1.Probe{PeriodSeconds: 1, ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt(8080)}}},
	}
	spec := corev1.PodSpec{
		AutomountServiceAccountToken: ptr.To(false), RestartPolicy: corev1.RestartPolicyNever,
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: ptr.To(true), RunAsUser: ptr.To(int64(1000)), RunAsGroup: ptr.To(int64(1000)), FSGroup: ptr.To(int64(1000)),
			SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
		},
	}
	if secret != "" {
		container.VolumeMounts = []corev1.VolumeMount{{Name: "tls", MountPath: "/run/tls", ReadOnly: true}}
		spec.Volumes = []corev1.Volume{{Name: "tls", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: secret, DefaultMode: ptr.To(int32(0440))}}}}
	}
	spec.Containers = []corev1.Container{container}
	return corev1.Pod{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}, ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}, Spec: spec}
}

func verifyMcpRoutes(t *testing.T, namespace string, kubectl func([]byte, ...string) string) {
	t.Helper()
	ingress := kubectl(nil, "get", "ingresses.networking.k8s.io", "-o", "jsonpath={.items[*].spec.defaultBackend.service.name}{\" \"}{.items[*].spec.rules[*].http.paths[*].backend.service.name}")
	require.NotContains(t, strings.Fields(ingress), "mcp-gateway")
	kinds := kubectl(nil, "api-resources", "--api-group=gateway.networking.k8s.io", "-o", "name")
	if !strings.Contains(kinds, "httproutes.gateway.networking.k8s.io") {
		return
	}
	var routes struct {
		Items []struct {
			Metadata metav1.ObjectMeta
			Spec     struct {
				Rules []struct {
					BackendRefs []struct{ Group, Kind, Name, Namespace string }
				}
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(kubectl(nil, "get", "httproutes.gateway.networking.k8s.io", "-A", "-o", "json")), &routes))
	for _, route := range routes.Items {
		for _, rule := range route.Spec.Rules {
			for _, ref := range rule.BackendRefs {
				target := ref.Namespace
				if target == "" {
					target = route.Metadata.Namespace
				}
				require.False(t, target == namespace && ref.Group == "" && (ref.Kind == "" || ref.Kind == "Service") && ref.Name == "mcp-gateway", "unexpected gateway reference in HTTPRoute %s/%s", route.Metadata.Namespace, route.Metadata.Name)
			}
		}
	}
}
