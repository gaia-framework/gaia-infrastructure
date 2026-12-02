package acceptance

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
)

func TestManagedRedisWorkerRecovery(t *testing.T) {
	if os.Getenv("GAIA_AMR_LIVE") != "1" {
		t.Skip("requires a disposable GAIA deployment connected to Azure Managed Redis")
	}
	exerciseWorkerRecovery(t, true)
}

// Verify the control-plane configuration and both live processes before interrupting a worker.
func verifyManagedRedis(t *testing.T, opts *k8s.KubectlOptions, deployments ...string) {
	t.Helper()
	id := variable(t, "GAIA_AMR_RESOURCE_ID")
	require.Regexp(t, "(?i)^/subscriptions/[^/]+/resourceGroups/[^/]+/providers/Microsoft[.]Cache/redisEnterprise/[^/]+$", id)
	policy := variable(t, "GAIA_AMR_POLICY")
	modes := map[string]string{"OSSCluster": "cluster", "EnterpriseCluster": "standalone"}
	require.Contains(t, modes, policy)
	read := func(id, field string) string {
		out, err := exec.CommandContext(t.Context(), "az", "resource", "show", "--ids", id, "--api-version", "2025-07-01", "--query", "properties."+field, "-o", "tsv").Output()
		require.NoError(t, err)
		return strings.TrimSpace(string(out))
	}
	require.Equal(t, "Enabled", read(id, "highAvailability"))
	require.Equal(t, policy, read(id+"/databases/default", "clusteringPolicy"))
	host := read(id, "hostName")
	port := read(id+"/databases/default", "port")
	require.NotEmpty(t, host)
	for _, d := range deployments {
		// Only emit non-secret fields. The connection URL may contain credentials.
		js := `const { REDIS_URL, REDIS_MODE, QUEUE_PROVIDER } = process.env;
if (!URL.canParse(REDIS_URL)) throw new Error("Invalid REDIS_URL");
const url = new URL(REDIS_URL);
console.log(JSON.stringify([url.protocol, url.hostname, url.port, REDIS_MODE, QUEUE_PROVIDER]));`
		out, err := k8s.RunKubectlAndGetOutputE(t, opts, "exec", "deploy/"+d, "--", "node", "-e", js)
		require.NoError(t, err)
		var actual []string
		require.NoError(t, json.Unmarshal([]byte(out), &actual))
		require.Equal(t, []string{"rediss:", host, port, modes[policy], "bullmq"}, actual)
	}
}

func TestManagedRedisScaleContinuity(t *testing.T) {
	if os.Getenv("GAIA_AMR_SCALE_LIVE") != "1" {
		t.Skip("requires an operator-initiated scale of a disposable HA cache")
	}
	opts, client := workloadCluster(t)
	ns, err := client.CoreV1().Namespaces().Get(t.Context(), opts.Namespace, metav1.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, "recovery", ns.Labels["gaia-test"])
	verifyManagedRedis(t, opts, variable(t, "GAIA_API_DEPLOYMENT"), variable(t, "GAIA_WORKER_DEPLOYMENT"))
	target := variable(t, "GAIA_AMR_TARGET_SKU")
	read := func(ctx context.Context) (string, string) {
		cmd := exec.CommandContext(ctx, "az", "resource", "show", "--ids", variable(t, "GAIA_AMR_RESOURCE_ID"), "--api-version", "2025-07-01", "--query", "[sku.name,properties.provisioningState]", "-o", "json")
		cmd.WaitDelay = 2 * time.Second
		out, err := cmd.Output()
		require.NoError(t, err)
		var props []string
		require.NoError(t, json.Unmarshal(out, &props))
		require.Len(t, props, 2)
		return props[0], props[1]
	}
	sku, state := read(t.Context())
	require.NotEqual(t, target, sku)
	require.Equal(t, "Succeeded", state)
	tunnel := k8s.NewTunnel(opts, k8s.ResourceTypeService, variable(t, "GAIA_API_SERVICE"), 0, 3001)
	tunnel.ForwardPort(t)
	defer tunnel.Close()
	s := appSession(t, "http://"+tunnel.Endpoint(), variable(t, "GAIA_WEB_ORIGIN"), "", "")
	s.login(t)
	const model = "lmstudio/gaia-acceptance"
	var chat struct{ ID string }
	s.request(t, api+"/conversations", map[string]string{"title": "AMR scale " + marker(t), "model": model}, &chat, 200, 201)
	require.NotEmpty(t, chat.ID)
	var refreshAt time.Time
	renew := func(ctx context.Context) {
		if time.Now().Before(refreshAt) {
			return
		}
		var session struct {
			CSRFToken string
			ExpiresIn int
		}
		s.requestContext(t, ctx, api+"/auth/session/refresh", struct{}{}, &session, 200)
		require.NotEmpty(t, session.CSRFToken)
		require.Positive(t, session.ExpiresIn)
		s.csrf = session.CSRFToken
		refreshAt = time.Now().Add(time.Duration(session.ExpiresIn) * time.Second / 2)
	}
	run := func(parent context.Context) {
		ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
		defer cancel()
		renew(ctx)
		var submitted struct{ RunID string }
		s.requestContext(t, ctx, api+"/runs", map[string]any{"conversationId": chat.ID, "model": model, "tools": []string{}, "content": []map[string]string{{"type": "text", "text": "Confirm the queue is available."}}}, &submitted, 200, 201, 202)
		require.NotEmpty(t, submitted.RunID)
		require.NoError(t, wait.PollUntilContextCancel(ctx, time.Second, true, func(ctx context.Context) (bool, error) {
			renew(ctx)
			var r struct{ Status string }
			s.requestContext(t, ctx, api+"/runs/"+url.PathEscape(submitted.RunID), nil, &r, 200)
			require.NotContains(t, []string{"failed", "cancelled"}, r.Status)
			return r.Status == "completed", nil
		}))
	}
	run(t.Context())
	t.Logf("Baseline Run completed on %s. Apply the scale to %s now.", sku, target)
	var during int
	require.NoError(t, wait.PollUntilContextTimeout(t.Context(), 10*time.Second, 35*time.Minute, true, func(ctx context.Context) (bool, error) {
		current, state := read(ctx)
		run(ctx)
		if state == "Updating" || state == "Scaling" {
			during++
		}
		return current == target && state == "Succeeded", nil
	}))
	require.Positive(t, during, "the observation window did not cover an in-progress scale")
	t.Logf("%d GAIA Runs completed while Azure reported scaling in progress", during)
}
