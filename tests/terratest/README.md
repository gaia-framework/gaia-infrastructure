# Deployment acceptance with Go

Use these opt-in tests to verify a deployed example app, distributed Kubernetes workloads, or Azure services. Application checks create conversations and run tools under a disposable owner account. An ordinary `go test ./...` compiles the suite and skips the cloud tests.

## AKS gateway inputs

Run from this directory. Use a dedicated kubeconfig containing the AKS context named by the stack's `cluster` output. Sign Azure CLI into the test subscription with permission to read the gateways and their security policies. Supply a fresh synthetic GAIA owner and the CA that signed the test gateways' certificates.

| Environment variable | Purpose |
| --- | --- |
| `GAIA_AKS_LIVE=1` | Enables live checks. |
| `GAIA_AKS_STACK` | Initialized AKS root with the state and outputs for this lab. |
| `GAIA_AKS_NODE_GROUP` | Dedicated AKS node resource group containing the controller-created gateway. |
| `KUBECONFIG` | Private kubeconfig for this lab. |
| `GAIA_GATEWAY_CA` | PEM CA for the external HTTPS listeners. |
| `INITIAL_OWNER_EMAIL`, `INITIAL_OWNER_PASSWORD` | Disposable GAIA account for the approval-aware example app. |

```sh
go test -count=1 -v -timeout=30m -run '^(TestAzureGateways|TestAzureGatewayOwnership)$' .
```

The tests read each Gateway and HTTPRoute through the Kubernetes Gateway API, dial its actual frontend and verify TLS using the configured listener hostname. Each path must serve readiness, deny anonymous conversation access, block the test WAF marker, and execute the app-owned tool after authenticated approval. The Azure SDK verifies the expected WAF attachment on each Azure gateway. With the backend HTTPS overlays applied, set `GAIA_BACKEND_TLS=1` and rerun to verify a request in the TLS sidecar and the absence of its synthetic query token in that log.

## Optional lifecycle checks

The test operator labels only a disposable namespace with `gaia-test=<run-id>`. The run ID is the generated `q` plus ten hexadecimal characters used by the Azure live runner.

- **Argo self-healing.** For an Argo-managed ALB chart, label `azure-alb-system`, set `GAIA_AKS_RUN_ID` and `GAIA_ARGO_SELF_HEAL=1`, and run `go test -count=1 -v -timeout=10m -run '^TestArgoControllerRecovery$' .`. The test changes a chart-owned Deployment metadata label, checks the same Deployment UID regains its original value, and waits for the Application to report Synced and Healthy.
- **Recreate the gateway routes.** This temporarily removes **both** gateway routes in the lab. Use the test runner's generated resource-group names and a `gaia` namespace labeled with the same run ID. Supply `GAIA_AKS_RUN_ID`, `GAIA_GITOPS_DIR` pointing to this checkout's GitOps directory and `GAIA_AKS_REBUILD=1`. Run `go test -count=1 -v -timeout=55m -run '^TestRebuildGatewayRoutes$' .`. Use the test fixture with a running TLS backend, existing CA issuers and gateways owned directly by these overlays. The test renders both overlays, removes the routes and controller-owned ApplicationLoadBalancer, waits for Azure to remove that gateway, verifies that the Terraform-owned BYO gateway survives, and reapplies both HTTPS overlays. Rerun the data-plane checks afterward.
- **Verify retirement.** After removing the lab's Kubernetes gateway objects and before destroying its Terraform resources, set `GAIA_AKS_RETIREMENT=1` and run `go test -count=1 -v -timeout=20m -run '^TestAzureGatewayRetirement$' .`. It verifies the managed gateway has disappeared from the node group and the original BYO gateway remains.

The existing [Azure runner](../live/README.md) handles environment creation, image deployment and final destruction. The tests above can also be run against an equivalent disposable installation maintained by the operator. Destruction requires checking Azure itself because Kubernetes controllers can own resources outside Terraform state.

## Application approval

From the repository root, supply the API origin, the configured web origin and the environment variables for a disposable owner. The test signs in, creates and reads a conversation, checks the exact pending tool, approves it and verifies the deterministic receipt.

```sh
GAIA_APPROVAL_LIVE=1 GAIA_APP_API=https://api.example.com GAIA_WEB_ORIGIN=https://chat.example.com \
  go -C tests/terratest test -count=1 -v -timeout=10m -run '^TestApplicationApproval$' .
```

Set `INITIAL_OWNER_EMAIL` and `INITIAL_OWNER_PASSWORD` from your secret source. A local HTTP API must use a loopback address. For a private listener, set `GAIA_APP_CA` to its PEM CA. For a gateway without public DNS, set `GAIA_APP_GATEWAY` to its actual frontend hostname. The API origin supplies the Host header and TLS server name.

## Other scenarios

The [on-demand deployment guide](../live/README.md) shows how to run the HPA/PDB, worker and Redis recovery, and outbound Container App scenarios. Kubernetes scenarios take an explicit `KUBECONFIG`, `GAIA_KUBE_CONTEXT` and `GAIA_TEST_NAMESPACE`.

The Azure launcher calls these tests after installing their fixtures:

| Test | What must succeed |
| --- | --- |
| `TestVaultDelivery` | External Secrets Operator synchronizes the synthetic vault marker. The running consumer separately reads that value from its CSI-mounted file. |
| `TestPrivateChartFederation` | Argo CD’s repository registration has the expected credential-free fields, its repo-server has a federated token path and the consumer application becomes Synced and Healthy from the private OCI repository. |
| `TestPublicCertificate` | cert-manager issues from staging, promotes to production, renews to a different leaf and serves both production leaves over a trusted public TLS connection. |

For an offline render check, install kubectl and run `GAIA_RENDER=1 go -C tests/terratest test -count=1 -run '^TestOperatorOverlays$' .` from the repository root. This exercises the real Kustomize renderer and uses a temporary operator copy of the manifests.

The [Managed Redis and remote Argo guide](../live/managed-redis.md) covers clustered cache recovery, Azure Monitor role evidence and local Argo reconciliation on remote AKS.
