# Qualify the MCP gateway on kind

Use a dedicated context. The [kind Terraform root](../../terraform/local/stacks/kind) creates the cluster. The [Argo Terraform root](../../terraform/kubernetes/stacks/argocd) bootstraps the controller. Keep each root's state and kubeconfig in the private rehearsal directory. Confirm the context before every deployment and cleanup command.

## Prepare the consumer and service identities

Use the [matching acceptance images](README.md#optional-mcp-gateway-rehearsal). Load locally built images into the named kind cluster or supply a read-only pull credential for the private registry. The consumer needs the disposable application settings used for the [application approval test](../terratest/README.md). Place them in `gaia-env` outside Git. Set `GAIA_FRAMEWORK_CONFIG_DIR=/app`, SQLite under the data PVC, the initial owner and public application origin consistently.

Create the application namespace, then run the following from `tests/terratest`. The preparation test creates two service identities and three probe identities. It fails on a pre-existing Secret name.

```sh
export KUBECONFIG=/absolute/path/to/lab-kubeconfig
export GAIA_KUBE_CONTEXT=kind-gaia-mcp-proof
export GAIA_TEST_NAMESPACE=gaia
kubectl --context "$GAIA_KUBE_CONTEXT" create namespace "$GAIA_TEST_NAMESPACE"
GAIA_MCP_PREPARE=1 go test -count=1 -run '^TestPrepareMcpIdentities$' .
```

Deploy the example consumer with gateway execution off. Port-forward its Service to the configured loopback port. Set `GAIA_APP_API`, `GAIA_WEB_ORIGIN` and the disposable owner variables in your shell, then run `GAIA_APPROVAL_LIVE=1 go test -count=1 -run '^TestApplicationApproval$' .`. This signs in and exercises ordinary approval handling before enabling MCP.

## Reconcile the gateway and verify a signed-in Run

The [operator overlay](../../gitops/examples/mcp-gateway) supplies the production pattern. For the deterministic rehearsal, compose the example consumer with [the provider fixture](fixtures/mcp/kustomization.yaml), which already includes the gateway base. Copy the operator's `client.yaml`, the fixture's `consumer.yaml` and `consumer-mcp.json` into your overlay. Apply the two patches to the `gaia-example` Deployment. Generate the `mcp-test-catalog` ConfigMap from `consumer-mcp.json`. Substitute both image digests. The [Azure launcher](../terratest/cmd/azure-live/mcp.go) constructs this same overlay for its acceptance runs. The provider listens only inside the cluster and its policy permits requests from gateway pods.

Make the overlay available from your operator repository or package the rendered resources as a private Helm chart. Configure the Argo AppProject source and destination, then sync the Application. Wait for Synced and Healthy. Restart port-forwarding after a consumer rollout. Run:

```sh
GAIA_MCP_TRANSPORT=1 go test -count=1 -v -run '^TestMcpGatewayTransport$' .
GAIA_APPROVAL_LIVE=1 GAIA_MCP_LIVE=1 go test -count=1 -v -run '^TestApplicationApproval$' .
kubectl --context "$GAIA_KUBE_CONTEXT" -n "$GAIA_TEST_NAMESPACE" logs deploy/mcp-fixture
```

Set `GAIA_MCP_TRACE_CONTEXT` and `GAIA_MCP_TRACE_NAMESPACE` to the same context and namespace to assert the provider logged the receipt returned by the signed-in Run. `TestMcpGatewayTransport` independently checks service authentication, positive controls and forbidden network paths under the cluster's CNI.

## Workers, outages and personal connections

For a worker test, deploy the stock distributed chart with the matching consumer image, PostgreSQL with pgvector, Redis and prepared object storage. Ensure the `vector` extension is enabled in the test database or the migration role can create it. Set `workers.combined.workingDir=/app` and `workers.combined.command=["node","/app/build/worker.js"]` for the sample consumer. Add the [scoped gateway values](../../gitops/examples/mcp-gateway/helm-values.yaml) and mount the same fixture catalog. Point the approval test at the distributed API Service. Correlate its receipt with the provider and the worker log entry for `mcp_fixture__receipt`.

For the outage rehearsal, use the instrumented fixture consumer and a one-replica gateway. Set the trace context and namespace above and pause Argo auto-sync. Switch back to the standalone `gaia-example` fixture and point `GAIA_APP_API` at the port-forwarded URL for its Service. From `tests/terratest` run `GAIA_MCP_OUTAGE_CYCLE=1 go test -v -count=1 -run '^TestMcpGatewayOutageRecovery$' .`. The test checks a baseline provider receipt, scales the gateway to zero and waits for its pod to disappear. It requires a transport failure from the selected receipt tool's execution in the specific GAIA Run, checks the provider never saw that challenge, exercises ordinary approvals, restores the replica and verifies a fresh provider receipt. It also restores the replica if an assertion fails. Re-enable auto-sync afterward. For rotation, install the replacement client leaf and key from `mcp-test-rotated` through your secret provisioner, restart the actual caller, restore port-forwarding and repeat the test on a new connection.

The [Framework acceptance guide](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/mcp-gateway.md#verify) describes the separate two-user CenterAuth test. A Service DNS origin requires HTTPS, provider TLS trust and exact operator-origin/egress rules. The [optional Microsoft Learn test](README.md#optional-mcp-gateway-rehearsal) verifies that GAIA waits for approval before sending a user's tool arguments.

Delete the lab Argo Application first to stop reconciliation. Destroy the isolated Argo and kind Terraform roots in that order. Verify both state lists are empty, the lab Docker node is absent and the temporary credential material has been removed.
