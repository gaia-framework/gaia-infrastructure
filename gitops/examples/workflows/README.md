# Workflow execution profiles

Native execution is the default. These configurations use the workflow-capable GAIA image and chart from the same release.

## Kubernetes and Argo CD

The [AKS stack](../../../terraform/azure/stacks/aks) or [local kind stack](../../../terraform/local/stacks/kind) provisions the cluster. The [Argo CD stack](../../../terraform/kubernetes/stacks/argocd) installs the controller into the selected kubeconfig context. Argo manages the GAIA chart and its scheduling workers. Create the destination namespace `gaia` and supply the shared PostgreSQL, Redis, private storage, image pull access and GAIA Secrets required by the distributed chart.

If Argo CD, GAIA, Temporal, and their datastores share an AKS pool, budget pod slots for system pods, scheduling workers, and canary Jobs. Reserve subnet addresses and node quota for upgrade surge. In a live check with a 30-pod node, the API was ready while the workflow worker remained Pending with `Too many pods`. The same deployment completed workflows on all three profiles after scaling to two nodes. Check worker readiness alongside API health when sizing your pool.

The [workflow workload Application and project](workload) use the stock Framework chart and values in a separate deployment repository. Vendor this example into your deployment repository at `gitops/examples/workflows/`. Replace its URL in the Application and project, and set immutable commit IDs for the chart and deployment values. Supply `environments/gaia/values.yaml` with your matching GAIA image digest, environment and authentication Secret names, origins, and storage settings. This environment file is applied last. Keep one Application for the GAIA workload. If you already sync it, update that Application and preserve its release name, namespace and HPA ignore rule.

Choose the profile entries in `spec.sources[0].helm.valueFiles` between `values-distributed.yaml` and your environment file.

| Available executions | Profile values | Service prerequisite |
| --- | --- | --- |
| Native | Omit both profile files | GAIA SQL store and scheduling worker |
| Native and self-hosted Temporal | [helm-values.yaml](helm-values.yaml) | Private Temporal frontend and registered namespace |
| Native and Temporal Cloud | [cloud-values.yaml](cloud-values.yaml) | Cloud namespace, TLS egress and API-key Secret `gaia-workflow-cloud` in `gaia` |
| All three | Both files | Both Temporal prerequisites |

Set the actual Cloud endpoint and namespace in your private overlay. An external authentication or secrets controller can create the Secret. Each enabled profile uses the same address, namespace and task queue across GAIA admission and scheduling. To enable scheduled execution probes, configure `workflows.canary` for the chosen profiles, origin and dedicated test account. The example workload project allows `batch/CronJob` in `gaia`. When reusing the [generic project](../../argocd/project.yaml) or the [private OCI project](../private-helm/project.yaml), add that namespaced permission for canaries and `autoscaling/HorizontalPodAutoscaler` when enabling API autoscaling. Render the Application and project with `kubectl kustomize gitops/examples/workflows/workload`.

### Install the optional self-hosted service

The [separate Temporal Application and project](temporal) install the upstream server chart in Kubernetes namespace `temporal`. Configure its deployment repository URL and commit as above. Precreate the namespace, a `temporal-postgres` Secret containing key `password`, and the `temporal` and `temporal_visibility` PostgreSQL databases owned by the selected role. Update the [PostgreSQL values](temporal-postgresql-values.yaml) with the private database address, TLS and replica settings. Use `kubectl kustomize gitops/examples/workflows/temporal` to inspect the two resources. Sync Temporal first and wait for the post-sync Job to register the `gaia-workflows` Temporal namespace. Then sync GAIA. An installation using an existing Temporal server can proceed directly to the GAIA Application after the namespace exists.

For a Helm-managed server, install the same chart and values directly.

```sh
helm upgrade --install temporal temporal --repo https://go.temporal.io/helm-charts --version 1.8.0 \
  --namespace temporal -f temporal-postgresql-values.yaml --wait --timeout 15m
```

The chart's schema Job prepares the two stores. Its namespace Job creates `gaia-workflows` with three-day retention on first installation. Set the required retention before installation and manage subsequent retention changes with Temporal. Configure storage backups and frontend security to suit the cluster. [Temporal chart and database configuration](https://github.com/temporalio/helm-charts)

## Azure App Service

The [App Service and PostgreSQL stack](../../../terraform/azure/stacks/appservice-postgres) creates a standalone combined API and scheduling process. Configure profiles in the stack’s `api_settings` map. The web site receives its own `web_settings`. For a private Temporal frontend, set `api_virtual_network_subnet_id` to the ID of an existing subnet delegated to App Service in its region. Configure the private endpoint, DNS and routes for that subnet.

For a Cloud API key, supply an existing user-assigned identity to `api_key_vault_identity_id` and grant that identity access to the intended vault secret. The stack attaches this identity to the API site and selects it for Key Vault references. Its shared registry identity remains dedicated to image pulls. Example additions to the stack inputs follow.

```hcl
api_key_vault_identity_id = "/subscriptions/<subscription>/resourceGroups/<group>/providers/Microsoft.ManagedIdentity/userAssignedIdentities/gaia-api-secrets"
api_settings = {
  # Include the API's other required settings in this map.
  WORKFLOWS_DEFAULT_PROFILE          = "native"
  WORKFLOWS_TEMPORAL_CLOUD_ENABLED   = "true"
  WORKFLOWS_TEMPORAL_CLOUD_ADDRESS   = "<temporal-cloud-frontend>:7233"
  WORKFLOWS_TEMPORAL_CLOUD_NAMESPACE = "<namespace>.<account>"
  WORKFLOWS_TEMPORAL_CLOUD_API_KEY   = "@Microsoft.KeyVault(SecretUri=https://<vault>.vault.azure.net/secrets/gaia-temporal-cloud)"
}
```

For native execution, the stack's combined process and application database are sufficient. [GAIA workflow deployment guide](https://github.com/gaia-framework/gaia-framework/blob/develop/docs/docs/deployment/workflows.md) · [Azure Key Vault references](https://learn.microsoft.com/en-us/azure/app-service/app-service-key-vault-references)
