# Deploy GAIA Computers with Argo CD

For a personal installation, run GAIA in K3s or AKS and enroll a Linux VM as **My Computer**. The VM owns the workspace DATA disk and opens authenticated connections to GAIA. Choose hosted Azure allocation when owners should be able to request their own VM. Choose a headless pod pool when you want to schedule independent workspaces on cluster nodes.

| Operator overlay | Where the workspace runs | Additional infrastructure |
| --- | --- | --- |
| [enrolled](enrolled/kustomization.yaml) | An enrolled local or Azure VM | A signed Linux guest that can reach GAIA over HTTPS/WSS |
| [k3s-hosted](k3s-hosted/kustomization.yaml) | A private, GAIA-managed Azure VM | Private guest network, signed gallery image and scoped maintenance credential |
| [aks-hosted](aks-hosted/kustomization.yaml) | A private, GAIA-managed Azure VM | The same guest infrastructure plus AKS Workload Identity for maintenance |
| [pool-controller](pool-controller/kustomization.yaml) | Headless workspaces in pods with their own PVCs | The [execution namespace and storage baseline](pods/README.md), qualified worker nodes and a scoped controller token |

Each control-plane overlay configures the same `gaia-api` Argo Application. Start from one overlay and combine the needed Helm values in your deployment repository. The examples are opt-in. The standard GAIA installation and ingress paths continue to use their existing defaults.

## Configure the installation

1. Use the [GAIA backend chart](https://github.com/gaia-framework/gaia-framework/tree/HEAD/charts/gaia-backend). Check out a Framework release that includes backend chart 0.10.0 so Helm can resolve the sibling voice chart. Verify the version in `charts/gaia-backend/Chart.yaml` before packaging. From that checkout, register the PostgreSQL dependency repository and build the package.

   ```sh
   helm repo add bitnami https://charts.bitnami.com/bitnami
   helm dependency build charts/gaia-backend
   helm package charts/gaia-backend
   ```

   Follow the [private OCI chart setup](../private-helm/README.md) to publish `gaia-backend-0.10.0.tgz` to your registry and configure Argo CD. Set the overlay's chart version and compatible backend image digest. Replace the example registry, digest and account IDs.
2. In the GAIA namespace, supply `gaia-runtime` for shared service connections, `gaia-signing` for the API and `gaia-verifier` with the verification settings needed by workers and migrations. Create `gaia-runtime-config` with key `config.production.local.yaml`. Keep credentials and signing keys in your Secret manager. Enable durable Runs, the workspace tool capability, machine authority and durable workspace execution. GUI profiles also need the GUI tool capability. Use the signed image IDs, resource reservation and callbacks matching the enrolled guest. The Framework reference includes the full runtime fields and per-offer costs, disk and VM sizes. [Framework configuration](https://github.com/gaia-framework/gaia-framework/blob/HEAD/apps/backend/config.yaml) · [VM deployment guide](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/kubernetes.md#use-a-vm-as-a-computer) · [Workspace pool controller setup](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/kubernetes-workspaces.md#configure-a-pool)
3. Route `/api/v1`, `/workspace-machines/connect`, `/runner` and `/session` to the API through the guest- and browser-reachable TLS hostname. Support WebSocket upgrades and streaming on the desktop routes. Set the streaming request timeout for your viewing sessions. For private PKI, install the callback CA on both sides. For LiveKit, add the project configuration and reachability for the guest publisher, browser subscriber, room API and TURN.
4. For hosted Azure offers, supply an existing installation network/gallery or provision the [hosted-computers stack](../../../terraform/azure/stacks/hosted-computers/README.md). Set a numbered image version and matching signed guest digest. Give the dedicated maintenance worker its allocator credential. See the two choices below.
5. Review `kubectl kustomize gitops/examples/computers/<overlay>` against the intended cluster context. Apply your customized overlay. Wait for Argo sync, migration success and healthy API and worker replicas. Sign in through the real ingress, wake an owner’s Computer, read a file retained across deallocation, and check desktop takeover and sign-out using each enabled transport. Check the second owner's ordinary view and access decisions on every API replica.

### Hosted allocator identities

**AKS.** Use the cluster OIDC issuer and an Entra workload identity federated to the exact subject `system:serviceaccount:gaia:gaia-computer-maintenance` with the Azure token-exchange audience. Set the service account annotation in [maintenance.yaml](aks-hosted/maintenance.yaml) to the allocator’s client ID. Supply `kind: workload-identity` and `tokenFile: ${AZURE_FEDERATED_TOKEN_FILE:-/var/empty/gaia/no-allocator-token}` under `workspace-execution.hostedAzure.allocatorCredential`. Confirm the Azure webhook projects the rotating credential into the dedicated maintenance pod. [Azure Workload Identity](https://learn.microsoft.com/azure/aks/workload-identity-deploy-cluster)

**K3s.** Provision a dedicated Entra service principal and certificate. Deliver the PEM through your installation's Secret manager to `gaia-computer-allocator` under key `allocator.pem`. The dedicated maintenance worker mounts the file read-only with group access. Set `kind: certificate` and `certificatePath: /run/gaia-allocator/allocator.pem` under `workspace-execution.hostedAzure.allocatorCredential`. Verify the private key is readable inside that worker and the volume is absent from the other pods.

The signed VM profiles work independently of a pod execution pool. Review [pool setup and recovery](pods/README.md) before enabling a Kubernetes execution profile.
