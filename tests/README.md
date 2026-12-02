# Verify a deployment

The pull request workflow checks Terraform formatting, validates the Azure, local kind and Kubernetes Argo CD roots, and runs the mocked Azure plan tests. It also runs the Go suite with operator overlay rendering enabled. Live rehearsals are started separately by an operator.

Run the plan suite for each Azure root. The providers are mocked during the tests. Initialization installs the versions pinned in each root’s lock file.

```sh
for stack in terraform/azure/stacks/*; do
  terraform -chdir="$stack" init -backend=false -lockfile=readonly &&
  terraform -chdir="$stack" validate &&
  terraform -chdir="$stack" test || exit 1
done
kubectl kustomize gitops/example-app > /dev/null
kubectl kustomize gitops/gateways/byo > /dev/null
kubectl kustomize gitops/gateways/managed > /dev/null
```

## Live acceptance

For connected-device video and audio, run the [external media acceptance](live/media/README.md) with the optional LiveKit and SeaweedFS installation.

Use the [local Argo lifecycle test](../terraform/kubernetes/stacks/argocd/README.md#test-the-complete-local-lifecycle) to apply and destroy both a real kind cluster and its Helm release. For worker interruption, Redis recovery, private chart federation or public certificate renewal, see the [live scenarios](live/README.md). The [Go launcher](terratest/cmd/azure-live) prepares the Azure environment, invokes the Terratest checks and verifies teardown.

The [Go/Terratest gateway suite](terratest/README.md) handles the AKS checks that span Kubernetes and Azure. It checks the route status for the current resource generation, verifies each TLS frontend and WAF attachment, and executes the example app's approval flow through each gateway. Optional cases exercise Argo self-healing and the different ownership rules during gateway teardown. The Azure runner invokes the data-plane tests twice, with and without backend TLS.

Use Go for deployed application, Kubernetes, Azure and rendered-manifest checks. The Azure launcher handles fixture setup and interrupted-run cleanup. Browser media acceptance runs directly from TypeScript with Node and Chromium.

Use `.tftest.hcl` for Terraform inputs, outputs, resource wiring and provider lifecycle. The default Azure tests use mocked providers. The separate kind test performs a real apply and lets Terraform destroy the cluster at the end. With Docker running, choose an unused cluster name and a new, private directory for its kubeconfig:

```sh
stack=terraform/local/stacks/kind
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
terraform -chdir="$stack" init -lockfile=readonly
terraform -chdir="$stack" test -test-directory=live-tests \
  -var="cluster_name=gaia-test-$(date +%s)" -var="kubeconfig_path=$KUBECONFIG"
```

The [Azure acceptance runner](live/README.md) coordinates Terraform with operations that happen after an apply. It signs in to GAIA, approves an app-owned tool, checks TLS and WAF through the actual gateways and waits for the ALB controller to clean up before destroying AKS. Run it explicitly in a test subscription. You can run the Go checks against an existing disposable deployment. The render test also runs offline.

Use a dedicated environment, a unique resource group per root, private Terraform state, and a synthetic owner. The test writes a conversation and executes a deterministic example tool. It needs no LLM credentials. Set the owner's `INITIAL_OWNER_EMAIL` and `INITIAL_OWNER_PASSWORD` through your local secret source. Never point this probe at an account whose chats should remain unchanged.

| Deployment | Sequence |
| --- | --- |
| App Service | Follow the [App Service guide](../terraform/azure/stacks/appservice-postgres/README.md). Confirm the two Azure sites reference the same plan. Check the generated frontend config and fetch its referenced JavaScript bundle. Run the approval probe against the API and configured web origin. Connect separately with the runtime SQL login and verify a stored conversation, applied migrations, and absence of schema CREATE. If using a config mount, put a harmless observable override in that file and verify its effect. |
| Local Kubernetes | Sync the [consumer workload](../gitops/README.md). Port-forward the service and run the approval probe. On disposable data, let Argo correct a deliberate replica-count change. Check a conversation survives a pod replacement. |
| AKS | Apply the desired gateway modes, verify each route's status and run the probe through each frontend independently. Remove the controller-managed gateway using the documented teardown order. Verify ordinary AKS still serves the app through its internal Service after both gateways are removed. |
| Optional services | Check the configured Container App’s readiness and HTTPS response, Key Vault’s RBAC and firewall, and the WAF policy mode and attachment. For MQTT, enroll a disposable client with its own certificate and the device group attribute, connect with MQTT 5 over TLS, subscribe to its downlink and verify an acknowledged QoS 1 publish on its uplink. Remove the test registration. |

```sh
GAIA_APPROVAL_LIVE=1 GAIA_APP_API=https://api.example.com GAIA_WEB_ORIGIN=https://chat.example.com \
  go -C tests/terratest test -count=1 -run '^TestApplicationApproval$' .
```

For a gateway with test DNS, set `GAIA_APP_GATEWAY` to the actual frontend FQDN and `GAIA_APP_CA` to the CA PEM file. The API hostname remains the TLS server name. The probe checks readiness, anonymous denial, sign-in, conversation readback, the exact pending tool, approval, completion and its deterministic result.

## End the rehearsal

Use the same working directory, state, subscription and variables that created it. Review a saved destroy plan and its resource IDs, then apply that plan. On Kubernetes, remove controller-owned gateway objects and wait for Azure cleanup first. Check `terraform state list` is empty and independently check each test group with `az group exists --name <group>`. Include the AKS node group and any provider-managed Container Apps infrastructure group. Inspect soft-deleted Key Vault records separately. Never delete a shared plan, an existing Argo CD installation, or image registries belonging to another environment.

Run `GAIA_RENDER=1 go -C tests/terratest test -count=1 -run '^TestOperatorOverlays$' .` to check custom hostname, namespace and policy overrides without a cluster. The [on-demand Azure test](live/README.md) provisions its own environment, runs real application requests and verifies teardown. It is never triggered by an ordinary pull request.
