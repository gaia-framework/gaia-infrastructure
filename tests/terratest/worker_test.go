package acceptance

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	aca "github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/appcontainers/armappcontainers/v4"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/util/wait"
)

func runningReplica(replica *aca.Replica) bool {
	if replica == nil || replica.Properties == nil {
		return false
	}
	p := replica.Properties
	if p.RunningState == nil || *p.RunningState != aca.ContainerAppReplicaRunningStateRunning || len(p.Containers) == 0 {
		return false
	}
	for _, container := range p.Containers {
		if container == nil || container.Ready == nil || !*container.Ready {
			return false
		}
	}
	return true
}

func TestOutboundWorker(t *testing.T) {
	if os.Getenv("GAIA_WORKER_LIVE") != "1" {
		t.Skip("requires a disposable Azure Container App")
	}
	sub := variable(t, "GAIA_TEST_SUBSCRIPTION")
	group := variable(t, "GAIA_WORKER_GROUP")
	app := variable(t, "GAIA_WORKER_APP")
	cred, err := azidentity.NewAzureCLICredential(&azidentity.AzureCLICredentialOptions{Subscription: sub})
	require.NoError(t, err)
	clients, err := aca.NewClientFactory(sub, cred, nil)
	require.NoError(t, err)
	ctx := t.Context()
	deployment, err := clients.NewContainerAppsClient().Get(ctx, group, app, nil)
	require.NoError(t, err)
	props := deployment.Properties
	require.NotNil(t, props)
	require.NotNil(t, props.Configuration)
	require.Nil(t, props.Configuration.Ingress, "worker must have ingress disabled")
	require.NotNil(t, props.Template)
	require.NotNil(t, props.Template.Scale)
	require.NotNil(t, props.Template.Scale.MinReplicas)
	require.Positive(t, *props.Template.Scale.MinReplicas)
	require.NotNil(t, props.LatestRevisionName)
	revision := *props.LatestRevisionName
	require.NotEmpty(t, revision)
	revisions := clients.NewContainerAppsRevisionsClient()
	replicas := clients.NewContainerAppsRevisionReplicasClient()
	err = wait.PollUntilContextTimeout(ctx, 4*time.Second, 6*time.Minute, true, func(ctx context.Context) (bool, error) {
		current, e := revisions.GetRevision(ctx, group, app, revision, nil)
		if e != nil {
			return false, e
		}
		r := current.Properties
		if r == nil || r.Active == nil || !*r.Active || r.HealthState == nil || *r.HealthState != aca.RevisionHealthStateHealthy {
			return false, nil
		}
		list, e := replicas.ListReplicas(ctx, group, app, revision, nil)
		if e != nil {
			return false, e
		}
		for _, replica := range list.Value {
			if runningReplica(replica) {
				return true, nil
			}
		}
		return false, nil
	})
	require.NoError(t, err, "expected an active healthy revision with a running replica and ready containers")
}
