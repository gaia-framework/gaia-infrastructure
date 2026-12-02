# Qualify Azure Managed Redis and remote Argo CD

Use a disposable installation. The worker test terminates a worker that is processing a Run. The resize test needs an operator-authorized, billable change to an HA cache. The role test reads Azure Monitor. These live scenarios run on demand.

## Prepare one installation per clustering policy

1. Use the [services stack](../../terraform/azure/stacks/services/managed-redis.md) to create an HA cache with `NoEviction` and either `OSSCluster` or `EnterpriseCluster`. Give the AKS workloads private DNS and network access to the cache. For OSS clustering, allow connections to the shard ports advertised by the service as well as the seed endpoint.
2. Deploy the [distributed GAIA recovery fixture](README.md) with PostgreSQL, shared object storage, the deterministic model, one API and one combined worker. Set `REDIS_URL`, `REDIS_TLS_SERVER_NAME`, `REDIS_MODE` and the Redis password on both processes. Select `cluster` for OSS and `standalone` for Enterprise. Use BullMQ and the framework's cluster-safe queue prefixes. Use separate namespaces, databases and caches for independent test installations.
3. Match your chart's migration and storage preparation commands to your image. Mount the model configuration at the path for the selected environment. Set the owner credentials through your secret source. Label the disposable namespace `gaia-test=recovery`.
4. Export `KUBECONFIG`, `GAIA_KUBE_CONTEXT`, `GAIA_TEST_NAMESPACE`, `GAIA_API_DEPLOYMENT`, `GAIA_API_SERVICE`, `GAIA_WORKER_DEPLOYMENT`, `GAIA_WEB_ORIGIN`, `INITIAL_OWNER_EMAIL`, and `INITIAL_OWNER_PASSWORD`. Set `GAIA_AMR_RESOURCE_ID` to the cache resource ID and `GAIA_AMR_POLICY` to its exact clustering policy. Sign in to the Azure CLI with read access to the cache and database.

From the repository root, run the worker check against each installation:

```sh
GAIA_AMR_LIVE=1 go -C tests/terratest test -count=1 -v -timeout=15m -run '^TestManagedRedisWorkerRecovery$' .
```

The test verifies the live cache policy, HA setting, and both processes' TLS endpoints, Redis modes and queue providers. It waits until the model receives the first Run, removes the worker, checks that a replacement finishes the same Run, reads the conversation and submits a second Run.

## Monitor GAIA during a cache resize

Choose an available SKU that Azure supports for the source cache. Prepare a saved Terraform plan and confirm its only resource change is an in-place update of the intended cache. In the first terminal start:

```sh
GAIA_AMR_SCALE_LIVE=1 GAIA_AMR_TARGET_SKU="$TARGET_SKU" \
  go -C tests/terratest test -count=1 -v -timeout=45m -run '^TestManagedRedisScaleContinuity$' .
```

After the baseline Run completes, record the UTC time and apply the saved plan in a second terminal. Record the end time after Azure reports success. The test submits authenticated Runs before, during and after the resize and requires each submitted Run to complete.

For an independent data check, run the following from a shell with OpenSSL and an explicit workload kubeconfig. The probe runs in the GAIA API container and uses its installed ioredis client. Keep it running through the resize. The keys expire automatically.

```sh
marker=$(openssl rand -hex 16)
kubectl --context "$GAIA_KUBE_CONTEXT" -n "$GAIA_TEST_NAMESPACE" exec -i "deploy/$GAIA_API_DEPLOYMENT" -- \
  node --input-type=commonjs-typescript - "$marker" 1800 "$GAIA_AMR_POLICY" < tests/live/fixtures/amr-continuity.ts
```

To finish early after the resize, use the same marker in a second terminal and run `kubectl --context "$GAIA_KUBE_CONTEXT" -n "$GAIA_TEST_NAMESPACE" exec "deploy/$GAIA_API_DEPLOYMENT" -- touch "/tmp/gaia-amr-$marker.done"`. Inspect the sample count, transient errors and final health. The probe fails if it reads a missing or changed sentinel after a successful read. An interrupted kubectl session does not establish a passing result.

## Verify a replica promotion

