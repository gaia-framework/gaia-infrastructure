# AKS with optional Azure ingress

Before deploying a distributed backend, [prepare shared application storage](../../application-storage.md) for the API and workers.

After cluster bootstrap, deploy the GAIA workload with the required workflow profiles. The optional self-hosted Temporal server has a separate release, PostgreSQL stores and namespace. [Workflow GitOps examples](../../../../gitops/examples/workflows)

This root provisions Azure CNI networking, an AKS cluster with workload identity and OIDC, and a kubelet pull grant on a new or existing Azure Container Registry (ACR). Choose non-overlapping address ranges, VM capacity, the Azure region and your API-server operator IPv4. Use `names` to specify your own Azure names and `tags` for ownership and billing. Check the cluster and node resource group names are new. Run `terraform init`, then review and apply a saved plan with a private variables file.

```hcl
subscription_id = "<subscription-id>"
suffix          = "example1234"
operator_ip     = "192.0.2.10"
region          = "eastus2"
gateway_modes   = [] # Select ["byo"] or ["managed"] to provision Azure ingress.
```

### Choose a registry

Omit `registry` to create an authenticated Basic registry with a public endpoint. For a new private Premium registry, set `registry = { private_access = true }`. To use an operator-owned registry, provide its resource ID and match its public network setting. This example connects to a private registry and enables the optional [Argo CD chart reader](../../../../gitops/bootstrap/README.md).

```hcl
registry = {
  existing_id          = "/subscriptions/<subscription-id>/resourceGroups/registry/providers/Microsoft.ContainerRegistry/registries/exampleimages"
  private_access       = true
  endpoint_subnet_cidr = "10.41.6.0/27"
}
argocd_registry_reader = { identity_name = "chart-reader" }
```

For an existing public registry use just `existing_id`. Keep it outside both AKS resource groups. Omit `names.registry` when reusing a registry. The stack owns its pull grants, and, for private access, a dedicated endpoint subnet, private endpoint, DNS zone and VNet link. It leaves an external registry with its owner. For a custom network, choose a free range inside `vnet_cidr` separate from nodes and gateways. The default range is `10.41.6.0/27`. Override `names.subnets.registry` to rename the subnet. Private Link changes the registry connection only. The AKS API and optional gateways keep their own access settings.

Use `terraform output -raw registry` as the login server for both images and chart sources. Import or push your release from a trusted publisher with write access and verify the destination digest. A private endpoint requires a publisher with network and DNS access to the registry and data endpoints. Keep publishing credentials separate from the pull identities. See [registry access](../../registry.md) for permissions and ownership.

Use `az aks get-credentials -g <resource-group> -n <cluster> --file <private-kubeconfig>` and set `KUBECONFIG` in your deployment shell. Confirm the active context before applying manifests. For private access verify the registry and regional data hostnames resolve to private addresses from the cluster. Deploy a workload pinned to the registry digest without pull secrets, verify the running image ID and request its health route. If using Argo CD, verify its Application reports **Synced / Healthy** against the same registry. A deployment with an image already cached on a node can mask a pull failure. Use a fresh digest or `imagePullPolicy: Always` during acceptance.

If a new deployment reports `ErrImagePull`, inspect the pod events. During initial role propagation, the kubelet can succeed on its next retry. For persistent failures check the kubelet's role, image digest, network access and both DNS records. The kubelet and Argo CD use separate identities. A successful chart sync alone does not confirm the workload can start.

### Optional workspace pool

Enabling `workspace_node_pool` requires an explicit AKS network-policy engine. Set `network_policy` to `calico` or `azure` so the execution namespace's default-deny and callback policies have an engine to enforce them. Verify enforcement on the installed cluster before admitting workspaces. The example below adds one billable Linux worker with a finite per-pod process limit. Verify SKU/zone availability and disk attachment limits in your region. Review the saved plan before changing network policy or existing pools. Installations that only connect to enrolled or hosted VMs can omit both settings.

For a pool that needs a separate guest kernel per pod, set `workspace_node_pool.pod_sandboxing = true` on a new pool with a supported nested-virtualization SKU. Terraform requests Azure Linux and `KataVmIsolation`. Set `runtimeClassName: kata-vm-isolation` in the corresponding GAIA profile. Changing an existing pool's OS/runtime can rotate nodes. Drain its Computers first. Before admitting mutually untrusted users, verify separate guest kernels, file isolation, effective seccomp and PID limits, enforced egress and Azure Disk reattachment on the installed runtime. [AKS pod sandboxing](https://learn.microsoft.com/en-us/azure/aks/use-pod-sandboxing)

