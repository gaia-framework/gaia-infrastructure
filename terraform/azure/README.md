# Choose Azure infrastructure

A module is a reusable building block. A stack is a separately initialized Terraform root that selects modules, wires their outputs to inputs and owns its own state. You can use one stack, combine them through explicit IDs, or call individual modules from your own root.

| Need | Stack or module | Optional choices |
| --- | --- | --- |
| Linux App Service and PostgreSQL Flexible Server | [appservice-postgres](stacks/appservice-postgres) composes appservice, acr and postgres-flexible | The API and web can share a plan; see the stack's inputs for existing-plan and image settings. |
| Kubernetes on Azure | [aks](stacks/aks) composes network, managed-identity, aks and acr | Empty gateway_modes provisions ordinary AKS. Select byo, managed or both. Add CSI, a vault-reader identity and WAF independently. |
| Application Gateway for Containers | agc for Terraform-owned gateways; the ALB controller for managed gateways | The controller owns the managed gateway and its WAF binding. |
| Workload identities | [managed-identity](modules/managed-identity) | One module handles standalone identities and optional OIDC federations. The consuming stack assigns roles on the resource that needs them. The cluster, kubelet, ALB controller and vault reader have different responsibilities. |
| Personal Azure Computers | [hosted-computers](stacks/hosted-computers) | Dedicated guest network, outbound NAT, private gallery and scoped allocator. Choose a federated AKS service account or an existing certificate-backed principal. GAIA provisions the individual Computers. |
| [New or existing container registry](registry.md) | acr, used by AKS and App Service | Keep Basic, opt into Premium with Private Link, or connect to an operator-owned registry. |
| Network, vault, WAF | network, keyvault and waf child modules | Pass your own names, scopes and tags. A WAF policy can be shared or attached by its owning root. |
| Container Apps, Event Grid MQTT, Managed Redis and other individual services | [services](stacks/services) | Set only the desired service objects. The Container App runs the operator's image and environment; a bot is one use. For an outbound bot keep one active receiver per platform token and use a scoped Bot Service credential. |

For a persistent installation, [initialize Azure Blob remote state](remote-state.md) with a separate key for each environment and stack.

The AKS, App Service and services roots each own their own state. Never import the same Azure object into two states. Existing IDs are supported where documented by each stack or module. Use a new root with individual modules when your ownership or network topology differs. App Service plans, ACR and AKS are not prerequisites for the local deployment.

### Container registry access

By default, the AKS and App Service stacks create a Basic Azure Container Registry (ACR) with a publicly reachable endpoint. Pulls require authentication. The admin account is disabled and Basic does not support [anonymous pulls](https://learn.microsoft.com/en-us/azure/container-registry/anonymous-pull-access). The stack grants `AcrPull` to the AKS kubelet or App Service pull identity on that registry. Publishers need separate push permissions.

For an existing registry, check its [role assignment mode](https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-abac-repository-permissions). Use `AcrPull` for RBAC-only registries and `Container Registry Repository Reader` to pull images from ABAC-enabled registries. The [services stack](stacks/services) grants a Container App `AcrPull` when you supply a registry. For ABAC, grant the reader role separately.

Private access through [Azure Private Link for ACR](https://learn.microsoft.com/en-us/azure/container-registry/container-registry-private-endpoints) requires Premium, a private endpoint and DNS. Before disabling public access, verify that publishers and workloads can reach both the registry and its data endpoints over the private network. For App Service, check image pulls from both the API and web app.

### Azure Files for Azure Container Instances

GAIA can run one-shot `execute_runtime` jobs on Azure Container Instances (ACI). This optional runtime needs an Azure Files account and a protected subnet. GAIA creates a share for each execution, collects its outputs and removes the share during cleanup. For subnet and storage requirements, see [multi-instance deployment](https://github.com/gaia-framework/gaia-framework/blob/HEAD/docs/docs/deployment/multi-instance.md).

For persistent workspaces, choose local Docker, an enrolled VM, or a Kubernetes pool. The ACI workspace adapter has been retired. See [Computer deployment examples](../../gitops/examples/computers/README.md).
