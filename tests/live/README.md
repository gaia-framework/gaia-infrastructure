# On-demand Azure deployment test

Run this explicitly when changing the AKS stack, Azure gateway manifests or identity wiring. It provisions billable resources in the selected Azure subscription. Ordinary Terraform and render tests require no Azure deployment.

The launcher owns a fresh Basic registry and writes test image and chart tags. To qualify private connectivity or a shared registry, use the [registry acceptance procedure](../../terraform/azure/registry.md#verify-the-deployment) directly against disposable stacks. Keep the launcher isolated from operator-owned content.

Install Azure CLI, Terraform, kubectl, Helm and the Go version in [the test module](../terratest/go.mod). The launcher generates its private test certificates with Go. The default run checks both gateways before and after enabling backend TLS. The GitOps modes run the private chart, certificate and approval checks. The optional [gateway test guide](../terratest/README.md) covers Argo self-healing, route recreation and controller cleanup. Sign in to the intended subscription. Use a region that supports Application Gateway for Containers, a public IPv4 address from which your test runner can reach the AKS API, and quota for two nodes. The operator needs resource provisioning, scoped role assignment, source ACR read and target ACR import permissions. The controller uses workload identity. The synthetic vault permits the runner and the test cluster's egress IP.

Put the Go installation on an absolute, trusted PATH outside the checkout. The runner resolves symlinks and pins the executable before provisioning. On Unix it rejects world-writable installations. On Windows, restrict write access to the toolchain directory using its ACLs. The cleanup command does not run acceptance tests.

Prepare **fresh** test signing keys, application encryption keys and an initial owner in a private backend.env file. The framework's self-hosted initializer can create a disposable backend.env in a private directory. Follow the self-hosting guide for your framework version. The harness chooses test-only storage, origins and SQLite.

Supply the ACR digest of an image with the example application's approval-aware provider. The rehearsal selects `example-provider/approval-demo` and sets `OPENAI_LLM_PROVIDER_ENABLED=false` so the production image can start without an OpenAI key. Other consumer apps should use an acceptance action from their own application.

```sh
go -C tests/terratest run ./cmd/azure-live \
  --subscription "$TEST_SUBSCRIPTION_ID" --region eastus2 \
  --operator-ip "$TEST_RUNNER_IPV4" \
  --image "$EXAMPLE_APP_ACR_IMAGE_BY_DIGEST" \
  --backend-env /private/new-gaia-test/backend.env
```

For a directory-restricted identity, pass its object ID with `--operator-object-id`. Supply an absolute path for `--backend-env`. Supply a vault-compatible public egress route from the test runner. The launcher uses local state in the default workspace under its private directory. It ignores inherited Terraform variable and CLI argument overrides. Keep this directory for interrupted cleanup.

The test creates a uniquely tagged vault resource group and uses Terraform to provision a new AKS environment with separate delegated subnets. It imports the consumer image into the new registry and installs pinned Gateway API, ALB controller, cert-manager and ESO versions. It checks both frontends using the test API hostname and a disposable CA, without publishing DNS. It verifies the controller-owned managed WAF binding, a normal GAIA sign-in and approval, a marker blocked by WAF, and the route to the TLS backend. It also reads a synthetic Key Vault value through **both** ESO and CSI. Existing workloads and bot tokens are outside the test.

### Optional MCP gateway rehearsal

For a local rehearsal, see [Qualify the MCP gateway on kind](mcp-kind.md). Follow the [private gateway operator guide](../../gitops/examples/mcp-gateway/README.md) for application and network settings. Pass `--mcp-gateway-image REGISTRY.azurecr.io/gaia/mcp-gateway@sha256:DIGEST` alongside `--image` to add the gateway to a direct, `--gitops byo` or `--gitops managed` rehearsal. The runner imports both private images, requests an AKS network policy engine and keeps the gateway off the public routes. Omit the flag to run the ordinary application rehearsal.

Use a test consumer that implements both the existing approval demo and the deterministic `mcp receipt <challenge>` prompt. The fixture pins the provider and two tool files from [gaia-example-app at `96d6ac7`](https://github.com/gaia-framework/gaia-example-app/tree/96d6ac7eca33424054110075d01f0cb5c73a792f) by Git content hash. A checkout with those objects works even if its current files differ. A shallow clone of a newer branch may lack them.

Set `FRAMEWORK` to a Framework checkout with TypeScript installed. Run these commands from the infrastructure root to fetch the pinned objects into a temporary repository. The builder reads the Git objects directly, so no checkout or example-app dependency install is required.

```sh
EXAMPLE_APP=$(mktemp -d) &&
  git init "$EXAMPLE_APP" &&
  git -C "$EXAMPLE_APP" fetch --no-tags --depth=1 https://github.com/gaia-framework/gaia-example-app.git 96d6ac7eca33424054110075d01f0cb5c73a792f &&
  node tests/live/fixtures/mcp/check-consumer.mjs "$FRAMEWORK" "$EXAMPLE_APP"
```

The check stages the consumer in a temporary directory and tests approval, receipt and personal documentation prompts without a cluster. CI runs it against a single revision. When refreshing the fixture, update the builder pins, the workflow checkout and this revision together. Check runtime imports and repeat the [live rehearsal](mcp-kind.md) before adopting a different provider.

To build the private image:

1. Build the stock gateway and backend Dockerfiles from the same Framework Git revision, including its matching runtime base image. Push only to your private test registry.
2. Run `node tests/live/fixtures/mcp/build-consumer.mjs "$FRAMEWORK" "$EXAMPLE_APP" "$NEW_BUILD_DIR"` with a new staging directory.
3. Build and push the generated Dockerfile with `--build-arg BACKEND_IMAGE=REGISTRY.azurecr.io/gaia/backend@sha256:DIGEST`. Supply the resulting **consumer** digest to `--image`. This image adds the fixture model and ordinary approval demo to the matching backend.
4. Supply the disposable backend environment described below. Start the runner from `tests/terratest`. Check regional quota and availability of the node VM size for this subscription before starting. Use `--node-vm-size` if your region requires a different SKU. Keep the printed private rehearsal directory until teardown finishes.

For an optional live documentation search, enable user-added servers on the test consumer and set the same approved origin `https://learn.microsoft.com` on both processes. Permit the provider through the gateway egress policy. With the test consumer built above, set `GAIA_MCP_LEARN_APPROVAL=1`, `GAIA_APP_API`, `GAIA_WEB_ORIGIN` and the disposable owner credentials, then run `go test -run '^TestPersonalMcpApproval$' -count=1 .`. The test waits for the mandatory tool approval, approves the fixed public query, checks the result and disconnects the saved endpoint. CDN addresses can change between discovery and execution. Use an FQDN-capable policy or an equivalent controlled egress path for ongoing deployments.

Each authenticated Run sends a fresh challenge and checks the completed tool invocation for the SHA-256 receipt. The private fixture accepts calls only from the gateway. The transport test exercises authorized, missing, wrong-SAN and untrusted client identities and checks allowed and denied network paths. The test issuer keeps its signing keys in memory. For AKS, the two leaf bundles pass through the lab Key Vault and External Secrets. The gateway pod receives no Azure credentials. After the CSI rollout the direct test uses the actual backend identity to read the synthetic runtime secret and requires a Key Vault RBAC denial for the gateway bundle. It then runs the [outage and restoration test](mcp-kind.md#workers-outages-and-personal-connections) through a real GAIA frontend with the mounted client certificate. Local rehearsals can run `TestPrepareMcpIdentities` with `GAIA_MCP_PREPARE=1`, an explicit `KUBECONFIG`, `GAIA_KUBE_CONTEXT` and `GAIA_TEST_NAMESPACE` instead. Run `TestMcpGatewayTransport` with those same settings and `GAIA_MCP_TRANSPORT=1` after installing the receipt fixture.

## Recover an interrupted run

The launcher prints a private rehearsal directory before creating cloud resources. Save that path. On success or an ordinary test failure it removes the gateway objects, waits for Azure to retire the managed gateway, applies a checked destroy plan, verifies empty state and all three group names, then removes the directory. A deleted Key Vault remains subject to its soft-delete retention.

After Ctrl+C, a reboot or a teardown error, make sure the original launcher and its Terraform process have exited. Sign Azure CLI back into the same subscription and run this from the checkout, using the absolute directory printed by the launcher:

```sh
go -C tests/terratest run ./cmd/azure-live --cleanup "$REHEARSAL_DIRECTORY"
```

Keep the directory private until teardown succeeds. It contains state and disposable credentials. If cleanup is interrupted, repeat the same command once the previous process has stopped.

- Before the `gateways-retired` checkpoint, cleanup repeats the gateway retirement checks. After that checkpoint it can resume without reaching the Kubernetes API.
- Cleanup checks ownership on each run. When Terraform state exists, it generates and validates a fresh destroy plan and verifies that the state is empty. It rechecks the ownership tag immediately before deleting each remaining application or vault group.
- A mismatched group tag, kubeconfig endpoint, checkpoint or out-of-scope destroy plan stops cleanup. Inspect the subscription and saved state before retrying. Never edit the checkpoint to skip a check.

Use the launcher flag `--node-vm-size SIZE` to pick an AKS node size available in your subscription and region before starting a new rehearsal.

For local or App Service acceptance, follow the [deployment test matrix](../README.md). An AKS pass does not qualify those different runtime paths.

## Verify API availability on a distributed installation

Set `KUBECONFIG` to the lab’s kubeconfig for both Kubernetes examples below. Run the Go commands from the repository root. Install the stock backend chart with its distributed profile and the [availability values](../../gitops/availability/values.yaml). Supply a shared PostgreSQL database, Redis, production-compatible shared blob storage, an API signing Secret and the migration identity. For Azure Blob, provision the private container named by `BLOB_STORAGE_BUCKET_NAME` before starting GAIA, and give the runtime read/write access. The chart's local object-storage preparation job does not create that cloud container. Readiness reports `object-storage: unavailable` when the target is missing or inaccessible. The API and worker images must implement the entrypoints your chart selects. A custom consumer image can supply its own chart or entrypoints. The metrics API must report CPU for the API pods.

```sh
export GAIA_KUBE_CONTEXT="$LAB_CONTEXT" GAIA_TEST_NAMESPACE="$LAB_NAMESPACE"
GAIA_AVAILABILITY_LIVE=1 GAIA_API_DEPLOYMENT="$API_DEPLOYMENT" GAIA_HPA="$API_HPA" GAIA_PDB="$API_PDB" \
  go -C tests/terratest test -count=1 -timeout=20m -run '^TestAPIAvailability$' .
```

The default check reads the HPA target, CPU measurement, ready API pods and disruption budget. In a disposable installation, set `GAIA_EVICT_ONE=1` to request one Kubernetes eviction and verify a replacement API pod becomes ready and the budget recovers. To verify application state, create a conversation before eviction and read the same ID afterward. A voluntary eviction exercises a different failure mode from losing a node.

## Interrupt a worker and Redis

Use a disposable distributed installation with one combined worker, a single Redis StatefulSet and persistent PostgreSQL. Mark only the disposable namespace with `gaia-test=recovery`. Install `tests/live/fixtures/model` there with `kubectl --context "$CONTEXT" -n "$NS" apply -k tests/live/fixtures/model`. Enable the lmstudio provider with `baseUrl: http://recovery-model:1234` and the model ID `lmstudio/gaia-acceptance` in the lab backend configuration. Expose the same base URL to the worker. Supply the disposable owner's `INITIAL_OWNER_EMAIL` and `INITIAL_OWNER_PASSWORD` through your private environment.

```sh
export GAIA_KUBE_CONTEXT="$CONTEXT" GAIA_TEST_NAMESPACE="$NS"
export GAIA_API_DEPLOYMENT="$API_DEPLOYMENT" GAIA_API_SERVICE="$API_SERVICE"
export GAIA_WORKER_DEPLOYMENT="$WORKER_DEPLOYMENT" GAIA_REDIS_STATEFULSET="$REDIS_STATEFULSET"
GAIA_RECOVERY_LIVE=1 GAIA_WEB_ORIGIN="$CONFIGURED_WEB_ORIGIN" \
  go -C tests/terratest test -count=1 -timeout=30m -run '^TestWorkerRedisRecovery$' .
```

The fixture delays a uniquely marked request. The test deletes the active worker during that request and checks that its replacement completes the original Run. It then stops the Redis replica, checks API and worker readiness, restores the previous scale, reads the same conversation and Run with the original login, and submits a new Run through the recovered queue. Keep the fixture private to the lab. The test creates disposable application data. Destroy the lab after validation.

For a development lab on kind, the [Azurite fixture](fixtures/azurite.yaml) supplies an ephemeral Blob service inside the cluster. Apply it in the workload namespace. In an operator copy of the stock chart's distributed values, set `nodeEnv: development`, change its existing `extraEnv` entry for `AZURE_STORAGE_MODE` to `azurite`, and enable `objectStoragePreparation.job.enabled`. Supply `AZURITE_BLOB_ENDPOINT=http://recovery-azurite:10000/devstoreaccount1` and a development `AZURITE_PUBLIC_BLOB_ENDPOINT` in the runtime environment. The recovery test uses the internal endpoint. Point `runtimeConfig.existingConfigMap` at `recovery-model-config`, enable it, and select key `config.development.local.yaml` and mount path `/app/apps/backend/config.development.local.yaml`. Use the matching production key/path for a lab testing production settings with Azure Blob. Set the combined worker replica count to one. Supply your image, PostgreSQL and Redis credentials, disposable owner, signing keys and origins as described above. The emulator uses disposable data and well-known development credentials. Keep its Service private.

## Verify GitOps and public HTTPS on AKS

Use the Azure runner command above with `--gitops byo` or `--gitops managed`. Install `cmctl` on PATH. This alternative exercises the Argo-managed controller installation, private ACR Helm pull via workload identity, staging ACME, trusted production issuance, explicit renewal and the example app's approval tool through the real gateway. It creates a short-lived Azure Traffic Manager DNS alias under a generated test name. It requires public DNS, outbound Internet access, available CA quota and an operator allowed to push the test chart and create Traffic Manager profiles. A complete run for each mode provisions two independent labs. The default Azure runner still covers WAF, backend TLS and Key Vault.

## Verify Container App ingress

For HTTP ingress, follow the [client certificate checks](../../terraform/azure/stacks/services/README.md#container-app-client-certificates) from a caller that can reach the app. For internal ingress, also confirm that a caller outside the environment cannot reach the application.

## Verify an outbound Container App

Set `GAIA_TEST_SUBSCRIPTION`, `GAIA_WORKER_GROUP` and `GAIA_WORKER_APP` to the subscription ID, resource group and app name of a deployed, always-running worker. Sign into Azure CLI with access to the selected subscription. Run `GAIA_WORKER_LIVE=1 go -C tests/terratest test -count=1 -run '^TestOutboundWorker$' .` from the repository root. It checks that ingress is disabled, the minimum replica count is positive and the latest active revision has a healthy, ready replica. For a bot deployment, separately exercise a real message and reply using a test platform token.

For a managed cache or a local Argo controller targeting AKS, follow [Qualify Azure Managed Redis and remote Argo CD](managed-redis.md).