```hcl
network_policy = "calico"
workspace_node_pool = {
  vm_size = "Standard_D2s_v5"
  zones   = ["1"]
  # node_count = 1
  # pod_max_pid = 512
}
```

Drain affected Computers and confirm their writers have stopped before applying a node-pool rotation, including a zone change or removal of custom kubelet settings. The provider can cycle nodes without draining their pods. [AzureRM node-pool rotation](https://registry.terraform.io/providers/hashicorp/azurerm/latest/docs/resources/kubernetes_cluster_node_pool)

The base installation leaves new nodes ineligible for GAIA’s protected workspace selector until the operator qualifies their seccomp profile, CSI storage, network controls and effective PID limit. Include reimaged and replacement nodes in your bootstrap. Install the [execution namespace and controller configuration](../../../../gitops/examples/computers/pods/README.md) after the cluster is ready. [AKS node configuration](https://learn.microsoft.com/azure/aks/custom-node-configuration-reference)

For ordinary AKS, install Argo CD, follow the [GitOps guide](../../../../gitops/README.md) and use your existing ingress or port-forward. To add Azure Application Gateway for Containers, choose a supported region, register its providers and allocate a delegated subnet for each mode. The Terraform root creates the controller identity and its scoped Azure permissions. [Azure ALB controller prerequisites](https://learn.microsoft.com/azure/application-gateway/for-containers/quickstart-deploy-application-gateway-for-containers-alb-controller-helm)

### Configure a gateway

The tested versions were Argo CD v3.4.5, Gateway API standard CRDs v1.4.1 and ALB controller 1.8.12. Install trusted, pinned releases in the intended cluster. For the controller:

```sh
helm upgrade --install gaia-alb oci://mcr.microsoft.com/application-lb/charts/alb-controller \
  --version 1.8.12 --namespace azure-alb-system --create-namespace \
  --set albController.namespace=azure-alb-system \
  --set "albController.podIdentity.clientID=$(terraform output -raw controller_client_id)" --wait
```

Create a TLS Secret named `gaia-gateway-tls` in the workload namespace with a certificate valid for your API hostname. Set that hostname on both the Gateway listener and its HTTPRoute. The route expects Service `gaia` on port 3001. Set the namespace consistently on every resource and in the Argo destination.

| Mode | How to configure your deployment Git repo | Azure lifecycle owner |
| --- | --- | --- |
| BYO | In [the BYO settings](../../../../gitops/overlays/byo/settings.env), use the outputs `byo_id` and `byo_frontend` for the gateway ID and frontend. Set your hostname and namespace. | Terraform owns the gateway, association and frontend. |
| Managed | In [the managed settings](../../../../gitops/overlays/managed/settings.env), use the output `managed_subnet` for the delegated subnet ID. Set your hostname and namespace. | The running ALB controller creates Azure resources in the node group and removes them when the Kubernetes object is deleted. |

Apply a separate [Argo Application](../../../../gitops/argocd/gateway.yaml) with its source path set to `gitops/overlays/managed` or `gitops/overlays/byo`. Check Argo **Synced / Healthy**, Gateway **Programmed**, and HTTPRoute **Accepted / ResolvedRefs**. Test the public endpoint through each intended gateway. To qualify a test hostname before publishing DNS, the approval probe accepts `GAIA_APP_GATEWAY=<Azure-frontend-FQDN>` and `GAIA_APP_CA=<private-test-CA.pem>` and still verifies the API hostname in TLS.

### Remove a gateway or destroy a cluster

Stop Argo reconciling the gateway objects. Delete the HTTPRoutes, then Gateways, then the managed ApplicationLoadBalancer, if present. Keep the controller, federation and cluster running until the managed resource disappears from Azure. Check the BYO resource still exists if using both. Remove the controller only after that check. Plan the change to `gateway_modes` or review and apply a full destroy. Verify both resource groups are gone after a full teardown. Back up any application data you intend to keep before removing PVCs or node disks.

The [platform guide](../../../../gitops/platform.md) includes operator overlays with one hostname input, both WAF modes, vault workload identity and backend TLS. The regional `gateway_waf`, `vault_reader` (ESO provisioner), and `csi_reader` (one runtime secret) inputs are optional. For CSI, set `secret_id` to the ARM resource ID ending in `/secrets/<name>` and federate only the consuming service account.

For an environment that uses its own naming convention, override just the entries you need. The keys in `subnets` identify their purpose.

```hcl
names = {
  network             = "workloads-network"
  cluster_identity    = "workloads-cluster-identity"
  controller_identity = "workloads-gateway-identity"
  subnets             = { nodes = "cluster-nodes", byo = "edge-byo", managed = "edge-managed" }
}
```
