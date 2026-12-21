# Choose an Azure container registry

The [AKS](stacks/aks) and [App Service](stacks/appservice-postgres) Terraform stacks use the same `registry` input. Choose once, before your first apply. Local deployments do not need Azure Container Registry (ACR).

| Goal | Value in your private `.tfvars` | Who owns the registry |
| --- | --- | --- |
| Start with the lowest-cost tier | Omit `registry` | This stack creates Basic with an authenticated public endpoint. |
| Keep pulls on the workload network | `registry = { private_access = true }` | This stack creates Premium with public network access disabled. |
| Reuse a registry that permits public connections | `registry = { existing_id = "..." }` | The existing owner controls access and retains the images. |
| Attach to a private Premium registry | `registry = { existing_id = "...", private_access = true }` | The existing owner keeps the registry. This stack creates its own private endpoint and DNS. |

## Before applying

For a new registry, customize the name with `names.registry` if needed. Both new configurations disable the admin account. The public endpoint requires authentication. Private Link incurs charges for Premium, private networking and DNS. Check [ACR tiers](https://learn.microsoft.com/azure/container-registry/container-registry-skus) and [Private Link requirements](https://learn.microsoft.com/azure/container-registry/container-registry-private-endpoints).

For an existing registry, omit `names.registry`. Get the resource ID and verify the registry settings with an authorized identity.

```sh
az account show --query '{subscription:id,tenant:tenantId}'
az acr show --name "$ACR_NAME" --resource-group "$ACR_GROUP" \
  --query '{id:id,server:loginServer,sku:sku.name,public:publicNetworkAccess,roles:roleAssignmentMode}'
```

Use the full ID in your variables file. This example connects to an existing private registry.

```hcl
registry = {
  existing_id    = "/subscriptions/<subscription-id>/resourceGroups/<registry-group>/providers/Microsoft.ContainerRegistry/registries/<registry-name>"
  private_access = true
}
```

- Keep the registry outside the consumer's resource group and the AKS node group. Use separate state for the owner. The stack reads registry metadata and creates its own role assignments. It never imports the registry into its managed resources or requests admin passwords.
- For a registry in [another subscription](https://learn.microsoft.com/azure/aks/cluster-container-registry-integration#use-an-acr-in-a-different-subscription-or-attach-using-resource-id) in the same Microsoft Entra tenant, set `subscription_id` to the workload subscription and use the registry owner's full resource ID for `registry.existing_id`. Resource group names can repeat across subscriptions. The stack rejects a registry in a group it will delete, even when the ID uses different capitalization.
- Match the owner's network policy. For private access, the registry must already be Premium with public network access disabled. For public access, check any firewall restrictions against the workload's outbound addresses. Review the owner's anonymous access and admin settings separately.
- The deployment identity needs registry read and role assignment permissions. For private access it also needs permission to create an approved private endpoint connection and manage the workload network and private DNS. When using Azure CLI with multiple accounts, select the intended subscription in the deployment shell before running Terraform. Check both AzureRM and AzAPI are using that identity.
- Use a dedicated registry if workloads should only see GAIA content. For [registry-wide RBAC or repository ABAC](https://learn.microsoft.com/azure/container-registry/container-registry-rbac-abac-repository-permissions), Terraform grants `AcrPull` or `Container Registry Repository Reader` respectively. Both grants cover **all repositories**. An ABAC registry requiring repository-specific conditions needs a custom role assignment. Publishers need separate write permissions.

## Deploy and publish

Follow the stack's apply steps. AKS uses the kubelet identity for image pulls. For [Argo CD](../../gitops/bootstrap), enable `argocd_registry_reader` for a separate federated chart reader. App Service uses a shared pull identity for both sites. For a fresh private [App Service deployment](stacks/appservice-postgres#provision-and-deploy), start with `precreate_apps = true` and `enable_apps = false`. This lets you configure networking and the database firewall before starting either container.

For Private Link, the stack creates a dedicated endpoint subnet or uses the subnet supplied to the App Service stack. It links its own `privatelink.azurecr.io` zone to the workload VNet. Use a VNet without an existing link to that zone name. With custom DNS, forward the ACR private zone to a resolver that can see the link. Azure manages the registry and regional data records through the endpoint's DNS zone group. Review the extra regional data endpoints with the owner of a shared registry.

Use the **login server returned by Azure** for images and Helm repositories. It can include a suffix. Keep the ordinary registry hostname for TLS, even on private networks. Run `terraform output -raw registry` from the AKS root or `terraform output -raw registry_hostname` from the App Service root.

Push from a runner with network access to the registry and data endpoints. An internet-only runner cannot push directly to a private endpoint. For existing images you can also use [server-side import](https://learn.microsoft.com/azure/container-registry/container-registry-import-images) if the registries permit trusted services and the operator has import rights. Use a unique destination tag and compare the manifest digests. Charts still need a publisher with an appropriate network path.

## Verify the deployment

Use an isolated resource group per stack, a separate state key per run and disposable content. For an existing-registry rehearsal, create the registry separately and keep its ID and a baseline image digest. Test these paths before relying on a deployment.

1. Run `terraform plan` again. Confirm there is no unexpected registry replacement, network change or role churn. For a private registry, check that the login server and regional data hosts resolve to private addresses from the workload network. Check that a client outside the network cannot access the data plane, even with valid credentials.
2. On AKS, deploy a fresh image with no pull secret. Verify the running digest and HTTP health. Sync an OCI chart from the same registry with the Argo CD repo-server identity. Verify **Synced** and **Healthy** and check the actual application response. Role propagation can briefly delay the first pull. If it persists, check the assigned identity, role mode, DNS and network routes.
3. On App Service, enable the sites and check image pulls after a restart. Request the API's `/health/ready`, the web app's `/health`, the runtime API URL and a real JavaScript asset. For private access, verify VNet image routing on both sites.
4. For a disposable test, remove test applications and publisher grants, then review and apply the consumer's destroy plan. Verify its state is empty and its resource groups, private connections and role assignments are gone. Confirm the external registry and its original digest still exist before the owner removes the test registry.

## Upgrades and ownership

Run `terraform init` to install the pinned providers. Existing Basic deployments keep their registry. Terraform records an address move from `azurerm_container_registry.this` to `azurerm_container_registry.this[0]` inside the registry module. Review the plan before applying.

**Adding `existing_id` to a stack that already owns a registry can delete the old registry and its images.** Use a fresh consumer stack or plan a separate ownership transfer with backups and reviewed state changes. Stop if the plan proposes unexpected deletions. Before switching an existing deployment to private networking, confirm the publishing path and schedule a maintenance window for DNS, network and image-pull changes.