Azure Managed Redis does not expose an operator-initiated reboot or failover command. A planned scale can exercise failover. Collect independent provider evidence before recording a promotion as passed. Allow time for metric ingestion, then set `GAIA_AMR_CHANGE_START` and `GAIA_AMR_CHANGE_END` to RFC 3339 UTC timestamps for the operation.

```sh
GAIA_AMR_PROMOTION_LIVE=1 go -C tests/terratest test -count=1 -v -run '^TestManagedRedisPrimaryPromotion$' .
```

The check reads one-minute `ShardKeyCount` samples split by instance, shard, slot range and role. It requires two Redis shard UIDs to exchange primary and replica roles for the same slot range. Azure reports the shard UID separately from the VM instance ID, which can change during a resize. A healthy HA setting, a new connection or a successful resize alone cannot establish that transition. Minute sampling can miss a short-lived change. [Azure failover behavior](https://learn.microsoft.com/en-us/azure/redis/failover) · [Azure Monitor cache metrics](https://learn.microsoft.com/en-us/azure/redis/monitor-cache-reference)

## Local Argo CD managing remote AKS

Install Argo CD in a local management cluster. Register the real AKS API endpoint and its trusted CA with Argo. Scope the controller's remote service account and AppProject to the disposable workload namespace and required resource types. Supply credentials separately from Git. Short-lived registration tokens need renewal if you retain the setup. Ensure the controller can reach the AKS API and the repo-server can read the deployment repository. See the [GitOps guide](../../gitops/README.md).

Declare a nonempty `gaia-test-revision` label under the workload Deployment's `metadata.labels` in Git. Target the remote server and namespace in the Application, enable automated self-heal, and sync a known Git commit. Keep the workload kubeconfig above. Set `GAIA_ARGO_KUBECONFIG` to the local cluster kubeconfig, `GAIA_ARGO_APPLICATION` to the Application in `argocd`, and `GAIA_GIT_REVISION` to its full commit SHA. The test operator needs read access to the `kube-system` namespace on both clusters, read access to the Application, and permission to patch the test Deployment.

```sh
GAIA_REMOTE_ARGO_LIVE=1 go -C tests/terratest test -count=1 -v -timeout=12m -run '^TestRemoteArgoReconciliation$' .
```

The check verifies distinct cluster identities and a healthy sync at the expected revision. It patches the remote Deployment label and waits for local Argo to restore the Git value on the same Deployment UID. Its cleanup also restores the original value if the test fails with its own drift still present.

## Recorded live results

On November 26, 2026 (UTC), a local kind cluster running Argo CD managed two GAIA installations on remote AKS. Each installation used its own private-endpoint Azure Managed Redis cache in East US 2, shared PostgreSQL between its API and worker, and the deterministic model fixture. The published stock backend was version `19.1.0-alpha.838`.

| Check | OSSCluster | EnterpriseCluster |
| --- | --- | --- |
| Replace a worker during an active GAIA Run | Original Run completed on a replacement worker and a second Run completed. This passed again during the first resize. | Same result in both rehearsals. |
| Planned failover during the resize from `ComputeOptimized_X3` to `Balanced_B0` | Shard 4 became primary and shard 3 became replica for slots 8192–16383. | Shard 2 became primary and shard 1 became replica for slots 0–8191. |
| GAIA Run continuity during that resize | All 77 Runs submitted during scaling completed. The baseline and post-resize Runs also passed. | All 73 Runs submitted during scaling completed. The baseline and post-resize Runs also passed. |
| Local Argo CD self-heal | Restored the Git label on the same remote Deployment at the pinned revision before and after maintenance. | Same result. |

The longer Redis probes recorded 1,397 successful samples and one transient command error on OSS, and 1,421 successful samples with zero errors on Enterprise. Both finished healthy and every successful sentinel read returned the original value. These checks exercised planned maintenance and worker loss. Unplanned node or zone loss and sustained production load remain outside this rehearsal.

During the initial scale-up the long-running test client let its access cookie expire after 15 minutes and received HTTP 401. The final test used GAIA's session refresh endpoint. It completed the full return resize on both policies.

## Cleanup

Remove the disposable Argo Applications and cluster registration or delete the dedicated management cluster. Remove test workloads, private endpoints, cluster and supporting resources. Review the saved destroy plan in each cache-owner stack before applying. Verify the Azure resource groups, including the AKS node resource group, have disappeared. Preserve operator-owned resources when using an existing cluster or cache.
